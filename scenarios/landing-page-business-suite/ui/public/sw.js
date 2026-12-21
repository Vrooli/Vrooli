// A navigation can return private HTML, a download, or even an API response.
// Never store or replay it as a shared shell. The fallback is entirely static.
const offline = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Connection interrupted</title>
<style>
  body { margin:0; background:#0b1728; color:#f5f7ff; font:1rem/1.55 system-ui,sans-serif }
  main { max-width:28rem; margin:12vh auto 0; padding:1.5rem }
  h1 { font-size:1.5rem; line-height:1.25 }
  p { color:#cfdbeb }
  button { min-height:48px; padding:.75rem 1.5rem; border:0; border-radius:2rem;
           font:inherit; font-weight:650; background:#deff52; color:#0b1728; cursor:pointer }
  button:focus-visible { outline:3px solid white; outline-offset:4px }
</style>
<main>
  <h1>Connection interrupted</h1>
  <p>Check your internet connection, then reload this page.</p>
  <button type="button">Try again</button>
</main>
<script>document.querySelector('button').onclick = () => location.reload();</script>
</html>`;

self.addEventListener('install', event => event.waitUntil(self.skipWaiting()));

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    await caches.delete('silent-founder-os-shell-v1');
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', event => {
  const { request } = event;
  if (request.method !== 'GET' || request.mode !== 'navigate') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin || url.pathname.startsWith('/api/')) return;
  event.respondWith(fetch(request).catch(() => new Response(offline, {
    status: 503,
    headers: {
      'Content-Type': 'text/html; charset=utf-8',
      'Cache-Control': 'no-store',
      'Referrer-Policy': 'no-referrer',
      'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; form-action 'none'",
    },
  })));
});
