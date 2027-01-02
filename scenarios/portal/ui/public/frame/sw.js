// v2 also removes older caches that may contain dynamic frame responses.
const CACHE = "vrooli-frame-shell-v2";
const SHELL = ["./", "./index.html", "./frame.css", "./frame.mjs", "./frame-model.mjs", "./frame-store.mjs", "./manifest.webmanifest"];
const SHELL_PATHS = new Set(SHELL.map((path) => new URL(path, self.location.href).pathname));

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)));
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((key) => key.startsWith("vrooli-frame-") && key !== CACHE).map((key) => caches.delete(key)))).then(() => self.clients.claim()));
});

self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin || !SHELL_PATHS.has(url.pathname)) return;
  // Keep only the versioned static shell. Query-bearing or dynamic requests
  // must never be persisted in Cache Storage, even when they share /frame/.
  event.respondWith(caches.open(CACHE).then((cache) => cache.match(event.request, { ignoreSearch: true }).then((cached) => cached || fetch(event.request))));
});
