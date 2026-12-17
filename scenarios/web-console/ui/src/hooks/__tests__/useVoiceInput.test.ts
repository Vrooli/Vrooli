import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act, waitFor } from "@testing-library/react";
import { apiBaseMock } from "../../test-utils";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { forgetUnfinishedSession, registerVoiceTransport as registerBrowserVoiceTransport, type VoiceStreamHandlers } from "@vrooli/audio-capture-browser";
import {
  _resetMicOwnershipForTesting,
  getActiveMicLeases,
  registerMicStream,
} from "../../audio-integration";

vi.mock("@vrooli/api-base", () => apiBaseMock());

beforeEach(() => forgetUnfinishedSession());

vi.mock("../../audio-integration/hooks/voice/PcmVoiceStreamProvider", async () => {
  const { MemoryTurnJournalStore, PcmVoiceStreamProvider, TurnJournal } = await import("@vrooli/audio-capture-browser");
  const journalStore = new MemoryTurnJournalStore();
  return {
    PcmVoiceStreamProvider: class extends PcmVoiceStreamProvider {
      constructor() {
        super({
          journalFactory: (sessionId) => new TurnJournal(journalStore, sessionId, 0n, 64 * 1024, "persistent"),
          captureFactory: (_stream, onFrame) => {
            const timer = setTimeout(() => onFrame(new Float32Array(1600).fill(0.2), 16000), 0);
            return { stop: () => clearTimeout(timer) };
          },
        });
      }
    },
  };
});

const fetchCapabilitiesMock = vi.fn();
const fetchCapabilitiesLivenessCachedMock = vi.fn();
const refreshCapabilitiesLivenessMock = vi.fn();
const getCapabilitiesLivenessSnapshotMock = vi.fn(() => null);

vi.mock("../../api/capabilities", () => ({
  fetchCapabilities: fetchCapabilitiesMock,
  fetchCapabilitiesLiveness: fetchCapabilitiesLivenessCachedMock,
  fetchCapabilitiesLivenessCached: fetchCapabilitiesLivenessCachedMock,
  refreshCapabilitiesLiveness: refreshCapabilitiesLivenessMock,
  getCapabilitiesLivenessSnapshot: getCapabilitiesLivenessSnapshotMock,
}));

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const mockCapabilities = (whisperAvailable: boolean) => {
  const resp = {
    capabilities: [
      {
        id: "audio-tools",
        status: whisperAvailable ? "available" : "unavailable",
        features: whisperAvailable ? ["voice-input", "voice-streaming"] : [],
        featureStatus: whisperAvailable
          ? { "voice-input": "available", "voice-streaming": "available" }
          : { "voice-input": "unavailable", "voice-streaming": "unavailable" },
      },
    ],
    timestamp: new Date().toISOString(),
  };
  fetchCapabilitiesMock.mockResolvedValue(resp);
  fetchCapabilitiesLivenessCachedMock.mockResolvedValue(resp);
  refreshCapabilitiesLivenessMock.mockResolvedValue(resp);
};

const mockMediaDevices = (success: boolean) => {
  const mockStream = {
    getTracks: () => [{ readyState: "live", muted: false, kind: "audio", stop: vi.fn() }],
  } as unknown as MediaStream;
  const getUserMedia = success
    ? vi.fn().mockResolvedValue(mockStream)
    : vi.fn().mockRejectedValue(new Error("Permission denied"));
  Object.defineProperty(navigator, "mediaDevices", {
    value: {
      getUserMedia,
    },
    configurable: true,
  });
  return { getUserMedia, mockStream };
};

function removeSpeechRecognition() {
  const speechWindow = window as { SpeechRecognition?: unknown; webkitSpeechRecognition?: unknown };
  delete speechWindow.SpeechRecognition;
  delete speechWindow.webkitSpeechRecognition;
}

// ---------------------------------------------------------------------------
// Hook integration tests — backend detection and durable refusal
// ---------------------------------------------------------------------------

