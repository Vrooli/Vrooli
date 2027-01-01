import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { JSDOM } from 'jsdom';
import { canonicalBase, createPresentationDocuments, injectPresentationHead, presentationHead, presentationVisitor } from './presentation-documents.mjs';
import { createLandingServer } from '../server.js';
import { productMarkPaths } from '../src/surfaces/public-landing/presentation/productMarks.js';

const template = '<!doctype html><html lang="en"><head><title>Legacy</title><meta name="description" content="Legacy"><meta property="og:title" content="Legacy"><meta property="og:image" content="legacy.png"><meta name="twitter:title" content="Legacy"><link rel="canonical" href="https://wrong.test/"><meta charset="utf-8"><script src="/assets/app.js"></script></head><body><div id="root"></div></body></html>';
function fixture(route = '/', revision = 'a'.repeat(64), variant = '') {
  return { presentation: {
    mode: route === '/' ? 'single_app' : 'app_detail',
    page: { title: 'Aquila — a place for your agents', description: 'Voice, files & sessions.', locale: 'en', display: { shell: { brandName: 'Aquila' } }, theme: { background: '#faf8f2' } },
    diagnostics: { requestedRoute: route, resolvedRoute: route, requestedVariant: variant, resolvedVariant: variant || 'control', resolvedRevision: revision, blockDigest: 'b'.repeat(64), locale: 'en' },
  } };
}
const branding = { branding: { canonicalBaseUrl: 'https://suite.example/base/' } };
function responseRecorder() {
  return { headers: {}, statusCode: 200, body: '', setHeader(name, value) { this.headers[name] = value; }, status(value) { this.statusCode = value; return this; }, type(value) { this.contentType = value; return this; }, send(value) { this.body = value; return this; } };
}
function harness(respond = (_url, init) => fixture(JSON.parse(init.body).route)) {
  const calls = [];
  const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => template,
    fetchImplementation: async (url, init) => { calls.push({ url, init }); return new Response(JSON.stringify(url.includes('GetPublicBranding') ? branding : respond(url, init)), { headers: { 'content-type': 'application/json' } }); },
  });
  return { calls, async request(url, method = 'GET') { const res = responseRecorder(); let next = false; await middleware({ url, originalUrl: url, method }, res, () => { next = true; }); return { ...res, next }; } };
}

test('LP-PRES-011: root and app metadata follow the public revision before JavaScript', async () => {
  const run = harness();
  for (const route of ['/', '/apps/aquila']) {
    const result = await run.request(route);
    assert.equal(result.statusCode, 200); assert.equal(result.headers['Cache-Control'], 'private, no-store');
    const doc = new JSDOM(result.body).window.document;
    assert.equal(doc.title, 'Aquila — a place for your agents');
    assert.equal(doc.querySelectorAll('title').length, 1);
    assert.equal(doc.querySelectorAll('meta[property="og:title"]').length, 1);
    assert.equal(doc.querySelector('meta[property="og:image"]'), null);
    assert.equal(doc.querySelector('link[rel="canonical"]').href, `https://suite.example/base${route}`);
    const structuredData = JSON.parse(doc.querySelector('#lpbs-page-structured-data').textContent);
    assert.equal(structuredData['@type'], 'WebPage');
    assert.equal(structuredData.name, 'Aquila — a place for your agents');
    assert.equal(structuredData.description, 'Voice, files & sessions.');
    assert.equal(structuredData.url, `https://suite.example/base${route}`);
    assert.equal(structuredData.isPartOf.name, 'Aquila');
    const boot = JSON.parse(doc.querySelector('#lpbs-presentation-bootstrap').textContent);
    assert.equal(boot.request.route, route); assert.equal(boot.config.presentation.diagnostics.resolvedRevision, 'a'.repeat(64));
    assert.equal(boot.canonicalBaseUrl, 'https://suite.example/base');
  }
  for (const { url, init } of run.calls) {
    assert.equal(new URL(url).hostname, '127.0.0.1'); assert.equal(init.cache, 'no-store');
    assert.equal(init.headers.authorization, undefined); assert.equal(init.headers.cookie, undefined);
    if (url.includes('GetLandingConfig')) assert.match(JSON.parse(init.body).visitorId, /^[A-Za-z0-9_-]{1,128}$/);
  }
});

