import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { useClip } from "./useClip";

describe("local video permission", () => {
  afterEach(cleanup);

  it("discards permission when private covers are enabled, even before a frame arrives", () => {
    const viewer = { canvas: { current: null }, cursor: { current: null }, contact: { current: undefined } };
    const { result, rerender } = renderHook(({ allowed }) => useClip(viewer, allowed, "one"), {
      initialProps: { allowed: true },
    });
    expect(result.current.requested).toBe(false);
    act(() => result.current.setOptIn(true));
    expect(result.current.requested).toBe(true);
    rerender({ allowed: false });
    expect(result.current.requested).toBe(false);
    expect(result.current.clip).toBeUndefined();
    rerender({ allowed: true });
    expect(result.current.requested).toBe(false);
    act(() => result.current.setOptIn(true));
    expect(result.current.requested).toBe(true);
  });

  it("withdraws capture permission on page hide", () => {
    const viewer = {
      canvas: { current: document.createElement("canvas") },
      cursor: { current: null },
      contact: { current: undefined },
    };
    const { result } = renderHook(() => useClip(viewer, true, "two"));
    act(() => result.current.setOptIn(true));
    expect(result.current.requested).toBe(true);
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });
    expect(result.current.requested).toBe(false);
    expect(result.current.clip).toBeUndefined();
  });
});
