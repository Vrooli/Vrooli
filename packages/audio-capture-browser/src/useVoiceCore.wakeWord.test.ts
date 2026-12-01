import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useVoiceCore } from "./useVoiceCore";
import { acquireMicStream, getActiveMicLeases, type MicLease } from "./voice/micOwnership";
import type { VoiceCoreServices } from "./voice/services";
import { createWakeWordEngine, PassiveListener, type PassiveListenerOpts } from "./voice/wakeword";

vi.mock("./voice/sharedAudioContext", () => ({
  getSharedAudioContext: () => context,
  ensureRunningSharedAudioContext: async () => context,
  suspendSharedAudioContext: vi.fn(),
  armIdleSuspend: vi.fn(),
  keepAudioContextAwake: vi.fn(),
}));

const context = {
  state: "running",
  sampleRate: 48_000,
  createMediaStreamSource: vi.fn((mediaStream: MediaStream) => ({ mediaStream, disconnect: vi.fn() })),
};

function setMicrophone(getUserMedia: () => Promise<MediaStream>) {
  vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { mediaDevices: { getUserMedia } }));
}

class FixturePassiveListener extends PassiveListener {
  constructor(opts: PassiveListenerOpts) {
    super({
      ...opts,
      seams: {
        createCapturePipeline: () => ({
          analyser: { fftSize: 2048, getFloatTimeDomainData: () => {} } as AnalyserNode,
          nodes: [],
        }),
      },
    });
  }
}

const services: VoiceCoreServices = {
  PcmVoiceStreamProvider: class { dispose() {} } as unknown as VoiceCoreServices["PcmVoiceStreamProvider"],
  WhisperProvider: class { dispose() {} } as unknown as VoiceCoreServices["WhisperProvider"],
  transcribeAudio: vi.fn(),
  transcribeAudioBypassFilter: vi.fn(),
  playRecordingStartCue: vi.fn(),
  playRecordingStopCue: vi.fn(),
  playRecordingFaultCue: vi.fn(),
  createAudioFilterChain: vi.fn((_ctx, source) => ({
    analyser: { fftSize: 128, getFloatTimeDomainData: (data: Float32Array) => data.fill(0) } as AnalyserNode,
    filteredStream: source.mediaStream,
    nodes: [],
  })),
  getVoiceStreamConfig: async () => ({}),
  getWakeWordConfig: async () => ({
    configured: true,
    template: { label: "Hello Vrooli", samples: [{ audio: new Uint8Array() }], updatedAt: "2026-11-30" },
  }),
  bytesToFeatures: async () => ({
    kind: "mfcc-v1", data: [[1, 2, 3], [3, 2, 1]], sampleRate: 16_000, durationSec: 0.8,
  }),
  createWakeWordEngine,
  PassiveListener: FixturePassiveListener,
};

function mediaFixture() {
  const track = Object.assign(new EventTarget(), { readyState: "live", stop: vi.fn() });
  const stream = { getTracks: () => [track] } as unknown as MediaStream;
  return { track, stream };
}

