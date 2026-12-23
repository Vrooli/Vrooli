import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { runInNewContext } from 'node:vm';
import { describe, expect, it, vi } from 'vitest';

const serviceWorkerSource = readFileSync(resolve(process.cwd(), 'public/frame/sw.js'), 'utf8');

type WorkerEvent = {
  request?: { method: string; url: string };
  respondWith?: (response: Promise<unknown>) => void;
  waitUntil?: (promise: Promise<unknown>) => void;
};

function loadServiceWorker() {
  const listeners: Record<string, (event: WorkerEvent) => void> = {};
  const cachedShell = { shell: true };
  const cache = {
    addAll: vi.fn(() => Promise.resolve(undefined)),
    match: vi.fn(() => Promise.resolve(cachedShell)),
  };
  const caches = {
    open: vi.fn(() => Promise.resolve(cache)),
    keys: vi.fn(() => Promise.resolve(['vrooli-frame-shell-v1', 'vrooli-frame-shell-v2', 'unrelated-cache'])),
    delete: vi.fn(() => Promise.resolve(true)),
  };
  const fetch = vi.fn(() => Promise.resolve({ ok: true, network: true }));
  const self = {
    location: { href: 'https://portal.test/frame/sw.js', origin: 'https://portal.test' },
    addEventListener: (name: string, listener: (event: WorkerEvent) => void) => { listeners[name] = listener; },
    skipWaiting: vi.fn(),
    clients: { claim: vi.fn(() => Promise.resolve(undefined)) },
  };
  runInNewContext(serviceWorkerSource, { self, caches, fetch, URL, Set, Promise });
  return { listeners, cache, caches, fetch };
}

describe('frame service worker cache boundary', () => {
  it('serves only the versioned static shell from cache, ignoring URL query values', async () => {
    const { listeners, cache, fetch } = loadServiceWorker();
    let responsePromise: Promise<unknown> | undefined;
    listeners.fetch?.({
      request: { method: 'GET', url: 'https://portal.test/frame/frame.mjs?token=private' },
      respondWith: (promise: Promise<unknown>) => { responsePromise = promise; },
    });

    expect(await responsePromise).toEqual({ shell: true });
    expect(cache.match).toHaveBeenCalledWith(
      { method: 'GET', url: 'https://portal.test/frame/frame.mjs?token=private' },
      { ignoreSearch: true },
    );
    expect(fetch).not.toHaveBeenCalled();
  });

  it('leaves dynamic, cross-origin and non-GET requests out of Cache Storage', () => {
    const { listeners, cache } = loadServiceWorker();
    const respondWith = vi.fn();
    for (const request of [
      { method: 'GET', url: 'https://portal.test/frame/private-album?token=secret' },
      { method: 'GET', url: 'https://other.test/frame/frame.mjs' },
      { method: 'POST', url: 'https://portal.test/frame/frame.mjs' },
    ]) {
      listeners.fetch?.({ request, respondWith });
    }

    expect(respondWith).not.toHaveBeenCalled();
    expect(cache.match).not.toHaveBeenCalled();
  });

  it('retires the older cache that could contain dynamic frame responses', async () => {
    const { listeners, caches } = loadServiceWorker();
    let activation: Promise<unknown> | undefined;
    listeners.activate?.({ waitUntil: (promise: Promise<unknown>) => { activation = promise; } });
    await activation;

    expect(caches.delete).toHaveBeenCalledTimes(1);
    expect(caches.delete).toHaveBeenCalledWith('vrooli-frame-shell-v1');
  });
});
