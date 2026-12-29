import { createRef, type ComponentProps } from "react";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { NativeDeviceWorkspacePane } from "./NativeDeviceWorkspacePane";

type PaneProps = ComponentProps<typeof NativeDeviceWorkspacePane>;

function setup(overrides: Partial<PaneProps> = {}) {
  const props: PaneProps = {
    canvasRef: createRef<HTMLCanvasElement>(),
    target: { id: "device", name: "Android", kind: "device", availability: "ready", driver: "idle" },
    size: { width: 320, height: 640 },
    controller: false,
    busy: false,
    frameError: false,
    onActivateSurface: vi.fn(),
    onRetry: vi.fn(),
    onInput: vi.fn(async () => {}),
    ...overrides,
  };
  const { rerender } = render(<NativeDeviceWorkspacePane {...props} />);
  const canvas = props.canvasRef.current!;
  canvas.width = 320;
  canvas.height = 640;
  const bounds = vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(10, 20, 160, 320));
  const pointer = (type: string, x = 50, y = 120) => {
    const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: y, button: 0 });
    Object.defineProperties(event, { pointerId: { value: 1 }, isPrimary: { value: true } });
    fireEvent(canvas, event);
  };
  return { canvas, bounds, pointer, props, update: (changes: Partial<PaneProps>) => rerender(
    <NativeDeviceWorkspacePane {...props} {...changes} />,
  ) };
}

