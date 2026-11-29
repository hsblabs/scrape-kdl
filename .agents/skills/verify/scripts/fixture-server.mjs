#!/usr/bin/env node
import { createServer } from "node:http";
import { appendFile, readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(scriptDir, "../../../..");

function parseArgs(argv) {
  let host = "127.0.0.1";
  let port = 0;
  let logPath = "";
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--host" && argv[i + 1]) {
      host = argv[++i];
    } else if (arg === "--port" && argv[i + 1]) {
      port = Number.parseInt(argv[++i], 10);
      if (!Number.isInteger(port) || port < 0 || port > 65535) {
        throw new Error(`invalid --port: ${argv[i]}`);
      }
    } else if (arg === "--log" && argv[i + 1]) {
      logPath = argv[++i];
    } else if (arg === "-h" || arg === "--help") {
      process.stdout.write(
        "Usage: fixture-server.mjs [--host 127.0.0.1] [--port 0] [--log FILE]\n",
      );
      process.exit(0);
    } else {
      throw new Error(`unknown argument: ${arg}`);
    }
  }
  return { host, port, logPath };
}

function escapeHTML(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function parseCookieNames(cookieHeader) {
  if (!cookieHeader) return [];
  return cookieHeader
    .split(";")
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => {
      const idx = part.indexOf("=");
      return idx === -1 ? part : part.slice(0, idx).trim();
    })
    .filter(Boolean);
}

function authorizationScheme(authHeader) {
  if (!authHeader) return "";
  const space = authHeader.trim().indexOf(" ");
  return space === -1 ? "present" : authHeader.trim().slice(0, space);
}

async function logRequest(logPath, req, status) {
  if (!logPath) return;
  const auth = req.headers.authorization;
  const entry = {
    timestamp: new Date().toISOString(),
    method: req.method ?? "GET",
    path: req.url ?? "/",
    status,
    userAgent: req.headers["user-agent"] ?? "",
    hasAuthorization: Boolean(auth),
    authorizationScheme: authorizationScheme(auth),
    cookieNames: parseCookieNames(req.headers.cookie),
  };
  await appendFile(logPath, `${JSON.stringify(entry)}\n`, "utf8");
}

const { host, port, logPath } = parseArgs(process.argv.slice(2));
const [basicHTML, rodHTML] = await Promise.all([
  readFile(resolve(repoRoot, "fixtures/html/basic-http.html"), "utf8"),
  readFile(resolve(repoRoot, "fixtures/html/rod-browser-e2e.html"), "utf8"),
]);

// Shift_JIS bytes for: <!doctype html><html><body><h1>テスト</h1></body></html>
const shiftJisBody = Buffer.concat([
  Buffer.from("<!doctype html><html><body><h1>", "ascii"),
  Buffer.from([0x83, 0x65, 0x83, 0x58, 0x83, 0x67]),
  Buffer.from("</h1></body></html>", "ascii"),
]);

const server = createServer(async (req, res) => {
  const url = new URL(req.url ?? "/", `http://${host}`);
  let status = 200;

  try {
    if (url.pathname === "/health") {
      const body = JSON.stringify({ ok: true, pid: process.pid });
      res.writeHead(200, { "content-type": "application/json; charset=utf-8" });
      res.end(body);
      return;
    }

    if (url.pathname === "/articles" || url.pathname.startsWith("/articles/")) {
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      res.end(basicHTML);
    } else if (url.pathname === "/rod-e2e") {
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      res.end(rodHTML);
    } else if (url.pathname === "/echo") {
      const cookieNames = parseCookieNames(req.headers.cookie);
      const auth = req.headers.authorization;
      const html = `<!doctype html>
<html>
  <body>
    <h1 id="path">${escapeHTML(url.pathname)}</h1>
    <div id="user-agent">${escapeHTML(req.headers["user-agent"] ?? "")}</div>
    <div id="auth-present">${auth ? "yes" : "no"}</div>
    <div id="auth-scheme">${escapeHTML(authorizationScheme(auth))}</div>
    <div id="cookie-names">${escapeHTML(cookieNames.join(","))}</div>
  </body>
</html>
`;
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      res.end(html);
    } else if (url.pathname === "/redirect-to-article") {
      status = 302;
      res.writeHead(302, { location: "/articles/redirected" });
      res.end();
    } else if (url.pathname === "/charset-shiftjis") {
      res.writeHead(200, { "content-type": "text/html; charset=shift_jis" });
      res.end(shiftJisBody);
    } else if (url.pathname === "/slow") {
      const rawMs = Number.parseInt(url.searchParams.get("ms") ?? "1500", 10);
      const delayMs = Number.isFinite(rawMs)
        ? Math.max(0, Math.min(rawMs, 10_000))
        : 1500;
      await new Promise((resolveDelay) => setTimeout(resolveDelay, delayMs));
      if (!res.writableEnded) {
        res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
        res.end(basicHTML);
      }
    } else if (url.pathname === "/large") {
      const rawBytes = Number.parseInt(
        url.searchParams.get("bytes") ?? "4096",
        10,
      );
      const size = Number.isFinite(rawBytes)
        ? Math.max(64, Math.min(rawBytes, 5 * 1024 * 1024))
        : 4096;
      const prefix = "<!doctype html><html><body><h1>Large</h1><p>";
      const suffix = "</p></body></html>";
      const padLen = Math.max(0, size - prefix.length - suffix.length);
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      res.end(`${prefix}${"x".repeat(padLen)}${suffix}`);
    } else {
      status = 404;
      res.writeHead(404, { "content-type": "text/plain; charset=utf-8" });
      res.end("not found\n");
    }
  } finally {
    if (url.pathname !== "/health") {
      await logRequest(logPath, req, status).catch(() => {});
    }
  }
});

function shutdown() {
  server.closeAllConnections();
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 500).unref();
}

process.on("SIGTERM", shutdown);
process.on("SIGINT", shutdown);

server.listen(port, host, () => {
  const address = server.address();
  if (!address || typeof address !== "object") {
    process.stderr.write("failed to bind address\n");
    process.exit(1);
  }
  const info = {
    url: `http://${host}:${address.port}`,
    port: address.port,
    pid: process.pid,
  };
  process.stdout.write(`${JSON.stringify(info)}\n`);
});
