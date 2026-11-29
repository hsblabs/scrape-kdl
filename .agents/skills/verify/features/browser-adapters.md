# Browser adapters

Browser adapters let a user execute browser-mode extractors with DOM workflows and opt-in `evaluate-js` through either the Go `go-rod` module (`adapters/rod` and `scrape-kdl-rod`) or the TypeScript Playwright package (`@hsblabs/scrape-kdl-playwright`).

## Sub-features

- `rod-stub-contract` verifies `adapters/rod` compilation, CLI flags, and adapter contracts offline with no external browser or network.
- `rod-cli-build` builds `scrape-kdl-rod` against the local root module using a temporary `-modfile` without modifying `adapters/rod/go.mod`.
- `rod-js-opt-in` denies `evaluate-js` unless `--allow-js` is supplied, and succeeds with `--allow-js --allow-private-hosts` against the local `/rod-e2e` fixture.
- `rod-e2e-suite` runs Chromium E2E tests through `scripts/verify-rod.sh --e2e`.
- `playwright-e2e-suite` runs Chromium E2E tests (including WPT HTML compatibility, lease serialization, timeout, cancellation, and idle recovery) via `make test-playwright-e2e`.

## How to get to it (user POV)

- Run `scrape-kdl-rod --spec extractor.kdl [--allow-js] [--allow-private-hosts] [--json]`.
- Run `make test-rod-contract`, `make test-rod`, `make test-rod-e2e`, or `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH=... make test-playwright-e2e`.

## Driving it with verify-env.sh

Preconditions:

- An active run was started with `verify-env.sh launch` and passed `verify-env.sh doctor --run-id "$RUN_ID"`.
- For Chromium E2E steps, `doctor` reports an available `chromium` executable (or Playwright's browser is installed) and Go module cache can resolve `github.com/go-rod/rod`. If either is unavailable, run only `rod-stub-contract` and report the skipped browser checks explicitly.

- **Run offline go-rod contract suite.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature browser-adapters --step rod-contract -- .agents/skills/verify/scripts/verify-env.sh scope rod`. Exit code is `0` and `adapters/rod/go.mod` remains unmodified.
- **Build `scrape-kdl-rod` with temporary modfile.** Run `.agents/skills/verify/scripts/verify-env.sh build-rod --run-id "$RUN_ID"`. Output prints `ROD_BIN=$RUN_DIR/bin/scrape-kdl-rod`, and `verify-env.sh doctor --run-id "$RUN_ID"` still reports `adapters/rod/go.mod: release-clean`.
- **Prove JavaScript opt-in enforcement.** Rewrite `http://127.0.0.1:18080` in `fixtures/valid/rod-browser-e2e.kdl` to `${SERVER_URL}/rod-e2e` inside `$RUN_DIR/scratch/rod-e2e.kdl`, then run without `--allow-js`:

```bash
sed "s|http://127.0.0.1:18080|${SERVER_URL}/rod-e2e|g" ./fixtures/valid/rod-browser-e2e.kdl > "$RUN_DIR/scratch/rod-e2e.kdl"
.agents/skills/verify/scripts/verify-env.sh capture \
  --run-id "$RUN_ID" \
  --feature browser-adapters \
  --step rod-js-denied \
  --allow-fail \
  -- scrape-kdl-rod --spec "$RUN_DIR/scratch/rod-e2e.kdl" --allow-private-hosts --json
```

`exitcode.txt` is `1` and `stdout.txt` reports a JavaScript-disabled execution error (`E_JAVASCRIPT_DISABLED`).

- **Run `scrape-kdl-rod` with `--allow-js`.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature browser-adapters --step rod-js-allowed -- scrape-kdl-rod --spec "$RUN_DIR/scratch/rod-e2e.kdl" --allow-js --allow-private-hosts --json`. Exit code is `0` and `stdout.txt` contains `"ok": true` with the result matching `fixtures/expected-output/rod-browser-e2e.json`.
- **Run Playwright Chromium E2E.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature browser-adapters --step playwright-e2e -- .agents/skills/verify/scripts/verify-env.sh scope playwright-e2e`. Exit code is `0` and every Playwright E2E test passes.

## Gotchas

- Never add a `replace` directive directly to `adapters/rod/go.mod`. Always use `verify-env.sh build-rod` or `scripts/verify-rod.sh`, which isolate edits in a temporary `-modfile`.
- On macOS without downloaded Playwright browsers, `make test-playwright-e2e` fails unless `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH` is set. `verify-env.sh scope playwright-e2e` sets this automatically when Google Chrome or Chromium is installed.
- `scrape-kdl-rod` launches headless Chromium via `go-rod`'s launcher, which may attempt to download Chromium if none is cached. Confirm `doctor` or the local launcher cache before treating a timeout as an adapter bug.