describe("NativeDeviceWorkspacePane", () => {
  it("retires agent feedback on takeover, loss of frames or a private screen", () => {
    const context = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
    try {
      const target: PaneProps["target"] = {
        id: "guest", name: "Android", kind: "emulator", availability: "ready", driver: "agent",
        can_observe: true, lock_state: "unlocked", screen_state: "on",
      };
      const { update } = setup({ target, agentView: { turn: "active", target: { provider: "device", id: target.id } } });
      const unavailable: Partial<PaneProps>[] = [
        { controller: true }, { busy: true }, { frameError: true },
        { target: { ...target, driver: "idle" } },
        { target: { ...target, can_observe: false } },
        { target: { ...target, lock_state: "locked" } },
        { target: { ...target, screen_state: "off" } },
      ];
      for (const state of unavailable) {
        update({});
        const feedback = screen.getByTestId("agent-presentation");
        update(state);
        expect(feedback).not.toBeInTheDocument();
      }
    } finally {
      context.mockRestore();
    }
  });

  it("keeps pinching and two-finger panning local, then maps the next tap through the transformed canvas", () => {
    const { canvas, bounds, pointer, props } = setup();
    vi.spyOn(canvas.parentElement!, "getBoundingClientRect").mockReturnValue(new DOMRect(10, 20, 160, 320));
    const touch = (type: string, id: number, x: number) => {
      const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: 120, button: 0 });
      Object.defineProperties(event, { pointerId: { value: id }, isPrimary: { value: id === 1 }, pointerType: { value: "touch" } });
      fireEvent(canvas, event);
    };
    touch("pointerdown", 1, 60);
    touch("pointerdown", 2, 120);
    touch("pointermove", 2, 150);
    touch("pointermove", 1, 30);
    touch("pointerup", 2, 150);
    touch("pointerup", 1, 30);
    expect(canvas.style.transform).toContain("scale(2)");
    expect(props.onActivateSurface).not.toHaveBeenCalled();
    bounds.mockReturnValue(new DOMRect(-70, -80, 320, 640));
    pointer("pointerdown");
    pointer("pointerup");
    expect(props.onActivateSurface).toHaveBeenCalledWith(expect.objectContaining({ x: 120, y: 200 }), props.size);
  });

  it("activates from the completed idle tap at its original device coordinates", () => {
    const { pointer, props } = setup();
    pointer("pointerdown");
    expect(props.onActivateSurface).not.toHaveBeenCalled();
    pointer("pointerup", 53, 122);
    expect(props.onActivateSurface).toHaveBeenCalledTimes(1);
    expect(props.onActivateSurface).toHaveBeenCalledWith(
      { kind: "tap", x: 80, y: 200, width: 320, height: 640 },
      { width: 320, height: 640 },
    );
    expect(props.onInput).not.toHaveBeenCalled();
  });

  it.each(["pointercancel", "lostpointercapture"])("ignores a tap interrupted by %s", (event) => {
    const { pointer, props } = setup();
    pointer("pointerdown");
    pointer(event);
    pointer("pointerup");
    expect(props.onActivateSurface).not.toHaveBeenCalled();
  });

  it("maps a reduced preview to the Android display's logical geometry", () => {
    const viewport = { width: 1080, height: 2160 };
    const { pointer, props } = setup({ viewport });
    pointer("pointerdown");
    pointer("pointerup");
    expect(props.onActivateSurface).toHaveBeenCalledWith(
      { kind: "tap", x: 270, y: 675, ...viewport },
      viewport,
    );
  });

  it("ignores a drag that returns to its starting point", () => {
    const { pointer, props } = setup();
    pointer("pointerdown");
    pointer("pointermove", 50, 160);
    pointer("pointerup");
    expect(props.onActivateSurface).not.toHaveBeenCalled();
  });

  it("sends the first swipe when taking control", () => {
    const { pointer, props } = setup();
    pointer("pointerdown", 50, 220);
    pointer("pointerup", 50, 120);
    expect(props.onActivateSurface).toHaveBeenCalledOnce();
    expect(props.onActivateSurface).toHaveBeenCalledWith(
      { kind: "swipe", x: 80, y: 400, end_x: 80, end_y: 200, width: 320, height: 640, duration_ms: expect.any(Number) },
      { width: 320, height: 640 },
    );
  });

  it.each([false, true])("preserves a quick follow-up tap only while control is current (change %s)", async (changeLease) => {
    let finish!: () => void;
    const onInput = vi.fn(async () => {});
    onInput.mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve; }));
    const { pointer, props, update } = setup({ controller: true, onInput });
    pointer("pointerdown");
    pointer("pointerup");
    pointer("pointerdown", 60, 120);
    pointer("pointerup", 60, 120);
    pointer("pointerdown", 80, 120);
    pointer("pointerup", 80, 120);
    expect(onInput).toHaveBeenCalledOnce();
    if (changeLease) update({ target: { ...props.target, control_id: "new-lease" } });
    await act(async () => { finish(); });
    expect(onInput).toHaveBeenCalledTimes(changeLease ? 1 : 2);
    if (!changeLease) expect(onInput).toHaveBeenLastCalledWith({ kind: "tap", x: 100, y: 200, width: 320, height: 640 });
  });

  it("ignores the tap if the frame moves or repaints at a new size before release", () => {
    const { bounds, canvas, pointer, props } = setup();
    pointer("pointerdown");
    bounds.mockReturnValue(new DOMRect(10, 25, 160, 320));
    pointer("pointerup");
    pointer("pointerdown");
    canvas.width = 640;
    canvas.height = 320;
    pointer("pointerup");
    expect(props.onActivateSurface).not.toHaveBeenCalled();
  });

  it("allows keyboard activation without sending input and keeps an active agent in control", () => {
    const { canvas, pointer, props, update } = setup();
    fireEvent.keyDown(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.liveFrame }), { key: "Enter" });
    expect(props.onActivateSurface).toHaveBeenCalledWith();
    pointer("pointerdown");
    update({ target: { ...props.target, driver: "agent" } });
    pointer("pointerup");
    fireEvent.keyDown(canvas, { key: "Enter" });
    expect(props.onActivateSurface).toHaveBeenCalledTimes(1);
    expect(props.onInput).not.toHaveBeenCalled();
  });


  it("sends physical keyboard text and Android keys while controlling", async () => {
    const onInput = vi.fn(async () => {});
    const { canvas, pointer } = setup({ controller: true, onInput });
    pointer("pointerdown");
    expect(canvas).toHaveFocus();
    fireEvent.keyDown(canvas, { key: "a" });
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "text", text: "a" }); });
    fireEvent.keyDown(canvas, { key: "Enter" });
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "key", key: "KEYCODE_ENTER" }); });
    fireEvent.keyDown(canvas, { key: "Backspace" });
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "key", key: "KEYCODE_DEL" }); });
    const callsBeforeTab = onInput.mock.calls.length;
    fireEvent.keyDown(canvas, { key: "Tab" });
    expect(onInput).toHaveBeenCalledTimes(callsBeforeTab);
  });

  it("streams text and special keys from the on-screen device keyboard", async () => {
    const onInput = vi.fn(async () => {});
    setup({ controller: true, keyboardOpen: true, onInput });
    const textbox = await screen.findByRole("textbox", { name: strings.nativeDeviceWorkspace.keyboardText });
    expect(textbox).toHaveFocus();
    fireEvent.change(textbox, { target: { value: "hello device" } });
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "text", text: "hello device" }); });
    fireEvent.click(screen.getByRole("button", { name: "Enter" }));
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "key", key: "KEYCODE_ENTER" }); });
    fireEvent.change(textbox, { target: { value: "hello devic" } });
    await waitFor(() => { expect(onInput).toHaveBeenCalledWith({ kind: "key", key: "KEYCODE_DEL" }); });
  });

  it("offers wake recovery when the device turns its screen off", () => {
    const onPrepare = vi.fn();
    const { pointer, props, update } = setup({ onPrepare });
    pointer("pointerdown");
    update({ target: { ...props.target, screen_state: "off" } });
    pointer("pointerup");
    fireEvent.click(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.action.wakeDevice }));
    expect(onPrepare).toHaveBeenCalledTimes(1);
    expect(props.onActivateSurface).not.toHaveBeenCalled();
  });

  it("keeps the TV remote available during a preview outage", () => {
    const onActivateTVKey = vi.fn();
    const setupTV = setup({
      target: { id: "tv", name: "TV", kind: "device", device_class: "tv",
        availability: "ready", driver: "idle", screen_state: "on", lock_state: "unlocked", can_control: true,
        controller: { id: "tv-remote", name: "Android TV remote", kind: "virtual", layout: "tv-remote", actions: [
          { id: "left", label: "Left" }, { id: "right", label: "Right" }, { id: "volume-down", label: "Volume down" },
        ] },
      },
      frameError: true,
      onActivateTVKey,
    });
    expect(screen.queryByRole("button", { name: "Volume up" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Volume down" }));
    expect(onActivateTVKey).toHaveBeenCalledOnce();
    expect(onActivateTVKey).toHaveBeenCalledWith({ kind: "volume-down" });
    fireEvent.click(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.action.retryLiveView }));
    expect(setupTV.props.onRetry).toHaveBeenCalledOnce();
    fireEvent.keyDown(screen.getByRole("button", { name: "Right" }), { key: "Escape" });
    expect(screen.queryByRole("navigation", { name: "TV remote" })).not.toBeInTheDocument();
    const launcher = screen.getByRole("button", { name: "TV remote" });
    expect(launcher).toHaveFocus();
    fireEvent.click(launcher);
    expect(screen.getByRole("button", { name: "Hide TV remote" })).toHaveFocus();
    setupTV.update({ target: { ...setupTV.props.target, driver: "agent" } });
    expect(screen.getByRole("button", { name: "Volume down" })).toBeDisabled();
    setupTV.update({ controller: true, target: { ...setupTV.props.target, driver: "human" } });
    fireEvent.click(screen.getByRole("button", { name: "Left" }));
    expect(setupTV.props.onInput).toHaveBeenCalledOnce();
    expect(setupTV.props.onInput).toHaveBeenCalledWith({ kind: "left" });
    setupTV.update({ target: { ...setupTV.props.target, screen_state: "off" } });
    expect(screen.queryByRole("navigation", { name: "TV remote" })).not.toBeInTheDocument();
  });
});
