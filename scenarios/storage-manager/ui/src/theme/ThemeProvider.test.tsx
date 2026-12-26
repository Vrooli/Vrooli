/**
 * ThemeProvider tests — verify the data-resolved-theme attribute toggles in response to
 * user choice and that the choice persists to localStorage. `system` is the
 * only branch that consults matchMedia; covered by stubbing matchMedia.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";

import { ThemeProvider, useTheme, type ThemeChoice } from "./ThemeProvider";

const STORAGE_KEY = "vrooli.theme";

const wrapper =
  (initialChoice?: ThemeChoice) =>
  ({ children }: { children: ReactNode }) =>
    <ThemeProvider initialChoice={initialChoice}>{children}</ThemeProvider>;

describe("ThemeProvider", () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.removeAttribute("data-resolved-theme");
    document.documentElement.removeAttribute("data-resolved-theme");
  });

  afterEach(() => {
    cleanup();
  });

  it("sets data-resolved-theme on the html element for an explicit light choice", () => {
    renderHook(() => useTheme(), { wrapper: wrapper("light") });
    expect(document.documentElement.getAttribute("data-resolved-theme")).toBe("light");
    expect(document.documentElement.dataset.resolvedTheme).toBe("light");
  });

  it("sets data-resolved-theme to dark when the user chooses dark", () => {
    const { result } = renderHook(() => useTheme(), { wrapper: wrapper("light") });
    act(() => result.current.setTheme("dark"));
    expect(document.documentElement.getAttribute("data-resolved-theme")).toBe("dark");
    expect(result.current.choice).toBe("dark");
    expect(result.current.resolved).toBe("dark");
    expect(document.documentElement.dataset.resolvedTheme).toBe("dark");
  });

  it("removes data-resolved-theme when the user chooses system", () => {
    // matchMedia in jsdom defaults to no-match; resolved should be "light".
    const { result } = renderHook(() => useTheme(), { wrapper: wrapper("light") });
    act(() => result.current.setTheme("system"));
    expect(document.documentElement.hasAttribute("data-resolved-theme")).toBe(false);
    expect(document.documentElement.dataset.resolvedTheme).toBe("light");
    expect(result.current.choice).toBe("system");
  });

  it("persists the choice to localStorage", () => {
    const { result } = renderHook(() => useTheme(), { wrapper: wrapper("light") });
    act(() => result.current.setTheme("dark"));
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe("dark");
  });

  it("resolves system to dark when prefers-color-scheme matches", () => {
    const matchMediaSpy = vi.spyOn(window, "matchMedia").mockImplementation((q) => ({
      matches: q === "(prefers-color-scheme: dark)",
      media: q,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));

    const { result } = renderHook(() => useTheme(), { wrapper: wrapper("system") });
    expect(result.current.resolved).toBe("dark");
    expect(document.documentElement.dataset.resolvedTheme).toBe("dark");

    matchMediaSpy.mockRestore();
  });

  it("updates system theme when the OS preference changes and removes its listener", () => {
    let listener: (()=>void)|undefined;
    const media={matches:false,media:"(prefers-color-scheme: dark)",onchange:null,
      addEventListener:vi.fn((_event:string, callback:()=>void)=>{listener=callback;}),
      removeEventListener:vi.fn(),addListener:vi.fn(),removeListener:vi.fn(),dispatchEvent:vi.fn()};
    const spy=vi.spyOn(window,"matchMedia").mockReturnValue(media as unknown as MediaQueryList);
    try {
      const {result,unmount}=renderHook(()=>useTheme(),{wrapper:wrapper("system")});
      expect(result.current.resolved).toBe("light");
      expect(listener).toBeDefined();
      act(()=>{media.matches=true;listener?.();});
      expect(result.current.resolved).toBe("dark");
      expect(document.documentElement.dataset.resolvedTheme).toBe("dark");
      act(()=>{media.matches=false;listener?.();});
      expect(result.current.resolved).toBe("light");
      unmount();
      expect(media.removeEventListener).toHaveBeenCalledWith("change",listener);
    } finally {spy.mockRestore();}
  });
});
