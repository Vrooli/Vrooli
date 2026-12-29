import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createCanonicalPcmCapture } from "../pcmCapture";
import { holdSharedAudioContext } from "./sharedAudioContext";
import { UnaryWhisperProvider } from "./unaryWhisperProvider";

vi.mock("../pcmCapture", () => ({ createCanonicalPcmCapture: vi.fn() }));
vi.mock("./sharedAudioContext", () => ({
  ensureRunningSharedAudioContext: vi.fn(async () => ({ state: "running" })),
  holdSharedAudioContext: vi.fn(() => vi.fn()),
}));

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

  it.each(["degraded", "unrecognized", "rejected"])("keeps %s speech out of a text-only host", async speakerPolicy => {
    const transcribe = vi.fn().mockResolvedValueOnce({ text: "Send it", speakerPolicy, speakerPolicyCause: "insufficient_speech" })
      .mockResolvedValueOnce({ text: "Next turn", speakerPolicy: "applied" });
    const provider = new UnaryWhisperProvider(transcribe);
    provider.onResult = vi.fn();
    provider.onError = vi.fn();
    await provider.start();
    provider.stop();
    await RecorderFixture.instance.finish("first");
    expect(provider.onResult).not.toHaveBeenCalled();
    expect(provider.onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      code: speakerPolicy === "rejected" ? "speaker_rejected" : "speaker_review_required", retry: false,
    }));
    expect(vi.mocked(provider.onError).mock.calls[0]![0].speakerPolicyCause)
      .toBe(speakerPolicy === "unrecognized" ? undefined : "insufficient_speech");
    expect(provider.getLastTurnAudio()?.blob.size).toBeGreaterThan(0);
    await provider.start();
    provider.stop();
    await RecorderFixture.instance.finish("second");
    expect(provider.onResult).toHaveBeenCalledExactlyOnceWith("Next turn");
  });

  it("keeps repetition status only on the filtered turn", async () => {
    const transcribe = vi.fn()
      .mockResolvedValueOnce({ text: "", repetitionSuppressed: true })
      .mockResolvedValueOnce({ text: "next draft" });
    const provider = new UnaryWhisperProvider(transcribe);
    provider.onResult = vi.fn();
    await provider.start();
    provider.stop();
    await RecorderFixture.instance.finish("first");
    expect(provider.onResult).toHaveBeenLastCalledWith("");
    expect(provider.getLastTurnAudio()?.repetitionSuppressed).toBe(true);
    await provider.start();
    provider.stop();
    await RecorderFixture.instance.finish("second");
    expect(provider.onResult).toHaveBeenLastCalledWith("next draft");
    expect(provider.getLastTurnAudio()?.repetitionSuppressed).toBeUndefined();
  });

  it.each(["missing", "unsupported"])("records canonical WAV when WebM is %s", async mode => {
    vi.stubGlobal("MediaRecorder", mode === "missing" ? undefined : class {
      static isTypeSupported() { return false; }
    });
    const stop = vi.fn();
    vi.mocked(createCanonicalPcmCapture).mockImplementationOnce(async (_, mic, frame) => {
      expect(mic).toBe(stream);
      frame(new Float32Array(4800).fill(0.5), 48000);
      return { stop };
    });
    const transcribe = vi.fn(async (_blob: Blob) => ({ text: "speech" }));
    const provider = new UnaryWhisperProvider(transcribe);
    await provider.start();
    provider.stop();
    provider.dispose();
    expect(stop).toHaveBeenCalledOnce();
    expect(stopTrack).toHaveBeenCalledOnce();
    expect(stopTrack).toHaveBeenCalledBefore(transcribe);
    expect(vi.mocked(holdSharedAudioContext).mock.results.at(-1)?.value).toHaveBeenCalledOnce();
    const blob = transcribe.mock.calls[0]![0];
    expect(blob.type).toBe("audio/wav");
    expect(blob.size).toBe(44 + 1600 * 2);
  });

  it("releases the microphone if graph creation fails", async () => {
    vi.stubGlobal("MediaRecorder", undefined);
    vi.mocked(createCanonicalPcmCapture).mockRejectedValueOnce(new Error("graph failure"));
    const provider = new UnaryWhisperProvider(vi.fn());
    provider.onError = vi.fn();
    await provider.start();
    expect(provider.onError).toHaveBeenCalledWith(expect.objectContaining({ code: "capture_start_failed" }));
    expect(stopTrack).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBeNull();
  });

  it("discards a late graph after teardown", async () => {
    vi.stubGlobal("MediaRecorder", undefined);
    const stop = vi.fn();
    const transcribe = vi.fn();
    const provider = new UnaryWhisperProvider(transcribe);
    vi.mocked(createCanonicalPcmCapture).mockImplementationOnce(async (_, _mic, frame) => {
      provider.dispose();
      frame(new Float32Array(480), 48000);
      return { stop };
    });
    await provider.start();
    provider.stop();
    expect(stop).toHaveBeenCalledOnce();
    expect(stopTrack).toHaveBeenCalledOnce();
    expect(transcribe).not.toHaveBeenCalled();
  });

  it("flushes the final recorder chunk and releases the leased microphone before calling the adapter", async () => {
    const transcribe = vi.fn(async (blob: Blob) => {
      expect(blob.type).toBe("audio/webm");
      expect(blob.size).toBe(4);
      return { text: " received " };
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

  it.each(["success", "failure"])("ignores late transcription %s after disposal", async (outcome) => {
    let settle!: () => void;
    const transcribe = vi.fn(() => new Promise<{ text: string }>((resolve, reject) => {
      settle = () => outcome === "success" ? resolve({ text: "stale" }) : reject(new Error("stale"));
    }));
    const provider = new UnaryWhisperProvider(transcribe, { discardOnDispose: true });
    provider.onResult = vi.fn();
    provider.onError = vi.fn();
    await provider.start();
    provider.stop();
    const finishing = RecorderFixture.instance.finish("audio");
    expect(transcribe).toHaveBeenCalledOnce();
    provider.dispose();
    settle();
    await finishing;
    expect(provider.onResult).not.toHaveBeenCalled();
    expect(provider.onError).not.toHaveBeenCalled();
    expect(provider.getLastTurnAudio()).toBeNull();
  });

  it("settles an empty recorder only for the host that requests it", async () => {
    const transcribe = vi.fn(async () => ({ text: "unexpected" }));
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
    const transcribe = vi.fn(async () => ({ text: "received" }));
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
    const provider = new UnaryWhisperProvider(vi.fn(async () => ({ text: "" })));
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
    const provider = new UnaryWhisperProvider(vi.fn(async () => ({ text: "" })));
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