test('LP-PRES-009: admin and unknown paths never request a public assignment', async () => {
  const run = harness();
  for (const route of ['/admin/presentation/control', '/login', '/account', '/account/credits', '/checkout', '/service-checkout', '/feedback', '/not-a-page']) {
    const result = await run.request(route);
    assert.equal(result.statusCode, route === '/not-a-page' ? 404 : 200);
    assert.equal(result.headers['X-Robots-Tag'], 'noindex, nofollow');
    assert.doesNotMatch(result.body, /lpbs-presentation-bootstrap|rel="canonical"|Legacy/);
  }
  assert.equal(run.calls.length, 0);
  for (const route of ['/assets/app.js', '/public/icon.svg', '/api/health', '/health', '/config', '/embedded/app']) assert.equal((await run.request(route)).next, true);
  assert.equal((await run.request('/', 'POST')).next, true);
  assert.equal(run.calls.length, 0);
});

test('the website verification documents expose their evidence before JavaScript', async () => {
  const route = '/services/website-verification/';
  const docs = createPresentationDocuments({
    apiBase: 'http://127.0.0.1:9876',
    readIndex: file => readFile(new URL('../public/' + file, import.meta.url), 'utf8'),
    fetchImplementation: async () => Response.json(branding),
  });
  for (const path of [route, route + 'agents/']) {
    const res = responseRecorder();
    await docs({ method: 'GET', originalUrl: path }, res, assert.fail);
    assert.equal(res.statusCode, 200);
    assert.equal(res.headers['X-Robots-Tag'], undefined);
    const { document } = new JSDOM(res.body, { url: 'https://client.test' + path }).window;
    assert.equal(document.querySelector('link[rel="canonical"]').href, 'https://suite.example/base' + path);
    assert.equal(document.querySelector('link[rel="alternate"]').href, 'https://client.test' + route + 'offer.json');
    if (path === route) {
      const service = JSON.parse(document.querySelector('script[type="application/ld+json"]').textContent);
      assert.equal(service['@type'], 'Service');
      assert(!service.offers);
      assert(service.description.includes('Public checkout is closed.'));
      assert.equal(document.querySelector('#service data').value,'100');
      const scores = document.querySelectorAll('#report table a');
      assert.equal(scores.length,4);
      for (const a of scores) assert(a.getAttribute('aria-label').startsWith(a.textContent.trim()));
      assert.equal(document.querySelectorAll('#report a[download]').length, 2);
      assert(document.querySelector('#checkout').hidden);
      assert.equal(document.querySelector('section#private').getAttribute('aria-labelledby'),'own');
      assert.equal(document.querySelector('.shot.original img').getAttribute('fetchpriority'),'high');
      assert.equal(document.querySelector('.shot.repair img').getAttribute('loading'),'lazy');
    }
    assert.ok(document.querySelector(path === route ? 'a[href="sample/after/comparison.json"]' : '#ci'));
  }
});

test('company market scan offer is indexable and publishes machine-readable alternates', async () => {
  const run = harness();
  const result = await run.request('/services/company-market-scan');
  assert.equal(result.statusCode, 200);
  assert.equal(result.headers['X-Robots-Tag'], undefined);
  const doc = new JSDOM(result.body).window.document;
  assert.equal(doc.title, 'Company Market Scan');
  assert.match(doc.querySelector('meta[name="description"]').content, /\$49/);
  assert.equal(doc.querySelector('meta[name="robots"]').content, 'index, follow');
  assert.equal(doc.querySelector('link[rel="alternate"][type="application/ld+json"]').getAttribute('href'), '/services/company-market-scan.json');
  assert.equal(doc.querySelector('link[rel="alternate"][type="text/plain"]').getAttribute('href'), '/llms.txt');
  assert.equal(run.calls.length, 0);
});

test('LP-PRES-009: missing/private app remains a real noindex 404, outages a 503', async () => {
  for (const status of [404, 500, 503]) {
    const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => template, fetchImplementation: async () => new Response('{}', { status }) });
    const res = responseRecorder(); await middleware({ method: 'GET', url: '/apps/private' }, res, () => assert.fail('unexpected next'));
    assert.equal(res.statusCode, status === 404 ? 404 : 503);
    assert.equal(res.headers['X-Robots-Tag'], 'noindex, nofollow');
    assert.doesNotMatch(res.body, /lpbs-presentation-bootstrap|rel="canonical"|Legacy/);
  }
});

