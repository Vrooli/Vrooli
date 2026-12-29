import { Blob as NodeBlob } from "node:buffer";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { endMicrophoneTrack } from "../../test-utils/trackEnded";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { MAX_ENROLL_CLIP_MS, recordEnrollmentClip } from "./speakerEnrollmentRecorder";
import { recordWakeWordSample } from "./wakeWordRecorder";

const mp4 = Uint8Array.of(0, 0, 0, 24, 102, 116, 121, 112, 77, 52, 65, 32);
const webm = Uint8Array.of(0x1a, 0x45, 0xdf, 0xa3, 1, 2, 3, 4);
const ogg = Uint8Array.of(79, 103, 103, 83, 1, 2, 3, 4);
const recorderError = new Error("fixture recorder failure");
let bytes = webm;
let mime = "audio/webm;codecs=opus";
let supported = mime;
const last: { recorder?: FakeRecorder } = {};
let track: FakeTrack;
let getUserMedia: ReturnType<typeof vi.fn>;
let fail: "constructor" | "start" | "stop" | "no-stop-event" | undefined;

class FakeTrack extends EventTarget {
  readonly readyState = "live";
  stop = vi.fn();
  getSettings() { return { sampleRate: 44_100 }; }
}

class FakeRecorder {
  static isTypeSupported(type: string) { return type === supported; }
  mimeType = mime;
  state = "inactive";
  ondataavailable: ((ev: { data: NodeBlob }) => void) | null = null;
  onstop: (() => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(_stream: MediaStream, readonly options?: MediaRecorderOptions) {
    if (fail === "constructor") throw recorderError;
    last.recorder = this;
  }

  start() {
    if (fail === "start") throw recorderError;
    this.state = "recording";
  }

  stop = vi.fn(() => {
    if (fail === "stop") throw recorderError;
    this.state = "inactive";
    if (fail === "no-stop-event") return;
    void Promise.resolve().then(() => {
      this.ondataavailable?.({ data: new NodeBlob([bytes], { type: mime }) });
      this.onstop?.();
    });
  });
}

beforeEach(() => {
  vi.useFakeTimers();
  fail = undefined;
  delete last.recorder;
  mime = "audio/webm;codecs=opus";
  supported = mime;
  bytes = webm;
  track = new FakeTrack();
  getUserMedia = vi.fn().mockResolvedValue({ getTracks: () => [track], getAudioTracks: () => [track] });
  vi.stubGlobal("MediaRecorder", FakeRecorder);
  vi.stubGlobal("Blob", NodeBlob);
  vi.stubGlobal("AudioContext", class {
    readonly sampleRate = 48_000;
    close() { return Promise.resolve(); }
  });
  Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia } });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("admin enrollment recorder", () => {
  it("keeps original MP4 bytes and labels them AAC for both enrollment paths", async () => {
    bytes = mp4;
    mime = "audio/mp4";
    supported = "audio/mp4;codecs=mp4a.40.2";
    const speaker = await recordEnrollmentClip();
    speaker.stop();
    expect(await speaker.done).toEqual({ audio: mp4, format: AudioFormat.AAC });
    const wake = await recordWakeWordSample();
    wake.stop();
    expect(await wake.done).toEqual({ audio: mp4, format: AudioFormat.AAC, sampleRateHz: 44_100 });
    expect(getUserMedia).toHaveBeenNthCalledWith(1, { audio: true });
    expect(getUserMedia).toHaveBeenNthCalledWith(2, {
      audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
    });
  });

  it.each([
    [webm, "audio/webm;codecs=opus", AudioFormat.WEBM],
    [ogg, "audio/ogg;codecs=opus", AudioFormat.OGG],
  ] as const)("preserves supported native bytes at the automatic cap (%s)", async (source, type, format) => {
    bytes = source;
    mime = "audio/webm";
    supported = type;
    const speaker = await recordEnrollmentClip();
    expect(last.recorder?.options?.mimeType).toBe(type);
    await vi.advanceTimersByTimeAsync(MAX_ENROLL_CLIP_MS);
    expect(await speaker.done).toEqual({ audio: source, format });
    speaker.stop();
    expect(last.recorder?.stop).toHaveBeenCalledTimes(1);
    expect(track.stop).toHaveBeenCalledTimes(1);
  });

  it("auto-stops wake-word samples at three seconds", async () => {
    const handle = await recordWakeWordSample();
    await vi.advanceTimersByTimeAsync(2999);
    expect(last.recorder?.stop).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(await handle.done).toEqual({ audio: webm, format: AudioFormat.WEBM, sampleRateHz: 44_100 });
    expect(track.stop).toHaveBeenCalledTimes(1);
  });

  it.each(["constructor", "start"] as const)("releases the microphone when %s fails", async (mode) => {
    fail = mode;
    const recording = mode === "start" ? recordWakeWordSample() : recordEnrollmentClip();
    await expect(recording).rejects.toThrow(recorderError);
    expect(track.stop).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("refuses browsers with no supported enrollment container before asking for a mic", async () => {
    supported = "audio/unknown";
    await expect(recordEnrollmentClip()).rejects.toThrow(/supported audio format/i);
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it("does not treat default MP4 encoding as proof of AAC", async () => {
    supported = "audio/mp4";
    await expect(recordWakeWordSample()).rejects.toThrow(/supported audio format/i);
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it("rejects MP4 if the recorder actually reports Opus", async () => {
    supported = "audio/mp4;codecs=mp4a.40.2";
    mime = "audio/mp4;codecs=opus";
    bytes = mp4;
    const handle = await recordEnrollmentClip();
    handle.stop();
    await expect(handle.done).rejects.toThrow(/without supported AAC/);
    expect(track.stop).toHaveBeenCalledTimes(1);
  });

  it("rejects empty captures and refuses a format that only claims WebM in metadata", async () => {
    for (const source of [new Uint8Array(), Uint8Array.of(1, 2, 3, 4)]) {
      bytes = source;
      const handle = await recordEnrollmentClip();
      handle.stop();
      await expect(handle.done).rejects.toThrow(/no audio|unsupported recording format/i);
    }
    expect(track.stop).toHaveBeenCalledTimes(2);
  });

  it.each(["stop", "no-stop-event"] as const)("cleans up a recorder that fails during %s", async (mode) => {
    fail = mode;
    const handle = await recordEnrollmentClip();
    const failed = expect(handle.done).rejects.toThrow(/record/i);
    handle.stop();
    await vi.runAllTimersAsync();
    await failed;
    expect(track.stop).toHaveBeenCalledTimes(1);
  });

  it("releases the mic and discards audio after a recorder error or track ending", async () => {
    const failed = await recordWakeWordSample();
    last.recorder?.onerror?.();
    await expect(failed.done).rejects.toThrow(/record/i);
    const ended = await recordWakeWordSample();
    endMicrophoneTrack(track, "wake-word-enrollment");
    await expect(ended.done).rejects.toThrow(/record/i);
    expect(track.stop).toHaveBeenCalledTimes(2);
  });

  it("discards a permission result that arrives after cancellation", async () => {
    let allow: (stream: unknown) => void = () => {};
    const permission = new Promise<unknown>((resolve) => { allow = resolve; });
    getUserMedia.mockReturnValueOnce(permission);
    const attempt = new AbortController();
    const pending = recordWakeWordSample(attempt.signal);
    attempt.abort();
    allow({ getTracks: () => [track] });
    await expect(pending).rejects.toHaveProperty("name", "AbortError");
    expect(track.stop).toHaveBeenCalledTimes(1);
    expect(last.recorder).toBeUndefined();
  });

  it("discards an active capture after cancellation, even when native events arrive later", async () => {
    const attempt = new AbortController();
    const handle = await recordEnrollmentClip(undefined, attempt.signal);
    const canceled = expect(handle.done).rejects.toHaveProperty("name", "AbortError");
    attempt.abort();
    await canceled;
    expect(last.recorder?.stop).toHaveBeenCalledTimes(1);
    expect(track.stop).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
  });
});
