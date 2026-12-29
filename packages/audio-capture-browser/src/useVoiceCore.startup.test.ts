import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useVoiceCore } from "./useVoiceCore";
import type { StreamMessageHandlers } from "./streamMessages";
import { createVoiceProviderFailure, type VoiceProviderFailure } from "./voice/types";
import type { VoiceCoreServices } from "./voice/services";
import type { TranscriptionProvider } from "./voice/types";

class StartFailProvider implements TranscriptionProvider {
  readonly markStartRequested = vi.fn();
  readonly start = vi.fn(async () => {
    throw new Error("capture device disappeared");
  });
  readonly stop = vi.fn();
  readonly dispose = vi.fn();
  readonly getStream = vi.fn(() => null);
  readonly getLastTurnAudio = vi.fn(() => null);
  readonly disposeLastTurn = vi.fn();
  readonly dropTail = vi.fn();
  onResult: ((text: string) => void) | null = null;
  onError: ((error: VoiceProviderFailure) => void) | null = null;
  onPartial: ((text: string, segmentLocal?: boolean) => void) | null = null;
  onStatus: ((status: { code: string; message: string }) => void) | null = null;
  onDiagnostic = null;
}

function services(provider: StartFailProvider): VoiceCoreServices {
  return {
    PcmVoiceStreamProvider: class {
      constructor() {
        return provider as unknown as InstanceType<VoiceCoreServices["PcmVoiceStreamProvider"]>;
      }
    } as unknown as VoiceCoreServices["PcmVoiceStreamProvider"],
    getVoiceStreamConfig: vi.fn(async () => ({})),
    getWakeWordConfig: vi.fn(async () => ({ configured: false, template: null })),
    transcribeAudio: vi.fn(async () => ""),
    transcribeAudioBypassFilter: vi.fn(async () => ""),
    createAudioFilterChain: vi.fn(() => ({ analyser: {} as AnalyserNode, filteredStream: {} as MediaStream, nodes: [] })),
    playRecordingStartCue: vi.fn(),
    playRecordingStopCue: vi.fn(),
    WhisperProvider: class {
      start = vi.fn();
      stop = vi.fn();
      dispose = vi.fn();
      getStream = vi.fn(() => null);
      getLastTurnAudio = vi.fn(() => null);
      disposeLastTurn = vi.fn();
      dropTail = vi.fn();
      onResult = null;
      onError = null;
    },
    bytesToFeatures: vi.fn(async () => ({ frames: [], sampleRate: 16_000 })),
    createWakeWordEngine: vi.fn(() => ({ sampleRate: 16_000 } as never)),
    PassiveListener: class {
      start = vi.fn(async () => {});
      dispose = vi.fn();
    },
  };
}

