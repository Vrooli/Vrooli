// @vitest-environment node
import { readFile } from 'node:fs/promises';
import { afterEach, expect, it, vi } from 'vitest';
import { loadSignal } from './signal';

const loader = vi.hoisted(() => ({
  setWasmUrl: vi.fn(), setWasmFallbackUrl: vi.fn(), setWasmThreadsUrl: vi.fn(),
  setScriptFetch: vi.fn(), setWasmBinary: vi.fn(), awaitInstance: vi.fn(),
}));
vi.mock('@rive-app/canvas', () => ({ RuntimeLoader: loader }));
afterEach(() => vi.unstubAllGlobals());

it('rejects damaged exports before startup, then retries with the actual pinned assets only once', async () => {
  const art = await readFile('src/features/monitoring/motion/signal.riv');
  const wasm = await readFile('node_modules/@rive-app/canvas/rive.wasm');
  const fetch = vi.fn((url: string) => Promise.resolve(new Response(new Uint8Array(url.endsWith('.wasm') ? wasm : art))));
  vi.stubGlobal('fetch', fetch);
  fetch.mockResolvedValueOnce(new Response(new Uint8Array(wasm))).mockResolvedValueOnce(new Response(new Uint8Array(art.length)));
  await expect(loadSignal()).rejects.toThrow('Unknown motion revision');
  expect(loader.awaitInstance).not.toHaveBeenCalled();
  loader.awaitInstance.mockRejectedValueOnce(new Error('WASM unavailable'));
  await expect(loadSignal()).rejects.toThrow('WASM unavailable');
  const [first, second] = await Promise.all([loadSignal(), loadSignal()]);
  expect(first).toBe(second);
  expect(Buffer.from(first).equals(art)).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(6);
  expect(loader.awaitInstance).toHaveBeenCalledTimes(2);
  expect(loader.setWasmFallbackUrl).toHaveBeenCalledWith(null);
  expect(loader.setWasmThreadsUrl).toHaveBeenCalledWith(null);
  expect(loader.setScriptFetch).toHaveBeenCalledWith(false);
  expect(fetch).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({ mode: 'same-origin', redirect: 'error' }));
});
