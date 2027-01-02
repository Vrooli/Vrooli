import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { usePhysicalGamepad } from "./usePhysicalGamepad";

function gamepad(id = "Controller", index = 0, mapping: GamepadMappingType = "standard") {
  return {
    id, index, mapping, connected: true, timestamp: 0,
    axes: [0, 0, 0, 0],
    buttons: Array.from({ length: 17 }, () => ({ pressed: false, touched: false, value: 0 })),
  };
}

describe("usePhysicalGamepad", () => {
  const onAction = vi.fn();
  const readPads = vi.fn();
  const initialProps = { enabled: true, targetKey: "tv-one", allowedActionIds: ["up", "select", "left"] as readonly string[], onAction };
  const getGamepadsProperty = Object.getOwnPropertyDescriptor(navigator, "getGamepads");
  let frames: Map<number, FrameRequestCallback>;
  let focused: boolean;
  let visibility: DocumentVisibilityState;
  let pad: ReturnType<typeof gamepad>;

  function setButton(index: number, pressed: boolean, controller = pad) {
    const button = controller.buttons[index];
    if (!button) throw new Error(`Missing fixture button ${index}`);
    button.pressed = pressed;
  }

  function tick() {
    act(() => {
      const pending = [...frames.values()];
      frames.clear();
      pending.forEach(callback => callback(performance.now()));
    });
  }

  beforeEach(() => {
    onAction.mockReset();
    pad = gamepad();
    readPads.mockReset().mockReturnValue([pad]);
    Object.defineProperty(navigator, "getGamepads", { configurable: true, value: readPads });
    focused = true;
    visibility = "visible";
    vi.spyOn(document, "hasFocus").mockImplementation(() => focused);
    vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
    let frameId = 0;
    frames = new Map();
    vi.spyOn(window, "requestAnimationFrame").mockImplementation(callback => {
      frames.set(++frameId, callback);
      return frameId;
    });
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(id => { frames.delete(id); });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    if (getGamepadsProperty) Object.defineProperty(navigator, "getGamepads", getGamepadsProperty);
    else Reflect.deleteProperty(navigator, "getGamepads");
  });

  it("discovers only standard gamepads and dispatches only a selected pad's allowed press edges", () => {
    const other = gamepad("Other controller", 2);
    readPads.mockReturnValue([pad, gamepad("Nonstandard", 1, ""), other]);
    const { result } = renderHook(() => usePhysicalGamepad(initialProps));
    expect(result.current.gamepads).toEqual([{ id: pad.id, index: 0 }, { id: other.id, index: 2 }]);

    setButton(0, true);
    tick();
    expect(onAction).not.toHaveBeenCalled();
    act(() => result.current.attach(1));
    expect(result.current.attached).toBeUndefined();
    act(() => result.current.attach(0));
    tick();
    expect(onAction).not.toHaveBeenCalled();

    setButton(0, false);
    tick();
    setButton(0, true, other);
    setButton(1, true);
    tick();
    expect(onAction).not.toHaveBeenCalled();

    setButton(0, true);
    tick();
    tick();
    expect(onAction.mock.calls).toEqual([["select"]]);
    setButton(0, false);
    tick();
    setButton(0, true);
    tick();
    expect(onAction.mock.calls).toEqual([["select"], ["select"]]);
  });

  it("keeps stick jitter and duplicate directional sources from repeating an action", () => {
    const { result } = renderHook(() => usePhysicalGamepad(initialProps));
    act(() => result.current.attach(0));
    tick();
    pad.axes[0] = -0.8;
    tick();
    setButton(14, true);
    pad.axes[0] = -0.59;
    tick();
    pad.axes[0] = -0.74;
    tick();
    expect(onAction.mock.calls).toEqual([["left"]]);

    setButton(14, false);
    pad.axes[0] = 0;
    tick();
    setButton(12, true);
    tick();
    expect(onAction.mock.calls).toEqual([["left"], ["up"]]);
  });

  it("pauses for focus, visibility and control loss, then requires a fresh press", () => {
    const { result, rerender, unmount } = renderHook(usePhysicalGamepad, { initialProps });
    act(() => result.current.attach(0));
    tick();
    focused = false;
    act(() => window.dispatchEvent(new Event("blur")));
    expect(frames.size).toBe(0);
    setButton(0, true);
    tick();
    focused = true;
    act(() => window.dispatchEvent(new Event("focus")));
    tick();
    expect(onAction).not.toHaveBeenCalled();

    visibility = "hidden";
    act(() => document.dispatchEvent(new Event("visibilitychange")));
    expect(frames.size).toBe(0);
    visibility = "visible";
    act(() => document.dispatchEvent(new Event("visibilitychange")));
    tick();
    expect(onAction).not.toHaveBeenCalled();

    rerender({ ...initialProps, enabled: false });
    expect(frames.size).toBe(0);
    expect(result.current.attached?.index).toBe(0);
    rerender(initialProps);
    tick();
    expect(onAction).not.toHaveBeenCalled();
    setButton(0, false);
    tick();
    setButton(0, true);
    tick();
    expect(onAction.mock.calls).toEqual([["select"]]);
    unmount();
    expect(frames.size).toBe(0);
  });

  it("clears the assignment on disconnect, target change and explicit detach", () => {
    const { result, rerender } = renderHook(usePhysicalGamepad, { initialProps });
    act(() => result.current.attach(0));
    tick();
    const disconnect = Object.assign(new Event("gamepaddisconnected"), { gamepad: pad });
    // A controller with the same model ID can immediately reuse this index.
    readPads.mockReturnValue([gamepad()]);
    act(() => window.dispatchEvent(disconnect));
    expect(result.current.attached).toBeUndefined();
    expect(frames.size).toBe(0);

    act(() => result.current.attach(0));
    rerender({ ...initialProps, targetKey: "tv-two" });
    expect(result.current.attached).toBeUndefined();
    rerender(initialProps);
    expect(result.current.attached).toBeUndefined();
    act(() => result.current.attach(0));
    act(() => result.current.detach());
    expect(result.current.attached).toBeUndefined();
    expect(frames.size).toBe(0);
  });

  it("requires a new press when the owner changes the available actions", () => {
    const { result, rerender } = renderHook(usePhysicalGamepad, { initialProps });
    act(() => result.current.attach(0));
    tick();
    setButton(16, true);
    tick();
    rerender({ ...initialProps, allowedActionIds: ["home"] });
    tick();
    expect(onAction).not.toHaveBeenCalled();

    setButton(16, false);
    tick();
    setButton(16, true);
    tick();
    expect(onAction.mock.calls).toEqual([["home"]]);
  });

  it("handles blocked browser APIs and a gamepad first exposed by a button press", () => {
    readPads.mockImplementation(() => { throw new DOMException("Blocked", "SecurityError"); });
    const { result } = renderHook(() => usePhysicalGamepad(initialProps));
    expect(result.current.supported).toBe(false);
    expect(result.current.gamepads).toEqual([]);
    readPads.mockReturnValue([pad]);
    act(() => window.dispatchEvent(new Event("gamepadconnected")));
    expect(result.current.supported).toBe(true);
    expect(result.current.gamepads).toEqual([{ id: pad.id, index: 0 }]);
    expect(result.current.attached).toBeUndefined();
  });
});