describe("useVoiceInput", () => {
  let originalFetch: typeof globalThis.fetch;
  const openStream = vi.fn((_start: unknown, handlers: VoiceStreamHandlers) => {
    queueMicrotask(() => handlers.onReady());
    return { isOpen: () => true, sendAudio: () => {}, end: () => {}, close: () => {} };
  });

  beforeEach(() => {
    originalFetch = globalThis.fetch;
    vi.clearAllMocks();
    registerBrowserVoiceTransport({
      openStream,
      transcribeRetained: async () => "",
    });
    removeSpeechRecognition();
    useWorkspaceStore.setState({ voiceEnabled: true });
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
  });

  it("refuses voice input when the durable backend is unavailable", async () => {
    mockCapabilities(false);
    mockMediaDevices(true);

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => {
      await vi.dynamicImportSettled?.();
      await new Promise((r) => setTimeout(r, 50));
    });

    expect(result.current.backend).toBe("none");
    expect(result.current.supported).toBe(false);
    expect(openStream).not.toHaveBeenCalled();
    // Readiness only, and deliberately silent: nobody has asked for
    // audio at mount, so the probe records what it found and raises
    // nothing. It used to set `error` AND `fallbackNotice` here, which
    // the host turned into two notices for one unreachable backend —
    // beside its own capability banner, that was three to dismiss on
    // every load.
    expect(result.current.error).toBeNull();
    expect(result.current.fallbackNotice).toBeNull();
  });

  it("uses whisper when available", async () => {
    mockCapabilities(true);
    mockMediaDevices(true);

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });

    expect(result.current.backend).toBe("whisper");
    expect(result.current.supported).toBe(true);
    expect(openStream).toHaveBeenCalledOnce();
  });

  it("allows server dictation when the selected stream is ready and batch input is unavailable", async () => {
    fetchCapabilitiesMock.mockResolvedValue({
      capabilities: [{
        id: "audio-tools",
        status: "available",
        featureStatus: { "voice-input": "unavailable", "voice-streaming": "available" },
      }],
    });

    const { probeWhisperHealth } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    await expect(probeWhisperHealth()).resolves.toMatchObject({
      whisperHealthy: true,
      streamingAvailable: true,
    });
  });

  it("surfaces the selected streaming model problem without borrowing the batch start command", async () => {
    const reason = "The attached recognizer loaded a different model composition.";
    fetchCapabilitiesMock.mockResolvedValue({ capabilities: [{
      id: "audio-tools",
      status: "available",
      featureStatus: { "voice-input": "unavailable", "voice-streaming": "unavailable" },
      featureReason: { "voice-streaming": reason },
      featureOperatorCommand: { "voice-input": "vrooli resource start sherpa-onnx" },
    }] });
    removeSpeechRecognition();

    const { useScenarioVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useScenarioVoiceInput(vi.fn()));
    await waitFor(() => expect(result.current.capabilityReason).toBe(reason));
    expect(result.current.operatorCommand).toBeUndefined();
    expect(openStream).not.toHaveBeenCalled();
  });

  it("reports unsupported when no backend available", async () => {
    mockCapabilities(false);
    removeSpeechRecognition();

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });

    expect(result.current.supported).toBe(false);
    expect(result.current.backend).toBe("none");
  });

  it("disables when voiceEnabled is false", async () => {
    useWorkspaceStore.setState({ voiceEnabled: false });
    mockCapabilities(true);

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });

    expect(result.current.supported).toBe(false);
    expect(result.current.backend).toBe("none");
  });

  it("reports error when capabilities fetch fails", async () => {
    fetchCapabilitiesMock.mockRejectedValue(new Error("Network error"));
    fetchCapabilitiesLivenessCachedMock.mockRejectedValue(new Error("Network error"));
    refreshCapabilitiesLivenessMock.mockRejectedValue(new Error("Network error"));
    removeSpeechRecognition();

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });

    expect(result.current.supported).toBe(false);
    expect(result.current.backend).toBe("none");
  });
});

