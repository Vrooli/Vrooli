import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { _resetMicOwnershipForTesting, getActiveMicLeases } from "../micOwnership";
import { PassiveListener, type PassiveListenerSeams, type WakeWordCaptureHandoff } from "./passiveListener";
import type { WakeWordEngine, WakeWordTemplate } from "./types";

vi.mock("../audioUtils", () => ({
  AudioRingBuffer: class {
    sampleRate: number;
    constructor(_seconds: number, sampleRate: number) { this.sampleRate = sampleRate; }
    mark() { return 0; }
    extractSinceMark() { return new Float32Array(0); }
  },
  createPassiveCapturePipeline: () => ({ analyser: { fftSize: 2048, getFloatTimeDomainData: () => {} }, nodes: [] }),
  downsample: (samples: Float32Array) => samples,
}));
vi.mock("../vad", () => ({
  createPassiveVadRefs: () => ({ state: "calibrating", recordingStart: 0 }),
  vadTick: () => null,
}));

function fakeAudioContext(throwOnSource = false) {
  return {
    state: "running" as AudioContextState,
    sampleRate: 48_000,
    resume: vi.fn().mockResolvedValue(undefined),
    close: vi.fn().mockResolvedValue(undefined),
    createMediaStreamSource: vi.fn(() => {
      if (throwOnSource) throw new Error("createMediaStreamSource failed");
      return { connect: vi.fn(), disconnect: vi.fn() };
    }),
  };
}

function installGetUserMedia() {
  const track = {
    readyState: "live" as MediaStreamTrackState,
    muted: false,
    kind: "audio",
    stop: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  };
  const stream = { getTracks: () => [track] } as unknown as MediaStream;
  const getUserMedia = vi.fn().mockResolvedValue(stream);
  Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia } });
  return { getUserMedia, stop: track.stop };
}

const seams: PassiveListenerSeams = {
  createRingBuffer: (_seconds, sampleRate) => ({ sampleRate, mark: () => 0, extractSinceMark: () => new Float32Array(0) } as never),
  createCapturePipeline: () => ({ analyser: { fftSize: 2048, getFloatTimeDomainData: () => {} } as never, nodes: [] }),
  downsample: (samples) => samples,
  createVadRefs: () => ({ state: "calibrating", recordingStart: 0 } as never),
  vadTick: () => null,
};

const engine: WakeWordEngine = {
  extractFeatures: vi.fn(),
  compare: vi.fn(),
  compareBest: vi.fn(),
  calibrate: vi.fn(),
} as unknown as WakeWordEngine;
const template = { samples: [], label: "Hey Test", threshold: 0.5, updatedAt: 0, calibration: null } as unknown as WakeWordTemplate;

