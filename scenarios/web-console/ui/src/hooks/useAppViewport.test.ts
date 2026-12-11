import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const viewportState = vi.hoisted(() => ({
  current: {
    layoutWidth: 390,
    layoutHeight: 844,
    frameHeight: undefined as number | undefined,
    visibleWidth: 390,
    visibleHeight: 760,
    offsetLeft: 0,
    offsetTop: 0,
    scale: 1,
    keyboardInset: 0,
    keyboardVisible: false,
    reachesScreenBottom: true,
  },
}));

vi.mock("@vrooli/react-component-library/useViewportEnvironment/1", () => ({
  useViewportEnvironment: () => viewportState.current,
}));

import { useAppViewport } from "./useAppViewport";

const cssVar = (name: string) => document.documentElement.style.getPropertyValue(name) || undefined;

describe("useAppViewport", () => {
  beforeEach(() => {
    viewportState.current = {
      layoutWidth: 390,
      layoutHeight: 844,
      frameHeight: undefined,
      visibleWidth: 390,
      visibleHeight: 760,
      offsetLeft: 0,
      offsetTop: 0,
      scale: 1,
      keyboardInset: 0,
      keyboardVisible: false,
      reachesScreenBottom: true,
    };
  });

  afterEach(() => {
    document.documentElement.removeAttribute("style");
    vi.restoreAllMocks();
  });

  it("projects the snapshot into only the shell's variables; the library owns its own", () => {
    renderHook(() => { useAppViewport(); });
    expect(cssVar("--wc-app-height")).toBe("844px");
    expect(cssVar("--wc-safe-bottom")).toBe("env(safe-area-inset-bottom)");
    // The library owns the overlays' inset; the shell publishes only its own.
    expect(cssVar("--rcl-safe-bottom")).toBeUndefined();
    expect(cssVar("--rcl-viewport-height")).toBeUndefined();
    expect(cssVar("--rcl-keyboard-inset")).toBeUndefined();
  });

  it("projects established keyboard state and notifies followers once per transition", () => {
    const onKeyboardChange = vi.fn();
    const { rerender } = renderHook(() => { useAppViewport({ onKeyboardChange }); });
    expect(onKeyboardChange).toHaveBeenLastCalledWith(false);

    viewportState.current = { ...viewportState.current, visibleHeight: 520, keyboardInset: 324, keyboardVisible: true, reachesScreenBottom: false };
    rerender();
    expect(cssVar("--wc-app-height")).toBe("520px");
    expect(cssVar("--wc-safe-bottom")).toBe("0px");
    expect(onKeyboardChange).toHaveBeenLastCalledWith(true);
    expect(onKeyboardChange).toHaveBeenCalledTimes(2);

    rerender();
    expect(onKeyboardChange).toHaveBeenCalledTimes(2);
  });

  it("restores the layout height when visual viewport remains shrunken after dismissal", () => {
    viewportState.current = {
      ...viewportState.current,
      visibleHeight: 520,
      keyboardInset: 0,
      keyboardVisible: false,
    };
    renderHook(() => { useAppViewport(); });
    expect(cssVar("--wc-app-height")).toBe("844px");
  });

  it("uses the measured installed-app frame and restores it after keyboard dismissal", () => {
    viewportState.current = {
      ...viewportState.current,
      layoutHeight: 793,
      frameHeight: 852,
      visibleHeight: 793,
    };
    const { rerender } = renderHook(() => { useAppViewport(); });
    expect(cssVar("--wc-app-height")).toBe("852px");

    viewportState.current = {
      ...viewportState.current,
      visibleHeight: 500,
      keyboardInset: 293,
      keyboardVisible: true,
      reachesScreenBottom: false,
    };
    rerender();
    expect(cssVar("--wc-app-height")).toBe("500px");
    expect(cssVar("--wc-safe-bottom")).toBe("0px");

    viewportState.current = {
      ...viewportState.current,
      keyboardInset: 0,
      keyboardVisible: false,
      reachesScreenBottom: true,
    };
    rerender();
    expect(cssVar("--wc-app-height")).toBe("852px");
    expect(cssVar("--wc-safe-bottom")).toBe("env(safe-area-inset-bottom)");
  });

  it("reserves no bottom inset in the shell when the library says the app stops short of the screen's bottom", () => {
    viewportState.current = { ...viewportState.current, visibleHeight: 793, reachesScreenBottom: false };
    renderHook(() => { useAppViewport(); });
    expect(cssVar("--wc-safe-bottom")).toBe("0px");
  });

  it("does not scroll for ordinary resize snapshots", () => {
    const scrollTo = vi.spyOn(window, "scrollTo").mockImplementation(() => undefined);
    const { rerender } = renderHook(() => { useAppViewport(); });
    viewportState.current = { ...viewportState.current, visibleHeight: 680 };
    rerender();
    expect(scrollTo).not.toHaveBeenCalled();
  });

  it("corrects a demonstrated visual viewport offset", () => {
    const scrollTo = vi.spyOn(window, "scrollTo").mockImplementation(() => undefined);
    viewportState.current = { ...viewportState.current, offsetTop: 24 };
    renderHook(() => { useAppViewport(); });
    expect(scrollTo).toHaveBeenCalledOnce();
    expect(scrollTo).toHaveBeenCalledWith(0, 0);
  });

  it("preserves the visual viewport position while pinch zoomed", () => {
    const scrollTo = vi.spyOn(window, "scrollTo").mockImplementation(() => undefined);
    viewportState.current = { ...viewportState.current, scale: 2, offsetLeft: 36, offsetTop: 24 };
    renderHook(() => { useAppViewport(); });
    expect(scrollTo).not.toHaveBeenCalled();
  });

  it("removes its application variables on unmount", () => {
    const { unmount } = renderHook(() => { useAppViewport(); });
    unmount();
    expect(cssVar("--wc-app-height")).toBeUndefined();
    expect(cssVar("--wc-safe-bottom")).toBeUndefined();
  });
});