// ---------------------------------------------------------------------------
// Capture lifecycle ownership (mic-lease honesty + self-healing)
// ---------------------------------------------------------------------------

describe("voice capture lifecycle ownership", () => {
  let originalFetch: typeof globalThis.fetch;

  beforeEach(() => {
    originalFetch = globalThis.fetch;
    vi.clearAllMocks();
    removeSpeechRecognition();
    _resetMicOwnershipForTesting();
    useWorkspaceStore.setState({ voiceEnabled: true });
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    _resetMicOwnershipForTesting();
  });

  it("refuses recording without a durable provider and does not acquire the mic", async () => {
    mockCapabilities(false);
    mockMediaDevices(true);

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(result.current.backend).toBe("none");
    expect(result.current.supported).toBe(false);

    await act(async () => { await result.current.startRecording(); });
    expect(result.current.voiceState).toBe("idle");
    expect(getActiveMicLeases()).toHaveLength(0);
  });

  it("self-heals an orphaned live mic lease while the UI is idle (registry-vs-UI mismatch)", async () => {
    mockCapabilities(true); // whisper backend; idle, not recording
    mockMediaDevices(true);
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(result.current.voiceState).toBe("idle");

    // Inject the bug: a live active-recording lease appears while the UI is idle.
    await act(async () => {
      registerMicStream("voice-stream", {
        getTracks: () => [{ readyState: "live", muted: false, kind: "audio", stop: vi.fn(), addEventListener() {}, removeEventListener() {} }],
      } as unknown as MediaStream);
    });

    // The registry subscription detected and self-healed the orphan.
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(warn).toHaveBeenCalledWith(
      expect.stringContaining("INVARIANT VIOLATION"),
      expect.anything(),
      expect.anything(),
    );

    warn.mockRestore();
  });

  it("does not acquire the mic on mount or visibility with persisted wake-word flag", async () => {
    mockCapabilities(true);
    const media = mockMediaDevices(true);
    useWorkspaceStore.setState({
      voiceEnabled: true,
      wakeWordEnabled: true,
      persistentMode: false,
    });

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(result.current.backend).toBe("whisper");
    expect(media.getUserMedia).not.toHaveBeenCalled();
    expect(getActiveMicLeases()).toHaveLength(0);

    await act(async () => {
      Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
      document.dispatchEvent(new Event("visibilitychange"));
      await Promise.resolve();
    });

    expect(media.getUserMedia).not.toHaveBeenCalled();
    expect(getActiveMicLeases()).toHaveLength(0);
  });

  it("prepareRecording never acquires the mic (no pre-warm / no idle mic hold)", async () => {
    // Regression: low-latency pre-warm was removed. Signalling intent must NOT
    // open the microphone — holding the mic idle ducks other apps' audio and
    // churns the iOS audio session. The mic is acquired only on actual record.
    mockCapabilities(true);
    const media = mockMediaDevices(true);
    useWorkspaceStore.setState({
      voiceEnabled: true,
      wakeWordEnabled: false,
      persistentMode: false,
    });

    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(media.getUserMedia).not.toHaveBeenCalled();

    await act(async () => {
      result.current.prepareRecording();
      await new Promise((r) => setTimeout(r, 50));
    });

    // Still no mic — prepare only arms intent / passive reconcile.
    expect(media.getUserMedia).not.toHaveBeenCalled();
    expect(getActiveMicLeases()).toHaveLength(0);
  });
});

function installConnectBrowserFakes() {
  const tracks: Array<MediaStreamTrack & { stop: ReturnType<typeof vi.fn> }> = [];
  const getUserMedia = vi.fn(async () => {
    const track = {
      kind: "audio",
      muted: false,
      readyState: "live" as MediaStreamTrackState,
      stop: vi.fn(function stop(this: { readyState: MediaStreamTrackState }) {
        this.readyState = "ended";
      }),
      addEventListener() {},
      removeEventListener() {},
    } as unknown as MediaStreamTrack & { stop: ReturnType<typeof vi.fn> };
    tracks.push(track);
    return {
      active: true,
      getTracks: () => [track],
      getAudioTracks: () => [track],
    } as unknown as MediaStream;
  });
  Object.defineProperty(navigator, "mediaDevices", {
    configurable: true,
    value: { getUserMedia },
  });
  return { getUserMedia, tracks };
}

