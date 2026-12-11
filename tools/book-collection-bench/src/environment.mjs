export async function readPageEnvironment(page, details = {}) {
  const [runtime, browser] = await Promise.all([
    page.evaluate(() => ({
      userAgent: navigator.userAgent,
      // The visual viewport is the region actually visible to the user. Keep
      // the layout viewport alongside it: mobile pages can have a wider
      // layout viewport when their content causes horizontal overflow.
      viewport: visualViewport
        ? { width: visualViewport.width, height: visualViewport.height }
        : { width: innerWidth, height: innerHeight },
      layoutViewport: { width: innerWidth, height: innerHeight },
      visualViewport: visualViewport
        ? { width: visualViewport.width, height: visualViewport.height, scale: visualViewport.scale }
        : null,
      screen: { width: screen.width, height: screen.height },
      deviceScaleFactor: devicePixelRatio,
      touchPoints: navigator.maxTouchPoints ?? 0,
      reducedMotion: matchMedia('(prefers-reduced-motion: reduce)').matches,
      language: navigator.language,
      visibilityState: document.visibilityState,
    })),
    (async () => {
      const instance = page.context?.().browser?.();
      return instance ? { name: instance.browserType().name(), version: instance.version() } : { name: 'unknown', version: 'unknown' };
    })(),
  ]);
  return {
    ...details,
    browser,
    userAgent: runtime.userAgent,
    viewport: runtime.viewport,
    layoutViewport: runtime.layoutViewport,
    visualViewport: runtime.visualViewport,
    screen: runtime.screen,
    deviceScaleFactor: runtime.deviceScaleFactor,
    touchPoints: runtime.touchPoints,
    reducedMotion: runtime.reducedMotion,
    language: runtime.language,
    visibilityStateBeforeSample: runtime.visibilityState,
  };
}
