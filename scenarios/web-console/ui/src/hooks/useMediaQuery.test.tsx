import { renderHook, act } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

describe("useMediaQuery", () => {
  it("tracks matchMedia changes and removes its listener", () => {
    let matches = false;
    let listener: (() => void) | undefined;
    const remove = vi.fn();
    vi.stubGlobal("matchMedia", vi.fn(() => ({
      get matches() { return matches; },
      addEventListener: (_: string, cb: () => void) => { listener = cb; },
      removeEventListener: remove,
    })));
    const { result, unmount } = renderHook(() => useMediaQuery("(min-width: 1px)"));
    expect(result.current).toBe(false);
    act(() => { matches = true; listener?.(); });
    expect(result.current).toBe(true);
    unmount();
    expect(remove).toHaveBeenCalled();
    vi.unstubAllGlobals();
  });
});