describe("voice capture lifecycle server-final wedge", () => {
  let originalFetch: typeof globalThis.fetch;

  beforeEach(() => {
    originalFetch = globalThis.fetch;
    vi.clearAllMocks();
    removeSpeechRecognition();
    _resetMicOwnershipForTesting();
    useWorkspaceStore.setState({
      voiceEnabled: true,
      wakeWordEnabled: false,
      persistentMode: false,
    });
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    _resetMicOwnershipForTesting();
  });

  it("does not accept a premature server final as a successful turn", async () => {
    mockCapabilities(true);
    const browser = installConnectBrowserFakes();
    const streams: VoiceStreamHandlers[] = [];
    const sendAudio = vi.fn();
    registerBrowserVoiceTransport({
      openStream: (_start, handlers) => {
        streams.push(handlers);
        queueMicrotask(() => handlers.onReady());
        return {
          isOpen: () => true,
          sendAudio,
          end: () => {},
          close: () => handlers.onClose(),
        };
      },
      transcribeRetained: async () => "",
    });
    const onTranscript = vi.fn();
    const { useScenarioVoiceInput: useVoiceInput } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    const { result } = renderHook(() => useVoiceInput(onTranscript));

    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(result.current.backend).toBe("whisper");

    await act(async () => { await result.current.startRecording(); });
    await waitFor(() => expect(result.current.voiceState).toBe("recording"));
    expect(getActiveMicLeases()).toHaveLength(1);
    const firstStream = streams.at(-1);
    if (!firstStream) throw new Error("expected voice transport fake to exist");
    expect(browser.tracks[0]?.readyState).toBe("live");
    await waitFor(() => expect(sendAudio).toHaveBeenCalled());

    await act(async () => {
      firstStream.onEvent({ type: "final", text: "server finished" });
      await Promise.resolve();
    });

    // A server final while the browser is still recording is a degraded
    // transport signal, not a successful turn. The provider reconnects and
    // replays retained PCM so the words are not silently discarded.
    await waitFor(() => expect(result.current.streamingDegradationNotice).toContain("recovering retained audio"));
    expect(result.current.voiceState).toBe("recording");
    expect(onTranscript).not.toHaveBeenCalled();
    expect(getActiveMicLeases()).toHaveLength(1);
    expect(browser.tracks[0]?.readyState).toBe("live");

    await act(async () => { result.current.releaseMicrophone(); });
    await waitFor(() => expect(result.current.voiceState).toBe("idle"));
    expect(getActiveMicLeases()).toHaveLength(0);
    expect(browser.tracks[0]?.stop).toHaveBeenCalled();

    await act(async () => { await result.current.startRecording(); });
    await waitFor(() => expect(result.current.voiceState).toBe("recording"));
    expect(browser.getUserMedia).toHaveBeenCalledTimes(2);
    expect(getActiveMicLeases()).toHaveLength(1);
  });
});

it("does not preconnect a microphone forbidden by the embedding policy", async () => {
  const policy = vi.fn(() => false);
  const original = Object.getOwnPropertyDescriptor(document, "featurePolicy");
  Object.defineProperty(document, "featurePolicy", { configurable: true, value: { allowsFeature: policy } });
  try {
    const { probeWhisperHealth } = await import("../../audio-integration/hooks/useScenarioVoiceInput");
    await expect(probeWhisperHealth()).resolves.toMatchObject({ whisperHealthy: false, streamingAvailable: false });
    expect(policy).toHaveBeenCalledWith("microphone");
  } finally {
    if (original) Object.defineProperty(document, "featurePolicy", original);
    else Reflect.deleteProperty(document, "featurePolicy");
  }
});