test('LP-PRES-011: rejects stale scope, preview, fallback and incomplete diagnostics', async () => {
  const invalid = [
    p => { p.presentation.diagnostics.preview = true; }, p => { p.fallback = true; },
    p => { p.presentation.diagnostics.resolvedRoute = '/apps/other'; }, p => { p.presentation.diagnostics.requestedRoute = '/'; },
    p => { p.presentation.diagnostics.requestedVariant = 'wrong'; }, p => { p.presentation.diagnostics.resolvedRevision = ''; },
    p => { p.presentation.diagnostics.blockDigest = ''; }, p => { p.presentation.page.locale = 'fr'; },
    p => { p.presentation.mode = 'bundle'; }, p => { delete p.presentation; },
  ];
  for (const mutate of invalid) {
    const config = fixture('/apps/aquila'); mutate(config);
    const result = await harness(() => config).request('/apps/aquila');
    assert.equal(result.statusCode, 503); assert.doesNotMatch(result.body, /lpbs-presentation-bootstrap/);
  }
});

test('LP-PRES-011: no shared metadata cache and no query-variant indexing', async () => {
  let revision = 'a'.repeat(64);
  const run = harness((_url, init) => { const req = JSON.parse(init.body); return fixture(req.route, revision, req.variantSlug); });
  const first = await run.request('/'); revision = 'c'.repeat(64);
  const second = await run.request('/?variant=alternate');
  assert.match(first.body, new RegExp('content="' + 'a'.repeat(64) + '"'));
  assert.match(second.body, new RegExp('content="' + 'c'.repeat(64) + '"'));
  assert.equal(second.headers['X-Robots-Tag'], 'noindex, nofollow');
  const doc = new JSDOM(second.body).window.document;
  assert.equal(doc.querySelector('link[rel="canonical"]').href, 'https://suite.example/base/');
});

test('LP-PRES-011: canonical base is configured authority, not executable or request input', () => {
  for (const value of ['', 'javascript:alert(1)', '//evil.test', 'https://user:pass@test/', 'https://test/?x=1', 'https://test/#hash', 'https://test/\\evil']) assert.equal(canonicalBase(value), '');
  assert.equal(canonicalBase('https://suite.example/base/'), 'https://suite.example/base');
  const head = presentationHead(fixture(), { route: '/', variant: '', locale: '' }, {});
  assert.equal(head.canonical, '');
  assert.throws(() => createPresentationDocuments({ apiBase: 'https://attacker.test', readIndex: async () => template }));
});

test('LP-PRES-011: untrusted copy cannot escape head or bootstrap script context', () => {
  const attack = '</script><script>globalThis.compromised=true</script> & " \u2028';
  const head = { title: attack, description: attack, locale: 'en', noindex: true };
  const html = injectPresentationHead(template, head, { text: attack });
  const doc = new JSDOM(html).window.document;
  assert.equal(doc.title, attack);
  assert.equal(doc.querySelectorAll('script').length, 2); // existing app script + inert JSON
  assert.equal(JSON.parse(doc.querySelector('#lpbs-presentation-bootstrap').textContent).text, attack);
  assert.equal(doc.querySelector('meta[name="description"]').content, attack);

  const config = fixture();
  config.presentation.page.title = attack;
  config.presentation.page.description = attack;
  const qualifiedHead = presentationHead(config, { route: '/', variant: '', locale: '' }, branding.branding);
  const qualifiedDoc = new JSDOM(injectPresentationHead(template, qualifiedHead, null)).window.document;
  assert.equal(qualifiedDoc.querySelectorAll('script').length, 2);
  const structuredData = JSON.parse(qualifiedDoc.querySelector('#lpbs-page-structured-data').textContent);
  assert.equal(structuredData.name, attack);
  assert.equal(structuredData.description, attack);
});