describe("package-owned PassiveListener mic lifecycle", () => {
  it("reports a completed unmatched utterance without a handoff and keeps listening", async () => {
    installGetUserMedia();
    let now = 1_000;
    let frame!: FrameRequestCallback;
    vi.spyOn(performance, "now").mockImplementation(() => now);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { frame = callback; return 1; });
    const onUnmatchedSpeech = vi.fn();
    const onWakeWordDetected = vi.fn();
    const listener = new PassiveListener({
      engine, template, onError: vi.fn(), onWakeWordDetected, onUnmatchedSpeech, captureCommand: true,
      seams: {
        ...seams,
        vadTick: (vad, _rms, tick) => {
          if (tick === 1_000) vad.state = "waitingForSpeech";
          if (tick === 1_100 || tick === 1_500) vad.state = "speechDetected";
          return tick === 1_200 || tick === 2_100 ? "segment-boundary" : null;
        },
      },
    });
    await listener.start();
    for (now of [1_100, 1_200, 1_500]) frame(now);
    expect(onUnmatchedSpeech).not.toHaveBeenCalled();
    now = 2_100;
    frame(now);
    expect(onUnmatchedSpeech).toHaveBeenCalledExactlyOnceWith();
    expect(onWakeWordDetected).not.toHaveBeenCalled();
    expect(getActiveMicLeases()).toHaveLength(1);
    listener.dispose();
  });

  beforeEach(() => {
    vi.stubGlobal("AudioContext", vi.fn(() => fakeAudioContext()));
    vi.stubGlobal("requestAnimationFrame", vi.fn(() => 1));
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
  });
  afterEach(() => {
    _resetMicOwnershipForTesting();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("acquires and releases its passive lease", async () => {
    installGetUserMedia();
    const onMicReleased = vi.fn();
    const listener = new PassiveListener({
      engine, template, onWakeWordDetected: vi.fn(), onError: vi.fn(), onMicReleased,
      audioContext: fakeAudioContext() as unknown as AudioContext, seams,
    });

    await listener.start();
    expect(getActiveMicLeases().map((lease) => lease.owner)).toEqual(["passive-wake-word"]);

    listener.dispose("toggle-off");
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(onMicReleased).toHaveBeenCalledWith("toggle-off");
  });

  it("releases a stream if audio setup fails after getUserMedia", async () => {
    const { stop } = installGetUserMedia();
    const onError = vi.fn();
    const listener = new PassiveListener({
      engine, template, onWakeWordDetected: vi.fn(), onError, seams,
      audioContext: fakeAudioContext(true) as unknown as AudioContext,
    });

    await listener.start();
    expect(stop).toHaveBeenCalledTimes(1);
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(onError).toHaveBeenCalledTimes(1);
  });

  it("reports denied microphone access without retaining a lease", async () => {
    const getUserMedia = vi.fn().mockRejectedValue(new Error("Permission denied"));
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia } });
    const onError = vi.fn();
    const listener = new PassiveListener({ engine, template, onWakeWordDetected: vi.fn(), onError, seams });

    await listener.start();
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(onError).toHaveBeenCalledTimes(1);
  });

  it.each(["paused", "joined"])("retains exact %s command samples while live capture starts on the same lease", async (mode) => {
    const { AudioRingBuffer } = await vi.importActual<typeof import("../audioUtils")>("../audioUtils");
    const { getUserMedia, stop } = installGetUserMedia();
    let now = 1_000;
    let frame: FrameRequestCallback | undefined;
    let write: ((samples: Float32Array) => void) | undefined;
    let handoff: WakeWordCaptureHandoff | undefined;
    const compareBest = vi.fn(() => ({ score: 0.98, isMatch: true }));
    const extractFeatures = vi.fn(() => ({ kind: "mfcc-v1" as const, data: [], sampleRate: 16_000, durationSec: 1 }));
    vi.spyOn(performance, "now").mockImplementation(() => now);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { frame = callback; return 1; });
    const listener = new PassiveListener({
      engine: {
        ...engine, compareBest, extractFeatures,
        ...(mode === "joined" ? { matchPrefix: (pcm: Float32Array) => pcm.length >= 6 ? 4 : undefined } : {}),
      },
      template,
      captureCommand: true,
      onError: vi.fn(),
      onWakeWordDetected: (_stream, next) => { handoff = next; },
      audioContext: { ...fakeAudioContext(), sampleRate: 16_000 } as unknown as AudioContext,
      seams: {
        ...seams,
        createRingBuffer: (seconds, rate) => new AudioRingBuffer(seconds, rate),
        createCapturePipeline: (_ctx, _source, _ring, writeFrame) => {
          write = writeFrame;
          return { analyser: { fftSize: 128, getFloatTimeDomainData: () => {} } as AnalyserNode, nodes: [] };
        },
        vadTick: (vad, _rms, tick) => {
          if (tick === 1_000) vad.state = "waitingForSpeech";
          if (tick === 1_100) vad.state = "speechDetected";
          if (mode === "paused" && tick === 1_500) {
            vad.state = "watchingSilence";
            vad.silenceStart = tick;
            vad.silenceThreshold = 0.02;
          }
          return null;
        },
      },
    });
    await listener.start();
    const at = (tick: number, samples: number[]) => {
      now = tick;
      write?.(Float32Array.from(samples));
      frame?.(tick);
    };
    at(1_100, [1, 2]);
    at(1_500, [3, 4]);
    const pause = Array<number>(1600).fill(0);
    at(1_630, mode === "paused" ? pause : [5, 6]);
    if (mode === "paused") expect(extractFeatures).toHaveBeenCalledWith(Float32Array.from([1, 2, 3, 4]), 16_000);

    const claimed = handoff?.claim();
    expect(claimed).toBeDefined();
    expect(handoff?.claim()).toBeNull();
    expect(getActiveMicLeases().map(({ owner }) => owner)).toEqual(["voice-stream"]);
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(stop).not.toHaveBeenCalled();

    // The first command samples arrive while the provider restores its journal.
    write?.(Float32Array.from(mode === "paused" ? [5, 6, 7] : [7]));
    const output: number[] = [];
    const capture = await claimed!.captureFactory(claimed!.lease.stream, (samples) => output.push(...samples));
    write?.(Float32Array.from([8, 9]));
    expect(output).toEqual(mode === "paused" ? [...pause, 5, 6, 7, 8, 9] : [5, 6, 7, 8, 9]);
    capture.stop();
    claimed!.lease.release("manual-stop");
    expect(stop).toHaveBeenCalledOnce();
    expect(getActiveMicLeases()).toHaveLength(0);
  });

  it.each([
    [80, 10, 16000], [100, 10, 16000], [100, 50, 16000], [120, 10, 16000], [120, 50, 16000],
    [100, 50, 44100], [120, 10, 48000], [120, 37, 16000],
  ])(
    "checks a %i ms pause with %i ms already recorded at the first silent tick at %i Hz", async (pauseMs, observedMs, rate) => {
      const { AudioRingBuffer, downsample } = await vi.importActual<typeof import("../audioUtils")>("../audioUtils");
      const { createPassiveVadRefs, vadTick } = await vi.importActual<typeof import("../vad")>("../vad");
      const { MfccDtwEngine } = await import("./engine");
      installGetUserMedia();
      const samplesAt = (ms: number) => Math.round(ms * rate / 1000);
      const silence = (ms: number) => new Float32Array(samplesAt(ms));
      const phrase = silence(750).map((_, i) => {
        const t = i * 16_000 / rate;
        return 0.35 * Math.sin(t * (0.11 + 0.000014 * t));
      });
      const command = silence(320).map((_, i) => 0.4 * Math.cos(i * 0.29));
      const matcher = new MfccDtwEngine();
      const enrollment = new Float32Array([...silence(200), ...phrase, ...silence(10)]);
      const sample = matcher.extractFeatures(downsample(enrollment, rate, 16_000), 16_000);
      // A shorter pause may still qualify as a joined phrase. Isolate the
      // pause rule for that negative control only.
      const compareBest = vi.spyOn(matcher, "compareBest");
      let now = 1_000;
      let frame!: FrameRequestCallback;
      let write!: (samples: Float32Array) => void;
      let handoff: WakeWordCaptureHandoff | undefined;
      let latest = new Float32Array(128);
      vi.spyOn(performance, "now").mockImplementation(() => now);
      vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { frame = cb; return 1; });
      const listener = new PassiveListener({
        engine: pauseMs >= 100 ? matcher : {
          extractFeatures: matcher.extractFeatures.bind(matcher),
          compare: matcher.compare.bind(matcher),
          compareBest: matcher.compareBest.bind(matcher),
          calibrate: matcher.calibrate.bind(matcher),
        },
        template: { ...template, samples: [sample], threshold: 0.7 },
        captureCommand: true,
        onWakeWordDetected: (_, next) => { handoff = next; },
        onError: vi.fn(),
        audioContext: { ...fakeAudioContext(), sampleRate: rate } as unknown as AudioContext,
        seams: {
          ...seams, downsample, createVadRefs: createPassiveVadRefs, vadTick,
          createRingBuffer: (seconds, hz) => new AudioRingBuffer(seconds, hz),
          createCapturePipeline: (_ctx, _source, _ring, accept) => {
            write = accept!;
            const analyser = { fftSize: 128, getFloatTimeDomainData: (out: Float32Array) => out.set(latest) };
            return { analyser: analyser as unknown as AnalyserNode, nodes: [] };
          },
        },
      });
      await listener.start();
      const send = (samples: Float32Array) => {
        write(samples);
        latest = samples.slice(-128);
        now += samples.length * 1000 / rate;
        frame(now);
      };
      send(silence(600));
      send(phrase.slice(0, samplesAt(100)));
      send(new Float32Array([...phrase.slice(samplesAt(100)), ...silence(observedMs)]));
      const remaining = pauseMs - observedMs;
      if (remaining > 66) send(silence(66));
      const tail = remaining > 66 ? remaining - 66 : remaining;
      const head = 80 - tail;
      send(new Float32Array([...silence(tail), ...command.slice(0, samplesAt(head))]));
      if (pauseMs < 100) {
        expect(handoff).toBeUndefined();
        expect(compareBest).not.toHaveBeenCalled();
        listener.dispose();
        return;
      }
      expect(compareBest.mock.calls.length).toBeLessThanOrEqual(19);
      const claim = handoff?.claim();
      expect(claim).toBeDefined();
      const received: number[] = [];
      const capture = await claim!.captureFactory(claim!.lease.stream, chunk => received.push(...chunk));
      write(command.slice(samplesAt(head)));
      expect(received).toEqual([...silence(pauseMs), ...command]);
      capture.stop();
      claim!.lease.release("manual-stop");
    });

  it("keeps one passive lease across an accelerated hour of idle listening", async () => {
    installGetUserMedia();
    let now = 0;
    vi.spyOn(performance, "now").mockImplementation(() => {
      now += 1_000;
      return now;
    });
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", vi.fn((callback: FrameRequestCallback) => {
      frames.push(callback);
      return frames.length;
    }));

    const listener = new PassiveListener({
      engine, template, onWakeWordDetected: vi.fn(), onError: vi.fn(), seams,
      audioContext: fakeAudioContext() as unknown as AudioContext,
    });
    await listener.start();

    for (let second = 0; second < 3_600; second += 1) {
      const frame = frames.shift();
      expect(frame).toBeDefined();
      frame?.(now);
    }

    expect(getActiveMicLeases()).toHaveLength(1);
    expect(getActiveMicLeases()[0]?.owner).toBe("passive-wake-word");
    listener.dispose("unmount");
    expect(getActiveMicLeases()).toHaveLength(0);
  });
});
