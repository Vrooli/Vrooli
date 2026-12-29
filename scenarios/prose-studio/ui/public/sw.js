// Proxy mounts share an origin. Each owns only the cache for its scope.
const prefix = "prose-studio-app-shell:" + self.registration.scope + ":";
const shell = prefix + "v5";
const home = self.registration.scope;
const manifest = new URL("public/site.webmanifest", home).href;

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(shell).then((cache) => cache.addAll([home, manifest])).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(caches.keys().then((names) =>
    Promise.all(names.filter((name) => name.startsWith(prefix) && name !== shell).map((name) => caches.delete(name)))
  ).then(() => self.clients.claim()));
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET" || !request.url.startsWith(home)) return;
  const relative = request.url.slice(home.length);
  if (relative.startsWith("api/") || relative.startsWith("vrooli.")) return;
  if (request.mode !== "navigate" && request.url !== manifest) return;
  const key = request.mode === "navigate" ? home : manifest;
  event.respondWith(fetch(request).catch(async () => {
    const cache = await caches.open(shell);
    return (await cache.match(key)) || Response.error();
  }));
});