test('LP-PRES-011: real scenario server handles root before static index and nested routes identically', async t => {
  const priorEnvironment = process.env.NODE_ENV;
  process.env.NODE_ENV = 'test'; // api-base's explicit isolated-test entry, not a live lifecycle bypass.
  t.after(() => { if (priorEnvironment === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = priorEnvironment; });
  const app = createLandingServer({ uiPort: '9875', apiPort: '9876', fetchImplementation: async (url, init) => new Response(JSON.stringify(url.includes('GetPublicBranding') ? branding : fixture(JSON.parse(init.body).route))) });
  const server = app.listen(0, '127.0.0.1'); await once(server, 'listening');
  t.after(() => new Promise(resolve => { server.closeAllConnections(); server.close(resolve); }));
  for (const route of ['/', '/apps/aquila']) {
    const response = await fetch(`http://127.0.0.1:${server.address().port}${route}`);
    assert.equal(response.status, 200); assert.equal(response.headers.get('cache-control'), 'private, no-store');
    const doc = new JSDOM(await response.text()).window.document;
    assert.equal(doc.title, 'Aquila — a place for your agents');
    assert.equal(doc.querySelector('link[rel="canonical"]').href, `https://suite.example/base${route}`);
  }
});

test('LP-PRES-011: crawler documents reach exact owner paths, never the SPA or request Host', async () => {
  const calls = [];
  const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => assert.fail('crawler requested SPA'),
    fetchImplementation: async (url, init) => { calls.push({ url, init }); return new Response(url.endsWith('/robots.txt') ? 'User-agent: *\nDisallow: /admin/\n' : '<?xml version="1.0"?><urlset/>'); },
  });
  for (const route of ['/robots.txt', '/sitemap.xml']) {
    const res = responseRecorder();
    await middleware({ method: 'GET', url: `${route}?host=https://attacker.test`, headers: { host: 'attacker.test', authorization: 'private-token' } }, res, () => assert.fail('crawler passed through'));
    assert.equal(res.statusCode, 200); assert.equal(res.headers['Cache-Control'], 'no-store');
    assert.equal(calls.at(-1).url, `http://127.0.0.1:9876${route}`);
    assert.equal(calls.at(-1).init.method, 'GET'); assert.equal(calls.at(-1).init.headers, undefined);
  }
});

test('LP-PRES-011: oversized owner payload and crawler outage fail closed', async () => {
  const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => template,
    fetchImplementation: async () => new Response('{}', { headers: { 'content-length': String(9 * 1024 * 1024) } }),
  });
  for (const route of ['/', '/robots.txt', '/sitemap.xml']) {
    const res = responseRecorder(); await middleware({ method: 'GET', url: route }, res, () => assert.fail('unexpected next'));
    assert.equal(res.statusCode, 503); assert.equal(res.headers['X-Robots-Tag'], 'noindex, nofollow');
    if (route === '/robots.txt') assert.equal(res.body, 'User-agent: *\nDisallow: /\n');
  }
});

test('LP-PRES-011: index.html cannot expose the static first-app metadata', async () => {
  const run = harness(); const response = await run.request('/index.html?variant=control');
  assert.equal(response.statusCode, 308); assert.equal(response.headers.Location, './?variant=control');
  assert.equal(run.calls.length, 0); assert.equal(response.next, false);
});

test('LP-PRES-009: direct download workflow pins its app detail and remains noindex', async () => {
  const run = harness((_url, init) => {
    const request = JSON.parse(init.body);
    assert.equal(request.route, '/apps/aquila');
    return fixture(request.route, 'a'.repeat(64), request.variantSlug);
  });
  const response = await run.request('/apps/aquila/download?locale=en&variant=control');
  assert.equal(response.statusCode, 200);
  assert.equal(response.headers['X-Robots-Tag'], 'noindex, nofollow');
  const doc = new JSDOM(response.body).window.document;
  assert.equal(doc.querySelector('link[rel="canonical"]').href, 'https://suite.example/base/apps/aquila');
  const bootstrap = JSON.parse(doc.querySelector('#lpbs-presentation-bootstrap').textContent);
  assert.deepEqual(bootstrap.request, { route: '/apps/aquila', locale: 'en', variant: 'control' });
  assert.equal(bootstrap.config.presentation.mode, 'app_detail');
  assert.equal((await run.request('/apps/aquila/download/unknown')).statusCode, 404);
});

test('LP-PRES-009: SSR and crawlers preserve only the exact isolated-routing marker', async () => {
  const calls = [];
  const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => template,
    fetchImplementation: async (url, init) => {
      calls.push(init);
      if (url.endsWith('/robots.txt')) return new Response('User-agent: *\nDisallow: /\n');
      return new Response(JSON.stringify(url.includes('GetPublicBranding') ? branding : fixture()));
    },
  });
  for (const marker of ['1', 'true', '0']) {
    for (const url of ['/', '/robots.txt']) {
      calls.length = 0;
      const res = responseRecorder();
      await middleware({ method: 'GET', url, headers: { 'x-vrooli-test-mode': marker, authorization: 'private', cookie: 'secret=value', host: 'attacker.test' } }, res, () => assert.fail('unexpected pass-through'));
      assert.equal(res.statusCode, 200);
      for (const call of calls) {
        assert.equal(call.headers?.['x-vrooli-test-mode'], marker === '1' ? '1' : undefined);
        for (const privateHeader of ['authorization', 'cookie', 'host']) assert.equal(call.headers?.[privateHeader], undefined);
      }
    }
  }
});

