import { waitForPaintReadinessInPage } from '../../../src/capture/paint';

describe('paint readiness', () => {
  const installPage = (fontsReady: Promise<unknown>) => {
    let now = 0;
    let frames = 0;
    let layoutShift: ((entryList: { getEntries: () => PerformanceEntry[] }) => void) | undefined;
    const originals = new Map<string, PropertyDescriptor | undefined>();
    const replace = (key: string, value: unknown) => {
      originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
      Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    };
    class MutationObserverMock {
      observe() {}
      disconnect() {}
    }
    class PerformanceObserverMock {
      constructor(callback: (entryList: { getEntries: () => PerformanceEntry[] }) => void) {
        layoutShift = callback;
      }
      observe() {}
      disconnect() {}
    }
    const raf = (callback: FrameRequestCallback) => {
      frames++;
      now += 50;
      queueMicrotask(() => callback(now));
      return frames;
    };
    const clock = { now: () => now };
    const windowMock = {
      setTimeout: globalThis.setTimeout.bind(globalThis),
      clearTimeout: globalThis.clearTimeout.bind(globalThis),
    };
    replace('document', {
      body: { innerText: 'ready', querySelectorAll: () => [] },
      documentElement: {},
      fonts: { ready: fontsReady },
    });
    replace('window', windowMock);
    replace('requestAnimationFrame', raf);
    replace('MutationObserver', MutationObserverMock);
    replace('PerformanceObserver', PerformanceObserverMock);
    const originalPerformance = Object.getOwnPropertyDescriptor(globalThis, 'performance');
    Object.defineProperty(globalThis, 'performance', { configurable: true, value: clock });

    return {
      emitLayoutShift(at: number) {
        now = at;
        layoutShift?.({
          getEntries: () => [{ hadRecentInput: false } as unknown as PerformanceEntry],
        });
      },
      restore() {
        Object.defineProperty(globalThis, 'performance', originalPerformance!);
        for (const [key, descriptor] of originals) {
          if (descriptor) Object.defineProperty(globalThis, key, descriptor);
          else Reflect.deleteProperty(globalThis, key);
        }
      },
    };
  };

  it('waits for font-driven layout shifts to settle before reporting stable pixels', async () => {
    let resolveFonts!: () => void;
    const fontsReady = new Promise<void>((resolve) => {
      resolveFonts = resolve;
    });
    const page = installPage(fontsReady);
    try {
      setTimeout(() => {
        page.emitLayoutShift(100);
        resolveFonts();
      }, 0);
      const readiness = await waitForPaintReadinessInPage({ timeoutMs: 1_000, quietMs: 200 });
      expect(readiness.content).toBe(true);
      expect(readiness.settled).toBe(true);
      expect(readiness.waitedMs).toBeGreaterThanOrEqual(400);
    } finally {
      page.restore();
    }
  });

  it('fails closed when content first appears after the paint deadline', async () => {
    let visible = false;
    const page = installPage(Promise.resolve());
    const body = (globalThis.document as unknown as { body: { innerText: string } }).body;
    Object.defineProperty(body, 'innerText', {
      configurable: true,
      get: () => (visible ? 'ready' : ''),
    });
    const start = setTimeout(() => {
      visible = true;
    }, 0);
    try {
      const readiness = await waitForPaintReadinessInPage({ timeoutMs: 50, quietMs: 200 });
      expect(readiness.content).toBe(false);
      expect(readiness.settled).toBe(false);
    } finally {
      clearTimeout(start);
      page.restore();
    }
  });
});
