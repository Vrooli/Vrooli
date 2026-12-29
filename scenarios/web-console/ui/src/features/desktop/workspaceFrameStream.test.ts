import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { startWorkspaceFrameStream } from "./workspaceFrameStream";
import { fetchTarget, type TargetProvider } from "./workspaceTargetAPI";

vi.mock("./workspaceTargetAPI", () => ({
  fetchTarget: vi.fn(),
  route: (id: string, action: string) => `/${encodeURIComponent(id)}/${action}`,
}));

function record(width: number, height = 720, length = 1) {
  const bytes = new Uint8Array(12 + (length === 1 ? 1 : 0));
  const header = new DataView(bytes.buffer);
  header.setUint32(0, length);
  header.setUint32(4, width);
  header.setUint32(8, height);
  return bytes;
}

function streamResponse() {
  let controller: ReadableStreamDefaultController<Uint8Array> | undefined;
  const cancel = vi.fn();
  const stream = new ReadableStream<Uint8Array>({ start: (value) => { controller = value; }, cancel });
  return {
    response: new Response(stream, { headers: { "Content-Type": "application/octet-stream" } }),
    write: (bytes: Uint8Array) => controller?.enqueue(bytes),
    disconnect: () => controller?.error(new Error("Disconnected")),
    cancel,
  };
}

function bitmap() {
  return { width: 1280, height: 720, close: vi.fn() };
}