test('LP-PRES-009: SSR selects from the scoped anonymous cookie without forwarding private cookies', async () => {
  const calls = [];
  const middleware = createPresentationDocuments({ apiBase: 'http://127.0.0.1:9876', readIndex: async () => template,
    fetchImplementation: async (url, init) => { calls.push({ url, init }); return new Response(JSON.stringify(url.includes('GetPublicBranding') ? branding : fixture(JSON.parse(init.body).route))); },
  });
  for (const route of ['/', '/apps/aquila']) {
    const res = responseRecorder();
    await middleware({ method: 'GET', url: route, headers: { cookie: 'auth=private; metrics_visitor_id=visitor_existing-123; unrelated=secret' } }, res, () => assert.fail('unexpected next'));
    assert.equal(res.statusCode, 200); assert.equal(res.headers['Set-Cookie'], undefined);
    const bootstrap = JSON.parse(new JSDOM(res.body).window.document.querySelector('#lpbs-presentation-bootstrap').textContent);
    assert.equal(bootstrap.visitorId, 'visitor_existing-123');
    assert.doesNotMatch(res.body, /auth=private|unrelated=secret/);
  }
  for (const { url, init } of calls) {
    assert.equal(init.headers.cookie, undefined);
    if (url.includes('GetLandingConfig')) assert.equal(JSON.parse(init.body).visitorId, 'visitor_existing-123');
  }
  const res = responseRecorder();
  await middleware({ method: 'GET', url: '/', secure: true, headers: {} }, res, () => assert.fail('unexpected next'));
  assert.match(res.headers['Set-Cookie'], /^metrics_visitor_id=[a-f0-9-]+; Path=\/; SameSite=Lax; Max-Age=31536000; Secure$/);
  const bootstrap = JSON.parse(new JSDOM(res.body).window.document.querySelector('#lpbs-presentation-bootstrap').textContent);
  assert.match(res.headers['Set-Cookie'], new RegExp(`^metrics_visitor_id=${bootstrap.visitorId};`));
  for (const cookie of ['metrics_visitor_id=<script>', 'metrics_visitor_id=one; metrics_visitor_id=two', 'metrics_visitor_id=' + 'a'.repeat(129), 'metrics_visitor_id=%0aattack']) {
    const visitor = presentationVisitor({ headers: { cookie } });
    assert.equal(visitor.fresh, true); assert.match(visitor.id, /^[a-f0-9-]+$/);
  }
});

test('LP-PRES-003: each page uses its configured mark, never the static first-app install identity', () => {
  const legacy = template.replace('</head>', '<link rel="icon" href="aquila-only.svg"><link rel="apple-touch-icon" href="aquila-only.svg"><link rel="manifest" href="aquila-only.webmanifest"><meta name="apple-mobile-web-app-title" content="Aquila only"><meta name="apple-mobile-web-app-capable" content="yes"></head>');
  for (const brandMark of ['letter-a', 'suite', 'landscape']) {
    const config = fixture();
    config.presentation.page.display.shell.brandMark = brandMark;
    config.presentation.page.theme.primary = '#263e38';
    const head = presentationHead(config, { route: '/', locale: '', variant: '' }, branding.branding);
    const doc = new JSDOM(injectPresentationHead(legacy, head)).window.document;
    assert.equal(doc.querySelectorAll('link[rel="icon"]').length, 1);
    assert.equal(doc.querySelector('link[rel="manifest"]'), null);
    assert.equal(doc.querySelector('link[rel="apple-touch-icon"]'), null);
    assert.equal(doc.querySelector('meta[name="apple-mobile-web-app-capable"]'), null);
    const svg = decodeURIComponent(doc.querySelector('link[rel="icon"]').href.split(',')[1]);
    assert.ok(svg.includes(`d="${productMarkPaths[brandMark]}"`));
    assert.ok(svg.includes('stroke="#263e38"'));
    assert.doesNotMatch(doc.documentElement.outerHTML, /aquila-only/);
  }
  const privateDoc = new JSDOM(injectPresentationHead(legacy, { title: 'Private page', noindex: true })).window.document;
  assert.equal(privateDoc.querySelector('link[rel="icon"]'), null);
  assert.equal(privateDoc.querySelector('link[rel="manifest"]'), null);
});

