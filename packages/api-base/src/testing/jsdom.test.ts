import { afterEach, describe, expect, it, vi } from "vitest";
import { JSDOM } from "jsdom";
import { installJsdomTestEnvironment } from "./jsdom.js";

const saved = {
  matchMedia: Object.getOwnPropertyDescriptor(window, "matchMedia"),
  scrollTo: Object.getOwnPropertyDescriptor(window, "scrollTo"),
  scrollIntoView: Object.getOwnPropertyDescriptor(Element.prototype, "scrollIntoView"),
  resizeObserver: Object.getOwnPropertyDescriptor(globalThis, "ResizeObserver"),
};

function restore(target: object, key: PropertyKey, descriptor?: PropertyDescriptor): void {
  if (descriptor) Object.defineProperty(target, key, descriptor);
  else Reflect.deleteProperty(target, key);
}

afterEach(() => {
  restore(window, "matchMedia", saved.matchMedia);
  restore(window, "scrollTo", saved.scrollTo);
  restore(Element.prototype, "scrollIntoView", saved.scrollIntoView);
  restore(globalThis, "ResizeObserver", saved.resizeObserver);
});

describe("installJsdomTestEnvironment", () => {
  it("installs neutral matchMedia when missing", () => {
    Reflect.deleteProperty(window, "matchMedia");
    installJsdomTestEnvironment();

    const query = window.matchMedia("(min-width: 1px)");
    expect(query.matches).toBe(false);
    expect(query.media).toBe("(min-width: 1px)");
    expect(query.onchange).toBeNull();
    expect(query.dispatchEvent(new Event("change"))).toBe(false);
    expect(() => query.addListener(null)).not.toThrow();
    expect(() => query.removeListener(null)).not.toThrow();
  });

  it("installs missing scrolling seams and replaces jsdom's actual noisy scrollTo stub", () => {
    Reflect.deleteProperty(Element.prototype, "scrollIntoView");
    const jsdomWindow = new JSDOM("").window;
    const jsdomScrollTo = jsdomWindow.scrollTo;
    expect(String(jsdomScrollTo)).toMatch(/notImplemented(?:Method)?\(/);
    Object.defineProperty(window, "scrollTo", { configurable: true, value: jsdomScrollTo });

    installJsdomTestEnvironment();
    expect(() => window.scrollTo(0, 0)).not.toThrow();
    expect(() => document.createElement("div").scrollIntoView()).not.toThrow();
    expect(String(window.scrollTo)).not.toMatch(/notImplemented(?:Method)?\(/);
    jsdomWindow.close();
  });

  it("replaces Vitest's native-looking jsdom WindowProxy scrollTo default", () => {
    restore(window, "scrollTo", saved.scrollTo);
    expect(navigator.userAgent).toMatch(/jsdom/i);
    expect(String(window.scrollTo)).toContain("[native code]");

    installJsdomTestEnvironment();

    expect(String(window.scrollTo)).not.toContain("[native code]");
    expect(() => window.scrollTo(0, 0)).not.toThrow();
  });

  it("installs a no-op ResizeObserver only when missing", () => {
    Reflect.deleteProperty(globalThis, "ResizeObserver");
    installJsdomTestEnvironment();

    const observer = new ResizeObserver(() => {});
    expect(() => observer.observe(document.createElement("div"))).not.toThrow();
    expect(() => observer.unobserve(document.createElement("div"))).not.toThrow();
    expect(() => observer.disconnect()).not.toThrow();
  });

  it("preserves existing consumer mocks and browser implementations", () => {
    const implementations = {
      matchMedia: vi.fn(),
      scrollTo: vi.fn(),
      scrollIntoView: vi.fn(),
      resizeObserver: class {},
    };
    Object.defineProperty(window, "matchMedia", { configurable: true, value: implementations.matchMedia });
    Object.defineProperty(window, "scrollTo", { configurable: true, value: implementations.scrollTo });
    Object.defineProperty(Element.prototype, "scrollIntoView", { configurable: true, value: implementations.scrollIntoView });
    Object.defineProperty(globalThis, "ResizeObserver", { configurable: true, value: implementations.resizeObserver });

    installJsdomTestEnvironment();

    expect(window.matchMedia).toBe(implementations.matchMedia);
    expect(window.scrollTo).toBe(implementations.scrollTo);
    expect(Element.prototype.scrollIntoView).toBe(implementations.scrollIntoView);
    expect(globalThis.ResizeObserver).toBe(implementations.resizeObserver);
  });
});
