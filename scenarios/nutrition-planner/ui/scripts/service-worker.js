const root = new URL(self.registration.scope);
const prefix = `nooch-shell:${root.pathname}:`;
const cacheName = prefix + shellVersion;

self.addEventListener("install", (event) => {
  const files = ["", "public/site.webmanifest", "public/logo.svg", ...assets];
  event.waitUntil(caches.open(cacheName).then((cache) =>
    cache.addAll(files.map((path) => new Request(new URL(path, root), { cache: "reload" }))),
  ).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(caches.keys().then((names) => Promise.all(
    names.filter((name) => name.startsWith(prefix) && name !== cacheName).map((name) => caches.delete(name)),
  )).then(() => self.clients.claim()));
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== root.origin || !url.pathname.startsWith(root.pathname)) return;

  if (request.mode === "navigate") {
    event.respondWith(fetch(request).catch(async () => {
      return (await (await caches.open(cacheName)).match(root)) ?? Response.error();
    }));
    return;
  }

  const path = url.pathname.slice(root.pathname.length);
  if (!path.startsWith("assets/") && !path.startsWith("public/")) return;
  event.respondWith((async () => {
    const cache = await caches.open(cacheName);
    const cached = await cache.match(request);
    if (cached) return cached;
    const response = await fetch(request);
    if (response.ok && !response.headers.get("content-type")?.includes("text/html")) {
      try { await cache.put(request, response.clone()); } catch { /* Network result remains usable. */ }
    }
    return response;
  })());
});