describe("useVoiceCore provider startup", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("recovers before opening the microphone when a host cannot snapshot its target", async () => {
    const provider = new StartFailProvider();
    const onTurnStart = vi.fn().mockImplementationOnce(() => { throw Error("stale field"); });
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900,
      deliveryMode: "turn", onTranscript: vi.fn(), onTurnStart,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => result.current.startRecording());
    expect(result.current.error).toBe("Dictation target unavailable");
    expect(provider.start).not.toHaveBeenCalled();
    await act(async () => result.current.startRecording());
    expect(provider.start).toHaveBeenCalledTimes(1);
  });

  it("previews pause boundaries, commits a revised whole turn once, and ignores superseded callbacks", async () => {
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true, preConnect: vi.fn(),
      recordVisibleTranscriptRevision: vi.fn(),
      onSegmentFinal: null as ((text: string, index: number) => void) | null,
    });
    provider.start.mockResolvedValue(undefined);
    const onTranscript = vi.fn(), onTurnStart = vi.fn();
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: true, wakeWordEnabled: false, segmentSilenceMs: 900,
      deliveryMode: "turn", onTranscript, onTurnStart,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => result.current.startRecording());
    const prior = provider.onResult;
    const segment = provider.onSegmentFinal;
    act(() => { segment?.("He hurt", 0); segment?.("his REST", 1); });
    expect(result.current.partialTranscript).toBe("He hurt his REST");
    expect(onTranscript).not.toHaveBeenCalled();
    act(() => { prior?.("He hurt his wrist."); prior?.("duplicate"); });
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("He hurt his wrist.");
    await act(async () => result.current.startRecording());
    act(() => {
      segment?.("stale", 0);
      prior?.("previous");
      provider.onResult?.("He hurt his wrist.");
    });
    expect(onTurnStart).toHaveBeenCalledTimes(2);
    expect(onTranscript.mock.calls).toEqual([["He hurt his wrist."], ["He hurt his wrist."]]);
  });

  it.each(["reject", "complete", "rewrite", "echo", "status", "accepted"])("holds verified segments until the turn can commit once (%s)", async outcome => {
    const audio = { blob: new Blob(["turn"]), durationMs: 800, mimeType: "audio/webm", capturedAt: Date.now() };
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true, preConnect: vi.fn(),
      recordVisibleTranscriptRevision: vi.fn(),
      getLastTurnAudio: vi.fn(() => audio),
      onSegmentRejected: null as ((index: number, score: number, threshold: number) => void) | null,
      onSegmentFinal: null as ((text: string, index: number, policy?: string) => void) | null,
      onSpeakerStatus: null as ((enabled: boolean, configured: boolean) => void) | null,
      onSegmentAccepted: null as ((index: number, score: number, threshold: number) => void) | null,
    });
    provider.start.mockResolvedValue(undefined);
    const onTranscript = vi.fn();
    const parseCommand = vi.fn(() => null);
    const recover = vi.fn(() => true);
    const bypass = vi.fn(async () => "Please do not send.");
    const { result } = renderHook(() => useVoiceCore({
      services: { ...services(provider), transcribeAudioBypassFilter: bypass }, parseCommand,
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: true, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript,
      onRecoveredTranscript: recover,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });
    act(() => {
      if (outcome === "status") provider.onSpeakerStatus?.(true, true);
      if (outcome === "accepted") provider.onSegmentAccepted?.(0, 0.7, 0.4);
      provider.onSegmentFinal?.("Please", 0, outcome === "status" || outcome === "accepted" ? undefined : "applied");
    });
    expect(onTranscript).not.toHaveBeenCalled();
    expect(parseCommand).not.toHaveBeenCalled();
    expect(result.current.partialTranscript).toBe("Please");
    act(() => {
      if (outcome === "reject") provider.onSegmentRejected?.(1, .2, .4);
      provider.onSegmentFinal?.("send.", 2, "applied");
      provider.onResult?.(outcome === "rewrite" ? "Please wait." : outcome === "echo" ? "" : "Please send.");
    });
    if (outcome === "reject") {
      expect(bypass).not.toHaveBeenCalled();
      await act(async () => { await result.current.retryWithoutFilter(); });
      expect(recover).toHaveBeenCalledExactlyOnceWith("Please do not send.");
      expect(onTranscript).not.toHaveBeenCalled();
      expect(parseCommand).not.toHaveBeenCalled();
    } else {
      const final = outcome === "rewrite" ? "Please wait." : "Please send.";
      expect(onTranscript).toHaveBeenCalledExactlyOnceWith(final);
      expect(parseCommand).toHaveBeenCalledExactlyOnceWith(final);
      expect(recover).not.toHaveBeenCalled();
    }
    expect(result.current.partialTranscript).toBe("");
  });

  it("stops preview, commands and insertion after a speaker gap until the next turn", async () => {
    const audio = { blob: new Blob(["turn"]), durationMs: 400, mimeType: "audio/webm", capturedAt: Date.now() };
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true,
      preConnect: vi.fn(),
      getLastTurnAudio: vi.fn(() => audio),
      onSegmentRejected: null as StreamMessageHandlers["onSegmentRejected"] | null,
      onSegmentFinal: null as ((text: string, index: number) => void) | null,
    });
    provider.start.mockResolvedValue(undefined);
    const onTranscript = vi.fn();
    const parseCommand = vi.fn(() => null);
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider), parseCommand,
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: true, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });
    let queued: FrameRequestCallback | undefined;
    const schedule = vi.fn((paint: FrameRequestCallback) => { queued = paint; return 41; });
    vi.stubGlobal("requestAnimationFrame", schedule);
    const cancel = vi.fn();
    vi.stubGlobal("cancelAnimationFrame", cancel);
    act(() => {
      provider.onPartial?.("Do not");
      provider.onSegmentRejected?.(0, 0.1, 0.4, "speaker_mismatch");
      provider.onPartial?.("Send");
      queued?.(0);
    });
    expect(cancel).toHaveBeenCalledWith(41);
    expect(schedule).toHaveBeenCalledOnce();
    expect(result.current.partialTranscript).toBe("");
    act(() => {
      provider.onSegmentFinal?.("Send", 1);
      provider.onResult?.("Send the invoice.");
    });
    expect(onTranscript).not.toHaveBeenCalled();
    expect(parseCommand).not.toHaveBeenCalled();
    expect(result.current.partialTranscript).toBe("");
    expect(result.current.rejectedAudio).toMatchObject({
      cause: "speaker-rejected", speakerPolicyCause: "speaker_mismatch", blob: audio.blob,
    });
    await act(async () => { await result.current.startRecording(); });
    act(() => provider.onResult?.("New turn."));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("New turn.");
  });

  it("keeps an interrupted retry available without delivering it into the next capture", async () => {
    const audio = { blob: new Blob(["first"]), durationMs: 400, mimeType: "audio/webm", capturedAt: Date.now() };
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true,
      preConnect: vi.fn(),
      getLastTurnAudio: vi.fn(() => audio),
      getStream: vi.fn(() => ({ getTracks: () => [], getAudioTracks: () => [] })),
    });
    provider.start.mockResolvedValue(undefined);
    let finish!: (value: string) => void;
    const transcribeAudio = vi.fn(() => new Promise<string>((resolve) => { finish = resolve; }));
    const onTranscript = vi.fn();
    const { result } = renderHook(() => useVoiceCore({
      services: { ...services(provider), transcribeAudio },
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });
    act(() => provider.onResult?.(""));
    expect(result.current.rejectedAudio).toMatchObject({ blob: audio.blob });
    let retry!: Promise<void>;
    act(() => { retry = result.current.retryWithoutFilter(); });
    expect(transcribeAudio).toHaveBeenCalledOnce();
    await act(async () => { await result.current.startRecording(); });
    await act(async () => {
      expect(result.current.voiceState).toBe("recording");
      finish("prior turn");
      await retry;
      await result.current.retryWithoutFilter();
    });
    expect(transcribeAudio).toHaveBeenCalledOnce();
    expect(onTranscript).not.toHaveBeenCalled();
    expect(result.current.rejectedAudio).toMatchObject({ blob: audio.blob, status: "idle" });
    act(() => provider.onResult?.("second turn"));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("second turn");
  });

  it("binds the review destination at start even if it changes before the empty result", async () => {
    const audio = { blob: new Blob(["first"]), durationMs: 400, mimeType: "audio/webm", capturedAt: Date.now() };
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true,
      preConnect: vi.fn(),
      getLastTurnAudio: vi.fn(() => audio),
    });
    provider.start.mockResolvedValue(undefined);
    const first = vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    const other = vi.fn(() => true);
    const onTranscript = vi.fn();
    const api = { ...services(provider), transcribeAudio: vi.fn(async () => "Send message.") };
    const { result, rerender } = renderHook((review: (text: string) => boolean) => useVoiceCore({
      services: api,
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900,
      onTranscript, onRecoveredTranscript: review,
    }), { initialProps: first });
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });
    rerender(other);
    act(() => provider.onResult?.(""));
    await act(async () => { await result.current.retryWithoutFilter(); });
    expect(result.current.rejectedAudio).toMatchObject({ status: "failed", blob: audio.blob });
    rerender(first);
    await act(async () => { await result.current.retryWithoutFilter(); });
    expect(first).toHaveBeenCalledTimes(2);
    expect(first).toHaveBeenCalledWith("Send message.");
    expect(other).not.toHaveBeenCalled();
    expect(onTranscript).not.toHaveBeenCalled();
    expect(result.current.rejectedAudio).toBeNull();
  });

  it("discards a queued interim paint when its segment commits", async () => {
    let pendingFrame: FrameRequestCallback | undefined;
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      pendingFrame = callback;
      return 41;
    });
    const cancelFrame = vi.fn();
    vi.stubGlobal("cancelAnimationFrame", cancelFrame);
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => true,
      preConnect: vi.fn(),
      onSegmentFinal: null as ((text: string, index: number) => void) | null,
      recordVisibleTranscriptRevision: vi.fn(),
    });
    provider.start.mockResolvedValue(undefined);
    const onTranscript = vi.fn();
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable: true }),
      voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: true, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });

    act(() => {
      provider.onPartial?.("old guess", true);
      expect(pendingFrame).toBeDefined();
      provider.onSegmentFinal?.("Hello.", 0);
      pendingFrame?.(0);
    });

    expect(cancelFrame).toHaveBeenCalledWith(41);
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("Hello.");
    expect(result.current.partialTranscript).toBe("");
  });

  it.each([false, true])("buffers a cold capture before readiness and respects persistent=%s", async (persistentMode) => {
    const streaming = new StartFailProvider();
    const batch = new StartFailProvider();
    const handoff = { claim: vi.fn(() => null), cancel: vi.fn() };
    const prepare = vi.fn(async () => handoff);
    let resolveProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    const probe = new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { resolveProbe = resolve; });
    const voiceServices: VoiceCoreServices = {
      ...services(streaming),
      prepareCaptureBeforeReadiness: prepare,
      WhisperProvider: class { constructor() { return batch; } } as unknown as VoiceCoreServices["WhisperProvider"],
    };
    const { result } = renderHook(() => useVoiceCore({
      services: voiceServices, capabilityCheck: () => probe, voiceEnabled: true, voiceLanguage: "en",
      vadSilenceTimeoutMs: 900, persistentMode, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript: vi.fn(),
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    let start!: Promise<void>;
    await act(async () => { start = result.current.startRecording(); });
    expect(prepare).toHaveBeenCalledOnce();
    expect(streaming.start).not.toHaveBeenCalled();
    expect(batch.start).not.toHaveBeenCalled();
    await act(async () => { resolveProbe({ whisperHealthy: true, streamingAvailable: false }); await start; });
    expect(streaming.start).not.toHaveBeenCalled();
    expect(handoff.cancel).toHaveBeenCalledOnce();
    if (persistentMode) {
      expect(batch.start).not.toHaveBeenCalled();
      expect(result.current.streamingDegradationNotice).toContain("No buffered or one-shot fallback");
    } else {
      expect(batch.start).toHaveBeenCalledWith(handoff);
    }
    expect(result.current.voiceState).toBe("idle");
  });

  it("hands the existing capture to one stream only after streaming readiness", async () => {
    const provider = Object.assign(new StartFailProvider(), {
      isStreamConnected: () => false,
      preConnect: vi.fn(),
    });
    const handoff = { claim: vi.fn(() => null), cancel: vi.fn() };
    let resolveProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    const probe = new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { resolveProbe = resolve; });
    const { result } = renderHook(() => useVoiceCore({
      services: { ...services(provider), prepareCaptureBeforeReadiness: async () => handoff },
      capabilityCheck: () => probe, voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: true, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript: vi.fn(),
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    let start!: Promise<void>;
    await act(async () => { start = result.current.startRecording(); });
    expect(provider.preConnect).not.toHaveBeenCalled();
    await act(async () => { resolveProbe({ whisperHealthy: true, streamingAvailable: true }); await start; });
    expect(provider.preConnect).toHaveBeenCalledExactlyOnceWith("en");
    expect(provider.start).toHaveBeenCalledWith(handoff);
  });

  it.each([false, true])("aborts a late cold permission result when readiness resolved first=%s", async (readyFirst) => {
    const streaming = new StartFailProvider();
    const batch = new StartFailProvider();
    const handoff = { claim: vi.fn(() => null), cancel: vi.fn() };
    let allowCapture!: (value: typeof handoff) => void;
    const prepare = vi.fn((signal: AbortSignal) => new Promise<typeof handoff>((resolve) => {
      allowCapture = resolve;
      expect(signal.aborted).toBe(false);
    }));
    let resolveProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    const probe = new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { resolveProbe = resolve; });
    const { result } = renderHook(() => useVoiceCore({
      services: { ...services(streaming), prepareCaptureBeforeReadiness: prepare,
        WhisperProvider: class { constructor() { return batch; } } as unknown as VoiceCoreServices["WhisperProvider"] },
      capabilityCheck: () => probe, voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript: vi.fn(),
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    let start!: Promise<void>;
    await act(async () => { start = result.current.startRecording(); });
    if (readyFirst) await act(async () => { resolveProbe({ whisperHealthy: true, streamingAvailable: false }); });
    await act(async () => { result.current.releaseMicrophone(); await start; });
    expect(prepare.mock.calls[0]?.[0].aborted).toBe(true);
    await act(async () => { allowCapture(handoff); resolveProbe({ whisperHealthy: true, streamingAvailable: false }); });
    expect(handoff.cancel).toHaveBeenCalledOnce();
    expect(handoff.claim).not.toHaveBeenCalled();
    expect(streaming.start).not.toHaveBeenCalled();
    expect(batch.start).not.toHaveBeenCalled();
    expect(result.current.voiceState).toBe("idle");
  });

  it("seals a short dictation at Stop and submits its captured opening after cold readiness", async () => {
    const batch = Object.assign(new StartFailProvider(), { markStopRequested: vi.fn() });
    batch.start.mockResolvedValue(undefined);
    const stream = { getTracks: () => [] } as unknown as MediaStream;
    batch.getStream.mockImplementation(() => stream as never);
    const seal = vi.fn();
    const handoff = { claim: vi.fn(() => null), cancel: vi.fn() };
    const prepare: NonNullable<VoiceCoreServices["prepareCaptureBeforeReadiness"]> = async (signal, ready) => {
      expect(signal.aborted).toBe(false);
      ready?.(stream, seal);
      return handoff;
    };
    let allow!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    const readiness = new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { allow = resolve; });
    const onTranscript = vi.fn();
    const { result } = renderHook(() => useVoiceCore({
      services: {
        ...services(new StartFailProvider()),
        prepareCaptureBeforeReadiness: prepare,
        WhisperProvider: class { constructor() { return batch; } } as unknown as VoiceCoreServices["WhisperProvider"],
      },
      capabilityCheck: () => readiness, voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
      persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript,
    }));
    await waitFor(() => expect(result.current.supported).toBe(true));
    let start!: Promise<void>;
    await act(async () => { start = result.current.startRecording(); });
    act(() => result.current.stopRecording());
    expect(seal).toHaveBeenCalledOnce();
    expect(batch.start).not.toHaveBeenCalled();
    await act(async () => {
      allow({ whisperHealthy: true, streamingAvailable: false });
      await start;
    });
    expect(batch.start).toHaveBeenCalledExactlyOnceWith(handoff);
    expect(batch.markStopRequested).toHaveBeenCalledExactlyOnceWith(expect.any(Number));
    expect(batch.stop).toHaveBeenCalledOnce();
    expect(result.current.voiceState).toBe("transcribing");
    act(() => batch.onResult?.("The complete opening words."));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("The complete opening words.");
  });

  it("starts capture before a slow capability probe resolves", async () => {
    const provider = new StartFailProvider();
    let resolveProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    const probe = new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => {
      resolveProbe = resolve;
    });
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      capabilityCheck: () => probe,
      voiceEnabled: true,
      voiceLanguage: "en",
      vadSilenceTimeoutMs: 900,
      persistentMode: false,
      wakeWordEnabled: false,
      segmentSilenceMs: 900,
      onTranscript: vi.fn(),
    }));

    await waitFor(() => expect(result.current.supported).toBe(true));
    let start: Promise<void> | undefined;
    await act(async () => {
      start = result.current.startRecording();
      await Promise.resolve();
    });
    expect(provider.start).toHaveBeenCalledOnce();
    expect(provider.markStartRequested).toHaveBeenCalledOnce();
    resolveProbe({ whisperHealthy: true, streamingAvailable: true });
    await act(async () => { await start; });
    await waitFor(() => expect(result.current.voiceState).toBe("idle"));
  });

  it("explains batch mode and picks up restored streaming without a page reload", async () => {
    vi.useFakeTimers();
    try {
      const streaming = Object.assign(new StartFailProvider(), {
        isStreamConnected: () => false,
        preConnect: vi.fn(),
      });
      const batch = new StartFailProvider();
      streaming.start.mockResolvedValue(undefined);
      batch.start.mockResolvedValue(undefined);
      let streamingAvailable = false;
      const { result, unmount } = renderHook(() => useVoiceCore({
        services: {
          ...services(streaming),
          WhisperProvider: class { constructor() { return batch; } } as unknown as VoiceCoreServices["WhisperProvider"],
        },
        capabilityCheck: async () => ({ whisperHealthy: true, streamingAvailable }),
        voiceEnabled: true, voiceLanguage: "en", vadSilenceTimeoutMs: 900,
        persistentMode: false, wakeWordEnabled: false, segmentSilenceMs: 900, onTranscript: vi.fn(),
      }));
      await act(async () => {});
      await act(async () => { await result.current.startRecording(); });
      expect(batch.start).toHaveBeenCalledOnce();
      expect(result.current.fallbackNotice).toContain("Text will appear after you stop recording");
      expect(streaming.start).not.toHaveBeenCalled();

      streamingAvailable = true;
      await act(async () => { await vi.advanceTimersByTimeAsync(25_000); });
      await act(async () => { await result.current.startRecording(); });
      expect(batch.dispose).toHaveBeenCalledOnce();
      expect(streaming.start).toHaveBeenCalledOnce();
      expect(result.current.fallbackNotice).toBeNull();
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("returns to idle with an explicit error when capture startup rejects", async () => {
    const provider = new StartFailProvider();
    provider.start.mockRejectedValue(Object.assign(new Error("capture device disappeared"), { code: "capture_start_failed" }));
    const onProviderFailure = vi.fn();
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      voiceEnabled: true,
      voiceLanguage: "en",
      vadSilenceTimeoutMs: 900,
      persistentMode: false,
      wakeWordEnabled: false,
      segmentSilenceMs: 900,
      onTranscript: vi.fn(),
      onProviderFailure,
    }));

    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => {
      await result.current.startRecording();
    });

    await waitFor(() => expect(result.current.voiceState).toBe("idle"));
    expect(result.current.error).toBe("Voice input could not start. Check microphone access and try again.");
    expect(provider.start).toHaveBeenCalledOnce();
    expect(provider.dispose).toHaveBeenCalledOnce();
    expect(onProviderFailure).toHaveBeenCalledExactlyOnceWith({
      source: "capture",
      code: "capture_start_failed",
      category: "internal",
      retry: true,
      message: expect.any(String),
    });
  });

  it("reports transcription failures with stable fields and keeps raw details out of diagnostics", async () => {
    const provider = new StartFailProvider();
    provider.start.mockResolvedValue(undefined);
    const onProviderFailure = vi.fn();
    const consoleWarn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      voiceEnabled: true,
      voiceLanguage: "en",
      vadSilenceTimeoutMs: 900,
      persistentMode: false,
      wakeWordEnabled: false,
      segmentSilenceMs: 900,
      onTranscript: vi.fn(),
      onProviderFailure,
    }));

    try {
      await waitFor(() => expect(result.current.supported).toBe(true));
      await act(async () => { await result.current.startRecording(); });
      act(() => { provider.onError?.(createVoiceProviderFailure("transcription_failed")); });

      expect(onProviderFailure).toHaveBeenCalledExactlyOnceWith({
        source: "transcription",
        code: "transcription_failed",
        category: "dependency",
        retry: true,
        message: expect.any(String),
      });
      expect(consoleWarn).not.toHaveBeenCalled();
      expect(result.current.error).toContain("Durable transcription failed");
      expect(provider.dispose).toHaveBeenCalledOnce();
    } finally {
      consoleWarn.mockRestore();
    }
  });

  it("reports an unavailable speech dependency before a provider is created", async () => {
    const provider = new StartFailProvider();
    const handoff = { claim: vi.fn(() => null), cancel: vi.fn() };
    const onProviderFailure = vi.fn();
    const capabilityCheck = vi.fn(async () => ({
      whisperHealthy: false,
      streamingAvailable: false,
      capabilityReason: "private probe detail",
    }));
    const { result } = renderHook(() => useVoiceCore({
      services: { ...services(provider), prepareCaptureBeforeReadiness: async () => handoff },
      capabilityCheck,
      voiceEnabled: true,
      voiceLanguage: "en",
      vadSilenceTimeoutMs: 900,
      persistentMode: false,
      wakeWordEnabled: false,
      segmentSilenceMs: 900,
      onTranscript: vi.fn(),
      onProviderFailure,
    }));

    await act(async () => { await result.current.startRecording(); });

    expect(result.current.error).toBe("private probe detail");
    expect(provider.start).not.toHaveBeenCalled();
    expect(onProviderFailure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "transcription",
      code: "transcription_unavailable",
      category: "dependency",
      retry: true,
      message: expect.any(String),
    }));
  });

  it("ignores an unhealthy capability result from a stopped turn after a newer turn starts", async () => {
    const provider = new StartFailProvider();
    let resolveOldProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    let resolveNewProbe!: (value: { whisperHealthy: boolean; streamingAvailable: boolean }) => void;
    let probeCalls = 0;
    const capabilityCheck = vi.fn(() => {
      probeCalls++;
      if (probeCalls === 1) return Promise.resolve({ whisperHealthy: true, streamingAvailable: true });
      if (probeCalls === 2) return new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { resolveOldProbe = resolve; });
      return new Promise<{ whisperHealthy: boolean; streamingAvailable: boolean }>((resolve) => { resolveNewProbe = resolve; });
    });
    let rejectSecondStart!: (error: Error) => void;
    provider.start.mockImplementationOnce(async () => { throw new Error("first start failed"); })
      .mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { rejectSecondStart = reject; }));
    const { result } = renderHook(() => useVoiceCore({
      services: services(provider),
      capabilityCheck,
      voiceEnabled: true,
      voiceLanguage: "en",
      vadSilenceTimeoutMs: 900,
      persistentMode: false,
      wakeWordEnabled: false,
      segmentSilenceMs: 900,
      onTranscript: vi.fn(),
    }));

    await waitFor(() => expect(result.current.supported).toBe(true));
    await act(async () => { await result.current.startRecording(); });
    await waitFor(() => expect(result.current.voiceState).toBe("idle"));
    expect(provider.dispose).toHaveBeenCalledOnce();

    let secondStart!: Promise<void>;
    await act(async () => { secondStart = result.current.startRecording(); await Promise.resolve(); });
    await waitFor(() => expect(result.current.voiceState).toBe("preparing"));
    resolveOldProbe({ whisperHealthy: false, streamingAvailable: false });
    await act(async () => { await Promise.resolve(); });

    expect(provider.dispose).toHaveBeenCalledOnce();
    expect(result.current.voiceState).toBe("preparing");
    expect(result.current.supported).toBe(true);

    rejectSecondStart(new Error("second start failed"));
    await act(async () => { await secondStart; });
    resolveNewProbe({ whisperHealthy: true, streamingAvailable: true });
  });
});
