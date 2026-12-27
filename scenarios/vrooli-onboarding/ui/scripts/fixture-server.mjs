/**
 * The built screens against a library in memory. For looking and for trying, never for shipping.
 *
 *   node scripts/fixture-server.mjs [port] [folder of the build] [folder of kept answers]
 *
 * The cookie `fake` holds the options of src/test-utils/fakeLibrary.ts as JSON, for example
 * {"apps":100,"trouble":true}. Each different cookie gets a library of its own.
 * {"kept":true} reads answers that a real computer gave (overview.json, list.json, parts.json, app.json)
 * and leaves everything else to the library in memory.
 */
import { readFile } from "node:fs/promises";
import { createServer as createHttp } from "node:http";
import path from "node:path";
import { Readable } from "node:stream";
import { fileURLToPath } from "node:url";
import { createServer as createVite } from "vite";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const port = Number(process.argv[2] ?? 4600);
const dist = path.resolve(root, process.argv[3] ?? "dist");
const kept = process.argv[4] && path.resolve(root, process.argv[4]);
const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".svg": "image/svg+xml", ".webp": "image/webp", ".woff2": "font/woff2", ".webmanifest": "application/manifest+json" };

const vite = await createVite({
  root,
  configFile: false,
  logLevel: "error",
  appType: "custom",
  server: { middlewareMode: true, hmr: false, ws: false },
  optimizeDeps: { noDiscovery: true },
  ssr: { noExternal: [/^@vrooli\//, /^@bufbuild\//, /^@connectrpc\//] },
});
const { FakeLibrary, librariesThere } = await vite.ssrLoadModule("/src/test-utils/fakeLibrary.ts");
const { createConnectRouter } = await vite.ssrLoadModule("@connectrpc/connect");
const { universalServerRequestFromFetch, universalServerResponseToFetch } = await vite.ssrLoadModule("@connectrpc/connect/protocol");

/** What a real computer answered, or nothing when it was not asked that. */
async function keptAnswer(pathname, { appId }) {
  const read = async (name) => {
    const answer = JSON.parse(await readFile(path.join(kept, `${name}.json`), "utf8"));
    return { ...answer, computer: { ...answer.computer, canChange: true } };
  };
  if (pathname.endsWith("/GetOverview")) return read("overview");
  if (pathname.endsWith("/ListApps")) return read("list");
  if (pathname.endsWith("/ListParts")) return read("parts");
  if (!pathname.endsWith("/GetApp")) return undefined;
  const whole = await read("app");
  if (whole.detail.app.id === appId) return whole;
  const { computer, revision, apps } = await read("list");
  return { computer, revision, detail: { app: apps.find((app) => app.id === appId) } };
}

const libraries = new Map();
/** One set of computers for each cookie. The one the page names in its request answers, and this one answers for the whole set. */
function handlersFor(cookie) {
  if (!libraries.has(cookie)) {
    const options = JSON.parse(cookie);
    const router = createConnectRouter();
    const here = new FakeLibrary(options);
    here.routes(router);
    libraries.set(cookie, new Map([["local", router.handlers]]));
    for (const [id, library] of Object.entries(librariesThere(here))) {
      const there = createConnectRouter();
      library.routes(there);
      libraries.get(cookie).set(id, there.handlers);
    }
  }
  return libraries.get(cookie);
}

async function answer(request, response) {
  const { pathname } = new URL(request.url, "http://here");
  if (request.method === "POST") {
    const cookie = decodeURIComponent(/(?:^|; )fake=([^;]*)/.exec(request.headers.cookie ?? "")?.[1] ?? "{}");
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const body = Buffer.concat(chunks);
    const asks = JSON.parse(body.toString() || "{}");
    const target = typeof asks.target === "string" ? asks.target : "";
    if (kept && JSON.parse(cookie).kept) {
      const real = await keptAnswer(pathname, asks);
      if (real) return response.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify(real));
    }
    const handlers = handlersFor(cookie).get(pathname.includes(".ComputersService/") || !target ? "local" : target) ?? [];
    const handler = handlers.find((one) => pathname.endsWith(one.requestPath));
    if (!handler) return response.writeHead(404).end();
    const gone = new AbortController();
    response.on("close", () => gone.abort());
    const asked = new Request(`http://here${pathname}`, { method: "POST", headers: { "content-type": "application/json", "connect-protocol-version": "1" }, body, signal: gone.signal });
    const given = universalServerResponseToFetch(await handler(universalServerRequestFromFetch(asked, {})));
    response.writeHead(given.status, Object.fromEntries(given.headers));
    return given.body ? Readable.fromWeb(given.body).pipe(response) : response.end();
  }
  const file = path.join(dist, path.normalize(pathname));
  if (path.extname(pathname)) {
    const content = await readFile(file).catch(() => undefined);
    return content ? response.writeHead(200, { "content-type": TYPES[path.extname(file)] ?? "application/octet-stream" }).end(content) : response.writeHead(404).end();
  }
  const page = await readFile(path.join(dist, "index.html"), "utf8");
  return response.writeHead(200, { "content-type": "text/html" }).end(page.replace("<head>", '<head><base href="/">'));
}

createHttp((request, response) => {
  answer(request, response).catch((error) => {
    console.error(request.url, error);
    if (!response.headersSent) response.writeHead(500);
    response.end();
  });
}).listen(port, "127.0.0.1", () => console.log(`http://127.0.0.1:${port}`));
