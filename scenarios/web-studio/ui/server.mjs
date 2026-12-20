import http from "node:http";
import { readFile } from "node:fs/promises";
import { extname, join, normalize } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("./dist/", import.meta.url));
const port = Number(process.env.UI_PORT || 20420);
const apiPort = Number(process.env.API_PORT || 8080);
const apiHost = "127.0.0.1";
const types = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".gif": "image/gif",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
  ".ttf": "font/ttf",
  ".mp4": "video/mp4",
  ".webm": "video/webm",
  ".wasm": "application/wasm"
};

function proxy(req, res) {
  const headers = { ...req.headers, host: `${apiHost}:${apiPort}` };
  const upstream = http.request({ hostname: apiHost, port: apiPort, path: req.url, method: req.method, headers }, (up) => {
    res.writeHead(up.statusCode || 502, up.headers);
    up.pipe(res);
  });
  upstream.on("error", (err) => {
    res.writeHead(502, { "content-type": "application/json" });
    res.end(JSON.stringify({ error: { code: "api_unreachable", message: `Web Studio API unreachable: ${err.message}` } }));
  });
  req.pipe(upstream);
}

const server = http.createServer(async (req, res) => {
  const urlPath = (req.url || "/").split("?", 1)[0];
  if (urlPath === "/health") {
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ status: "healthy", service: "web-studio-ui" }));
    return;
  }
  if (urlPath.startsWith("/api/") || urlPath.startsWith("/preview/")) {
    proxy(req, res);
    return;
  }
  const requested = urlPath === "/" ? "index.html" : urlPath.slice(1);
  const path = normalize(join(root, requested));
  if (!path.startsWith(root)) {
    res.writeHead(400);
    res.end("invalid path");
    return;
  }
  try {
    const body = await readFile(path);
    res.writeHead(200, {
      "content-type": types[extname(path)] || "application/octet-stream",
      "cache-control": "no-store",
      "access-control-allow-origin": "*"
    });
    res.end(body);
  } catch {
    res.writeHead(404, { "content-type": "text/plain" });
    res.end("not found");
  }
});
server.listen(port, "127.0.0.1", () => {
  console.log(`web-studio UI listening on 127.0.0.1:${port} (API ${apiHost}:${apiPort})`);
});
