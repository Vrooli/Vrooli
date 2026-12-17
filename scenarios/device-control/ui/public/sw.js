// Retire the former shell worker for returning installations. Device Control
// serves private views, so network failure must never replay a cached page.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => {
  event.waitUntil(
    Promise.all([
      caches.delete("device-control-app-shell-v1"),
      self.registration.unregister(),
    ]),
  );
});
