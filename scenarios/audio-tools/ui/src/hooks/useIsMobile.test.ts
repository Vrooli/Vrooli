import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act, cleanup } from "@testing-library/react";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

type MockMql = {
  matches: boolean;
  addEventListener: ReturnType<typeof vi.fn>;
  removeEventListener: ReturnType<typeof vi.fn>;
};

let mql: MockMql;
let changeListener: (() => void) | null = null;

function setupMatchMedia(matches: boolean) {
  mql = {
    matches,
    addEventListener: vi.fn((_event: string, cb: () => void) => {
      changeListener = cb;
    }),
    removeEventListener: vi.fn(),
  };
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockReturnValue(mql),
  });
}

afterEach(() => {
  cleanup();
  changeListener = null;
});

describe("mobile media query", () => {
  describe("desktop viewport", () => {
    beforeEach(() => setupMatchMedia(false));

    it("returns false when matchMedia.matches is false", () => {
      const { result } = renderHook(() => useMediaQuery("(max-width: 767px)"));
      expect(result.current).toBe(false);
    });

    it("registers a change listener on mount", () => {
      renderHook(() => useMediaQuery("(max-width: 767px)"));
      expect(mql.addEventListener).toHaveBeenCalledWith("change", expect.any(Function));
    });

    it("removes the change listener on unmount", () => {
      const { unmount } = renderHook(() => useMediaQuery("(max-width: 767px)"));
      unmount();
      expect(mql.removeEventListener).toHaveBeenCalledWith("change", expect.any(Function));
    });

    it("switches to true when the MQL fires a change event", () => {
      const { result } = renderHook(() => useMediaQuery("(max-width: 767px)"));
      expect(result.current).toBe(false);
      act(() => {
        mql.matches = true;
        if (changeListener) changeListener();
      });
      expect(result.current).toBe(true);
    });
  });

  describe("mobile viewport", () => {
    beforeEach(() => setupMatchMedia(true));

    it("returns true when matchMedia.matches is true", () => {
      const { result } = renderHook(() => useMediaQuery("(max-width: 767px)"));
      expect(result.current).toBe(true);
    });

    it("switches to false when the MQL fires a change event", () => {
      const { result } = renderHook(() => useMediaQuery("(max-width: 767px)"));
      expect(result.current).toBe(true);
      act(() => {
        mql.matches = false;
        if (changeListener) changeListener();
      });
      expect(result.current).toBe(false);
    });
  });
});
