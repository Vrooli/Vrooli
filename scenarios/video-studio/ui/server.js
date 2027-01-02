import http from "node:http";
import https from "node:https";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_DIR = path.join(__dirname, "dist");
const UI_PORT = process.env.UI_PORT;
const API_PORT = process.env.API_PORT;
if (!UI_PORT) throw new Error("UI_PORT is not set; start this scenario through the Vrooli lifecycle.");
if (!API_PORT) throw new Error("API_PORT is not set; start this scenario through the Vrooli lifecycle.");

const API_URL = process.env.API_URL || `http://127.0.0.1:${API_PORT}`;
const parsedApi = new URL(API_URL);
const upstream = parsedApi.protocol === "https:" ? https : http;

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
};

function proxy(req, res, upstreamPath) {
  const headers = { ...req.headers, host: `${parsedApi.hostname}:${parsedApi.port || (parsedApi.protocol === "https:" ? 443 : 80)}` };
  const proxyReq = upstream.request(
    {
      protocol: parsedApi.protocol,
      hostname: parsedApi.hostname,
      port: parsedApi.port,
      method: req.method,
      path: upstreamPath,
      headers,
    },
    (proxyRes) => {
      res.writeHead(proxyRes.statusCode || 502, proxyRes.headers);
      proxyRes.on("error", () => res.destroy());
      proxyRes.pipe(res);
    },
  );
  res.on("close", () => proxyReq.destroy());
  proxyReq.on("error", (err) => {
    if (!res.headersSent) {
      res.writeHead(502, { "content-type": "application/json" });
      res.end(JSON.stringify({ error: { code: "api_unreachable", message: err.message } }));
    } else {
      res.end();
    }
  });
  if (req.method === "GET" || req.method === "HEAD") proxyReq.end();
  else req.pipe(proxyReq);
}

function serveStatic(req, res) {
  const urlPath = decodeURIComponent((req.url || "/").split("?")[0]);
  let rel = urlPath === "/" ? "index.html" : urlPath.replace(/^\/+/, "");
  let filePath = path.resolve(DIST_DIR, rel);
  if (!filePath.startsWith(DIST_DIR + path.sep) && filePath !== path.join(DIST_DIR, "index.html")) {
    res.writeHead(403).end("forbidden");
    return;
  }
  if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
    filePath = path.join(DIST_DIR, "index.html");
  }
  if (!fs.existsSync(filePath)) {
    res.writeHead(503, { "content-type": "text/plain" });
    res.end("Video Studio UI bundle is missing. Run `pnpm run build` in scenarios/video-studio/ui.");
    return;
  }
  const ext = path.extname(filePath).toLowerCase();
  res.writeHead(200, { "content-type": MIME[ext] || "application/octet-stream", "cache-control": "no-store" });
  fs.createReadStream(filePath).pipe(res);
}

const server = http.createServer((req, res) => {
  const rawUrl = req.url || "/";
  if (rawUrl.startsWith("/api/") || rawUrl.startsWith("/kits/") || rawUrl === "/health" || rawUrl === "/api/v1/health") {
    proxy(req, res, rawUrl);
    return;
  }
  if (req.method !== "GET" && req.method !== "HEAD") {
    res.writeHead(405).end("method not allowed");
    return;
  }
  serveStatic(req, res);
});

server.listen(Number(UI_PORT), "127.0.0.1", () => {
  console.log(`[video-studio-ui] http://127.0.0.1:${UI_PORT} -> API ${API_URL}`);
});
