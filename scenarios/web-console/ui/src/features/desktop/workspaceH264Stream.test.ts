import { afterEach, describe, expect, it, vi } from "vitest";
import { waitFor } from "@testing-library/react";
import { h264Codec, startWorkspaceH264Stream, waitForH264Decoder } from "./workspaceH264Stream";
import { fetchTarget } from "./workspaceTargetAPI";

vi.mock("./workspaceTargetAPI", () => ({ fetchTarget: vi.fn(), route: (id: string, action: string) => `/${id}/${action}` }));
afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });

describe("encoded Android workspace", () => {
  it("extracts the advertised AVC profile from an Annex B SPS", () => {
    expect(h264Codec(new Uint8Array([0,0,0,1,0x67,0x42,0xe0,0x1f,0,0,1,0x65,0x80]))).toBe("avc1.42e01f");
    expect(h264Codec(new Uint8Array([0,0,1,0x65,0x80]))).toBeUndefined();
  });

  it("selects the existing fallback when WebCodecs is unavailable", () => {
    expect(startWorkspaceH264Stream("phone", {
      signal: new AbortController().signal, onFrame: vi.fn(), onStreamingChange: vi.fn(), onFailure: vi.fn(),
    })).toBe(false);
  });

  it("waits for a burst to drain without dropping a dependent picture", async () => {
    class FakeQueue extends EventTarget { state = "configured"; decodeQueueSize = 6; }
    const decoder = new FakeQueue();
    let ready = false;
    const waiting = waitForH264Decoder(decoder as unknown as VideoDecoder, new AbortController().signal).then(() => { ready = true; });
    await Promise.resolve();
    expect(ready).toBe(false);
    decoder.decodeQueueSize = 5;
    decoder.dispatchEvent(new Event("dequeue"));
    await waiting;
    expect(ready).toBe(true);
  });

  it("abandons a queued decoder promptly when the viewer closes", async () => {
    class FakeQueue extends EventTarget { state = "configured"; decodeQueueSize = 6; }
    const abort = new AbortController();
    const waiting = waitForH264Decoder(new FakeQueue() as unknown as VideoDecoder, abort.signal);
    abort.abort();
    await expect(waiting).rejects.toThrow("stopped");
  });

  it("decodes a framed key picture and releases resources when stopped", async () => {
    const closeFrame = vi.fn(), closeDecoder = vi.fn();
    class FakeDecoder {
      static isConfigSupported = vi.fn().mockResolvedValueOnce({ supported: false }).mockResolvedValueOnce({ supported: true });
      state = "configured";
      decodeQueueSize = 0;
      constructor(private init: { output: (frame: { timestamp: number; close: () => void }) => void }) {}
      configure() {}
      decode(chunk: { timestamp: number }) { this.init.output({ timestamp: chunk.timestamp, close: closeFrame }); }
      close() { this.state = "closed"; closeDecoder(); }
    }
    vi.stubGlobal("VideoDecoder", FakeDecoder);
    vi.stubGlobal("EncodedVideoChunk", class { timestamp: number; constructor(init: { timestamp: number }) { this.timestamp = init.timestamp; } });
    const createBitmap = vi.fn();
    vi.stubGlobal("createImageBitmap", createBitmap);
    const picture = new Uint8Array([0,0,0,1,0x67,0x42,0xe0,0x1f,0,0,0,1,0x65,0x80]);
    const record = new Uint8Array(21 + picture.length);
    const view = new DataView(record.buffer);
    view.setUint32(0, picture.length); view.setUint8(4, 1); view.setBigUint64(5, 1000n); view.setUint32(13, 1080); view.setUint32(17, 2270);
    record.set(picture, 21);
    vi.mocked(fetchTarget).mockResolvedValue(new Response(new ReadableStream({ start(c) { c.enqueue(record.subarray(0, 9)); c.enqueue(record.subarray(9)); } }), { headers: { "Content-Type": "application/vnd.vrooli.h264-pictures" } }));
    const abort = new AbortController();
    const onFrame = vi.fn(() => true), change = vi.fn(), failure = vi.fn(), metrics = vi.fn();
    expect(startWorkspaceH264Stream("phone", { signal: abort.signal, onFrame, onStreamingChange: change, onFailure: failure, onMetrics: metrics })).toBe(true);
    await waitFor(() => expect(onFrame).toHaveBeenCalledOnce());
    expect(FakeDecoder.isConfigSupported).toHaveBeenCalledTimes(2);
    expect(onFrame).toHaveBeenCalledWith(expect.anything(), { width: 1080, height: 2270 });
    await waitFor(() => expect(metrics).toHaveBeenCalledWith({ parseToPaintMs: expect.any(Number), viewerSkipped: 0 }), { timeout: 2000 });
    abort.abort();
    await waitFor(() => expect(closeDecoder).toHaveBeenCalledOnce());
    expect(closeFrame).toHaveBeenCalledOnce(); expect(createBitmap).not.toHaveBeenCalled(); expect(failure).not.toHaveBeenCalled();
  });

  it("counts decoded frames rejected by the viewer", async () => {
    const closeFrame = vi.fn();
    class FakeDecoder {
      static isConfigSupported = vi.fn().mockResolvedValue({ supported: true });
      state = "configured"; decodeQueueSize = 0;
      constructor(private init: { output: (frame: { timestamp: number; close: () => void }) => void }) {}
      configure() {}
      decode(chunk: { timestamp: number }) { this.init.output({ timestamp: chunk.timestamp, close: closeFrame }); }
      close() { this.state = "closed"; }
    }
    vi.stubGlobal("VideoDecoder", FakeDecoder);
    vi.stubGlobal("EncodedVideoChunk", class { timestamp: number; constructor(init: { timestamp: number }) { this.timestamp = init.timestamp; } });
    const picture = new Uint8Array([0,0,0,1,0x67,0x42,0xe0,0x1f,0,0,0,1,0x65,0x80]);
    const record = new Uint8Array(21 + picture.length), view = new DataView(record.buffer);
    view.setUint32(0, picture.length); view.setUint8(4, 1); view.setBigUint64(5, 1000n); view.setUint32(13, 1080); view.setUint32(17, 2270);
    record.set(picture, 21);
    vi.mocked(fetchTarget).mockResolvedValue(new Response(new ReadableStream({ start(c) { c.enqueue(record); c.enqueue(record); } }), { headers: { "Content-Type": "application/vnd.vrooli.h264-pictures" } }));
    const abort = new AbortController(), metrics = vi.fn(), onFrame = vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    startWorkspaceH264Stream("phone", { signal: abort.signal, onFrame, onStreamingChange: vi.fn(), onFailure: vi.fn(), onMetrics: metrics });
    await waitFor(() => expect(onFrame).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(metrics).toHaveBeenCalledWith({ parseToPaintMs: expect.any(Number), viewerSkipped: 1 }), { timeout: 2000 });
    abort.abort();
    expect(closeFrame).toHaveBeenCalledTimes(2);
  });
});
