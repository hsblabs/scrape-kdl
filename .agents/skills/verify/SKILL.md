---
name: verify
description: >-
  Drive and verify scrape-kdl end to end across its Go CLI (validate, compile,
  extract, version), offline HTML extraction, live HTTP extraction with URLPolicy
  and session files, TypeScript runtime packages, cross-runtime conformance, and
  go-rod or Playwright browser adapters. Use when proving behavior after code or
  spec changes, diagnosing a failure, or selecting fast scoped checks before
  running make verify.
---

# Verify scrape-kdl

Use this skill to run the built `scrape-kdl` CLI, the local HTTP fixture server, the TypeScript packages, and the browser adapters in an isolated run directory with preserved proof artifacts. Read [the feature map](./features/README.md) before driving a user-facing path.

Primary entry point: the Go `scrape-kdl` CLI (`cmd/scrape-kdl`). Secondary entry points: the Go library (`github.com/hsblabs/scrape-kdl`), the TypeScript packages (`@hsblabs/scrape-kdl`, `@hsblabs/scrape-kdl/node`, `@hsblabs/scrape-kdl/authoring`), the `scrape-kdl-rod` CLI and Go module (`adapters/rod`), and the `@hsblabs/scrape-kdl-playwright` adapter (`packages/scrape-kdl-playwright`).

## Launch

Start an isolated verification run with a unique run ID. Each run builds `scrape-kdl` into `/tmp/scrape-kdl-verify-<RUN_ID>/bin/scrape-kdl`, compiles the TypeScript workspaces into `packages/*/dist`, and starts `fixture-server.mjs` on `127.0.0.1:0` (OS-assigned ephemeral port so concurrent runs never collide).

```bash
eval "$(.agents/skills/verify/scripts/verify-env.sh launch --run-id verify-$(date +%s))"
```

Options:

- Pass `--no-ts` when verifying Go-only changes and skipping `npm run build:typescript`.
- Pass `--no-server` when verifying offline commands (`validate`, `compile`, `extract --html`, `version`).
- Pass `--evidence-dir PATH` to store proof outside `/tmp/scrape-kdl-verify-evidence-<RUN_ID>`.

Readiness check: `launch` exits `0` only after `scrape-kdl` compiles, `fixture-server.mjs` emits its bound URL JSON line, and `GET $SERVER_URL/health` returns HTTP `200` with `"ok":true`. It exports `RUN_ID`, `RUN_DIR`, `EVIDENCE_DIR`, `BIN`, `GIT_COMMIT`, `SERVER_URL`, `SERVER_PID`, and `REQUEST_LOG`.

## Doctor

Run the read-only health check before driving features or whenever output looks unexpected:

```bash
.agents/skills/verify/scripts/verify-env.sh doctor --run-id "$RUN_ID"
```

You can also run `doctor` without `--run-id` to inspect only the host toolchain (`go >= 1.26`, `node >= 22`, `npm`, optional `bun`, Chromium path, release-clean `adapters/rod/go.mod`, and `packages/scrape-kdl/dist`).

With `--run-id`, `doctor` verifies that `$BIN version --json` exits `0`, matches the current git `HEAD`, owns the running fixture server PID, receives a matching PID from `GET $SERVER_URL/health`, and sees an existing `$EVIDENCE_DIR`. Stop and re-launch if any check prints `fail`.

## Drive

Drive real commands through `verify-env.sh capture` so every step records its exact command, stdout, stderr, exit code, and server request log delta.

```bash
.agents/skills/verify/scripts/verify-env.sh capture \
  --run-id "$RUN_ID" \
  --feature validate-and-compile \
  --step validate-valid \
  -- scrape-kdl validate ./fixtures/valid/race-detail.kdl --json
```

Pass `--allow-fail` when the step proves an expected non-zero exit (invalid KDL, usage error, `E_URL_POLICY`, or rejected `--header` and `--cookie` flags). Always inspect `exitcode.txt`, `stdout.txt`, `stderr.txt`, and `requests.ndjson` after capture.

Fixture server routes available on `$SERVER_URL`:

- `GET /health`: returns `{"ok":true,"pid":...}` and is omitted from `requests.ndjson`.
- `GET /articles/<id>`: serves `fixtures/html/basic-http.html`.
- `GET /rod-e2e`: serves `fixtures/html/rod-browser-e2e.html`.
- `GET /echo`: returns HTML with `#path`, `#user-agent`, `#auth-present`, `#auth-scheme`, and `#cookie-names` without writing secret values to disk.
- `GET /redirect-to-article`: returns `302` to `/articles/redirected`.
- `GET /charset-shiftjis`: returns Shift_JIS HTML (`<h1>テスト</h1>`).
- `GET /slow?ms=1500`: delays response (capped at 10000 ms) for timeout and signal tests.
- `GET /large?bytes=4096`: returns an HTML document of the requested size (capped at 5 MiB) for `--max-body` checks.

