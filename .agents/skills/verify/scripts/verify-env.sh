#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$script_dir/../../../.." && pwd)"
tmp_base="${SCRAPE_KDL_VERIFY_TMP:-/tmp}"

die() {
  printf 'verify-env: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: verify-env.sh <command> [options]

Commands:
  launch    Build scrape-kdl into an isolated run directory and start the local fixture server
            Options: [--run-id ID] [--no-ts] [--no-server] [--evidence-dir DIR]
  doctor    Read-only health check for toolchain, repo invariants, and an active run
            Options: [--run-id ID]
  capture   Run a command and save command, stdout, stderr, exit code, and server request log
            Options: --run-id ID --feature NAME --step NAME [--allow-fail] -- <command...>
  build-rod Build scrape-kdl-rod into the active run directory using a temporary -modfile
            Options: --run-id ID
  scope     Run the narrowest repository verification checks for a changed area
            Areas: go-core | cli | ts | conformance | contracts | rod | rod-real | rod-e2e | playwright-e2e | all
  cleanup   Stop the fixture server by recorded PID and remove scratch state (preserves evidence)
            Options: --run-id ID
EOF
}

resolve_run_dir() {
  local run_id="$1"
  printf '%s/scrape-kdl-verify-%s' "$tmp_base" "$run_id"
}

resolve_default_evidence_dir() {
  local run_id="$1"
  printf '%s/scrape-kdl-verify-evidence-%s' "$tmp_base" "$run_id"
}

validate_slug() {
  local label="$1"
  local value="$2"
  [[ "$value" =~ ^[A-Za-z0-9._-]+$ ]] || die "invalid $label: $value"
}

detect_chromium() {
  if [[ -n "${PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH:-}" && -x "${PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH}" ]]; then
    printf '%s' "$PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH"
    return 0
  fi
  local candidate
  for candidate in \
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
    "/Applications/Chromium.app/Contents/MacOS/Chromium" \
    "$(command -v chromium 2>/dev/null || true)" \
    "$(command -v google-chrome 2>/dev/null || true)"
  do
    if [[ -n "$candidate" && -x "$candidate" ]]; then
      printf '%s' "$candidate"
      return 0
    fi
  done
  return 1
}

current_git_commit() {
  git -C "$repo_root" rev-parse --short=12 HEAD 2>/dev/null || printf 'unknown'
}

load_state() {
  local run_id="$1"
  validate_slug "run-id" "$run_id"
  local run_dir
  run_dir="$(resolve_run_dir "$run_id")"
  local state_file="$run_dir/state.env"
  [[ -f "$state_file" ]] || die "run state not found: $state_file (run launch first)"
  # shellcheck disable=SC1090
  source "$state_file"
}

