const root = new URL(self.registration.scope);
const prefix = `nooch-shell:${root.pathname}:`;
const cacheName = prefix + shellVersion;
const previousCaches = () => caches.keys().then((names) =>
  names.filter((name) => name.startsWith(prefix) && name !== cacheName));

self.addEventListener("install", (event) => {
  const files = ["", "public/site.webmanifest", "public/logo.svg"].map((path) =>
    new Request(new URL(path, root), { cache: "reload" }));
  // Content-addressed assets that the document already loaded can reuse the
  // HTTP cache. Keep the complete offline bundle available after installation.
  files.push(...assets.map((path) => new Request(new URL(path, root), {
    cache: "force-cache",
    priority: "low",
  })));
  event.waitUntil(caches.open(cacheName).then((cache) =>
    cache.addAll(files),
  ).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  // A tab open during an update can still request a route with the previous
  // bundle's content hash. Retain that version until the next update.
  event.waitUntil(previousCaches().then((names) => Promise.all(
    names.slice(0, -1).map((name) => caches.delete(name)),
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
    if (/^assets\/[^/]+-[\w-]{8}\.(?:js|css)$/.test(path)) {
      const previous = (await previousCaches()).at(-1);
      const retained = previous ? await caches.match(request, { cacheName: previous }) : undefined;
      if (retained) return retained;
    }
    const response = await fetch(request);
    if (response.ok && !response.headers.get("content-type")?.includes("text/html")) {
      try { await cache.put(request, response.clone()); } catch { /* Network result remains usable. */ }
    }
    return response;
  })());
});
