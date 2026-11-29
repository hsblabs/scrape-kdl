# HTTP extraction and policy

HTTP extraction lets a user fetch a document over HTTP with typed inputs, session headers and cookies, charset decoding, redirect handling, timeout and body limits, and default URL policy protection against non-public addresses.

## Sub-features

- `http-policy-block` rejects `127.0.0.1` by default with `E_URL_POLICY` and makes zero HTTP requests.
- `http-allow-private` fetches from the local fixture server when `--allow-private-hosts` is supplied, substituting typed `--input` values.
- `http-session-file` sends headers and cookies from `--session-file` (and `--session-file -`) without echoing or logging secret values.
- `http-secret-flag-reject` rejects removed `--header` and `--cookie` flags with exit code `2` and does not echo the secret value.
- `http-redirect-and-charset` follows `302` redirects and decodes `charset=shift_jis` responses.
- `http-limits` enforces `--max-body` and `--timeout` bounds.

## How to get to it (user POV)

- Run `scrape-kdl extract <file.kdl> --input name=value [--session-file session.json|-] [--allow-private-hosts] [--timeout 5s] [--max-body 1024] [--user-agent UA] [--json]`.

## Driving it with verify-env.sh

Preconditions:

- An active run was started with `verify-env.sh launch` (without `--no-server`) and passed `verify-env.sh doctor --run-id "$RUN_ID"`.
- `$SERVER_URL` is exported and points to the run's ephemeral `127.0.0.1` fixture server.

- **Prepare scratch specs and session file.** Create temporary KDL files and a synthetic session JSON inside `$RUN_DIR/scratch` (outside git):

```bash
cat > "$RUN_DIR/scratch/local-article.kdl" <<EOF
extractor "local-article" version="2026-07-15" language-version="2026-07-15" {
  source "html" {
    fetch mode="http" url="${SERVER_URL}/articles/{id}"
  }
  input "id" type="string" required=#true
  field "title" type="string" required=#true {
    select "h1" match="one"
    value "text"
    apply "normalize-whitespace"
  }
}
EOF

cat > "$RUN_DIR/scratch/local-echo.kdl" <<EOF
extractor "local-echo" version="2026-07-15" language-version="2026-07-15" {
  source "html" {
    fetch mode="http" url="${SERVER_URL}/echo"
    session policy="required"
  }
  field "auth_present" type="string" required=#true { select "#auth-present" match="one"; value "text" }
  field "auth_scheme" type="string" required=#true { select "#auth-scheme" match="one"; value "text" }
  field "cookie_names" type="string" required=#true { select "#cookie-names" match="one"; value "text" }
  field "user_agent" type="string" required=#true { select "#user-agent" match="one"; value "text" }
}
EOF

cat > "$RUN_DIR/scratch/session.json" <<'EOF'
{
  "headers": {"Authorization": ["Bearer synthetic-test-token"]},
  "cookies": [{"name": "sid", "value": "synthetic-cookie-value"}]
}
EOF
```

- **Default URLPolicy blocks loopback.** Run without `--allow-private-hosts`. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature http-extraction-and-policy --step policy-block --allow-fail -- scrape-kdl extract "$RUN_DIR/scratch/local-article.kdl" --input id=42 --json`. `exitcode.txt` is `1`, `stdout.txt` contains `"code": "E_URL_POLICY"`, and `requests.ndjson` has zero lines.
- **Opt-in loopback fetch.** Run with `--allow-private-hosts`. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature http-extraction-and-policy --step fetch-article -- scrape-kdl extract "$RUN_DIR/scratch/local-article.kdl" --input id=42 --allow-private-hosts --json`. Exit code is `0`, `stdout.txt` has `"title": "Scraping KDL Runtime"`, and `requests.ndjson` records `GET /articles/42` with status `200`.
- **Session file and User-Agent delivery.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature http-extraction-and-policy --step session-echo -- scrape-kdl extract "$RUN_DIR/scratch/local-echo.kdl" --session-file "$RUN_DIR/scratch/session.json" --user-agent "verify-agent/1.0" --allow-private-hosts --json`. Exit code is `0`, `stdout.txt` reports `auth_present: "yes"`, `auth_scheme: "Bearer"`, `cookie_names: "sid"`, and `user_agent: "verify-agent/1.0"`. `requests.ndjson` shows `hasAuthorization: true` and `cookieNames: ["sid"]` with no secret values written.
- **Reject removed plaintext secret flags.** Pass `--header` with a marker value. Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature http-extraction-and-policy --step reject-secret-flag --allow-fail -- scrape-kdl extract "$RUN_DIR/scratch/local-echo.kdl" --header "Authorization: Bearer do-not-echo" --json`. `exitcode.txt` is `2`, and neither `stdout.txt` nor `stderr.txt` contains `do-not-echo`.
- **Enforce max-body limit.** Create a spec pointing to `${SERVER_URL}/large?bytes=4096` and run with `--max-body 512 --allow-private-hosts --json` using `--allow-fail`. `exitcode.txt` is `1` and `stdout.txt` reports `"ok": false`.

## Gotchas

- Without `--allow-private-hosts`, `scrape-kdl extract` blocks all loopback and RFC1918 addresses before dialing. Always prove the block first, then opt in.
- Never place session JSON files inside the repository directory; write them only under `$RUN_DIR/scratch` so `cleanup` deletes them.
- `fixture-server.mjs` intentionally omits raw `Authorization` and `Cookie` values from `requests.ndjson` to obey the repository security contract.