Choose the narrowest repository check during iteration before running `make verify`:

| Changed area | Fast check command |
| --- | --- |
| Go parser, compiler, typesys, IR, DOM, executor | `.agents/skills/verify/scripts/verify-env.sh scope go-core` |
| Go CLI (`cmd/scrape-kdl`) | `.agents/skills/verify/scripts/verify-env.sh scope cli` |
| TypeScript packages (`packages/scrape-kdl`) | `.agents/skills/verify/scripts/verify-env.sh scope ts` |
| Cross-runtime Go and TypeScript parity | `.agents/skills/verify/scripts/verify-env.sh scope conformance` |
| Diagnostics, golden IR, builtin, or public API contracts | `.agents/skills/verify/scripts/verify-env.sh scope contracts` |
| go-rod adapter (stub contract, no network) | `.agents/skills/verify/scripts/verify-env.sh scope rod` |
| go-rod adapter (real dependency) | `.agents/skills/verify/scripts/verify-env.sh scope rod-real` |
| go-rod Chromium E2E | `.agents/skills/verify/scripts/verify-env.sh scope rod-e2e` |
| Playwright Chromium E2E (auto-detects Chrome) | `.agents/skills/verify/scripts/verify-env.sh scope playwright-e2e` |
| Full completion gate | `.agents/skills/verify/scripts/verify-env.sh scope all` |

Use `./features/` for complete step-by-step journeys:

- [Feature map index](./features/README.md)
- [Validate and compile](./features/validate-and-compile.md)
- [Offline HTML extraction](./features/offline-html-extraction.md)
- [HTTP extraction and policy](./features/http-extraction-and-policy.md)
- [TypeScript runtime and parity](./features/typescript-runtime-and-parity.md)
- [Browser adapters](./features/browser-adapters.md)

## Evidence

Proof artifacts live in `$EVIDENCE_DIR/<feature>/<step>/` (default `/tmp/scrape-kdl-verify-evidence-<RUN_ID>`), separate from `$RUN_DIR` so teardown never deletes them. Each captured step writes:

- `command.txt`: exact invoked command.
- `stdout.txt` and `stderr.txt`: raw streams.
- `exitcode.txt`: numeric exit status.
- `meta.json`: `runId`, `feature`, `step`, `commit`, `exitCode`, `timestamp`, `serverUrl`, and `command`.
- `requests.ndjson`: HTTP requests handled by `fixture-server.mjs` during that step (metadata only, never cookie values or authorization secrets).

Proof standards:

- Exercise the built binary, package export, or browser adapter through the user path rather than internal test helpers.
- Verify both the action and the observable side effect: exit code, stdout JSON envelope, stderr diagnostics, written `--out` file contents, and `requests.ndjson` entries.
- Confirm offline `--html` and `validate` commands produce zero lines in `requests.ndjson` instead of assuming no network activity occurred.
- Never log or commit real credentials, session tokens, or authorization header values.
- Never report a skipped browser or network path as verified through a stub or unit test.

## Cleanup

Tear down every run after capturing proof, including failed runs:

```bash
.agents/skills/verify/scripts/verify-env.sh cleanup --run-id "$RUN_ID"
```

Cleanup sends `SIGTERM` (and `SIGKILL` after 2 seconds if still alive) only to the exact PID saved in `$RUN_DIR/server.pid`, removes `$RUN_DIR` (binaries, temporary `rod.mod`, and scratch files), and leaves `$EVIDENCE_DIR` intact. Never kill processes by name.

After cleanup, verify that `$EVIDENCE_DIR` still holds the captured proof files and that `git status` shows no untracked binaries or `replace` edits in `adapters/rod/go.mod`.

## Helpers

All helper scripts live under `.agents/skills/verify/scripts/` and are executable directly:

- `.agents/skills/verify/scripts/verify-env.sh`: manages `launch`, `doctor`, `capture`, `build-rod`, `scope`, and `cleanup`. Run `.agents/skills/verify/scripts/verify-env.sh --help` for options.
- `.agents/skills/verify/scripts/fixture-server.mjs`: local HTTP fixture server started by `launch`. Run directly with `node .agents/skills/verify/scripts/fixture-server.mjs --host 127.0.0.1 --port 0 --log /tmp/requests.ndjson` when debugging HTTP behavior outside `launch`.
