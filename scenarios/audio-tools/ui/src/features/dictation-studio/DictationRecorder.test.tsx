import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import type { MicReleaseReason, WakeWordCaptureHandoff } from "@vrooli/audio-capture-browser";
import type { MicPermission } from "../diagnostics/useMicPermission";

interface FakeProvider {
  onSegmentRejected?: () => void;
  onReview?: (s: string) => void;
  readonly options?: FakeProviderOptions;
  onResult: ((s: string) => void) | null;
  onError: ((s: { message: string }) => void) | null;
  onPartial: ((s: string, segmentLocal?: boolean) => void) | null;
  onSegmentFinal: ((s: string, index: number, speakerPolicy?: string) => void) | null;
  onStatus: ((status: { code: string; message: string }) => void) | null;
  onDiagnostic: ((value: { state: string; durability: string; capturedSequence: number; sentSequence: number; processedSequence: number; doneSent?: boolean; retainedBytes: number; firstPartialLatencyMs: number | null; committedTextLagMs: number | null; terminalReason?: string }) => void) | null;
  lastTurn: { blob: Blob; mimeType: string; durationMs: number; capturedAt: number } | null;
  retryRetained: ReturnType<typeof vi.fn>;
  start: ReturnType<typeof vi.fn>;
  preConnect: ReturnType<typeof vi.fn>;
  markStopRequested: ReturnType<typeof vi.fn>;
  stop: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
  revokeMicrophonePermission: ReturnType<typeof vi.fn>;
  retainForDeparture: ReturnType<typeof vi.fn>;
  getDiagnostic?: () => { capturedSamples: number };
  getStream: () => MediaStream | null;
  getLastTurnAudio: () => FakeProvider["lastTurn"];
  exportDiagnostic: () => string;
  recordVisibleTranscriptRevision: ReturnType<typeof vi.fn>;
}

interface FakeProviderOptions {
  vocabulary?: string;
  getUserMedia?: () => Promise<MediaStream>;
  captureFactory?: (
    stream: MediaStream,
    onFrame: (samples: Float32Array, sampleRate: number) => void,
  ) => Promise<{ stop(): void }>;
}

const constructed: FakeProvider[] = [];
let fakeStream: MediaStream | null = null;
let extractedWav = { pcm: new Uint8Array([1, 2, 3, 4]), sampleRateHz: 16_000 };
const originalAudioContext = window.AudioContext;
const originalRequestAnimationFrame = window.requestAnimationFrame;
const originalCancelAnimationFrame = window.cancelAnimationFrame;
let micPermission: MicPermission = "granted";
const wakeListeners: {
  onMicReleased: (reason: MicReleaseReason) => void;
  onWakeWordDetected: (stream: MediaStream, handoff?: WakeWordCaptureHandoff) => void;
  dispose: ReturnType<typeof vi.fn>;
}[] = [];

vi.mock("../../audio-integration", () => ({
  PcmVoiceStreamProvider: class {
    onResult: ((s: string) => void) | null = null;
    onError: ((s: { message: string }) => void) | null = null;
    onPartial: ((s: string, segmentLocal?: boolean) => void) | null = null;
    onSegmentFinal: ((s: string, index: number, speakerPolicy?: string) => void) | null = null;
    onStatus: ((status: { code: string; message: string }) => void) | null = null;
    onDiagnostic: FakeProvider["onDiagnostic"] = null;
    lastTurn: FakeProvider["lastTurn"] = null;
    readonly options: FakeProviderOptions | undefined;
    start = vi.fn(async () => {
      if (!this.options) return;
      const stream = await this.options.getUserMedia?.();
      if (stream) await this.options.captureFactory?.(stream, () => {});
    });
    retryRetained = vi.fn(() => false);
    preConnect = vi.fn();
    markStopRequested = vi.fn();
    stop = vi.fn();
    dispose = vi.fn();
    revokeMicrophonePermission = vi.fn(() => {
      this.onStatus?.({ code: "mic_permission_revoked", message: "permission revoked" });
    });
    retainForDeparture = vi.fn().mockResolvedValue(true);
    recordVisibleTranscriptRevision = vi.fn();
    getStream = vi.fn(() => fakeStream);
    getLastTurnAudio() {
      return this.lastTurn;
    }
    exportDiagnostic() {
      return JSON.stringify({ schemaVersion: 1, state: "failed" });
    }
    constructor(options?: FakeProviderOptions) {
      this.options = options;
      constructed.push(this);
    }
  },
  MicReadinessIndicator: ({ state }: { state: string }) => (
    <span data-testid="mic-readiness" data-state={state} />
  ),
  getSharedAudioContext: () => ({ state: "running" }),
  keepAudioContextAwake: vi.fn(),
  preloadCanonicalPcmCapture: vi.fn().mockResolvedValue(undefined),
}));

vi.mock("../diagnostics/useMicPermission", () => ({ useMicPermission: () => micPermission }));

