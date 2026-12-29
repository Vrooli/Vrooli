// REVISION and SHELL come from the Vite build. Several apps and several
// installations can share a Portal origin. Only manage this mount's builds.
const scope = new URL(self.registration.scope);
const prefix = "vrooli-onboarding:" + encodeURIComponent(scope.pathname) + ":";
const current = prefix + REVISION;
const assets = new Set(SHELL.files.map((file) => new URL(file, scope).href));

self.addEventListener("install", (event) => {
  // Cache.addAll commits the complete list together. If a deployment is still
  // copying files, the previous worker can keep serving its complete build.
  event.waitUntil(caches.open(current).then((cache) => cache.addAll(
    [...assets].map((url) => new Request(url, { redirect: "error" })),
  )));
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith(prefix) && key !== current) await caches.delete(key);
    }
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  if (assets.has(request.url)) {
    event.respondWith(caches.open(current).then((cache) => cache.match(request)).then((saved) => saved ?? fetch(request)));
    return;
  }
  if (request.mode !== "navigate" || !request.url.startsWith(scope.href)) return;
  // Never store responses from the API, deep links, or sign-in pages. Let
  // HTTP errors through. Only a failed connection needs the offline shell.
  event.respondWith(fetch(request).catch(() => {
    const page = SHELL.html.replace("<head>", () => '<head><base href="' + scope.pathname + '">');
    return new Response(page, { headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } });
  }));
});
