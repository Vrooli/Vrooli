// Retire the previous shell worker on its next update. A deployment decision
// must always read current state, even after another Vrooli app has been used.
self.addEventListener("install", event => event.waitUntil(self.skipWaiting()));
self.addEventListener("activate", event => {
  event.waitUntil((async () => {
    await caches.delete("deployment-manager-app-shell-v1");
    await self.registration.unregister();
  })());
});
