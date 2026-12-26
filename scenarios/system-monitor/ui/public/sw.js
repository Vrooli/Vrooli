// Vega's live views require their data source. Keep offline navigation usable
// without storing host readings, account pages, tokens or obsolete app chunks.
self.addEventListener('install', event => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    await caches.delete('system-monitor-shell-v1');
    await self.clients.claim();
  })());
});

const offlinePage = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Vega · Connection lost</title>
<style>
  * { box-sizing:border-box }
  body { margin:0; color:#f1f6fd; background:radial-gradient(ellipse at top,#112335,#090f18 70%); font:1rem/1.55 system-ui,sans-serif }
  main { min-height:100svh; display:grid; place-content:center; padding:1.4rem }
  section { max-width:27rem; background:#111d2b; border:1px solid #25364b; border-radius:1.4rem; padding:clamp(1.3rem,5vw,2rem) }
  header { display:flex; align-items:center; gap:.6rem; font-weight:650; font-size:1.2rem }
  h1 { margin:1.5rem 0 .5rem; letter-spacing:-.04em; font-size:1.65rem; line-height:1.2 }
  p { color:#becde0; margin:0 0 1.3rem }
  a { display:inline-block; color:#092426; background:#5ce1ce; padding:.7rem 1.2rem; border-radius:.8rem; font-weight:650; text-decoration:none }
  a:focus-visible { outline:3px solid white; outline-offset:4px }
</style>
<main><section>
<header><svg aria-hidden="true" width="29" height="28" viewBox="0 0 30 28"><path d="M1 14h6l4-12 7 24 4-15 2 3h5" stroke="#5ce1ce" stroke-width="2" stroke-linejoin="round" fill="none"/></svg>Vega</header>
<h1>Connection lost</h1>
<p>Check your connection and make sure Vega is running. Live readings will return when you reconnect.</p>
<p>Running rentals may still incur charges.</p>
<a href="">Try again</a>
</section></main></html>`;

self.addEventListener('fetch', event => {
  const request = event.request;
  if (request.method !== 'GET' || request.mode !== 'navigate' || !request.url.startsWith(self.registration.scope)) return;
  const route = request.url.slice(self.registration.scope.length).split('?')[0];
  if (!/^(?:|index\.html|metrics\/(?:cpu|memory|gpu|disk|network)|plan|capacity|history|workloads|incidents|fleet|forensics|logs|scripts|reports)\/?$/.test(route)) return;
  event.respondWith(fetch(request).catch(() => new Response(offlinePage, {
    status: 503,
    headers: {
      'Content-Type': 'text/html; charset=utf-8',
      'Cache-Control': 'no-store',
      'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'",
      'Referrer-Policy': 'no-referrer',
    },
  })));
});
