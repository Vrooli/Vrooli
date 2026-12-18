import { pathToFileURL } from "node:url";
import path from "node:path";
import fs from "node:fs";
import { proxyToApi, startScenarioServer } from "@vrooli/api-base/server";

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT;
if (!uiPort) {
  throw new Error(
    "UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start react-component-library` rather than running server.js directly.",
  );
}

const apiPort = process.env.API_PORT;
if (!apiPort) {
  throw new Error(
    "API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start react-component-library` rather than running server.js directly.",
  );
}

const connectRpcPath = /^\/vrooli\.react_component_library\.v1\./;
const previewPath = /^\/preview(?:\/|$)/;
export const STATIC_ASSET_EXTENSIONS = new Set([
  "js",
  "mjs",
  "cjs",
  "css",
  "map",
  "png",
  "jpg",
  "jpeg",
  "svg",
  "gif",
  "webp",
  "ico",
  "woff",
  "woff2",
  "ttf",
  "otf",
  "json",
  "txt",
  "webmanifest",
]);

export function shouldProxyToApi(path) {
  return connectRpcPath.test(path) || previewPath.test(path);
}

// The scenario server's built-in Connect-RPC proxy gives up on an upstream
// that stays silent for 15 seconds, which is right for a preview asset and
// wrong for an RPC: a component test visits every story in a browser and
// answers once, at the end. The API allows a response 12 minutes (its server
// WriteTimeout); each caller keeps its own, shorter deadline
// (ui/src/api/client.ts), so this only stops the proxy cutting a run short
// with a 502 that has no envelope.
export const RPC_UPSTREAM_TIMEOUT_MS = 12 * 60 * 1000;

export function isAssetDetailRoute(routePath) {
  const match = /^\/assets\/([^/]+)$/.exec(routePath);
  if (!match) return false;
  const extension = path.extname(match[1]).slice(1).toLowerCase();
  return !STATIC_ASSET_EXTENSIONS.has(extension);
}

export function isAssetPreviewRoute(routePath) {
  return /^\/assets\/[^/]+\/preview$/.test(routePath);
}

// Vite deliberately emits relative URLs (`./assets/...`) so the app also
// works inside a tunnel or an iframe sub-path. A detail page is one segment
// below the app root, however, so those URLs would otherwise resolve to
// `/assets/assets/...`. Giving only nested SPA documents a relative parent
// base preserves both deployment modes without hard-coding a host path.
export function documentForAssetDetail(indexDocument) {
  return indexDocument.replace("<head>", '<head><base href="../">');
}

export function documentForAssetPreview(indexDocument) {
  return indexDocument.replace("<head>", '<head><base href="../../">');
}

export function startReactComponentLibraryServer() {
  return startScenarioServer({
    uiPort,
    apiPort,
    distDir: "./dist",
    serviceName: "react-component-library",
    proxyTimeoutMs: RPC_UPSTREAM_TIMEOUT_MS,
    // Design compositions run in opaque-origin sandbox frames that import the
    // versioned React runtime; those modules are public, uncredentialed code.
    publicPaths: ["/preview/runtime/"],
    embeddedProxy: { allowedScenarios: ["browser-automation-studio"] },
    setupRoutes(app) {
      app.get("/assets/:id/preview", (req, res, next) => {
        if (!isAssetPreviewRoute(req.path)) {
          next();
          return;
        }
        res
          .type("html")
          .send(
            documentForAssetPreview(
              fs.readFileSync(path.resolve(process.cwd(), "dist", "index.html"), "utf8"),
            ),
          );
      });
      // api-base correctly treats /assets/* as static asset requests to avoid
      // returning HTML for a missing JS/CSS file. The catalog deliberately
      // uses the same prefix for its SPA detail route, so claim only a
      // extensionless single segment before that generic safeguard runs.
      app.get("/assets/:id", (req, res, next) => {
        if (!isAssetDetailRoute(req.path)) {
          next();
          return;
        }
        res.type("html").send(
          documentForAssetDetail(
            // This is the tiny, route-specific part of the SPA document. Static
            // assets remain served by api-base, and their URLs stay relative.
            // Reading on request avoids stale HTML after lifecycle rebuilds.
            fs.readFileSync(path.resolve(process.cwd(), "dist", "index.html"), "utf8"),
          ),
        );
      });
      app.use((req, res, next) => {
        if (!shouldProxyToApi(req.path)) {
          next();
          return;
        }

        proxyToApi(req, res, req.originalUrl || req.url, {
          apiPort,
        }).catch(next);
      });
    },
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  startReactComponentLibraryServer();
}
