# Offline HTML extraction

Offline HTML extraction lets a user run any validated extractor against a saved HTML document from a file or standard input with zero network activity.

## Sub-features

- `offline-file` extracts fields and collections from `--html FILE` and matches the expected JSON structure.
- `offline-stdin` reads HTML from `--html -` on standard input.
- `offline-json-envelope` emits `{ok: true, result: ...}` with `--json`.
- `offline-partial-warnings` emits warnings on standard error and sets `partial` in the result when an optional or warn-on-error field fails.
- `offline-stdin-conflict` rejects assigning `-` to both the KDL source and `--html -` with exit code `2`.

## How to get to it (user POV)

- Run `scrape-kdl extract <file.kdl> --html <page.html> [--json] [-o out.json]`.
- Pipe HTML into `cat <page.html> | scrape-kdl extract <file.kdl> --html -`.

## Driving it with verify-env.sh

Preconditions:

- An active run was started with `verify-env.sh launch` and passed `verify-env.sh doctor --run-id "$RUN_ID"`.
- Fixtures exist at `fixtures/valid/basic-http.kdl`, `fixtures/html/basic-http.html`, `fixtures/expected-output/basic-http.json`, and `examples/partial-result/`.

- **Extract from HTML file.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature offline-html-extraction --step extract-file -- scrape-kdl extract ./fixtures/valid/basic-http.kdl --html ./fixtures/html/basic-http.html`. Exit code is `0`, `stdout.txt` matches `fixtures/expected-output/basic-http.json` (title `"Scraping KDL Runtime"` and three items), and `requests.ndjson` has zero lines.
- **Extract from HTML stdin.** Pipe HTML into `--html -` with `--json`. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature offline-html-extraction --step extract-stdin -- sh -c 'cat ./fixtures/html/basic-http.html | scrape-kdl extract ./fixtures/valid/basic-http.kdl --html - --json'`. Exit code is `0` and `stdout.txt` contains `"ok": true` with `"result"`.
- **Extract partial result with warnings.** Run against the partial-result example. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature offline-html-extraction --step extract-partial -- scrape-kdl extract ./examples/partial-result/extractor.kdl --html ./examples/partial-result/page.html`. Exit code is `0`, `stdout.txt` matches `examples/partial-result/expected-output.json`, and `stderr.txt` prints the warning line.
- **Reject double stdin.** Assign `-` to both KDL and HTML. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature offline-html-extraction --step stdin-conflict --allow-fail -- scrape-kdl extract - --html - --json`. `exitcode.txt` is `2` and `stdout.txt` reports `"ok": false` without waiting for input.

## Gotchas

- Offline `--html` mode skips `URLPolicy` and does not require runtime URL `--input` parameters, because no HTTP request is constructed.
- Verify that `requests.ndjson` has zero lines even when the spec declares a live `fetch url="..."`.
- `--html` expects decoded UTF-8 HTML text rather than HTTP `Content-Type` charset headers. Test charset decoding through the HTTP extraction feature instead.
