import { createServer, type Server, type IncomingMessage } from 'node:http';
import { ensureNavigationScopeForPage } from '../../src/session/navigation-scope';
import { buildContext } from '../../src/session/context-builder';
import { createTestConfig } from '../helpers/test-config';
import { withBrowser } from './support/browser-fixture';

async function serve(server: Server): Promise<string> {
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('missing test origin');
  return 'http://127.0.0.1:' + address.port;
}

async function close(server: Server): Promise<void> {
  server.closeAllConnections();
  await new Promise<void>((resolve) => server.close(() => resolve()));
}

type Receipt = { path: string; mode: boolean; lease: boolean; custom: boolean; marker: boolean };
function receipt(req: IncomingMessage): Receipt {
  const url = new URL(req.url ?? '/', 'http://fixture.invalid');
  return {
    path: url.pathname,
    mode: req.headers['x-vrooli-test-mode'] === '1',
    lease: req.headers['x-vrooli-test-lease-id'] === 'local-lease',
    custom: req.headers.authorization === 'fixture-only',
    marker:
      url.searchParams.has('__vrooli_test_mode') || url.searchParams.has('__vrooli_test_lease_id'),
  };
}

it('binds custom headers and socket markers to the exact origin and the initiating frame across redirect hops', async () => {
  const local: Receipt[] = [];
  const foreign: Receipt[] = [];
  let app = '';
  let other = '';
  const sink = createServer((req, res) => {
    foreign.push(receipt(req));
    res.setHeader('Access-Control-Allow-Origin', '*');
    res.setHeader('Content-Type', 'text/html');
    res.end('<p>foreign frame</p>');
  });
  const source = createServer((req, res) => {
    local.push(receipt(req));
    res.setHeader('Access-Control-Allow-Origin', '*');
    if (req.url === '/redirect') res.writeHead(302, { Location: other + '/hop' });
    else if (req.url === '/inside') res.writeHead(302, { Location: app + '/last' });
    else res.setHeader('Content-Type', 'text/html');
    res.end('<p>leased page</p>');
  });
  for (const [server, log] of [
    [sink, foreign],
    [source, local],
  ] as const) {
    server.on('upgrade', (req, socket) => {
      log.push(receipt(req));
      socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n');
    });
  }
  try {
    app = await serve(source);
    other = await serve(sink);
    await withBrowser({ headless: true }, async (browser) => {
      const { context } = await buildContext(
        browser,
        {
          execution_id: 'scoped-origin-test',
          workflow_id: 'scoped-header-fixture',
          base_url: app,
          viewport: { width: 800, height: 600 },
          reuse_mode: 'fresh',
          required_capabilities: {},
          browser_profile: {
            extra_headers: {
              'X-Vrooli-Test-Mode': '1',
              'X-Vrooli-Test-Lease-ID': 'local-lease',
              Authorization: 'fixture-only',
            },
            header_origins: [app],
          },
        },
        createTestConfig()
      );
      try {
        const page = await context.newPage();
        await ensureNavigationScopeForPage(page);
        page.setDefaultNavigationTimeout(4000);
        await page.goto(app + '/');
        await page.evaluate(async (destination) => {
          await fetch('/inside');
          await fetch('/redirect');
          await fetch(destination + '/resource');
          const frame = document.createElement('iframe');
          const loaded = new Promise((resolve) => {
            frame.onload = resolve;
          });
          frame.src = destination + '/frame';
          document.body.appendChild(frame);
          await loaded;
        }, other);
        const child = page.frames().find((frame) => frame.url() === other + '/frame');
        if (!child) throw new Error('missing foreign frame');
        const socket = async (url: string): Promise<void> => {
          await new Promise<void>((resolve) => {
            setTimeout(resolve, 2000);
            const ws = new WebSocket(url.replace(/^http/, 'ws'));
            ws.onclose = () => resolve();
          });
        };
        await page.evaluate(socket, app + '/own-socket');
        await page.evaluate(socket, other + '/foreign-socket');
        await child.evaluate(socket, other + '/child-socket');
        await child.evaluate(async (target) => {
          await fetch('/child-resource');
          await fetch(target + '/foreign-to-bound').catch(() => undefined);
        }, app);
        await page.goto(app + '/redirect');
        expect(page.url()).toBe(other + '/hop');
        await page.evaluate(socket, other + '/after-redirect');
      } finally {
        await context.close();
      }
    });
    for (const path of ['/', '/inside', '/last', '/redirect']) {
      expect(local).toContainEqual({ path, mode: true, lease: true, custom: true, marker: false });
    }
    expect(local.some((item) => item.path === '/own-socket' && item.marker)).toBe(true);
    expect(local.some((item) => item.path === '/foreign-to-bound')).toBe(false);
    expect(foreign.map((item) => item.path)).toEqual(
      expect.arrayContaining([
        '/hop',
        '/resource',
        '/frame',
        '/foreign-socket',
        '/child-socket',
        '/child-resource',
        '/after-redirect',
      ])
    );
    expect(foreign.filter((item) => item.mode || item.lease || item.custom || item.marker)).toEqual(
      []
    );
  } finally {
    await Promise.all([close(source), close(sink)]);
  }
}, 30000);
