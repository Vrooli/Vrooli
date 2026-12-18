import type { Page } from 'playwright-core';

// If a Chromium raster read finishes during setViewportSize it can restore
// the old layout after Playwright has committed the new dimensions. Only
// resize needs exclusive access. Independent reads and live input stay free.
interface Viewport {
  reads: Set<Promise<unknown>>;
  resized: Promise<void>;
}

const states = new WeakMap<Page, Viewport>();
function viewport(page: Page): Viewport {
  let state = states.get(page);
  if (!state) {
    state = { reads: new Set(), resized: Promise.resolve() };
    states.set(page, state);
  }
  return state;
}

export async function withViewport<T>(page: Page, read: () => Promise<T>): Promise<T> {
  const state = viewport(page);
  const result = state.resized.then(read);
  state.reads.add(result);
  try {
    return await result;
  } finally {
    state.reads.delete(result);
  }
}

export function changeViewport(page: Page, apply: () => Promise<void>): Promise<void> {
  const state = viewport(page);
  // Snapshot outstanding readers. Later reads join this resize, so a busy
  // preview cannot starve it. Each caller receives its own operation error.
  const result = Promise.allSettled([state.resized, ...state.reads]).then(apply);
  state.resized = result.catch(() => undefined);
  return result;
}
