import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UnaryWhisperProvider } from "./unaryWhisperProvider";

class RecorderFixture {
  static instance: RecorderFixture;
  static isTypeSupported = vi.fn(() => true);
  state: RecordingState = "inactive";
  ondataavailable: ((event: { data: Blob }) => void) | null = null;
  onstop: (() => Promise<void>) | null = null;

  constructor(_stream: MediaStream, readonly options: MediaRecorderOptions) {
    RecorderFixture.instance = this;
  }

  start() {
    this.state = "recording";
  }

  stop() {
    this.state = "inactive";
  }

  async finish(data?: string) {
    if (data) this.ondataavailable?.({ data: new Blob([data]) });
    await this.onstop?.();
  }
}

describe("unary Whisper recorder lifecycle", () => {
  const stopTrack = vi.fn();
  const stream = { getTracks: () => [{ readyState: "live", stop: stopTrack }] } as unknown as MediaStream;

  beforeEach(() => {
    stopTrack.mockClear();
    vi.stubGlobal("MediaRecorder", RecorderFixture);
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: vi.fn(async () => stream) } });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("flushes the final recorder chunk and releases the leased microphone before calling the adapter", async () => {
    const transcribe = vi.fn(async (blob: Blob) => {
      expect(blob.type).toBe("audio/webm");
      expect(blob.size).toBe(4);
      return " received ";
    });
    const provider = new UnaryWhisperProvider(transcribe);
    provider.onResult = vi.fn();
    provider.language = "fr";
    await provider.start();
    const recorder = RecorderFixture.instance;
    expect(recorder.options).toEqual({ mimeType: "audio/webm;codecs=opus", audioBitsPerSecond: 48000 });
    provider.stop();
    expect(stopTrack).not.toHaveBeenCalled();
    await recorder.finish("last");
    expect(stopTrack).toHaveBeenCalledOnce();
    expect(stopTrack).toHaveBeenCalledBefore(transcribe);
    expect(transcribe).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 2, "fr");
    expect(provider.onResult).toHaveBeenCalledExactlyOnceWith("received");
    expect(provider.getLastTurnAudio()?.mimeType).toBe("audio/webm;codecs=opus");
    expect(provider.getStream()).toBeNull();
    provider.disposeLastTurn();
    expect(provider.getLastTurnAudio()).toBeNull();
  });

  it("settles an empty recorder only for the host that requests it", async () => {
    const transcribe = vi.fn(async () => "unexpected");
    const legacy = new UnaryWhisperProvider(transcribe);
    legacy.onResult = vi.fn();
    await legacy.start();
    legacy.stop();
    await RecorderFixture.instance.finish();
    expect(legacy.onResult).not.toHaveBeenCalled();

    const settling = new UnaryWhisperProvider(transcribe, { settleEmptyCapture: true });
    settling.onResult = vi.fn();
    await settling.start();
    settling.stop();
    await RecorderFixture.instance.finish();
    expect(settling.onResult).toHaveBeenCalledExactlyOnceWith("");
    expect(transcribe).not.toHaveBeenCalled();
  });

  it("discards deferred recorder callbacks on teardown only for the host that requests it", async () => {
    const transcribe = vi.fn(async () => "received");
    const discarding = new UnaryWhisperProvider(transcribe, { discardOnDispose: true });
    await discarding.start();
    let recorder = RecorderFixture.instance;
    discarding.dispose();
    await recorder.finish("ignored");
    expect(discarding.getLastTurnAudio()).toBeNull();
    expect(transcribe).not.toHaveBeenCalled();

    const flushing = new UnaryWhisperProvider(transcribe);
    await flushing.start();
    recorder = RecorderFixture.instance;
    flushing.dispose();
    await recorder.finish("kept");
    expect(transcribe).toHaveBeenCalledOnce();
    expect(stopTrack).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["NotAllowedError", "microphone_permission_denied", "authorization", false],
    ["NotReadableError", "microphone_device_busy", "dependency", true],
  ] as const)("classifies microphone startup %s without exposing browser details", async (name, code, category, retry) => {
    const getUserMedia = vi.fn().mockRejectedValue(Object.assign(new Error("private browser detail"), { name }));
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });
    const provider = new UnaryWhisperProvider(vi.fn(async () => ""));
    provider.onError = vi.fn();

    await provider.start();

    expect(provider.onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "capture",
      code,
      category,
      retry,
      message: expect.any(String),
    }));
    expect(JSON.stringify(vi.mocked(provider.onError).mock.calls[0]?.[0])).not.toContain("private browser detail");
  });

  it("classifies an unavailable microphone API as a secure-context failure", async () => {
    vi.stubGlobal("navigator", { mediaDevices: undefined });
    const provider = new UnaryWhisperProvider(vi.fn(async () => ""));
    provider.onError = vi.fn();

    await provider.start();

    expect(provider.onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "capture",
      code: "microphone_secure_context_required",
      category: "dependency",
      retry: false,
      message: expect.any(String),
    }));
  });
});