test('utility documents use public Branding without a landing assignment', async () => {
  const run = harness();
  for (const route of ['/contact', '/privacy', '/terms']) {
    const result = await run.request(route);
    assert.equal(result.statusCode, 200);
    const doc = new JSDOM(result.body).window.document;
    assert.deepEqual([...doc.querySelectorAll('link[rel=canonical]')].map(el => el.href), ['https://suite.example/base' + route]);
    assert.equal(result.headers['X-Robots-Tag'], undefined);
  }
  assert.ok(run.calls.every(call => call.url.endsWith('/GetPublicBranding')));
  for (const base of ['https://example.com', 'https://EXAMPLE.NET.', 'https://www.example.org:443/a']) assert.equal(canonicalBase(base), '');
});

test('website verification indexes only configured public documents and canonical paths', async () => {
  const route = '/services/website-verification/';
  const source = file => readFile(new URL('../public/' + file, import.meta.url), 'utf8');
  for (const [path, origin, testMode, status, robots, target] of [
    [route, '', '', 200, 'noindex, nofollow'],
    [route + 'agents/', 'https://example.com', '', 200, 'noindex, nofollow'],
    [route + '?variant=test', 'https://public.test', '', 200, 'noindex, nofollow'],
    [route + 'agents/?variant_slug=trial', 'https://public.test', '', 200, 'noindex, nofollow'],
    [route, 'https://public.test', '1', 200, 'noindex, nofollow'],
    [route + '?utm_medium=local', 'https://public.test', '', 200, undefined],
    [route + 'agents/index.html', '', '', 308, undefined, './'],
    [route.slice(0,-1), '', '', 308, undefined, route],
  ]) {
    const docs = createPresentationDocuments({
      apiBase:'http://127.0.0.1:9876', readIndex:source,
      fetchImplementation: async () => Response.json({ branding:{canonicalBaseUrl:origin} }),
    });
    const response = responseRecorder();
    await docs({method:'GET', originalUrl:path, headers:{host:'untrusted.invalid','x-vrooli-test-mode':testMode}},response,assert.fail);
    assert.equal(response.statusCode,status,path);
    assert.equal(response.headers['X-Robots-Tag'],robots,path);
    assert.equal(response.headers.Location,target,path);
    assert(!response.body.includes('untrusted.invalid'));
    if (status === 200 && !robots) {
      assert(response.body.includes('<meta property="og:image" content="https://public.test/public/og-image.jpg">'));
      assert(response.body.includes('<meta name="twitter:image" content="https://public.test/public/og-image.jpg">'));
    }
    if (origin !== 'https://public.test') assert(!response.body.includes('rel="canonical"'));
  }
  const sample = await harness().request(route+'sample/after/report.zip');
  assert(sample.next);
  assert.equal(sample.headers['X-Robots-Tag'], 'noindex');
});

// A computer checks a supporter's signed proof against these keys. They live at
// the standard address, outside /api, so the public server must pass it on.
test('the public server serves the keys that verify what the website signs', async t => {
  const priorEnvironment = process.env.NODE_ENV;
  process.env.NODE_ENV = 'test';
  t.after(() => { if (priorEnvironment === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = priorEnvironment; });
  const asked = [];
  const api = createServer((req, res) => { asked.push(req.url); res.setHeader('content-type', 'application/json'); res.end('{"keys":[{"kid":"owner"}]}'); });
  api.listen(0, '127.0.0.1'); await once(api, 'listening');
  const server = createLandingServer({ uiPort: '9875', apiPort: String(api.address().port) }).listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => Promise.all([server, api].map(s => new Promise(resolve => { s.closeAllConnections(); s.close(resolve); }))));
  const response = await fetch(`http://127.0.0.1:${server.address().port}/.well-known/jwks.json`);
  assert.equal(response.status, 200);
  assert.deepEqual(await response.json(), { keys: [{ kid: 'owner' }] });
  assert.deepEqual(asked, ['/.well-known/jwks.json']);
});
