import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const run = promisify(execFile);
const driver = fileURLToPath(new URL('../../', import.meta.url));

async function listen(t, handler, escapes) {
  const server = http.createServer(handler);
  server.on('upgrade', (_req, socket) => {
    escapes.push('socket');
    socket.destroy();
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  return 'http://127.0.0.1:' + server.address().port;
}

test('both inventory tools require the verified runtime and keep synthetic requests inside the fixture', {
  skip: process.env.DEVICE_CONTROL_TEST_CAPTURE !== '1' && 'see docs/local-capture.md',
}, async t => {
  const home = await mkdtemp(path.join(tmpdir(), 'inventory-fixture-'));
  t.after(() => rm(home, { recursive: true, force: true }));
  const calls = [];
  const escapes = [];
  const second = await listen(t, (_req, res) => {
    escapes.push('http');
    res.end();
  }, escapes);
  const origin = await listen(t, (req, res) => {
    calls.push(req.url);
    switch (req.url) {
      case '/preview':
        res.setHeader('Content-Type', 'text/html');
        return res.end(`<!doctype html><html lang="en"><title>Inventory</title>
          <meta name="viewport" content="width=device-width">
          <main><h1>Overview</h1><button>Details</button><img src="/hop" alt=""></main>
          <script src="/app.js"></script></html>`);
      case '/app.js':
        res.setHeader('Content-Type', 'application/javascript');
        return res.end(`fetch('/api/v1/sessions'); new WebSocket('${second.replace('http', 'ws')}/socket'); fetch('${second}/external');`);
      case '/hop':
        res.writeHead(302, { Location: second + '/redirect' });
        return res.end();
      default:
        res.writeHead(500);
        res.end();
    }
  }, escapes);
  const manifest = path.join(home, 'states.json');
  await writeFile(manifest, JSON.stringify({ states: [{ id: 'overview', actions: [] }] }));
  const { stdout: cache } = await run('go', ['env', 'GOCACHE'], { cwd: driver });
  async function invoke(script, args, extra = {}) {
    const env = {
      ...process.env, GOCACHE: cache.trim(), BROWSER_EXECUTABLE_PATH: '/invalid',
      CHROME_DEVEL_SANDBOX: '/invalid', PLAYWRIGHT_BROWSERS_PATH: '/invalid', ...extra,
    };
    const { stdout } = await run(process.execPath, ['scripts/' + script + '.mjs', ...args], {
      cwd: driver, env, timeout: 45000,
    });
    return JSON.parse(stdout);
  }
  const opts = ['--scenario', 'web-console', '--build', 'fixture', '--revision', 'fixture', '--synthetic-profile', 'web-console', '--viewport', '1280x800'];
  const args = [origin + '/preview', path.join(home, 'surface'), ...opts, '--manifest', manifest];
  const crawl = ['crawl', origin + '/preview', path.join(home, 'inventory'), ...opts, '--max-routes', '1'];
  await assert.rejects(
    () => invoke('feature-inventory', crawl, { XDG_CACHE_HOME: path.join(home, 'absent') }),
    error => /verified Device Control runtime/.test(error.stderr),
  );
  await assert.rejects(
    () => invoke('served-surface-capture', args, { XDG_CACHE_HOME: path.join(home, 'absent') }),
    error => /verified Device Control runtime/.test(error.stderr),
  );
  assert.deepEqual([calls, escapes], [[], []]);

  const screen = await invoke('served-surface-capture', args);
  const inventory = await invoke('feature-inventory', crawl);
  assert.equal(screen.states, 1);
  assert.ok(inventory.features >= 2);
  assert.deepEqual(escapes, []);
  assert.deepEqual(calls.sort(), ['/app.js', '/app.js', '/hop', '/hop', '/preview', '/preview']);
  const receipt = JSON.parse(await readFile(path.join(home, 'surface/capture.json'), 'utf8'));
  const evidence = JSON.parse(await readFile(path.join(home, 'inventory/inventory.json'), 'utf8'));
  assert.equal(receipt.viewport, '1280x800');
  assert.equal(evidence.identity.viewport, receipt.viewport);
  const route = evidence.features.find(feature => feature.screenshot?.startsWith('evidence/route-'));
  for (const file of ['surface/overview.png', 'inventory/' + route.screenshot]) {
    const png = await readFile(path.join(home, file));
    assert.deepEqual([png.readUInt32BE(16), png.readUInt32BE(20)], [1280, 800]);
  }
  assert.equal(receipt.schema, 'bas-served-surface-capture/v1');
  assert.equal(evidence.schema, 'bas-feature-inventory/v1');
  assert.ok(receipt.synthetic_requests.some(row => row.pathname === '/api/v1/sessions' && row.outcome === 'synthetic'));
  assert.ok(receipt.synthetic_requests.some(row => row.pathname === '/hop' && row.outcome === 'blocked'));
});
