import { act, cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fetchFrame, type Surface } from "../api/surfaces";
import { forgetOperatorProof, setOperatorScope } from "../app/operator";
import { useViewer, type Viewer } from "./useViewer";

vi.mock("../api/surfaces", () => ({ fetchFrame: vi.fn() }));

const desktop: Surface = {
  id: "host-desktop",
  kind: "desktop",
  name: "Desktop",
  availability: "ready",
  driver: "idle",
  can_observe: true,
  capabilities: ["frame-stream", "frame", "input"],
};
const ctx = { drawImage: vi.fn(), clearRect: vi.fn() };
let viewer: Viewer;
function Screen({ surface }: { surface: Surface }) {
  viewer = useViewer(surface, "auto", 650);
  return viewer.observable ? <canvas ref={viewer.canvas} /> : null;
}

describe("signed desktop viewer", () => {
  beforeEach(() => {
    setOperatorScope("local");
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ width: 4, height: 3, close: vi.fn() }));
    vi.mocked(fetchFrame).mockImplementation((_id, _mode, signal) => {
      const body = new ReadableStream({
        start(controller) {
          signal.addEventListener("abort", () => controller.close(), { once: true });
          controller.enqueue(new Uint8Array([0, 0, 0, 4, 0, 0, 0, 4, 0, 0, 0, 3, 137, 80, 78, 71]));
        },
      });
      return Promise.resolve(new Response(body, {
        headers: { "Content-Type": "application/octet-stream", "X-Surface-Frame-Revision": "fresh" },
      }));
    });
  });
  afterEach(() => {
    cleanup();
    setOperatorScope(null);
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it.each([
    { lock_state: "locked" },
    { screen_state: "off" },
    { can_observe: false },
    { availability: "offline" as const },
  ])("drops pixels and input as soon as the owner reports %o", async (change) => {
    const held = { ...desktop, driver: "human" as const, control_id: "one" };
    const view = render(<Screen surface={held} />);
    await waitFor(() => expect(viewer.ready).toBe(true));
    expect(viewer.canSend()).toBe(true);
    view.rerender(<Screen surface={{ ...held, ...change }} />);
    expect(viewer.painted.current).toBeUndefined();
    expect(viewer.canSend()).toBe(false);
    expect(ctx.clearRect).toHaveBeenCalled();
    expect(fetchFrame).toHaveBeenCalledOnce();
    expect(vi.mocked(fetchFrame).mock.calls[0]?.[2].aborted).toBe(true);
  });

  it("stops the old stream synchronously on operator invalidation", async () => {
    render(<Screen surface={desktop} />);
    await waitFor(() => expect(viewer.ready).toBe(true));
    act(() => {
      forgetOperatorProof();
      expect(viewer.painted.current).toBeUndefined();
      expect(vi.mocked(fetchFrame).mock.calls[0]?.[2].aborted).toBe(true);
    });
    expect(viewer.canAcquire).toBe(false);
    expect(fetchFrame).toHaveBeenCalledOnce();
  });

  it("does not reopen a compositor prompt on an owner change", async () => {
    const target = { ...desktop, desktop_portal: true, capabilities: ["frame-stream", "input"] };
    const view = render(<Screen surface={target} />);
    expect(fetchFrame).not.toHaveBeenCalled();
    expect(viewer.view.needsSharing).toBe(true);
    act(() => viewer.requestScreen());
    await waitFor(() => expect(viewer.ready).toBe(true));
    view.rerender(<Screen surface={{ ...target, driver: "human", control_id: "new" }} />);
    expect(viewer.painted.current).toBeUndefined();
    expect(viewer.view.needsSharing).toBe(true);
    expect(fetchFrame).toHaveBeenCalledOnce();
  });

  it("never uses passive coordinates or a previous turn to send input", async () => {
    const view = render(<Screen surface={desktop} />);
    await waitFor(() => expect(viewer.ready).toBe(true));
    expect(viewer.canAcquire).toBe(true);
    expect(viewer.canSend()).toBe(false);
    const held = { ...desktop, driver: "human" as const, control_id: "one" };
    view.rerender(<Screen surface={held} />);
    expect(viewer.canSend()).toBe(false);
    await waitFor(() => expect(viewer.canSend()).toBe(true));
    view.rerender(<Screen surface={{ ...held, control_id: "another" }} />);
    expect(viewer.canSend()).toBe(false);
    expect(viewer.painted.current).toBeUndefined();
    expect(vi.mocked(fetchFrame).mock.calls[1]?.[2].aborted).toBe(true);
    await waitFor(() => expect(viewer.ready).toBe(true));
  });
});