function voiceOptions(overrides: Partial<Parameters<typeof useVoiceCore>[0]> = {}): Parameters<typeof useVoiceCore>[0] {
  return {
    services,
    capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
    voiceEnabled: true,
    voiceLanguage: "en",
    vadSilenceTimeoutMs: 900,
    persistentMode: false,
    wakeWordEnabled: true,
    segmentSilenceMs: 900,
    onTranscript: vi.fn(),
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("useVoiceCore passive microphone", () => {
  it("loads a newly enrolled wake word when enabled in an already-open composer", async () => {
    const getWakeWordConfig = vi.fn(services.getWakeWordConfig)
      .mockResolvedValueOnce({ configured: false, template: null });
    const baseOptions = voiceOptions({ services: { ...services, getWakeWordConfig } });
    const { result, rerender } = renderHook(
      ({ enabled }) => useVoiceCore({ ...baseOptions, wakeWordEnabled: enabled }),
      { initialProps: { enabled: false } },
    );
    await waitFor(() => expect(result.current.supported).toBe(true));
    expect(result.current.wakeWordConfigured).toBe(false);
    // The administrator saves the samples before enabling the feature.
    getWakeWordConfig.mockReset().mockImplementation(services.getWakeWordConfig);
    rerender({ enabled: true });
    await waitFor(() => expect(result.current.wakeWordConfigured).toBe(true));
    expect(getWakeWordConfig).toHaveBeenCalledOnce();
  });

  it("opens live capture only after a local match and releases the passive track first", async () => {
    const passive = mediaFixture();
    const active = mediaFixture();
    const getUserMedia = vi.fn()
      .mockResolvedValueOnce(passive.stream)
      .mockImplementationOnce(async () => {
        expect(passive.track.stop).toHaveBeenCalledOnce();
        expect(getActiveMicLeases()).toHaveLength(0);
        return active.stream;
      });
    setMicrophone(getUserMedia);

    let now = 1_000;
    let frame: FrameRequestCallback | undefined;
    vi.spyOn(performance, "now").mockImplementation(() => now);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { frame = callback; return 1; });
    vi.stubGlobal("cancelAnimationFrame", () => { frame = undefined; });
    let rms = 0;
    let feed: (input: Float32Array) => void = () => {};
    class SignalListener extends PassiveListener {
      constructor(opts: PassiveListenerOpts) {
        super({ ...opts, seams: {
          createCapturePipeline: (_context, _source, ring) => {
            feed = (input) => ring.write(input);
            return {
              analyser: {
                fftSize: 128,
                getFloatTimeDomainData: (out: Float32Array) => out.fill(rms),
              } as AnalyserNode,
              nodes: [],
            };
          },
        } });
      }
    }
    class Provider {
      private lease?: MicLease;
      async start() { this.lease = await acquireMicStream("voice-stream", { audio: true }); }
      dispose() { this.lease?.release("unmount"); }
      getStream() { return this.lease?.stream ?? null; }
    }
    const engine = createWakeWordEngine();
    const compare = vi.spyOn(engine, "compareBest")
      .mockReturnValueOnce({ score: 0.1, isMatch: false })
      .mockReturnValueOnce({ score: 0.9, isMatch: true });
    const { result } = renderHook(() => useVoiceCore(voiceOptions({
      services: {
        ...services,
        createWakeWordEngine: () => engine,
        PassiveListener: SignalListener,
        PcmVoiceStreamProvider: Provider as unknown as VoiceCoreServices["PcmVoiceStreamProvider"],
      },
    })));
    await waitFor(() => expect(result.current.wakeWordConfigured).toBe(true));
    await act(async () => result.current.prepareRecording());

    const tone = Float32Array.from({ length: 4_800 }, (_, index) => 0.2 * Math.sin(index * Math.PI / 40));
    const quiet = new Float32Array(tone.length);
    const advance = (durationMs: number, input: Float32Array) => {
      rms = input === quiet ? 0 : 0.14;
      for (let elapsed = 0; elapsed < durationMs; elapsed += 100) {
        now += 100;
        feed(input);
        frame?.(now);
      }
    };
    act(() => {
      advance(700, quiet); // Calibrate against the room.
      advance(700, tone);
      advance(1_500, quiet);
    });
    expect(compare).toHaveBeenCalledOnce();
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(result.current.passiveListeningActive).toBe(true);

    await act(async () => {
      advance(700, tone);
      advance(1_000, quiet);
    });
    expect(compare).toHaveBeenCalledTimes(2);
    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(result.current.passiveListeningActive).toBe(false);
    expect(getActiveMicLeases().map(({ owner }) => owner)).toEqual(["voice-stream"]);
    expect(result.current.voiceState).toBe("recording");
  });

  it.each(["hidden", "pagehide", "freeze"])("discards permission granted after %s and waits for fresh mic intent", async (event) => {
    const stale = mediaFixture();
    const fresh = mediaFixture();
    let resolvePermission!: (stream: MediaStream) => void;
    const getUserMedia = vi.fn()
      .mockImplementationOnce(() => new Promise<MediaStream>((resolve) => { resolvePermission = resolve; }))
      .mockResolvedValueOnce(fresh.stream);
    vi.stubGlobal("requestAnimationFrame", vi.fn(() => 1));
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    setMicrophone(getUserMedia);
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");

    const { result } = renderHook(() => useVoiceCore(voiceOptions()));
    await waitFor(() => expect(result.current.wakeWordConfigured).toBe(true));
    act(() => result.current.prepareRecording());
    expect(getUserMedia).toHaveBeenCalledTimes(1);

    await act(async () => {
      if (event === "hidden") {
        visibility.mockReturnValue("hidden");
        document.dispatchEvent(new Event("visibilitychange"));
      } else {
        (event === "pagehide" ? window : document).dispatchEvent(new Event(event));
      }
      resolvePermission(stale.stream);
    });
    expect(stale.track.stop).toHaveBeenCalledOnce();
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(result.current.passiveListeningActive).toBe(false);

    act(() => {
      visibility.mockReturnValue("visible");
      window.dispatchEvent(new Event("pageshow"));
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(getUserMedia).toHaveBeenCalledTimes(1);
    await act(async () => result.current.prepareRecording());
    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(getActiveMicLeases().map(({ owner }) => owner)).toEqual(["passive-wake-word"]);
    expect(result.current.passiveListeningActive).toBe(true);
    act(() => result.current.releaseMicrophone());
    expect(fresh.track.stop).toHaveBeenCalledOnce();
    expect(result.current.passiveListeningActive).toBe(false);
    expect(getActiveMicLeases()).toHaveLength(0);
  });
});
