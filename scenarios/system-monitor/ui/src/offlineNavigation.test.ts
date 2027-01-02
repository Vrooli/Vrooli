import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import { expect, it, vi } from 'vitest';

it('limits offline recovery to Vega page navigation and preserves other origin data', async () => {
  const scope = 'https://example.test/apps/system-monitor/proxy/';
  const handlers = new Map<string, (event: object) => void>();
  const remove = vi.fn();
  const claim = vi.fn();
  runInNewContext(readFileSync('public/sw.js', 'utf8'), {
    self: {
      registration: { scope }, clients: { claim },
      addEventListener: (name: string, handler: (event: object) => void) => handlers.set(name, handler),
    },
    Response, caches: { delete: remove }, fetch: () => Promise.reject(new Error('offline')),
  });
  let activation: Promise<void> | undefined;
  handlers.get('activate')?.({ waitUntil: (p: Promise<void>) => { activation = p; } });
  await activation;
  expect(remove.mock.calls).toEqual([['system-monitor-shell-v1']]);
  expect(claim).toHaveBeenCalledOnce();
  function request(url: string, mode = 'navigate', method = 'GET') {
    let response: Promise<Response> | undefined;
    handlers.get('fetch')?.({ request: { method, mode, url }, respondWith: (p: Promise<Response>) => { response = p; } });
    return response;
  }
  for (const path of ['api/health', 'auth/hosted/account', 'rent-compute', 'assets/rive.wasm']) {
    expect(request(scope + path)).toBeUndefined();
  }
  expect(request('https://example.test/plan')).toBeUndefined();
  expect(request(scope + 'plan', 'cors')).toBeUndefined();
  expect(request(scope + 'plan', 'navigate', 'POST')).toBeUndefined();
  const page = await request(scope + 'metrics/memory?machine=private-host');
  expect(page?.status).toBe(503);
  expect(page?.headers.get('Cache-Control')).toBe('no-store');
  const html = await page?.text();
  expect(html).toContain('Try again');
  expect(html).not.toContain('private-host');
});
