/** Function body intended for Playwright page.evaluate. Does not use host globals. */
export function startCollectionInstrumentation({ durationMs = 60_000, warmupMs = 2_000 } = {}) {
  if (globalThis.__collectionBench?.stop) globalThis.__collectionBench.stop();
  const startedAt = performance.now();
  const intervals = [];
  const heaps = [];
  let last = null;
  let raf = 0;
  let stopped = false;
  const initial = {
    href: location.href,
    userAgent: navigator.userAgent,
    width: visualViewport?.width ?? innerWidth,
    height: visualViewport?.height ?? innerHeight,
    layoutViewport: { width: innerWidth, height: innerHeight },
    visualViewport: visualViewport
      ? { width: visualViewport.width, height: visualViewport.height, scale: visualViewport.scale }
      : null,
    devicePixelRatio,
    visibilityState: document.visibilityState,
    reducedMotion: matchMedia('(prefers-reduced-motion: reduce)').matches,
  };
  const heap = () => {
    const value = performance.memory?.usedJSHeapSize;
    if (Number.isFinite(value)) heaps.push({ atMs: performance.now() - startedAt, usedBytes: value });
  };
  const onVisibility = () => { initial.visibilityChanges ??= []; initial.visibilityChanges.push({ atMs: performance.now() - startedAt, state: document.visibilityState }); };
  const onResize = () => {
    const next = {
      atMs: performance.now() - startedAt,
      width: visualViewport?.width ?? innerWidth,
      height: visualViewport?.height ?? innerHeight,
      layoutViewport: { width: innerWidth, height: innerHeight },
      visualViewport: visualViewport
        ? { width: visualViewport.width, height: visualViewport.height, scale: visualViewport.scale }
        : null,
      dpr: devicePixelRatio,
    };
    const changed = next.width !== initial.width || next.height !== initial.height ||
      next.layoutViewport.width !== initial.layoutViewport.width ||
      next.layoutViewport.height !== initial.layoutViewport.height ||
      next.dpr !== initial.devicePixelRatio ||
      next.visualViewport?.scale !== initial.visualViewport?.scale;
    if (changed) { initial.resizes ??= []; initial.resizes.push(next); }
  };
  document.addEventListener('visibilitychange', onVisibility);
  addEventListener('resize', onResize);
  function tick(now) {
    if (stopped) return;
    if (last !== null && now - startedAt >= warmupMs) intervals.push(now - last);
    last = now;
    if (now - startedAt >= durationMs) { stopped = true; return; }
    raf = requestAnimationFrame(tick);
  }
  heap();
  const heapTimer = setInterval(heap, 1_000);
  raf = requestAnimationFrame(tick);
  globalThis.__collectionBench = {
    async stop() {
      if (!stopped) { stopped = true; cancelAnimationFrame(raf); }
      clearInterval(heapTimer);
      document.removeEventListener('visibilitychange', onVisibility);
      removeEventListener('resize', onResize);
      heap();
      return { initial, intervals, heaps, actualDurationMs: performance.now() - startedAt };
    },
  };
  return { startedAt, initial };
}

export function stopCollectionInstrumentation() {
  return globalThis.__collectionBench?.stop?.() ?? null;
}