cmd_launch() {
  local run_id=""
  local build_ts=1
  local start_server=1
  local evidence_dir=""

  while (( $# > 0 )); do
    case "$1" in
      --run-id)
        shift; (( $# > 0 )) || die "--run-id requires a value"
        run_id="$1"
        ;;
      --no-ts)
        build_ts=0
        ;;
      --no-server)
        start_server=0
        ;;
      --evidence-dir)
        shift; (( $# > 0 )) || die "--evidence-dir requires a value"
        evidence_dir="$1"
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "unknown launch option: $1"
        ;;
    esac
    shift
  done

  if [[ -z "$run_id" ]]; then
    run_id="$(date -u +%Y%m%dT%H%M%SZ)-$$"
  fi
  validate_slug "run-id" "$run_id"

  local run_dir
  run_dir="$(resolve_run_dir "$run_id")"
  if [[ -e "$run_dir" ]]; then
    die "run directory already exists: $run_dir (choose another --run-id or run cleanup)"
  fi
  if [[ -z "$evidence_dir" ]]; then
    evidence_dir="$(resolve_default_evidence_dir "$run_id")"
  fi

  mkdir -p "$run_dir/bin" "$run_dir/scratch" "$evidence_dir"

  local commit built_at bin_path
  commit="$(current_git_commit)"
  built_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  bin_path="$run_dir/bin/scrape-kdl"

  (
    cd "$repo_root"
    GOTOOLCHAIN=local go build \
      -ldflags "-X main.version=verify -X main.commit=$commit -X main.date=$built_at" \
      -o "$bin_path" \
      ./cmd/scrape-kdl
  )

  if (( build_ts == 1 )); then
    (
      cd "$repo_root"
      npm run build:typescript >/dev/null
    )
  fi

  local server_url=""
  local server_pid=""
  local request_log="$run_dir/requests.ndjson"
  : > "$request_log"

  if (( start_server == 1 )); then
    local server_out="$run_dir/server.out"
    local server_err="$run_dir/server.err"
    node "$script_dir/fixture-server.mjs" --host 127.0.0.1 --port 0 --log "$request_log" \
      >"$server_out" 2>"$server_err" &
    server_pid="$!"
    printf '%s\n' "$server_pid" > "$run_dir/server.pid"

    local waited=0
    while (( waited < 50 )); do
      if ! kill -0 "$server_pid" 2>/dev/null; then
        local err_msg
        err_msg="$(cat "$server_err" 2>/dev/null || true)"
        rm -rf "$run_dir"
        die "fixture server exited during startup: $err_msg"
      fi
      if [[ -s "$server_out" ]]; then
        break
      fi
      sleep 0.1
      waited=$((waited + 1))
    done

    if [[ ! -s "$server_out" ]]; then
      kill "$server_pid" 2>/dev/null || true
      rm -rf "$run_dir"
      die "fixture server did not report readiness within 5s"
    fi

    server_url="$(node -e 'const fs=require("node:fs"); const line=fs.readFileSync(process.argv[1],"utf8").trim().split("\n")[0]; console.log(JSON.parse(line).url);' "$server_out")"
    printf '%s\n' "$server_url" > "$run_dir/server.url"

    local health_json
    health_json="$(node -e 'fetch(process.argv[1]).then(async r => { if (!r.ok) process.exit(1); process.stdout.write(await r.text()); }).catch(() => process.exit(1));' "$server_url/health")" \
      || {
        kill "$server_pid" 2>/dev/null || true
        rm -rf "$run_dir"
        die "fixture server health check failed at $server_url/health"
      }
    [[ "$health_json" == *'"ok":true'* ]] || die "unexpected health payload: $health_json"
  fi

  cat > "$run_dir/state.env" <<EOF
RUN_ID='$run_id'
RUN_DIR='$run_dir'
EVIDENCE_DIR='$evidence_dir'
REPO_ROOT='$repo_root'
GIT_COMMIT='$commit'
BIN='$bin_path'
SERVER_URL='$server_url'
SERVER_PID='$server_pid'
REQUEST_LOG='$request_log'
TS_BUILT='$build_ts'
EOF

  printf 'RUN_ID=%s\n' "$run_id"
  printf 'RUN_DIR=%s\n' "$run_dir"
  printf 'EVIDENCE_DIR=%s\n' "$evidence_dir"
  printf 'BIN=%s\n' "$bin_path"
  printf 'GIT_COMMIT=%s\n' "$commit"
  if [[ -n "$server_url" ]]; then
    printf 'SERVER_URL=%s\n' "$server_url"
    printf 'SERVER_PID=%s\n' "$server_pid"
    printf 'REQUEST_LOG=%s\n' "$request_log"
  fi
}

cmd_doctor() {
  local run_id="${SCRAPE_KDL_VERIFY_RUN_ID:-}"
  while (( $# > 0 )); do
    case "$1" in
      --run-id)
        shift; (( $# > 0 )) || die "--run-id requires a value"
        run_id="$1"
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "unknown doctor option: $1"
        ;;
    esac
    shift
  done

  local failed=0

  if command -v go >/dev/null 2>&1; then
    local go_ver go_minor
    go_ver="$(go env GOVERSION 2>/dev/null || go version | awk '{print $3}')"
    go_minor="$(printf '%s' "$go_ver" | sed -E 's/^go1\.([0-9]+).*/\1/')"
    if [[ "$go_minor" =~ ^[0-9]+$ ]] && (( go_minor >= 26 )); then
      printf 'ok   go: %s\n' "$go_ver"
    else
      printf 'fail go: %s (need >= go1.26)\n' "$go_ver"
      failed=1
    fi
  else
    printf 'fail go: not found\n'
    failed=1
  fi

  if command -v node >/dev/null 2>&1; then
    local node_ver node_major
    node_ver="$(node --version)"
    node_major="$(printf '%s' "$node_ver" | sed -E 's/^v([0-9]+).*/\1/')"
    if [[ "$node_major" =~ ^[0-9]+$ ]] && (( node_major >= 22 )); then
      printf 'ok   node: %s\n' "$node_ver"
    else
      printf 'fail node: %s (need >= v22)\n' "$node_ver"
      failed=1
    fi
  else
    printf 'fail node: not found\n'
    failed=1
  fi

  if command -v npm >/dev/null 2>&1; then
    printf 'ok   npm: %s\n' "$(npm --version)"
  else
    printf 'fail npm: not found\n'
    failed=1
  fi

  if command -v bun >/dev/null 2>&1; then
    printf 'ok   bun (optional): %s\n' "$(bun --version)"
  else
    printf 'info bun (optional): not installed\n'
  fi

  local chromium_path=""
  if chromium_path="$(detect_chromium)"; then
    printf 'ok   chromium: %s\n' "$chromium_path"
  else
    printf 'info chromium: not detected (set PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH for browser E2E)\n'
  fi

  if grep -q '^replace ' "$repo_root/adapters/rod/go.mod"; then
    printf 'fail adapters/rod/go.mod: contains committed replace directive\n'
    failed=1
  else
    printf 'ok   adapters/rod/go.mod: release-clean\n'
  fi

  if [[ -f "$repo_root/packages/scrape-kdl/dist/index.js" ]]; then
    printf 'ok   typescript dist: packages/scrape-kdl/dist/index.js present\n'
  else
    printf 'info typescript dist: not built yet (run launch or npm run build:typescript)\n'
  fi

  if [[ -n "$run_id" ]]; then
    local run_dir
    run_dir="$(resolve_run_dir "$run_id")"
    if [[ ! -f "$run_dir/state.env" ]]; then
      printf 'fail run: state file missing at %s/state.env\n' "$run_dir"
      failed=1
    else
      load_state "$run_id"
      local head_commit
      head_commit="$(current_git_commit)"
      if [[ -x "$BIN" ]]; then
        local ver_json
        if ver_json="$("$BIN" version --json 2>/dev/null)"; then
          local bin_commit
          bin_commit="$(node -e 'console.log(JSON.parse(process.argv[1]).commit ?? "")' "$ver_json")"
          if [[ "$bin_commit" == "$head_commit" ]]; then
            printf 'ok   cli binary: %s (commit=%s)\n' "$BIN" "$bin_commit"
          else
            printf 'fail cli binary: built commit %s does not match HEAD %s (re-launch)\n' "$bin_commit" "$head_commit"
            failed=1
          fi
        else
          printf 'fail cli binary: %s version --json failed\n' "$BIN"
          failed=1
        fi
      else
        printf 'fail cli binary: missing or not executable at %s\n' "$BIN"
        failed=1
      fi

      if [[ -n "${SERVER_PID:-}" ]]; then
        if kill -0 "$SERVER_PID" 2>/dev/null; then
          local health
          if health="$(node -e 'fetch(process.argv[1]).then(async r => { if (!r.ok) process.exit(1); process.stdout.write(await r.text()); }).catch(() => process.exit(1));' "$SERVER_URL/health" 2>/dev/null)"; then
            local health_pid
            health_pid="$(node -e 'console.log(JSON.parse(process.argv[1]).pid ?? "")' "$health" 2>/dev/null || true)"
            if [[ "$health_pid" == "$SERVER_PID" ]]; then
              printf 'ok   fixture server: %s (pid=%s)\n' "$SERVER_URL" "$SERVER_PID"
            else
              printf 'fail fixture server: %s answered with pid=%s, expected %s\n' "$SERVER_URL" "$health_pid" "$SERVER_PID"
              failed=1
            fi
          else
            printf 'fail fixture server: %s/health unreachable\n' "$SERVER_URL"
            failed=1
          fi
        else
          printf 'fail fixture server: pid %s is not running\n' "$SERVER_PID"
          failed=1
        fi
      else
        printf 'info fixture server: not started for run %s\n' "$RUN_ID"
      fi

      if [[ -d "$EVIDENCE_DIR" ]]; then
        printf 'ok   evidence dir: %s\n' "$EVIDENCE_DIR"
      else
        printf 'fail evidence dir: missing %s\n' "$EVIDENCE_DIR"
        failed=1
      fi
    fi
  fi

  return "$failed"
}

cmd_capture() {
  local run_id="${SCRAPE_KDL_VERIFY_RUN_ID:-}"
  local feature=""
  local step=""
  local allow_fail=0

  while (( $# > 0 )); do
    case "$1" in
      --run-id)
        shift; (( $# > 0 )) || die "--run-id requires a value"
        run_id="$1"
        ;;
      --feature)
        shift; (( $# > 0 )) || die "--feature requires a value"
        feature="$1"
        ;;
      --step)
        shift; (( $# > 0 )) || die "--step requires a value"
        step="$1"
        ;;
      --allow-fail)
        allow_fail=1
        ;;
      --)
        shift
        break
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "unknown capture option: $1 (put the target command after --)"
        ;;
    esac
    shift
  done

  [[ -n "$run_id" ]] || die "capture requires --run-id"
  [[ -n "$feature" ]] || die "capture requires --feature"
  [[ -n "$step" ]] || die "capture requires --step"
  (( $# > 0 )) || die "capture requires a command after --"

  validate_slug "feature" "$feature"
  validate_slug "step" "$step"
  load_state "$run_id"

  local step_dir="$EVIDENCE_DIR/$feature/$step"
  mkdir -p "$step_dir"

  printf '%q ' "$@" > "$step_dir/command.txt"
  printf '\n' >> "$step_dir/command.txt"

  local req_lines_before=0
  if [[ -f "$REQUEST_LOG" ]]; then
    req_lines_before="$(wc -l < "$REQUEST_LOG" | tr -d ' ')"
  fi

  local rc=0
  set +e
  PATH="$RUN_DIR/bin:$PATH" \
  SCRAPE_KDL_VERIFY_RUN_ID="$RUN_ID" \
  SCRAPE_KDL_VERIFY_RUN_DIR="$RUN_DIR" \
  SCRAPE_KDL_VERIFY_SERVER_URL="$SERVER_URL" \
  SCRAPE_KDL_VERIFY_EVIDENCE_DIR="$EVIDENCE_DIR" \
  "$@" >"$step_dir/stdout.txt" 2>"$step_dir/stderr.txt"
  rc=$?
  set -e

  printf '%s\n' "$rc" > "$step_dir/exitcode.txt"

  if [[ -f "$REQUEST_LOG" ]]; then
    local next_line=$((req_lines_before + 1))
    tail -n "+$next_line" "$REQUEST_LOG" > "$step_dir/requests.ndjson" || true
  fi

  node -e '
    const fs = require("node:fs");
    const [out, runId, feature, step, commit, exitCode, serverUrl, cmdFile] = process.argv.slice(1);
    const meta = {
      runId,
      feature,
      step,
      commit,
      exitCode: Number(exitCode),
      timestamp: new Date().toISOString(),
      serverUrl: serverUrl || null,
      command: fs.readFileSync(cmdFile, "utf8").trim(),
    };
    fs.writeFileSync(out, JSON.stringify(meta, null, 2) + "\n", "utf8");
  ' "$step_dir/meta.json" "$RUN_ID" "$feature" "$step" "$GIT_COMMIT" "$rc" "$SERVER_URL" "$step_dir/command.txt"

  local stdout_bytes stderr_bytes
  stdout_bytes="$(wc -c < "$step_dir/stdout.txt" | tr -d ' ')"
  stderr_bytes="$(wc -c < "$step_dir/stderr.txt" | tr -d ' ')"
  printf 'captured %s/%s exit=%s stdout=%sB stderr=%sB dir=%s\n' \
    "$feature" "$step" "$rc" "$stdout_bytes" "$stderr_bytes" "$step_dir"

  if (( allow_fail == 1 )); then
    return 0
  fi
  return "$rc"
}

cmd_build_rod() {
  local run_id="${SCRAPE_KDL_VERIFY_RUN_ID:-}"
  while (( $# > 0 )); do
    case "$1" in
      --run-id)
        shift; (( $# > 0 )) || die "--run-id requires a value"
        run_id="$1"
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "unknown build-rod option: $1"
        ;;
    esac
    shift
  done

  [[ -n "$run_id" ]] || die "build-rod requires --run-id"
  load_state "$run_id"

  local rod_dir="$repo_root/adapters/rod"
  local modfile="$RUN_DIR/rod.mod"
  local rod_bin="$RUN_DIR/bin/scrape-kdl-rod"
  cp "$rod_dir/go.mod" "$modfile"
  if [[ -f "$rod_dir/go.sum" ]]; then
    cp "$rod_dir/go.sum" "$RUN_DIR/rod.sum"
  fi
  GOWORK=off GOTOOLCHAIN=local go mod edit -modfile="$modfile" \
    -replace "github.com/hsblabs/scrape-kdl=$repo_root"
  (
    cd "$rod_dir"
    GOWORK=off GOTOOLCHAIN=local go build -modfile="$modfile" -o "$rod_bin" ./cmd/scrape-kdl-rod
  )
  printf 'ROD_BIN=%s\n' "$rod_bin"
}

cmd_scope() {
  local area="${1:-}"
  [[ -n "$area" ]] || die "scope requires an area (go-core|cli|ts|conformance|contracts|rod|rod-real|rod-e2e|playwright-e2e|all)"
  cd "$repo_root"
  case "$area" in
    go-core)
      GOTOOLCHAIN=local go test ./...
      ;;
    cli)
      GOTOOLCHAIN=local go test -v ./cmd/scrape-kdl
      ;;
    ts)
      npm run build:typescript
      npm run test:typescript
      ;;
    conformance)
      ./scripts/check-conformance.sh
      ;;
    contracts)
      make diagnostics golden ir-contract builtin-contract api-contract
      ;;
    rod)
      ./scripts/verify-rod-contract.sh
      ;;
    rod-real)
      ./scripts/verify-rod.sh
      ;;
    rod-e2e)
      ./scripts/verify-rod.sh --e2e
      ;;
    playwright-e2e)
      local chrome=""
      if chrome="$(detect_chromium)"; then
        PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH="$chrome" make test-playwright-e2e
      else
        make test-playwright-e2e
      fi
      ;;
    all)
      make verify
      ;;
    *)
      die "unknown scope area: $area"
      ;;
  esac
}

cmd_cleanup() {
  local run_id="${SCRAPE_KDL_VERIFY_RUN_ID:-}"
  while (( $# > 0 )); do
    case "$1" in
      --run-id)
        shift; (( $# > 0 )) || die "--run-id requires a value"
        run_id="$1"
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "unknown cleanup option: $1"
        ;;
    esac
    shift
  done

  [[ -n "$run_id" ]] || die "cleanup requires --run-id"
  validate_slug "run-id" "$run_id"

  local run_dir
  run_dir="$(resolve_run_dir "$run_id")"
  local evidence_dir=""
  if [[ -f "$run_dir/state.env" ]]; then
    # shellcheck disable=SC1090
    source "$run_dir/state.env"
    evidence_dir="${EVIDENCE_DIR:-}"
  fi

  if [[ -f "$run_dir/server.pid" ]]; then
    local pid
    pid="$(tr -d '[:space:]' < "$run_dir/server.pid")"
    if [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      local waited=0
      while kill -0 "$pid" 2>/dev/null && (( waited < 20 )); do
        sleep 0.1
        waited=$((waited + 1))
      done
      if kill -0 "$pid" 2>/dev/null; then
        kill -9 "$pid" 2>/dev/null || true
      fi
      printf 'stopped fixture server pid=%s\n' "$pid"
    fi
  fi

  if [[ -d "$run_dir" ]]; then
    rm -rf "$run_dir"
    printf 'removed scratch dir=%s\n' "$run_dir"
  else
    printf 'scratch dir already absent: %s\n' "$run_dir"
  fi

  if [[ -n "$evidence_dir" ]]; then
    printf 'preserved evidence dir=%s\n' "$evidence_dir"
  fi
}

main() {
  if (( $# == 0 )); then
    usage >&2
    exit 2
  fi
  local subcmd="$1"
  shift
  case "$subcmd" in
    launch) cmd_launch "$@" ;;
    doctor) cmd_doctor "$@" ;;
    capture) cmd_capture "$@" ;;
    build-rod) cmd_build_rod "$@" ;;
    scope) cmd_scope "$@" ;;
    cleanup) cmd_cleanup "$@" ;;
    -h|--help|help) usage ;;
    *) die "unknown command: $subcmd" ;;
  esac
}

main "$@"
