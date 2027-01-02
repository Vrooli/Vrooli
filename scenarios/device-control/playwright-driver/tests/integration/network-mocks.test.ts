import { create, type MessageInitShape } from '@bufbuild/protobuf';
import {
  ActionDefinitionSchema,
  ActionType,
  NetworkMockOperation as Op,
  NetworkMockParamsSchema,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import { createServer, type Server } from 'node:http';
import { once } from 'node:events';
import { gzipSync } from 'node:zlib';
import { browserHeaderScope, installScopedHeaders } from '../../src/session/header-scope';
import type { Page } from 'playwright-core';
import { NetworkHandler } from '../../src/handlers/network';
import { NetworkMocks } from '../../src/session/network-mocks';
import type { SessionSpec } from '../../src/types/session';
import { ownBrowser } from './support/browser-fixture';

const handler = new NetworkHandler();
const spec: SessionSpec = {
  execution_id: 'test',
  workflow_id: 'test',
  viewport: { width: 800, height: 600 },
  reuse_mode: 'fresh',
};
const request = (page: Page, path: string, method = 'GET'): Promise<string> =>
  page.evaluate(
    async ({ target, verb }) => {
      try {
        const res = await fetch(target, {
          method: verb,
          credentials: 'omit',
          cache: 'no-store',
          body: verb === 'POST' ? 'original' : undefined,
        });
        return await res.text();
      } catch {
        return 'blocked';
      }
    },
    { target: path, verb: method }
  );

async function listen(server: Server): Promise<string> {
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('expected loopback port');
  return 'http://127.0.0.1:' + address.port;
}

type Run = (
  operation: Op,
  pattern: string,
  options?: MessageInitShape<typeof NetworkMockParamsSchema>
) => ReturnType<NetworkHandler['execute']>;
function fixture(page: Page, session = { spec }): Run {
  const networkMocks = NetworkMocks.forSession(session);
  return (
    operation: Op,
    urlPattern: string,
    options: MessageInitShape<typeof NetworkMockParamsSchema> = {}
  ): ReturnType<NetworkHandler['execute']> =>
    handler.execute(
      {
        index: 0,
        nodeId: 'network-fixture',
        action: create(ActionDefinitionSchema, {
          type: ActionType.NETWORK_MOCK,
          params: { case: 'networkMock', value: { operation, urlPattern, ...options } },
        }),
      },
      { page, networkMocks }
    );
}

describe('network rules on an isolated browser page', () => {
  const owner = ownBrowser({ headless: true });
  let page: Page;
  let origin: string;
  let destination: string;
  let run: ReturnType<typeof fixture>;
  let foreignHits = 0;
  let foreignLeases = 0;
  let routed = 0;
  const foreign = createServer((req, res) => {
    foreignHits++;
    if (req.headers['x-vrooli-test-lease-id']) foreignLeases++;
    res.setHeader('access-control-allow-origin', '*');
    res.end('foreign');
  });
  const server = createServer((req, res) => {
    if (req.url === '/worker.js') {
      res.writeHead(200, { 'content-type': 'application/javascript' });
      res.end(`self.addEventListener('activate',event=>event.waitUntil(clients.claim()));
        self.addEventListener('fetch',event=>{if(new URL(event.request.url).pathname==='/worker-owned')event.respondWith(new Response('worker'));});`);
    } else if (req.url === '/abort') {
      server.emit('fixture:abort');
    } else if (req.url === '/held') {
      server.emit('fixture:held', () => res.end('held'));
    } else if (req.url === '/encoded') {
      const bytes = gzipSync('original');
      res.writeHead(200, {
        'content-encoding': 'gzip',
        'content-length': bytes.length,
        'x-upstream': '1',
      });
      res.end(bytes);
    } else if (req.url === '/routed') {
      if (
        req.headers['x-vrooli-test-mode'] === '1' &&
        req.headers['x-vrooli-test-lease-id'] === 'fixture-lease'
      )
        routed++;
      res.end('routed');
    } else if (req.url === '/redirect') {
      res.writeHead(307, { location: destination + '/target' });
      res.end();
    } else if (req.url === '/echo') {
      const chunks: Buffer[] = [];
      req.on('data', (chunk: Buffer) => chunks.push(chunk));
      req.on('end', () =>
        res.end(
          JSON.stringify({
            cookie: !!req.headers.cookie,
            method: req.method,
            override: req.headers['x-override'],
            body: Buffer.concat(chunks).toString(),
          })
        )
      );
    } else res.end('real');
  });
  beforeAll(async () => {
    origin = await listen(server);
    destination = await listen(foreign);
  });
  beforeEach(async () => {
    foreignHits = foreignLeases = routed = 0;
    if (!owner.browser) throw new Error('The fixture browser did not start.');
    const context = await owner.browser.newContext();
    page = await context.newPage();
    await page.goto(origin);
    run = fixture(page);
  });
  afterEach(async () => {
    await page?.context().close();
  });
  afterAll(async () => {
    for (const target of [server, foreign]) {
      target.closeAllConnections();
      await new Promise<void>((resolve) => target.close(() => resolve()));
    }
  });

  it('clears a matching mock while retaining sibling mocks and other route owners', async () => {
    await page.route('**/*', (route) =>
      route.request().url().endsWith('/unrelated')
        ? route.fulfill({ body: 'unrelated' })
        : route.fallback()
    );
    expect(await run(Op.MOCK, '**/first', { body: 'first' })).toMatchObject({ success: true });
    expect(await run(Op.MOCK, '**/second', { body: 'second' })).toMatchObject({ success: true });
    const snapshot = (): Promise<string[]> =>
      Promise.all(['/first', '/second', '/unrelated'].map((path) => request(page, path)));
    expect(await snapshot()).toEqual(['first', 'second', 'unrelated']);
    expect(await run(Op.CLEAR, '**/first')).toMatchObject({
      success: true,
      extracted_data: { network: { clearedRouteCount: 1 } },
    });
    expect(await snapshot()).toEqual(['real', 'second', 'unrelated']);
    expect(await run(Op.CLEAR, '**/*')).toMatchObject({ success: true });
    expect(await snapshot()).toEqual(['real', 'real', 'unrelated']);
  });

  it('keeps method mismatches in the routing chain and installs newest matching POST fixtures first', async () => {
    await page.route('**/api', (route) => route.fulfill({ body: 'get-owner' }));
    expect(
      await run(Op.MOCK, '**/*', { method: 'POST', statusCode: 503, body: 'fallback' })
    ).toMatchObject({ success: true });
    expect(await run(Op.MOCK, '**/api', { method: 'post', body: 'match' })).toMatchObject({
      success: true,
    });
    expect(await request(page, '/api')).toBe('get-owner');
    expect(await request(page, '/api', 'POST')).toBe('match');
    expect(await request(page, '/other', 'POST')).toBe('fallback');
    expect(await run(Op.CLEAR, '**/api', { method: 'POST' })).toMatchObject({ success: true });
    expect(await request(page, '/api', 'POST')).toBe('fallback');
  });

  it('preserves anonymous request intent when modifying a first-party request', async () => {
    await page.evaluate(() => {
      document.cookie = 'fixture=yes; Path=/';
    });
    expect(
      await run(Op.MODIFY_REQUEST, '**/echo', {
        method: 'POST',
        body: 'changed',
        headers: { 'X-Override': 'fixture' },
      })
    ).toMatchObject({ success: true });
    expect(await request(page, '/echo', 'POST')).toBe(
      JSON.stringify({ cookie: false, method: 'POST', override: 'fixture', body: 'changed' })
    );
  });

  it.each([Op.MODIFY_REQUEST, Op.MODIFY_RESPONSE])(
    'blocks redirects and cross-origin modifications for operation %i',
    async (operation) => {
      expect(await run(operation, '**/*', { method: 'POST', body: 'fixture' })).toMatchObject({
        success: true,
      });
      expect(await request(page, '/redirect', 'POST')).toBe('blocked');
      expect(await request(page, destination + '/target', 'POST')).toBe('blocked');
      expect(foreignHits).toBe(0);
    }
  );

  it('keeps the routed browser header owner attached through mock installation and clear', async () => {
    const scope = browserHeaderScope({
      header_origins: [origin],
      extra_headers: { 'X-Vrooli-Test-Mode': '1', 'X-Vrooli-Test-Lease-Id': 'fixture-lease' },
    });
    await installScopedHeaders(page.context(), scope, page);
    expect(
      await run(Op.MODIFY_REQUEST, '**/routed', { headers: { 'x-override': 'public' } })
    ).toMatchObject({ success: true });
    expect(await request(page, '/routed')).toBe('routed');
    expect(await request(page, destination + '/ordinary')).toBe('foreign');
    expect(await run(Op.CLEAR, '**/*')).toMatchObject({ success: true });
    expect(await request(page, '/routed')).toBe('routed');
    expect(await request(page, destination + '/ordinary')).toBe('foreign');
    expect({ routed, foreignHits, foreignLeases }).toEqual({
      routed: 2,
      foreignHits: 2,
      foreignLeases: 0,
    });
  });

  it('does not fulfill documents outside the admitted permission profile', async () => {
    const scoped = fixture(page, {
      spec: {
        ...spec,
        permission_profile: {
          effect: 'act',
          approval: 'none',
          control: true,
          url_allow: [origin + '/*'],
        },
      },
    });
    expect(await scoped(Op.MOCK, '**/*', { body: 'local only' })).toMatchObject({ success: true });
    await expect(page.goto(destination + '/landing', { timeout: 2000 })).rejects.toThrow();
    expect(foreignHits).toBe(0);
  });

  it.each([undefined, '', 'changed'])(
    'handles status and headers with response body %p',
    async (body) => {
      expect(
        await run(Op.MODIFY_RESPONSE, '**/encoded', {
          statusCode: 202,
          headers: { 'X-Patch': 'public' },
          body,
        })
      ).toMatchObject({ success: true });
      const evidence = await page.evaluate(async () => {
        const response = await fetch('/encoded');
        return {
          status: response.status,
          upstream: response.headers.get('x-upstream'),
          patch: response.headers.get('x-patch'),
          body: await response.text(),
        };
      });
      expect(evidence).toEqual({
        status: 202,
        upstream: '1',
        patch: 'public',
        body: body ?? 'original',
      });
    }
  );

  it('revokes a suspended response before clear and never sends a delayed mock to the real upstream', async () => {
    expect(await run(Op.MOCK, '**/delayed', { delayMs: 60000, body: 'late' })).toMatchObject({
      success: true,
    });
    const started = page.waitForRequest('**/delayed', { timeout: 1500 });
    const pending = request(page, '/delayed');
    await started;
    expect(await run(Op.CLEAR, '**/delayed')).toMatchObject({ success: true });
    expect(await pending).toBe('blocked');
    expect(await request(page, '/delayed')).toBe('real');
  });

  it('waits for a sent request before releasing its response interceptor', async () => {
    let serve!: () => void;
    const received = new Promise<void>((resolve) => {
      server.once('fixture:held', (send: () => void) => {
        serve = send;
        resolve();
      });
    });
    expect(await run(Op.MODIFY_RESPONSE, '**/held', { body: 'too late' })).toMatchObject({
      success: true,
    });
    const pending = request(page, '/held');
    await received;
    const cleared = run(Op.CLEAR, '**/held');
    serve();
    expect(await pending).toBe('blocked');
    expect(await cleared).toMatchObject({ success: true });
  });

  it('keeps request changes tied to the first-party origin at registration', async () => {
    expect(
      await run(Op.MODIFY_REQUEST, '**/bound', { headers: { 'X-Override': 'fixture' } })
    ).toMatchObject({ success: true });
    await page.goto(destination);
    const before = foreignHits;
    expect(await request(page, '/bound')).toBe('blocked');
    expect(foreignHits).toBe(before);
  });

  it('restores service worker routing after the last mock on a page', async () => {
    await page.evaluate(async () => {
      await navigator.serviceWorker.register('/worker.js');
      await navigator.serviceWorker.ready;
    });
    await page.waitForFunction(() => !!navigator.serviceWorker.controller, undefined, {
      timeout: 3000,
    });
    expect(await request(page, '/worker-owned')).toBe('worker');
    expect(await run(Op.MOCK, '**/worker-owned', { body: 'mock' })).toMatchObject({
      success: true,
    });
    expect(await request(page, '/worker-owned')).toBe('mock');
    expect(await run(Op.CLEAR, '**/worker-owned')).toMatchObject({ success: true });
    expect(await request(page, '/worker-owned')).toBe('worker');
  });

  it('settles canceled upstream requests before release', async () => {
    expect(await run(Op.MODIFY_RESPONSE, '**/abort', { body: 'replacement' })).toMatchObject({
      success: true,
    });
    const started = once(server, 'fixture:abort');
    const pending = page.evaluate(async () => {
      const abort = new AbortController();
      document.addEventListener('cancel-fixture', () => abort.abort(), { once: true });
      try {
        await fetch('/abort', { signal: abort.signal });
        return false;
      } catch {
        return true;
      }
    });
    await started;
    await page.evaluate(() => document.dispatchEvent(new Event('cancel-fixture')));
    expect(await pending).toBe(true);
    expect(await run(Op.CLEAR, '**/*')).toMatchObject({ success: true });
  }, 9000);

  it('scopes block rules to the selected page and removes all page-owned callbacks on clear', async () => {
    const other = await page.context().newPage();
    await other.goto(origin);
    const session = { spec };
    const a = fixture(page, session),
      b = fixture(other, session);
    expect(await a(Op.BLOCK, '**/payload')).toMatchObject({ success: true });
    expect(await request(page, '/payload')).toBe('blocked');
    expect(await request(other, '/payload')).toBe('real');
    expect(await b(Op.BLOCK, '**/payload')).toMatchObject({ success: true });
    expect(await request(other, '/payload')).toBe('blocked');
    expect(await a(Op.CLEAR, '**/payload')).toMatchObject({
      extracted_data: { network: { clearedRouteCount: 2 } },
    });
    expect(await request(page, '/payload')).toBe('real');
    expect(await request(other, '/payload')).toBe('real');
  });
});
