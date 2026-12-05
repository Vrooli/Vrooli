import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useViewportEnvironment } from "@vrooli/react-component-library/useViewportEnvironment/1";

class FakeVisualViewport extends EventTarget {
  width = 393;
  height = 793;
  offsetLeft = 0;
  offsetTop = 0;
  pageLeft = 0;
  pageTop = 0;
  scale = 1;
  onresize = null;
  onscroll = null;
}

// iOS 26 installed app: innerHeight stops short of the screen by the status-bar
// inset while 100lvh reports the whole screen. Which status-bar style the page
// asked for must not decide whether the app reaches the bottom of the screen.
describe("useViewportEnvironment 1.1.8 — the installed frame does not depend on the status-bar meta", () => {
  let safeTop: string;
  const realGetComputedStyle = window.getComputedStyle.bind(window);
  const realRect = HTMLElement.prototype.getBoundingClientRect;

  const setStatusBarStyle = (content: string | null) => {
    document.head.replaceChildren();
    if (content === null) return;
    const meta = document.createElement("meta");
    meta.name = "apple-mobile-web-app-status-bar-style";
    meta.content = content;
    document.head.append(meta);
  };

  beforeEach(() => {
    vi.useFakeTimers();
    safeTop = "59px";
    Object.defineProperty(navigator, "standalone", { configurable: true, value: true });
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 393 });
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 793 });
    Object.defineProperty(window, "visualViewport", { configurable: true, value: new FakeVisualViewport() });
    Object.defineProperty(window, "screen", { configurable: true, value: { width: 393, height: 852 } });
    vi.spyOn(window, "getComputedStyle").mockImplementation((element: Element) => (
      element instanceof HTMLElement && element.style.visibility === "hidden" && element.style.position === "fixed"
        ? ({ paddingTop: safeTop } as CSSStyleDeclaration)
        : realGetComputedStyle(element)
    ));
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      return this.style.height === "100lvh" ? ({ height: 852 } as DOMRect) : realRect.call(this);
    });
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => setTimeout(() => callback(performance.now()), 0) as unknown as number);
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => undefined);
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.restoreAllMocks();
    Object.defineProperty(navigator, "standalone", { configurable: true, value: false });
    document.head.replaceChildren();
    document.body.replaceChildren();
  });

  it.each(["default", "black-translucent", null])("adopts the full-screen frame under status-bar style %s", (style) => {
    setStatusBarStyle(style);
    const { result } = renderHook(() => useViewportEnvironment());
    act(() => { vi.advanceTimersByTime(3000); });
    expect(result.current.frameHeight).toBe(852);
  });

  it("keeps the layout height when the window already starts below the status bar", () => {
    setStatusBarStyle("default");
    safeTop = "0px";
    const { result } = renderHook(() => useViewportEnvironment());
    act(() => { vi.advanceTimersByTime(3000); });
    expect(result.current.frameHeight).toBe(793);
  });
});