describe("workspace frame stream", () => {
  const fetch = vi.mocked(fetchTarget);
  const decode = vi.fn<typeof createImageBitmap>();
  const onFrame = vi.fn<Parameters<typeof startWorkspaceFrameStream>[2]["onFrame"]>();
  const onStreamingChange = vi.fn();
  let owner: AbortController;
  let hidden: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.resetAllMocks();
    onFrame.mockReturnValue(true);
    decode.mockImplementation(() => Promise.resolve(bitmap()));
    vi.stubGlobal("createImageBitmap", decode);
    hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    owner = new AbortController();
  });

  afterEach(() => {
    owner.abort();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  const start = (provider: TargetProvider = "browser") => {
    startWorkspaceFrameStream(provider, "owned target", { signal: owner.signal, onFrame, onStreamingChange });
  };
  const flush = () => vi.advanceTimersByTimeAsync(0);

  it("paints fragmented records and decodes only the latest frame queued behind a slow decode", async () => {
    const feed = streamResponse();
    fetch.mockResolvedValue(feed.response);
    const first = bitmap();
    let finishFirst: (image: ImageBitmap) => void = () => {};
    decode.mockImplementationOnce(() => new Promise((resolve) => { finishFirst = resolve; }));
    const latest = bitmap();
    decode.mockResolvedValueOnce(latest);

    start();
    const frame = record(1000);
    feed.write(frame.subarray(0, 2));
    feed.write(frame.subarray(2, 12));
    await flush();
    expect(decode).not.toHaveBeenCalled();

    feed.write(frame.subarray(12));
    const burst = new Uint8Array(38);
    burst.set(record(1100));
    burst.set(record(0, 0, 0), 13);
    burst.set(record(1200), 25);
    feed.write(burst);
    await flush();
    const [provider, path, request] = fetch.mock.calls[0] ?? [];
    expect([provider, path]).toEqual(["browser", "/owned%20target/frame-stream"]);
    expect(request?.signal).toBeInstanceOf(AbortSignal);
    expect(decode).toHaveBeenCalledTimes(1);
    expect(onStreamingChange).not.toHaveBeenCalled();

    finishFirst(first);
    await flush();
    expect(onFrame.mock.calls).toEqual([[first, { width: 1000, height: 720 }], [latest, { width: 1200, height: 720 }]]);
    expect(onStreamingChange.mock.calls).toEqual([[true]]);
    expect(first.close).toHaveBeenCalledOnce();
    expect(latest.close).toHaveBeenCalledOnce();
  });

  it("starts fallback on disconnect and switches back only after a reconnected frame paints", async () => {
    const first = streamResponse();
    const second = streamResponse();
    fetch.mockResolvedValueOnce(first.response).mockResolvedValueOnce(second.response);
    onFrame.mockReturnValueOnce(false);
    start();
    first.write(record(1280));
    await flush();
    expect(onStreamingChange).not.toHaveBeenCalled();

    first.write(record(1280));
    await flush();
    first.disconnect();
    await flush();
    expect(onStreamingChange.mock.calls).toEqual([[true], [false]]);
    await vi.advanceTimersByTimeAsync(250);
    second.write(record(390, 844));
    await flush();
    expect(onFrame).toHaveBeenLastCalledWith(expect.any(Object), { width: 390, height: 844 });
    expect(onStreamingChange.mock.calls).toEqual([[true], [false], [true]]);
  });

  it("notifies the fallback when the first connection is refused", async () => {
    fetch.mockResolvedValue(new Response(null, { status: 503 }));
    const onInitialFailure = vi.fn();
    startWorkspaceFrameStream("device", "owned target", { signal: owner.signal, onFrame, onStreamingChange, onInitialFailure });
    await flush();
    expect(onInitialFailure).toHaveBeenCalledOnce();
    expect(onStreamingChange).not.toHaveBeenCalled();
  });

  it("keeps logical Android input dimensions separate from the decoded frame", async () => {
    const feed = streamResponse();
    const image = { ...bitmap(), width: 360, height: 760 };
    fetch.mockResolvedValue(feed.response);
    decode.mockResolvedValue(image);
    start("device");
    feed.write(record(1080, 2280));
    await flush();
    expect(fetch).toHaveBeenCalledWith("device", "/owned%20target/frame-stream", { signal: expect.any(AbortSignal) });
    expect(onFrame).toHaveBeenCalledWith(image, { width: 1080, height: 2280 });
    expect(onStreamingChange).toHaveBeenCalledWith(true);
  });

  it("falls back when a browser sends heartbeats but never delivers its first image", async () => {
    const feed = streamResponse();
    const fallback = vi.fn();
    fetch.mockResolvedValueOnce(feed.response);
    startWorkspaceFrameStream("browser", "quiet", { signal: owner.signal, onFrame, onStreamingChange, onInitialFailure: fallback });
    for (let i = 0; i < 4; i++) {
      feed.write(record(0, 0, 0));
      await vi.advanceTimersByTimeAsync(1000);
    }
    expect(fallback).toHaveBeenCalledOnce();
    expect(feed.cancel).toHaveBeenCalledOnce();
    expect(onStreamingChange).not.toHaveBeenCalled();
  });

  it("keeps a static frame alive while receiving heartbeats and reconnects after they stop", async () => {
    const first = streamResponse();
    const second = streamResponse();
    fetch.mockResolvedValueOnce(first.response).mockResolvedValueOnce(second.response);
    start();
    first.write(record(1280));
    await flush();
    await vi.advanceTimersByTimeAsync(19_000);
    first.write(record(0, 0, 0));
    await flush();
    await vi.advanceTimersByTimeAsync(19_000);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(onStreamingChange.mock.calls).toEqual([[true]]);
    await vi.advanceTimersByTimeAsync(1_250);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(first.cancel).toHaveBeenCalledOnce();
    expect(onStreamingChange.mock.calls).toEqual([[true], [false]]);
  });

  it("releases the read and drops a stale decode on hide, then resumes with only the current frame", async () => {
    const first = streamResponse();
    const second = streamResponse();
    fetch.mockResolvedValueOnce(first.response).mockResolvedValueOnce(second.response);
    const obsolete = bitmap();
    let finishObsolete: (image: ImageBitmap) => void = () => {};
    decode.mockImplementationOnce(() => new Promise((resolve) => { finishObsolete = resolve; }));
    start();
    first.write(record(1280));
    await flush();
    expect(decode).toHaveBeenCalledTimes(1);

    hidden.mockReturnValue(true);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(30_000);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(first.cancel).toHaveBeenCalledOnce();

    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    second.write(record(390, 844));
    await flush();
    expect(decode).toHaveBeenCalledTimes(1);
    finishObsolete(obsolete);
    await flush();
    expect(obsolete.close).toHaveBeenCalledOnce();
    expect(onFrame.mock.calls).toEqual([[expect.any(Object), { width: 390, height: 844 }]]);
    owner.abort();
    expect(second.cancel).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(onStreamingChange.mock.calls).toEqual([[true]]);
  });

  it("continues fallback when the stream is unavailable or its frame exceeds the wire limit", async () => {
    const feed = streamResponse();
    fetch.mockResolvedValueOnce(new Response(null, { status: 404 })).mockResolvedValueOnce(feed.response);
    start();
    await flush();
    await vi.advanceTimersByTimeAsync(250);
    feed.write(record(1280, 720, 8 * 1024 * 1024 + 1));
    await flush();
    expect(feed.cancel).toHaveBeenCalledOnce();
    expect(decode).not.toHaveBeenCalled();
    expect(onStreamingChange).not.toHaveBeenCalled();
  });
});
