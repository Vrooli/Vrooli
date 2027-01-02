import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchFrame } from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";
import { watchFrames } from "./frames";

vi.mock("../api/surfaces", () => ({ fetchFrame: vi.fn() }));

const fetch = vi.mocked(fetchFrame);
const snapshot = () =>
  new Response("fixture", {
    headers: {
      "content-type": "image/png",
      "X-Surface-Frame-Width": "390",
      "X-Surface-Frame-Height": "844",
      "X-Surface-Frame-Revision": "revision",
    },
  });
function stream(signal: AbortSignal) {
  const body = new ReadableStream({
    start(controller) {
      signal.addEventListener("abort", () => controller.close(), { once: true });
      controller.enqueue(new Uint8Array([0, 0, 0, 1, 0, 0, 1, 134, 0, 0, 3, 76, 1]));
    },
  });
  return new Response(body, { headers: { "content-type": "application/octet-stream" } });
}
function pending(signal: AbortSignal) {
  return new Promise<Response>((_resolve, reject) => {
    signal.addEventListener("abort", () => reject(new Error("Aborted")), { once: true });
  });
}
const callbacks = { paint: vi.fn(), stale: vi.fn(), paused: vi.fn() };
let stop: (() => void) | undefined;

describe("live display lifecycle", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn(() => Promise.resolve({ width: 195, height: 422, close: vi.fn() })),
    );
  });
  afterEach(() => {
    stop?.();
    stop = undefined;
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("skips the exclusive Android encoder when WebCodecs cannot decode AVC", async () => {
    const check = vi.fn(() => Promise.resolve({ supported: false }));
    vi.stubGlobal("VideoDecoder", { isConfigSupported: check });
    fetch.mockImplementation((_id, _mode, signal) => Promise.resolve(stream(signal)));
    stop = watchFrames("guest", ["h264-stream", "frame-stream", "frame"], callbacks);
    await vi.advanceTimersByTimeAsync(10);
    expect(check).toHaveBeenCalled();
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch.mock.calls[0]?.[1]).toBe("frame-stream");
    expect(callbacks.paint).toHaveBeenCalledOnce();
  });

  it("starts with AVC only when supported and ignores a late probe after disconnect", async () => {
    vi.stubGlobal("VideoDecoder", { isConfigSupported: () => Promise.resolve({ supported: true }) });
    fetch.mockImplementation((_id, _mode, signal) => pending(signal));
    stop = watchFrames("guest", ["h264-stream", "frame-stream"], callbacks);
    stop();
    await vi.advanceTimersByTimeAsync(5);
    expect(fetch).not.toHaveBeenCalled();
    stop = watchFrames("guest", ["h264-stream", "frame-stream"], callbacks);
    await vi.advanceTimersByTimeAsync(5);
    expect(fetch.mock.calls[0]?.[1]).toBe("h264-stream");
  });

  it("does not leave the display waiting forever for a stalled codec query", async () => {
    vi.stubGlobal("VideoDecoder", { isConfigSupported: () => new Promise(() => undefined) });
    fetch.mockImplementation((_id, _mode, signal) => Promise.resolve(stream(signal)));
    stop = watchFrames("guest", ["h264-stream", "frame-stream"], callbacks);
    await vi.advanceTimersByTimeAsync(500);
    expect(fetch.mock.calls[0]?.[1]).toBe("frame-stream");
    expect(callbacks.paint).toHaveBeenCalledOnce();
  });

  it("binds streamed desktop pixels to their exact display revision and rejects geometry drift", async () => {
    let push!: (packet: Uint8Array) => void;
    fetch.mockImplementation((_id, _mode, signal) => {
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          signal.addEventListener("abort", () => controller.close(), { once: true });
          push = (packet) => controller.enqueue(packet);
        },
      });
      return Promise.resolve(
        new Response(body, {
          headers: { "Content-Type": "application/octet-stream", "X-Surface-Frame-Revision": "display-one" },
        }),
      );
    });
    stop = watchFrames("desktop", ["frame-stream"], callbacks);
    const png = new Uint8Array([0, 0, 0, 4, 0, 0, 1, 134, 0, 0, 3, 76, 0x89, 0x50, 0x4e, 0x47]);
    push(png.slice(0, 8));
    await vi.advanceTimersByTimeAsync(5);
    expect(callbacks.paint).not.toHaveBeenCalled();
    push(png.slice(8));
    await vi.advanceTimersByTimeAsync(5);
    expect(createImageBitmap).toHaveBeenCalledWith(expect.objectContaining({ type: "image/png" }));
    expect(callbacks.paint).toHaveBeenCalledWith(
      "frame-stream",
      expect.anything(),
      { width: 390, height: 844 },
      4,
      "display-one",
      "PNG",
    );
    const changed = png.slice();
    changed[7] = 135;
    push(changed);
    await vi.advanceTimersByTimeAsync(5);
    expect(callbacks.paint).toHaveBeenCalledOnce();
    expect(callbacks.stale).toHaveBeenCalledOnce();
    expect(fetch.mock.calls[0]?.[2].aborted).toBe(true);
  });

  it("keeps snapshots updating until a recovered stream delivers its first frame", async () => {
    let attempts = 0;
    fetch.mockImplementation((_id, mode, signal) => {
      if (mode === "frame") return Promise.resolve(snapshot());
      return ++attempts === 1 ? Promise.reject(new Error("Interrupted")) : Promise.resolve(stream(signal));
    });
    stop = watchFrames("screen", ["frame-stream", "frame"], callbacks);
    await vi.advanceTimersByTimeAsync(140);
    expect(callbacks.paint).toHaveBeenCalledWith(
      "frame",
      expect.anything(),
      { width: 390, height: 844 },
      7,
      "revision",
      undefined,
    );
    await vi.advanceTimersByTimeAsync(30_100);
    expect(attempts).toBe(2);
    expect(callbacks.paint).toHaveBeenLastCalledWith(
      "frame-stream",
      expect.anything(),
      { width: 390, height: 844 },
      1,
      undefined,
      "JPEG",
    );
    expect(callbacks.stale).toHaveBeenCalledOnce();
    const count = fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(1200);
    expect(fetch).toHaveBeenCalledTimes(count);
  });

  it("clears an ended desktop admission without opening another session through a snapshot", async () => {
    let end!: () => void;
    fetch.mockImplementationOnce(() => {
      const body = new ReadableStream({
        start(controller) {
          end = () => controller.close();
          controller.enqueue(new Uint8Array([0, 0, 0, 1, 0, 0, 1, 134, 0, 0, 3, 76, 1]));
        },
      });
      return Promise.resolve(new Response(body, {
        headers: { "Content-Type": "application/octet-stream", "X-Surface-Frame-Revision": "first" },
      }));
    }).mockResolvedValue(snapshot());
    stop = watchFrames("desktop", ["frame-stream", "frame"], callbacks, { desktop: true });
    await vi.advanceTimersByTimeAsync(10);
    expect(callbacks.paint).toHaveBeenCalledOnce();
    end();
    await vi.advanceTimersByTimeAsync(31_000);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(callbacks.stale).toHaveBeenCalledOnce();
    expect(fetch).toHaveBeenCalledOnce();
    expect(callbacks.paint).toHaveBeenCalledOnce();
  });

  it("allows time for a local screen decision and never retries a declined system prompt", async () => {
    const denial = new DeviceControlApiError("desktop_sharing_declined", "", 409);
    fetch.mockImplementation((_id, _mode, signal) => new Promise((_resolve, reject) => {
      signal.addEventListener("abort", () => reject(new Error("Aborted")), { once: true });
      window.setTimeout(() => reject(denial), 25_000);
    }));
    stop = watchFrames("desktop", ["frame-stream", "frame"], callbacks, { portal: true });
    await vi.advanceTimersByTimeAsync(24_000);
    expect(fetch.mock.calls[0]?.[2].aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(60_000);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(callbacks.stale).toHaveBeenCalledOnce();
    expect(callbacks.stale).toHaveBeenCalledWith(denial);
    expect(callbacks.paused).not.toHaveBeenCalled();
    expect(fetch).toHaveBeenCalledOnce();
  });

  it("closes the login screen grant on hide without requesting another on return", async () => {
    fetch.mockImplementation((_id, _mode, signal) => pending(signal));
    stop = watchFrames("desktop", ["frame-stream"], callbacks, { portal: true });
    document.dispatchEvent(new Event("visibilitychange"));
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(50_000);
    expect(fetch.mock.calls[0]?.[2].aborted).toBe(true);
    expect(callbacks.paused).toHaveBeenCalledOnce();
    expect(callbacks.stale).not.toHaveBeenCalled();
    expect(fetch).toHaveBeenCalledOnce();
  });

  it("stops on lost authority without retrying a different stream", async () => {
    fetch.mockRejectedValue(new DeviceControlApiError("owner_required", "", 403));
    stop = watchFrames("screen", ["frame-stream", "frame"], callbacks);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(callbacks.stale).toHaveBeenCalledOnce();
    expect(callbacks.paint).not.toHaveBeenCalled();
    expect(fetch).toHaveBeenCalledOnce();
  });

  it("invalidates the last snapshot even if the next request is still pending", async () => {
    fetch.mockResolvedValueOnce(snapshot()).mockImplementation((_id, _mode, signal) => pending(signal));
    stop = watchFrames("screen", ["frame"], callbacks);
    await vi.advanceTimersByTimeAsync(4600);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(callbacks.paint).toHaveBeenCalledOnce();
    expect(callbacks.stale).toHaveBeenCalledOnce();
    const signal = fetch.mock.calls[1]?.[2];
    expect(signal?.aborted).toBe(false);
    stop();
    expect(signal?.aborted).toBe(true);
  });

  it("aborts in the background and starts with the preferred mode on return", async () => {
    fetch.mockImplementation((_id, _mode, signal) => pending(signal));
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    stop = watchFrames("screen", ["frame-stream", "frame"], callbacks);
    hidden.mockReturnValue(true);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch.mock.calls[0]?.[2].aborted).toBe(true);
    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(1);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(fetch.mock.calls[1]?.[1]).toBe("frame-stream");
    hidden.mockRestore();
    expect(callbacks.stale).not.toHaveBeenCalled();
  });
});
