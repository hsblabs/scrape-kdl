# Validate and compile

Validate and compile let a user check a Scraping KDL specification for syntax and semantic errors and emit deterministic Validated IR JSON without any network or browser activity.

## Sub-features

- `validate-valid` accepts a valid specification with relative imports and emits a valid result.
- `validate-invalid` rejects an invalid specification with deterministic diagnostic codes and exit code `1`.
- `validate-stdin` reads a specification from standard input using `-`.
- `compile-json` emits a single `{ok, diagnostics, ir}` envelope on standard output.
- `compile-out-file` writes bare Validated IR to a target file and confirms the path on standard error.
- `cli-usage-error` rejects invalid flag combinations (`--json` with `--out FILE`) with exit code `2`.

## How to get to it (user POV)

- Run `scrape-kdl validate <file.kdl|-> [--json]`.
- Run `scrape-kdl compile <file.kdl|-> [--json] [-o file.json|-]`.
- Run `scrape-kdl version [--json]` or `scrape-kdl help <command>`.

## Driving it with verify-env.sh

Preconditions:

- An active run was started with `verify-env.sh launch` and passed `verify-env.sh doctor --run-id "$RUN_ID"`.
- Repository fixtures exist at `fixtures/valid/race-detail.kdl`, `fixtures/valid/basic-http.kdl`, and `fixtures/invalid/http-js.kdl`.

- **Validate valid spec.** Validate a multi-file extractor with imports in JSON mode. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step validate-valid -- scrape-kdl validate ./fixtures/valid/race-detail.kdl --json`. Exit code is `0`, `stdout.txt` is JSON with `"ok": true` and a `W_JAVASCRIPT_PRESENT` warning diagnostic (no error diagnostics), and `requests.ndjson` is empty.
- **Validate invalid spec.** Validate an extractor that uses `evaluate-js` in HTTP mode. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step validate-invalid --allow-fail -- scrape-kdl validate ./fixtures/invalid/http-js.kdl --json`. `exitcode.txt` is `1`, `stdout.txt` has `"ok": false` with `E_BROWSER_CAPABILITY_REQUIRED`, and `stderr.txt` contains the human-readable diagnostic text.
- **Validate from stdin.** Pipe a valid KDL file into `-`. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step validate-stdin -- sh -c 'cat ./fixtures/valid/basic-http.kdl | scrape-kdl validate - --json'`. Exit code is `0` and `stdout.txt` has `"ok": true` and `"diagnostics": []`.
- **Compile with JSON envelope.** Compile to stdout JSON envelope. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step compile-json -- scrape-kdl compile ./fixtures/valid/basic-http.kdl --json`. Exit code is `0` and `stdout.txt` contains `"ok": true` and an `"ir"` object with `"ir_version": "2026-07-15"`.
- **Compile to file.** Write bare Validated IR into scratch output and read it back. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step compile-out -- scrape-kdl compile ./fixtures/valid/basic-http.kdl --out "$RUN_DIR/scratch/basic-http.ir.json"`. Exit code is `0`, `stderr.txt` contains `wrote:`, and reading `$RUN_DIR/scratch/basic-http.ir.json` yields valid JSON matching `fixtures/expected-ir/basic-http.json`.
- **Reject conflicting flags.** Combine `--json` with `--out FILE`. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature validate-and-compile --step compile-conflict --allow-fail -- scrape-kdl compile ./fixtures/valid/basic-http.kdl --json --out "$RUN_DIR/scratch/conflict.json"`. `exitcode.txt` is `2` and `stdout.txt` contains `"ok": false`.

## Gotchas

- Specs that contain `evaluate-js` (such as `fixtures/valid/race-detail.kdl`) emit a `W_JAVASCRIPT_PRESENT` warning on `stderr` while still exiting `0` with `"ok": true`. Check `severity` rather than assuming `diagnostics` is empty.
- `validate -` resolves relative imports against the current working directory. Run from the repository root or pass a file path when testing specs that contain `import`.
- `--json` still prints human-readable diagnostics and errors to `stderr`. Assert machine-readable structure on `stdout.txt` and keep `stderr.txt` separate.
- `compile --emit-ir` is accepted as a compatibility spelling, not a required flag.
