import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Profile } from "./controller";
import { useVirtualController } from "./useVirtualController";

const analog: Profile = {
  simultaneous_buttons: true,
  axes: [
    { name: "left-x", minimum: -1, maximum: 1 },
    { name: "left-y", minimum: -1, maximum: 1 },
    { name: "right-x", minimum: -1, maximum: 1 },
    { name: "right-y", minimum: -1, maximum: 1 },
  ],
};

function pointer(clientX: number, clientY: number, pointerId = 7) {
  return {
    pointerId,
    button: 0,
    clientX,
    clientY,
    preventDefault: vi.fn(),
    currentTarget: {
      getBoundingClientRect: () => ({ left: 0, top: 0, width: 100, height: 100 }),
      setPointerCapture: vi.fn(),
    },
  };
}

describe("virtual controller", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.spyOn(document, "hasFocus").mockReturnValue(true);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("holds buttons and keeps refreshing until released", () => {
    const send = vi.fn();
    const { result, unmount } = renderHook(() =>
      useVirtualController(true, true, { simultaneous_buttons: true }, send, vi.fn()),
    );
    const bind = result.current.bind("A");
    act(() => bind.onPointerDown(pointer(50, 50) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "controller", buttons: ["A"], duration_ms: 250 });
    act(() => vi.advanceTimersByTime(100));
    expect(send).toHaveBeenCalledTimes(2);
    act(() => bind.onPointerUp(pointer(50, 50) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "clear" });
    unmount();
  });

  it("drags a stick into published analog axes and recenters on release", () => {
    const send = vi.fn();
    const { result, unmount } = renderHook(() => useVirtualController(true, true, analog, send, vi.fn()));
    const stick = result.current.bindStick("left", {});
    act(() => stick.onPointerDown(pointer(100, 50) as never));
    expect(send).toHaveBeenLastCalledWith({
      type: "controller",
      buttons: [],
      axes: [{ name: "left-x", value: 1 }],
      duration_ms: 250,
    });
    act(() => stick.onPointerMove(pointer(50, 100) as never));
    expect(send).toHaveBeenLastCalledWith({
      type: "controller",
      buttons: [],
      axes: [{ name: "left-y", value: 1 }],
      duration_ms: 250,
    });
    expect(result.current.positions.left.y).toBe(1);
    act(() => stick.onPointerUp(pointer(50, 100) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "clear" });
    expect(result.current.positions.left).toEqual({ x: 0, y: 0 });
    unmount();
  });

  it("dispatches directional keys from a stick on key-only surfaces", () => {
    const send = vi.fn();
    const dispatch = vi.fn();
    const { result, unmount } = renderHook(() =>
      useVirtualController(true, false, undefined, send, dispatch),
    );
    const stick = result.current.bindStick("left", {
      fallback: { up: "DPAD_UP", down: "DPAD_DOWN", left: "DPAD_LEFT", right: "DPAD_RIGHT" },
    });
    act(() => stick.onPointerDown(pointer(50, 0) as never));
    expect(dispatch).toHaveBeenLastCalledWith("DPAD_UP");
    act(() => stick.onPointerMove(pointer(100, 50) as never));
    expect(dispatch).toHaveBeenLastCalledWith("DPAD_RIGHT");
    act(() => stick.onPointerUp(pointer(100, 50) as never));
    expect(result.current.positions.left).toEqual({ x: 0, y: 0 });
    expect(send).not.toHaveBeenCalled();
    unmount();
  });

  it("drives directional buttons from the left stick when the transport has no axes", () => {
    const send = vi.fn();
    const profile: Profile = { simultaneous_buttons: true, buttons: [{ name: "DPAD_UP" }, { name: "DPAD_LEFT" }] };
    const { result, unmount } = renderHook(() => useVirtualController(true, true, profile, send, vi.fn()));
    const stick = result.current.bindStick("left", { fallback: { up: "DPAD_UP", left: "DPAD_LEFT" } });
    act(() => stick.onPointerDown(pointer(50, 0) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "controller", buttons: ["DPAD_UP"], duration_ms: 250 });
    act(() => stick.onPointerMove(pointer(0, 50) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "controller", buttons: ["DPAD_LEFT"], duration_ms: 250 });
    act(() => stick.onPointerUp(pointer(0, 50) as never));
    expect(send).toHaveBeenLastCalledWith({ type: "clear" });
    unmount();
  });
});
