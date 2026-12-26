/** Install the browser APIs that jsdom omits or implements as noisy stubs. */
export function installJsdomTestEnvironment(): void {
  if (typeof window === "undefined") return;

  if (typeof window.matchMedia !== "function") {
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      writable: true,
      value: (media: string): MediaQueryList => ({
        matches: false,
        media,
        onchange: null,
        addListener: () => undefined,
        removeListener: () => undefined,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        dispatchEvent: () => false,
      }),
    });
  }

  // Replace only jsdom's known not-implemented stub. Consumer mocks and other
  // existing implementations stay intact, including vi.fn() setup overrides.
  if (typeof window.scrollTo !== "function" || isJsdomNotImplementedStub(window.scrollTo)) {
    Object.defineProperty(window, "scrollTo", {
      configurable: true,
      writable: true,
      value: () => undefined,
    });
  }

  if (
    typeof Element !== "undefined" &&
    (typeof Element.prototype.scrollIntoView !== "function" ||
      isJsdomNotImplementedStub(Element.prototype.scrollIntoView))
  ) {
    Object.defineProperty(Element.prototype, "scrollIntoView", {
      configurable: true,
      writable: true,
      value: () => undefined,
    });
  }

  if (typeof globalThis.ResizeObserver === "undefined") {
    class TestResizeObserver implements ResizeObserver {
      observe(_target: Element, _options?: ResizeObserverOptions): void {}
      unobserve(_target: Element): void {}
      disconnect(): void {}
    }
    Object.defineProperty(globalThis, "ResizeObserver", {
      configurable: true,
      writable: true,
      value: TestResizeObserver,
    });
  }
}

function isJsdomNotImplementedStub(value: unknown): boolean {
  if (typeof value !== "function") return false;
  // Consumer vi.fn() mocks are functions too; preserve them even if a runner
  // gives them a native-looking wrapper.
  if ("mock" in value) return false;

  const source = Function.prototype.toString.call(value);
  // jsdom 25 uses notImplemented(...); newer releases use notImplementedMethod(...).
  if (source.includes("notImplemented(") || source.includes("notImplementedMethod(")) return true;

  // Vitest's jsdom WindowProxy hides its accessor-backed stub behind a native-
  // looking wrapper. Limit this fallback to that runtime and wrapper shape.
  return typeof navigator !== "undefined" &&
    /jsdom/i.test(navigator.userAgent) &&
    source.includes("[native code]");
}