vi.mock("@vrooli/audio-capture-browser", async (importOriginal) => ({
  ...await importOriginal<typeof import("@vrooli/audio-capture-browser")>(),
  loadWakeWordTemplate: vi.fn().mockResolvedValue({ engine: {}, template: {} }),
  PassiveListener: class {
    start = vi.fn().mockResolvedValue(undefined);
    dispose = vi.fn();

    constructor({ onMicReleased, onWakeWordDetected }: Pick<typeof wakeListeners[number], "onMicReleased" | "onWakeWordDetected">) {
      wakeListeners.push({ onMicReleased, onWakeWordDetected, dispose: this.dispose });
    }
  },
}));

vi.mock("./audioWav", () => ({
  extractPcm16FromWav: () => extractedWav,
  pcm16DurationMs: () => 1_000,
}));

import { DictationRecorder } from "./DictationRecorder";

beforeEach(() => {
  constructed.length = 0;
  fakeStream = null;
  extractedWav = { pcm: new Uint8Array([1, 2, 3, 4]), sampleRateHz: 16_000 };
  micPermission = "granted";
  wakeListeners.length = 0;
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
  Object.defineProperty(window, "AudioContext", { configurable: true, value: originalAudioContext });
  Object.defineProperty(window, "requestAnimationFrame", { configurable: true, value: originalRequestAnimationFrame });
  Object.defineProperty(window, "cancelAnimationFrame", { configurable: true, value: originalCancelAnimationFrame });
});

