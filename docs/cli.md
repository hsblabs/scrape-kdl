# Command-line contract

The Go `scrape-kdl` binary provides `validate`, `compile`, `extract`, `verify`, `catalog`, `inspect`, `probe`, `mcp`, and `version`. It is the only v1 command-line distribution; the TypeScript packages do not ship a CLI.

## Help and command discovery

`-h` and `--help` print full help to standard output and exit 0 on the root and every subcommand. `scrape-kdl help <command>` is equivalent. A missing required command or argument prints concise usage to standard error and exits 2; the CLI never prompts to repair missing input.

```bash
scrape-kdl --help
scrape-kdl help extract
scrape-kdl compile --help
```

## Standard streams

Primary results go to standard output. Diagnostics, warnings, write confirmations, and errors go to standard error. `compile` and `extract` emit their bare IR or extraction result as formatted JSON by default. A redirected or piped invocation contains no color escape sequences, progress animation, carriage-return rendering, or prompts.

`-` is supported where a single stream is unambiguous:

```bash
cat extractor.kdl | scrape-kdl validate -
cat extractor.kdl | scrape-kdl compile - --out -
cat page.html | scrape-kdl extract extractor.kdl --html -
cat session.json | scrape-kdl extract extractor.kdl --session-file -
```

One invocation may assign standard input to only one of the KDL source, `--html -`, or `--session-file -`. Ambiguous combinations are usage errors and never wait for additional input. `--out -` explicitly selects standard output and does not consume standard input.

## Machine-readable output

`--json` emits exactly one JSON document on standard output on success, processing failure, or usage failure after the flag has been recognized. Human diagnostics and errors remain on standard error. `--json` cannot be combined with `--out FILE`; use `--out -` or omit `--out`.

The command-specific envelopes are:

- `validate`: `{"ok": boolean, "diagnostics": [...]}`;
- `compile`: `{"ok": true, "diagnostics": [...], "ir": {...}}` on success, or `{"ok": false, "diagnostics": [...]}` for compiler rejection;
- `extract`: `{"ok": true, "result": {...}}` on success, or `{"ok": false, "error": {...}}` on failure;
- `verify`: `{"ok": boolean, "stage": "static"|"snapshot"|"assertions"|"passed", "source": "...", "diagnostics": [...], "fixtures": [...]}` for verification runs, or `{"ok": false, "error": {...}}` for usage or operational failures;
- `catalog`: `{"ok": true, "catalog": {...}}` on success, or `{"ok": false, "error": {...}}` on failure;
- `inspect`: `{"ok": true, "skeleton": {...}}` on success, or `{"ok": false, "error": {...}}` on failure;
- `probe`: `{"ok": boolean, "selector": "...", "portable": boolean, "match_count": number, "samples": [...]}` for probe runs, or `{"ok": false, "error": {...}}` for usage or operational failures;
- `version`: `{"version": "...", "commit": "...", "built": "..."}`.

The default bare `compile` and `extract` documents remain convenient for direct piping. Automation that needs an explicit success discriminator should use `--json` and check the process exit status as well.

## MCP server

`scrape-kdl mcp` runs an offline Model Context Protocol (MCP) server over newline-delimited JSON-RPC 2.0 on standard input and standard output, exposing four read-only tools for LLM authoring and self-repair loops:

- `get_catalog`: closed-world built-in transforms, types, and language keywords for a `languageVersion`;
- `inspect_html`: bounded, noise-stripped DOM skeleton and outline from local or inline HTML;
- `probe_selector`: portable CSS selector evaluation, match counts, and sample values;
- `verify_extractor`: three-stage offline static, snapshot, and assertion verification.

Pass `--root DIR` to confine all local file reads and KDL relative imports to `DIR` via `os.Root`, and `--max-file-bytes BYTES` to cap individual file reads (default 32 MiB). Diagnostic errors are written only to standard error so standard output stays strictly JSON-RPC.

```json
{
  "mcpServers": {
    "scrape-kdl": {
      "command": "scrape-kdl",
      "args": ["mcp", "--root", "/path/to/workspace"]
    }
  }
}
```

## Network target policy

`extract` rejects addresses that the IANA special-purpose registries do not mark globally reachable by default. This includes loopback, private, link-local, carrier-grade NAT, documentation, benchmarking, multicast, unspecified, and reserved ranges. The declared host and the address selected at dial time are both checked, and every redirect hop is re-checked. Failures report `E_URL_POLICY`.

The guarded HTTP client makes direct connections and does not honor environment proxy settings, because proxy-side DNS resolution would bypass the target-address re-check. Pass `--allow-private-hosts` to restore the ordinary client behavior for local, intranet, or explicitly proxied extraction. Offline `--html` execution performs no network activity and is unaffected.

## Exit statuses and signals

| Status | Meaning |
|---:|---|
| 0 | success |
| 1 | validation, compilation, extraction, I/O, or other processing failure |
| 2 | command or flag usage error |
| 130 | interrupted by `SIGINT` |
| 143 | terminated by `SIGTERM` |

`SIGINT` and `SIGTERM` cancel the active extraction context. HTTP requests and runtime work observe that cancellation before the process exits with the signal-specific status. No partial primary document is written after an interrupted extraction.

## Session secrets

Session headers and cookies are accepted only through `--session-file FILE` or explicit `--session-file -` standard input. The JSON shape is:

```json
{
  "headers": {"Authorization": ["Bearer example"]},
  "cookies": [{"name": "session", "value": "example"}]
}
```

The former `--header` and `--cookie` flags were removed at the v0.5 contract boundary because command arguments can leak through shell history and process inspection. Migrate repeated flags into the corresponding `headers` array or `cookies` entry. The CLI rejects removed flags without echoing their values.

## Compatibility window

The help, stream, JSON, exit-status, signal, and secret-input contracts are
frozen for v1. Changes follow Semantic Versioning and require black-box tests
and compatibility notes. A future major CLI change requires a migration guide
for that target major; `docs/migrating-to-v1.md` remains the guide from the
untagged working draft to v1.
