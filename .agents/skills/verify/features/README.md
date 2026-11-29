# scrape-kdl verification map

This directory is the maintained source for verifying the user-facing behavior of `scrape-kdl`. Read this index before driving the application, then follow the matching feature file.

## Baseline preconditions

- Start an isolated run with `eval "$(.agents/skills/verify/scripts/verify-env.sh launch --run-id <RUN_ID>)"`.
- Confirm `.agents/skills/verify/scripts/verify-env.sh doctor --run-id "$RUN_ID"` exits `0` with matching git `HEAD`, executable `$BIN`, release-clean `adapters/rod/go.mod`, and healthy `$SERVER_URL`.
- Never reuse another session's `RUN_ID` or target external live websites during verification.
- Keep temporary specs and session files inside `$RUN_DIR/scratch`, never inside the git working tree.

## Driving conventions

- Run every verification command through `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature <feature> --step <step> -- <command>`.
- Treat commands and flags as literal. Do not weaken assertions to pass a failing check.
- Use `--allow-fail` only on steps that prove an expected failure (exit code `1` or `2`), and assert the exact exit code and error code in the captured artifacts.
- Run `.agents/skills/verify/scripts/verify-env.sh cleanup --run-id "$RUN_ID"` after every run, including failed runs. Never remove `$EVIDENCE_DIR` during cleanup.

## Proof and skip reporting

- Record `command.txt`, `stdout.txt`, `stderr.txt`, `exitcode.txt`, `meta.json`, and `requests.ndjson` for each step.
- Verify file outputs (`--out`) by reading the written file and comparing its content against the expected contract.
- Verify network isolation (`validate`, `compile`, `extract --html`) by confirming `requests.ndjson` for that step has zero lines.
- Report any unreachable path (such as missing Chromium or offline module cache for `go-rod`) with the attempted command and exact unmet precondition.
- Never report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with verify-env.sh` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

Keep internal implementation details out of the map. Name only user paths, real fixtures, flags, commands, and observable proof.

## Features

- [Validate and compile](./validate-and-compile.md) covers KDL validation, deterministic diagnostics, Validated IR output, stdin, `--out`, and `--json` envelopes.
- [Offline HTML extraction](./offline-html-extraction.md) covers saved HTML extraction from files and stdin, transforms, partial results, and zero-network isolation.
- [HTTP extraction and policy](./http-extraction-and-policy.md) covers default loopback blocking (`E_URL_POLICY`), `--allow-private-hosts`, typed inputs, session files, secret-flag rejection, redirects, charsets, and size limits.
- [TypeScript runtime and parity](./typescript-runtime-and-parity.md) covers `@hsblabs/scrape-kdl` ESM execution and Go/TypeScript conformance comparison.
- [Browser adapters](./browser-adapters.md) covers `scrape-kdl-rod` temporary-modfile execution, `AllowJavaScript` opt-in, and `@hsblabs/scrape-kdl-playwright` Chromium E2E.