describe("DictationRecorder", () => {
  it("keeps a paused list editable without sending terms on the next recording", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByText(strings.dictationStudio.dictionary));
    const input = screen.getByLabelText(strings.dictationStudio.dictionaryHelp);
    await user.type(input, "ThinkPad");
    await user.click(screen.getByLabelText(strings.dictationStudio.dictionaryUse));
    expect(screen.getByText(strings.dictationStudio.dictionaryPaused)).toBeVisible();
    expect(input).toHaveValue("ThinkPad");
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(constructed).toHaveLength(1);
    expect(constructed[0]!.start).toHaveBeenCalledOnce();
    expect(constructed[0]!.options?.vocabulary).toBeUndefined();
  });

  it("replaces a warmed socket on the next manual turn with normalized vocabulary", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByText(strings.dictationStudio.dictionary));
    const input = screen.getByLabelText(strings.dictationStudio.dictionaryHelp);
    await user.type(input, " Vrooli \nVrooli\nPan  Home");
    expect(constructed).toHaveLength(1);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(constructed[0]!.dispose).toHaveBeenCalledOnce();
    expect(constructed[1]!.options?.vocabulary).toBe("Vrooli, Pan Home.");
    expect(input).toBeDisabled();
  });

  it("cancels a pending manual start on page freeze and waits for fresh input after resume", async () => {
    const user = userEvent.setup();
    let finishStart!: () => void;
    const firstStart = new Promise<void>((resolve) => { finishStart = resolve; });
    const onTranscript = vi.fn();
    const recorder = () => screen.getByTestId(selectors.dictationStudio.recordState);
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    const abandoned = constructed[0]!;
    abandoned.start.mockReturnValueOnce(firstStart);

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(recorder()).toHaveAttribute("data-recorder-state", "preparing");
    act(() => { document.dispatchEvent(new Event("freeze")); });
    expect(abandoned.dispose).toHaveBeenCalledOnce();
    expect(recorder()).toHaveAttribute("data-recorder-state", "cancelled");

    await act(async () => {
      document.dispatchEvent(new Event("resume"));
      finishStart();
      abandoned.onResult?.("abandoned transcript");
    });
    expect(recorder()).toHaveAttribute("data-recorder-state", "cancelled");
    expect(constructed).toHaveLength(1);
    expect(onTranscript).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryRecording }));
    expect(constructed[1]?.start).toHaveBeenCalledOnce();
    expect(recorder()).toHaveAttribute("data-recorder-state", "recording");
  });

  it("finishes active manual audio through Stop once when the page freezes", async () => {
    const user = userEvent.setup();
    const onTranscript = vi.fn();
    const onCaptured = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const active = constructed[0]!;
    const state = screen.getByTestId(selectors.dictationStudio.recordState);
    expect(state).toHaveAttribute("data-recorder-state", "recording");
    active.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav",
      durationMs: 1_000,
      capturedAt: 1,
    };

    act(() => {
      document.dispatchEvent(new Event("freeze"));
      window.dispatchEvent(new Event("pagehide"));
      document.dispatchEvent(new Event("resume"));
    });
    expect(state).toHaveAttribute("data-recorder-state", "transcribing");
    expect(active.stop).toHaveBeenCalledOnce();
    expect(active.markStopRequested).toHaveBeenCalledOnce();
    expect(active.dispose).not.toHaveBeenCalled();
    expect(onTranscript).not.toHaveBeenCalled();
    expect(active.start).toHaveBeenCalledOnce();

    act(() => { active.onResult?.("the accepted audio"); });
    await waitFor(() => expect(state).toHaveAttribute("data-recorder-state", "captured"));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("the accepted audio");
    expect(onCaptured).toHaveBeenCalledOnce();
  });

  it.each([true, false])("holds native reload until the exact local save succeeds or reports failure (%s)", async (saved) => {
    const user = userEvent.setup();
    let finishSave!: (result: boolean) => void;
    const saving = new Promise<boolean>((resolve) => { finishSave = resolve; });
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    provider.retainForDeparture.mockReturnValueOnce(saving);

    const askToReload = () => {
      const event = new Event("beforeunload", { cancelable: true });
      act(() => { window.dispatchEvent(event); });
      return event.defaultPrevented;
    };
    expect(askToReload()).toBe(true);
    expect(screen.getByText(strings.dictationStudio.savingBeforeLeaving)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.dictationStudio.retryRecording })).toBeDisabled();
    expect(askToReload()).toBe(true);
    expect(provider.retainForDeparture).toHaveBeenCalledOnce();
    expect(provider.stop).not.toHaveBeenCalled();

    await act(async () => { finishSave(saved); });
    expect(screen.getByText(saved ? strings.dictationStudio.savedBeforeLeaving : strings.dictationStudio.saveBeforeLeavingFailed))
      .toBeInTheDocument();
    expect(askToReload()).toBe(false);
  });

  it("lets an empty capture leave without a local save", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    provider.getDiagnostic = () => ({ capturedSamples: 0 });
    const event = new Event("beforeunload", { cancelable: true });
    act(() => { window.dispatchEvent(event); });
    expect(event.defaultPrevented).toBe(false);
    expect(provider.retainForDeparture).not.toHaveBeenCalled();
  });

  it("keeps the existing background cancellation for a wake-started turn", async () => {
    const user = userEvent.setup();
    const onTranscript = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
    await screen.findByText(strings.dictationStudio.wakeListening);
    act(() => wakeListeners[0]?.onWakeWordDetected({} as MediaStream, { claim: vi.fn(), cancel: vi.fn() }));
    const active = constructed[0]!;
    const state = screen.getByTestId(selectors.dictationStudio.recordState);
    await waitFor(() => expect(state).toHaveAttribute("data-recorder-state", "recording"));

    act(() => { document.dispatchEvent(new Event("freeze")); });
    expect(state).toHaveAttribute("data-recorder-state", "cancelled");
    expect(active.stop).not.toHaveBeenCalled();
    expect(active.dispose).toHaveBeenCalledOnce();
    act(() => { active.onResult?.("stale wake result"); });
    expect(onTranscript).not.toHaveBeenCalled();
  });

  it("clears a revoked wake turn and keeps its local audio available after a fresh grant", async () => {
    const user = userEvent.setup();
    const onTranscript = vi.fn();
    const { rerender } = renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
    await screen.findByText(strings.dictationStudio.wakeListening);
    act(() => wakeListeners[0]!.onWakeWordDetected({} as MediaStream, { claim: vi.fn(), cancel: vi.fn() }));
    const active = constructed[0]!;
    await waitFor(() => expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "recording"));
    act(() => active.onPartial?.("stale partial"));
    active.lastTurn = { blob: new Blob(["wav"], { type: "audio/wav" }), mimeType: "audio/wav", durationMs: 100, capturedAt: 1 };

    micPermission = "denied";
    rerender(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    expect(active.revokeMicrophonePermission).toHaveBeenCalledOnce();
    expect(screen.getByRole("alert")).toHaveTextContent(strings.dictationStudio.micPermissionDenied);
    expect(screen.queryByText("stale partial")).not.toBeInTheDocument();
    expect(await screen.findByRole("button", { name: strings.dictationStudio.downloadInterruptedAudio })).toBeEnabled();
    act(() => active.onResult?.("stale final"));
    expect(onTranscript).not.toHaveBeenCalled();

    micPermission = "granted";
    rerender(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(constructed[1]!.start).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: strings.dictationStudio.wakeArm })).toBeEnabled();
  });

  it.each([true, false])("requires explicit wake rearm after revocation (track ended first: %s)", async (trackEndedFirst) => {
    const user = userEvent.setup();
    const recorder = <DictationRecorder onCaptured={() => {}} />;
    const { rerender } = renderWithProviders(recorder);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
    await screen.findByText(strings.dictationStudio.wakeListening);
    expect(wakeListeners).toHaveLength(1);

    if (trackEndedFirst) {
      act(() => wakeListeners[0]!.onMicReleased("ended"));
      expect(screen.getByRole("alert")).toHaveTextContent(strings.dictationStudio.wakeInterrupted);
    }
    micPermission = "denied";
    rerender(<DictationRecorder onCaptured={() => {}} />);
    expect(wakeListeners[0]!.dispose).toHaveBeenCalledWith(trackEndedFirst ? "ended" : "permission-revoked");
    expect(screen.getByRole("alert")).toHaveTextContent(strings.dictationStudio.micPermissionDenied);
    expect(screen.queryByText(strings.dictationStudio.wakeListening)).not.toBeInTheDocument();

    const wakeButton = screen.getByRole("button", { name: strings.dictationStudio.wakeArm });
    await user.click(wakeButton);
    expect(wakeListeners).toHaveLength(1);
    expect(wakeButton).toHaveAttribute("aria-pressed", "false");

    micPermission = "granted";
    rerender(<DictationRecorder onCaptured={() => {}} />);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(wakeListeners).toHaveLength(1);
    await user.click(wakeButton);
    await screen.findByText(strings.dictationStudio.wakeListening);
    expect(wakeListeners).toHaveLength(2);
    expect(constructed[0]!.start).not.toHaveBeenCalled();
  });

  it("preconnects the stream after microphone permission is granted", async () => {
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);

    await waitFor(() => expect(constructed[0]!.preConnect).toHaveBeenCalledWith("en"));
  });

  it("does not activate an AudioContext before the provider acquires the microphone", async () => {
    const resume = vi.fn().mockResolvedValue(undefined);
    class SuspendedAudioContext {
      state: AudioContextState = "suspended";
      resume = resume;
      close = vi.fn().mockResolvedValue(undefined);
    }
    Object.defineProperty(window, "AudioContext", { configurable: true, value: SuspendedAudioContext });
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));

    expect(resume).not.toHaveBeenCalled();
  });

  it("starts recording and flips the button to Stop", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") })).toBeInTheDocument(),
    );
    expect(constructed[0]!.start).toHaveBeenCalledTimes(1);
  });

  it("starts the transport handshake before microphone startup on the first press", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));

    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledOnce());
    expect(constructed[0]!.preConnect.mock.invocationCallOrder[1]).toBeLessThan(
      constructed[0]!.start.mock.invocationCallOrder[0]!,
    );
  });

  it("keeps unsettled interim text visible while a turn remains recording", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    act(() => constructed[0]!.onPartial?.("the quick"));
    expect(screen.getByTestId(selectors.dictationStudio.interimTranscript)).toHaveTextContent("the quick");
    expect(constructed[0]!.recordVisibleTranscriptRevision).toHaveBeenCalledTimes(1);

    act(() => constructed[0]!.onPartial?.("the quick brown"));
    expect(screen.getByTestId(selectors.dictationStudio.interimTranscript)).toHaveTextContent("the quick brown");
    expect(constructed[0]!.recordVisibleTranscriptRevision).toHaveBeenCalledTimes(2);
    expect(screen.queryByText(/^the quick$/)).not.toBeInTheDocument();
  });

  it("stop transitions immediately to transcribing while waiting for the final result", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") })).toBeInTheDocument(),
    );

    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));

    expect(constructed[0]!.markStopRequested).toHaveBeenCalledTimes(1);
    expect(constructed[0]!.markStopRequested.mock.invocationCallOrder[0]).toBeLessThan(
      constructed[0]!.stop.mock.invocationCallOrder[0]!,
    );
    expect(constructed[0]!.stop).toHaveBeenCalledTimes(1);
    expect(screen.getByText(strings.dictationStudio.transcribing)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordCancel)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordStart)).toBeDisabled();
  });

  it("cancels a stuck transcription and releases the provider", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));

    await user.click(screen.getByTestId(selectors.dictationStudio.recordCancel));

    expect(constructed[0]!.dispose).toHaveBeenCalledTimes(1);
    expect(screen.getByText(strings.dictationStudio.cancelled)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordStart)).not.toBeDisabled();
  });

  it("ignores a late final result after cancellation", async () => {
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    await user.click(screen.getByTestId(selectors.dictationStudio.recordCancel));

    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav",
      durationMs: 1_000,
      capturedAt: 0,
    };
    act(() => provider.onResult?.("late transcript"));
    await Promise.resolve();

    expect(onCaptured).not.toHaveBeenCalled();
    expect(screen.getByText(strings.dictationStudio.cancelled)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.dictationStudio.finalTranscript)).not.toBeInTheDocument();
  });

  it("keeps the review suggestion out of committed text and captured transcript", async () => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: async () => new ArrayBuffer(8) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => provider.onReview?.("Thank you."));
    await waitFor(() => expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" })));
    expect(onTranscript).not.toHaveBeenCalled();
    expect(onReview).toHaveBeenCalledExactlyOnceWith("Thank you.");
  });

  it.each(["First. Second.", ""])("holds a mixed-identity turn for review with terminal text %j", async (final) => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: async () => new ArrayBuffer(8) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => {
      provider.onSegmentFinal?.("First.", 0, "degraded");
      provider.onSegmentFinal?.("Second.", 1, "applied");
      provider.onResult?.(final);
    });
    expect(onTranscript).not.toHaveBeenCalled();
    expect(onReview).toHaveBeenCalledExactlyOnceWith("First. Second.");
    await waitFor(() => expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" })));
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(screen.queryByText(strings.dictationStudio.unverifiedSpeech)).toBeNull());
    act(() => {
      provider.onSegmentFinal?.("Confirmed.", 0, "applied");
      provider.onResult?.("Confirmed.");
    });
    await waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(2));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("Confirmed.");
    expect(onReview).toHaveBeenCalledTimes(1);
  });

  it("reports the retained PCM duration instead of the recording wall clock", async () => {
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    constructed[0]!.lastTurn = {
      // jsdom's Blob lacks arrayBuffer(); stub it (extractPcm16FromWav is mocked).
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav",
      durationMs: 3_400,
      capturedAt: 0,
    };
    act(() => {
      constructed[0]!.onResult?.("hello world");
    });

    await waitFor(() =>
      expect(onCaptured).toHaveBeenCalledWith(
        expect.objectContaining({ transcript: "hello world", sampleRateHz: 16_000, durationMs: 1_000 }),
      ),
    );
    const arg = onCaptured.mock.calls[0]![0] as { audio: Uint8Array };
    expect(Array.from(arg.audio)).toEqual([1, 2, 3, 4]);
  });

  it("preserves committed segment text when the terminal final envelope is empty", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    act(() => {
      constructed[0]!.onSegmentFinal?.("a quick brown fox jumps.", 0);
      constructed[0]!.onResult?.("");
    });

    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript)).toHaveTextContent("a quick brown fox jumps.");
  });

  it("warns about an unverified segment even when the next segment is verified", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    const provider = constructed[0]!;
    act(() => provider.onSegmentFinal?.("Hello.", 0, "applied"));
    expect(screen.queryByText(strings.dictationStudio.unverifiedSpeech)).toBeNull();
    act(() => provider.onSegmentFinal?.("Next.", 1, "degraded"));
    act(() => provider.onSegmentFinal?.("Last.", 2, "applied"));
    expect(screen.getByText(strings.dictationStudio.unverifiedSpeech)).toBeInTheDocument();
    act(() => provider.onSegmentRejected?.());
    expect(screen.getByText(strings.dictationStudio.speakerRejected)).toBeInTheDocument();
    expect(screen.getByText(strings.dictationStudio.unverifiedSpeech)).toBeInTheDocument();
  });

  it("replaces a committed segment's preview and keeps intentional repetition in the next segment", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    const provider = constructed[0]!;

    act(() => provider.onPartial?.("hello guess", true));
    expect(screen.getByTestId(selectors.dictationStudio.interimTranscript)).toHaveTextContent("hello guess");
    act(() => provider.onSegmentFinal?.("Hello.", 0));
    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript)).toHaveTextContent("Hello.");
    expect(screen.queryByTestId(selectors.dictationStudio.interimTranscript)).toBeNull();

    act(() => provider.onPartial?.("Hello. hello again", true));
    expect(screen.getByTestId(selectors.dictationStudio.interimTranscript)).toHaveTextContent("Hello. hello again");
    act(() => provider.onSegmentFinal?.("Hello again.", 1));
    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript)).toHaveTextContent("Hello. Hello again.");
    expect(screen.queryByTestId(selectors.dictationStudio.interimTranscript)).toBeNull();
  });

  it("joins committed segments without inserting a space before punctuation", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    act(() => {
      constructed[0]!.onSegmentFinal?.("hello", 0);
      constructed[0]!.onSegmentFinal?.(".", 1);
    });

    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript)).toHaveTextContent("hello.");
  });

  it("warns when the provider retained no audio for the turn", async () => {
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    constructed[0]!.lastTurn = null;
    act(() => {
      constructed[0]!.onResult?.("ignored");
    });

    expect(await screen.findByText(strings.dictationStudio.captureMissing)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "failed");
    expect(onCaptured).not.toHaveBeenCalled();
  });

  it("passes the transcript to the composer when bounded replay audio is unavailable", async () => {
    const onTranscript = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    constructed[0]!.lastTurn = null;
    act(() => constructed[0]!.onResult?.("long turn transcript"));

    expect(onTranscript).toHaveBeenCalledWith("long turn transcript");
    expect(await screen.findByText(strings.dictationStudio.captureMissing)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordStart)).not.toBeDisabled();
  });

  it("warns when the input stream never produces an audible level", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const disconnect = vi.fn();
    class SilentAudioContext {
      resume = vi.fn().mockResolvedValue(undefined);
      createMediaStreamSource = vi.fn(() => ({ connect: vi.fn(), disconnect }));
      createAnalyser = vi.fn(() => ({
        fftSize: 0,
        frequencyBinCount: 4,
        getByteTimeDomainData: (data: Uint8Array) => data.fill(128),
        disconnect,
      }));
    }
    Object.defineProperty(window, "AudioContext", { configurable: true, value: SilentAudioContext });
    let animationFrames = 0;
    Object.defineProperty(window, "requestAnimationFrame", {
      configurable: true,
      value: vi.fn((callback: FrameRequestCallback) => {
        if (animationFrames++ === 0) callback(0);
        return 1;
      }),
    });
    Object.defineProperty(window, "cancelAnimationFrame", { configurable: true, value: vi.fn() });

    fakeStream = {} as MediaStream;
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    fireEvent.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await act(async () => {
      await Promise.resolve();
    });
    expect(constructed[0]).toBeTruthy();
    act(() => {
      vi.advanceTimersByTime(2_000);
    });

    expect(screen.getByText(strings.dictationStudio.noAudioDetected)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") })).toBeInTheDocument();
  });

  it("keeps per-frame silence analysis while limiting meter renders to 20 Hz", async () => {
    const disconnect = vi.fn();
    let analysisFrames = 0;
    class MeterAudioContext {
      resume = vi.fn().mockResolvedValue(undefined);
      createMediaStreamSource = vi.fn(() => ({ connect: vi.fn(), disconnect }));
      createAnalyser = vi.fn(() => ({
        fftSize: 0,
        frequencyBinCount: 4,
        getByteTimeDomainData: (data: Uint8Array) => {
          analysisFrames += 1;
          data.fill(analysisFrames === 1 ? 255 : 128);
        },
        disconnect,
      }));
    }
    Object.defineProperty(window, "AudioContext", { configurable: true, value: MeterAudioContext });
    const scheduledFrame: { current: FrameRequestCallback | null } = { current: null };
    Object.defineProperty(window, "requestAnimationFrame", {
      configurable: true,
      value: vi.fn((callback: FrameRequestCallback) => {
        scheduledFrame.current = callback;
        return 1;
      }),
    });
    Object.defineProperty(window, "cancelAnimationFrame", { configurable: true, value: vi.fn() });
    fakeStream = {} as MediaStream;

    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    fireEvent.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await act(async () => { await Promise.resolve(); });

    const meter = screen.getByRole("meter");
    const changedValues = [meter.getAttribute("aria-valuenow")];
    for (const atMs of [0, 16, 32, 48, 64, 80, 96, 112]) {
      const frame = scheduledFrame.current;
      expect(frame).toBeTypeOf("function");
      act(() => frame?.(atMs));
      const value = meter.getAttribute("aria-valuenow");
      if (changedValues.at(-1) !== value) changedValues.push(value);
    }

    expect(analysisFrames).toBe(8);
    expect(changedValues).toEqual(["0", "100", "0"]);
  });

  it("uses retained speech on Retry without starting another microphone turn", async () => {
    const user = userEvent.setup();
    const onTranscript = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    provider.retryRetained.mockReturnValueOnce(true);
    act(() => provider.onError?.({ message: "Retained audio available" }));
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryRecording }));
    expect(provider.retryRetained).toHaveBeenCalledOnce();
    expect(provider.start).toHaveBeenCalledOnce();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "transcribing");
    act(() => provider.onResult?.("Recovered draft"));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("Recovered draft");
  });

  it("surfaces provider errors", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => {
      constructed[0]!.onError?.({ message: "mic-failed" });
    });
    expect(await screen.findByText(/mic-failed/)).toBeInTheDocument();
		expect(screen.getByTestId(selectors.dictationStudio.recordError)).toHaveTextContent("mic-failed");

    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.retryRecording, "i") }));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledTimes(2));
  });

  it("ignores virtual capture settings with an invalid sample count", async () => {
    const originalURL = window.location.href;
    window.history.replaceState({}, "", "/?stt_test_mode=1&stt_capture_source=virtual&stt_corpus_url=/corpus.wav&stt_virtual_samples=0");
    const fetchMock = vi.spyOn(globalThis, "fetch");
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledOnce());
    expect(fetchMock).not.toHaveBeenCalled();
    fetchMock.mockRestore();
    window.history.replaceState({}, "", originalURL);
  });

  it("ignores virtual capture mode when its corpus URL is missing", async () => {
    const originalURL = window.location.href;
    window.history.replaceState({}, "", "/?stt_test_mode=1&stt_capture_source=virtual&stt_virtual_samples=200");
    const fetchMock = vi.spyOn(globalThis, "fetch");
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledOnce());
    expect(fetchMock).not.toHaveBeenCalled();
    fetchMock.mockRestore();
    window.history.replaceState({}, "", originalURL);
  });

  it("starts the bounded virtual capture from bundle configuration", async () => {
    const originalURL = window.location.href;
    window.history.replaceState({}, "", "/?stt_test_mode=1&stt_capture_source=virtual&stt_corpus_url=/corpus.wav&stt_virtual_samples=200");
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue({
      ok: true,
      status: 200,
      arrayBuffer: () => Promise.resolve(new ArrayBuffer(2)),
    } as Response);
    const user = userEvent.setup();

    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledTimes(1));
    expect(fetchMock).toHaveBeenCalledWith("/corpus.wav", { credentials: "same-origin" });
    expect(constructed[0]!.preConnect).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") })).toBeInTheDocument();

    fetchMock.mockRestore();
    window.history.replaceState({}, "", originalURL);
  });

  it("surfaces durable recovery and queue status without developer tools", async () => {
    const queueMessage = "Waiting for the local Kyutai decoder.";
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => {
      constructed[0]!.onStatus?.({ code: "queued", message: queueMessage });
    });
    expect(await screen.findByText(queueMessage)).toBeInTheDocument();
  });

  it("[REQ:ATD-P1-002] shows coverage and exports a metadata-only turn diagnostic", async () => {
    const user = userEvent.setup();
    const createObjectURL = vi.fn(() => "blob:diagnostic");
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, "createObjectURL", { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => {
      constructed[0]!.onDiagnostic?.({ state: "failed", durability: "persistent", capturedSequence: 4, sentSequence: 4, processedSequence: 3, retainedBytes: 3200, firstPartialLatencyMs: 42, committedTextLagMs: 80, terminalReason: "recovery_failed" });
    });
    expect(await screen.findByTestId(selectors.dictationStudio.turnDetails)).toHaveTextContent("dictationStudio.turnCapturedChunks5");
    expect(screen.getByTestId(selectors.dictationStudio.turnCaptureStatus)).toHaveAttribute("data-has-captured-audio", "true");
    expect(screen.getByTestId(selectors.dictationStudio.turnSentStatus)).toHaveAttribute("data-has-sent-audio", "true");
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-has-processed-audio", "true");
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-retained-bytes", "3200");
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-first-partial-latency-ms", "42");
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-committed-text-lag-ms", "80");
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedReady)).toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.dictationStudio.exportDiagnostic));
    expect(createObjectURL).toHaveBeenCalledOnce();
    expect(click).toHaveBeenCalledOnce();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:diagnostic");
  });

  it("does not show processed readiness while the diagnostic is still recording", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());

    act(() => constructed[0]!.onDiagnostic?.({
      state: "recording", durability: "persistent", capturedSequence: 2, sentSequence: 2,
      processedSequence: 2, retainedBytes: 800, firstPartialLatencyMs: null, committedTextLagMs: null,
    }));

    expect(screen.getByTestId(selectors.dictationStudio.turnDetails)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.dictationStudio.turnProcessedReady)).not.toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-first-partial-latency-ms", "");
  });

  it("shows diagnostic readiness flags for an empty terminal turn", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => constructed[0]!.onDiagnostic?.({
      state: "failed", durability: "volatile", capturedSequence: -1, sentSequence: -1,
      processedSequence: -1, doneSent: true, retainedBytes: 0,
      firstPartialLatencyMs: null, committedTextLagMs: null,
    }));
    expect(screen.getByTestId(selectors.dictationStudio.turnCaptureStatus)).toHaveAttribute("data-has-captured-audio", "false");
    expect(screen.getByTestId(selectors.dictationStudio.turnSentStatus)).toHaveAttribute("data-has-sent-audio", "false");
    expect(screen.getByTestId(selectors.dictationStudio.turnDoneStatus)).toHaveAttribute("data-done-sent", "true");
    expect(screen.getByTestId(selectors.dictationStudio.turnDoneReady)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.turnProcessedStatus)).toHaveAttribute("data-has-processed-audio", "false");
    expect(screen.queryByTestId(selectors.dictationStudio.turnProcessedReady)).not.toBeInTheDocument();
  });

  it("keeps processed acknowledgements out of the connection status", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => constructed[0]!.onStatus?.({ code: "queued", message: "Connected" }));
    expect(screen.getByTestId(selectors.dictationStudio.streamStatus)).toHaveTextContent("Connected");

    act(() => constructed[0]!.onStatus?.({ code: "processed_acknowledgement", message: "internal durability update" }));

    expect(screen.getByTestId(selectors.dictationStudio.streamStatus)).toHaveTextContent("Connected");
    expect(screen.queryByText(/internal durability update/)).not.toBeInTheDocument();
  });

  it("ignores stale provider events after cancelling transcription", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    const provider = constructed[0]!;
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    await user.click(screen.getByTestId(selectors.dictationStudio.recordCancel));

    act(() => {
      provider.onError?.({ message: "stale error" });
      provider.onPartial?.("stale partial");
      provider.onSegmentFinal?.("stale segment", 0);
      provider.onStatus?.({ code: "queued", message: "stale status" });
      provider.onDiagnostic?.({ state: "failed", durability: "none", capturedSequence: -1, sentSequence: -1, processedSequence: -1, retainedBytes: 0, firstPartialLatencyMs: null, committedTextLagMs: null });
    });
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "cancelled");
    expect(screen.queryByTestId(selectors.dictationStudio.recordError)).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.dictationStudio.interimTranscript)).not.toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.streamStatus)).not.toHaveTextContent(/stale status/);
    expect(screen.queryByTestId(selectors.dictationStudio.turnDetails)).not.toBeInTheDocument();
  });

  it("does not warn when the level monitor observes audible input", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    class AudibleAudioContext {
      resume = vi.fn().mockResolvedValue(undefined);
      createMediaStreamSource = vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() }));
      createAnalyser = vi.fn(() => ({
        fftSize: 0,
        frequencyBinCount: 4,
        getByteTimeDomainData: (data: Uint8Array) => data.fill(255),
        disconnect: vi.fn(),
      }));
    }
    Object.defineProperty(window, "AudioContext", { configurable: true, value: AudibleAudioContext });
    let sampled = false;
    Object.defineProperty(window, "requestAnimationFrame", { configurable: true, value: vi.fn((callback: FrameRequestCallback) => { if (!sampled) { sampled = true; callback(0); } return 1; }) });
    Object.defineProperty(window, "cancelAnimationFrame", { configurable: true, value: vi.fn() });
    fakeStream = {} as MediaStream;
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    fireEvent.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await act(async () => { await Promise.resolve(); });
    act(() => { vi.advanceTimersByTime(2_000); });
    expect(screen.queryByText(strings.dictationStudio.noAudioDetected)).not.toBeInTheDocument();
  });

  it("reports a capture read failure and permits another recording", async () => {
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    constructed[0]!.lastTurn = {
      blob: { arrayBuffer: () => Promise.reject(new Error("unreadable")) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 0, capturedAt: 0,
    };

    act(() => constructed[0]!.onResult?.("transcript remains useful"));

    expect(await screen.findByText(strings.dictationStudio.captureMissing)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "failed");
    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript)).toHaveTextContent("transcript remains useful");
    expect(onCaptured).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.retryRecording, "i") }));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledTimes(2));
  });

  it("shows the fallback message when microphone startup rejects without an error message", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    constructed[0]!.start.mockRejectedValueOnce({ message: "" });

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));

    expect(await screen.findByTestId(selectors.dictationStudio.recordError)).toHaveTextContent(strings.dictationStudio.saveError);
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "failed");
  });

  it("shows browser settings guidance and allows retry after permission denial", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    constructed[0]!.start.mockRejectedValueOnce(new DOMException("Permission denied", "NotAllowedError"));

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(await screen.findByTestId(selectors.dictationStudio.recordError))
      .toHaveTextContent(strings.dictationStudio.micPermissionDenied);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryRecording }));
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "recording");
    expect(screen.queryByTestId(selectors.dictationStudio.recordError)).not.toBeInTheDocument();
  });

  it("ignores retained audio that resolves after the user cancels", async () => {
    let resolveAudio!: (value: ArrayBuffer) => void;
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    constructed[0]!.lastTurn = {
      blob: { arrayBuffer: () => new Promise<ArrayBuffer>((resolve) => { resolveAudio = resolve; }) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 0, capturedAt: 0,
    };
    act(() => constructed[0]!.onResult?.("cancelled transcript"));
    await waitFor(() => expect(resolveAudio).toBeTruthy());
    await user.click(screen.getByTestId(selectors.dictationStudio.recordCancel));
    await act(async () => { resolveAudio(new ArrayBuffer(8)); await Promise.resolve(); });
    expect(onCaptured).not.toHaveBeenCalled();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "cancelled");
  });

  it("ignores retained audio read failures after cancellation", async () => {
    let rejectAudio!: (reason: Error) => void;
    const onCaptured = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    await user.click(screen.getByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    constructed[0]!.lastTurn = {
      blob: { arrayBuffer: () => new Promise<ArrayBuffer>((_resolve, reject) => { rejectAudio = reject; }) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 0, capturedAt: 0,
    };
    act(() => constructed[0]!.onResult?.("cancelled transcript"));
    await waitFor(() => expect(rejectAudio).toBeTruthy());
    await user.click(screen.getByTestId(selectors.dictationStudio.recordCancel));
    await act(async () => { rejectAudio(new Error("cancelled read")); await Promise.resolve(); });
    expect(onCaptured).not.toHaveBeenCalled();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "cancelled");
    expect(screen.queryByText(strings.dictationStudio.captureMissing)).not.toBeInTheDocument();
  });

  it("recovers when creating the input level monitor throws", async () => {
    class BrokenAudioContext {
      resume = vi.fn().mockResolvedValue(undefined);
      createMediaStreamSource() { throw new Error("analyser unavailable"); }
    }
    Object.defineProperty(window, "AudioContext", { configurable: true, value: BrokenAudioContext });
    fakeStream = {} as MediaStream;
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));

    expect(await screen.findByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") })).toBeInTheDocument();
    expect(screen.getByTestId(selectors.dictationStudio.audioMeter)).toHaveAttribute("aria-valuenow", "0");
  });
});
