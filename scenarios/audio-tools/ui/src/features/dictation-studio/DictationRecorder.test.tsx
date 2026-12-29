import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import type { MicReleaseReason, WakeWordCaptureHandoff } from "@vrooli/audio-capture-browser";
import type { MicPermission } from "../diagnostics/useMicPermission";

interface FakeProvider {
  onSegmentRejected?: (index?: number, score?: number, threshold?: number, cause?: string) => void;
  onReview?: (s: string, policy?: "degraded", cause?: string) => void;
  readonly options?: FakeProviderOptions;
  onResult: ((s: string) => void) | null;
  onError: ((s: { message: string; code?: string }) => void) | null;
  onPartial: ((s: string, segmentLocal?: boolean) => void) | null;
  onSegmentFinal: ((s: string, index: number, speakerPolicy?: string) => void) | null;
  onStatus: ((status: { code: string; message: string }) => void) | null;
  onDiagnostic: ((value: { state: string; durability: string; capturedSequence: number; sentSequence: number; processedSequence: number; doneSent?: boolean; retainedBytes: number; firstPartialLatencyMs: number | null; committedTextLagMs: number | null; terminalReason?: string }) => void) | null;
  lastTurn: { initialPrompt?: string; blob: Blob; mimeType: string; durationMs: number; capturedAt: number } | null;
  canRetryRetained: ReturnType<typeof vi.fn>;
  retryRetained: ReturnType<typeof vi.fn>;
  start: ReturnType<typeof vi.fn>;
  preConnect: ReturnType<typeof vi.fn>;
  markStopRequested: ReturnType<typeof vi.fn>;
  stop: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
  revokeMicrophonePermission: ReturnType<typeof vi.fn>;
  retainForDeparture: ReturnType<typeof vi.fn>;
  getDiagnostic?: () => { capturedSamples: number; noSpeechDetected?: boolean };
  getStream: () => MediaStream | null;
  getLastTurnAudio: () => FakeProvider["lastTurn"];
  exportDiagnostic: () => string;
  recordVisibleTranscriptRevision: ReturnType<typeof vi.fn>;
}

interface FakeProviderOptions {
  language?: string;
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
  onUnmatchedSpeech: () => void;
  onMicReleased: (reason: MicReleaseReason) => void;
  onError: () => void;
  onWakeWordDetected: (stream: MediaStream, handoff?: WakeWordCaptureHandoff) => void;
  dispose: ReturnType<typeof vi.fn>;
}[] = [];

vi.mock("../../audio-integration", () => ({
  PcmVoiceStreamProvider: class {
    onResult: ((s: string) => void) | null = null;
    onError: ((s: { message: string; code?: string }) => void) | null = null;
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
    canRetryRetained = vi.fn(() => false);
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
    getDiagnostic = () => ({ capturedSamples: 16000, capturedSequence: 0, processedSequence: 0, sentSequence: 0 });
    getLastTurnAudio() {
      return this.lastTurn;
    }
    exportDiagnostic() {
      return JSON.stringify({ schemaVersion: 1, state: "failed" });
    }
    get language() { return this.options?.language ?? "en"; }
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

    constructor(opts: Omit<typeof wakeListeners[number], "dispose">) {
      wakeListeners.push({ ...opts, dispose: this.dispose });
    }
  },
}));

vi.mock("./audioWav", () => ({
  extractPcm16FromWav: () => extractedWav,
  pcm16DurationMs: () => 1_000,
}));

import { useDictationNotes } from "../studio/useDictationNotes";
import { DictationRecorder } from "./DictationRecorder";
import { DictionaryRecorder } from "./components/DictationRecorder";
import { useDictationDictionary } from "./useDictationDictionary";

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

  it.each([31999, 32000])("keeps the original local hints for a quiet retry at %i samples", async samples => {
    const user = userEvent.setup();
    const onCaptured = vi.fn();
    const view = renderWithProviders(<DictationRecorder language="fr" onCaptured={onCaptured} />);
    await user.click(screen.getByText(strings.dictationStudio.dictionary));
    await user.type(screen.getByLabelText(strings.dictationStudio.dictionaryHelp), "Vrooli\nAna -> Anna");
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed.at(-1)!;
    expect(provider.options).toMatchObject({ language: "fr", vocabulary: "Vrooli." });
    view.rerender(<DictationRecorder language="es" onCaptured={onCaptured} />);
    expect(provider.dispose).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    extractedWav = { pcm: new Uint8Array(samples * 2).fill(1), sampleRateHz: 16000 };
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 2000, capturedAt: 0,
      initialPrompt: samples >= 32000 ? provider.options?.vocabulary : undefined,
    };
    provider.getDiagnostic = () => ({ capturedSamples: samples, noSpeechDetected: true });
    act(() => { provider.onResult?.(""); });
    await waitFor(() => expect(onCaptured).toHaveBeenCalledOnce());
    expect(onCaptured.mock.calls[0]?.[0].language).toBe("fr");
    expect(onCaptured.mock.calls[0]?.[0].initialPrompt).toBe(samples < 32000 ? undefined : "Vrooli.");
  });

  it("replaces a preconnected language only when the next recording begins", async () => {
    const user = userEvent.setup();
    const view = renderWithProviders(<DictationRecorder onCaptured={() => {}} language="ja" />);
    const warmed = constructed[0]!;
    expect(warmed.preConnect).toHaveBeenCalledWith("ja");
    view.rerender(<DictationRecorder onCaptured={() => {}} language="es" />);
    expect(warmed.dispose).not.toHaveBeenCalled();
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(warmed.dispose).toHaveBeenCalledOnce();
    const active = constructed[1]!;
    expect(active.options?.language).toBe("es");
    expect(active.preConnect).toHaveBeenCalledWith("es");
    expect(active.start).toHaveBeenCalledOnce();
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
      await firstStart;
    });
    expect(recorder()).toHaveAttribute("data-recorder-state", "cancelled");
    expect(constructed).toHaveLength(1);
    expect(onTranscript).not.toHaveBeenCalled();

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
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
    expect(screen.getByTestId(selectors.dictationStudio.recordStart)).toBeDisabled();
    expect(askToReload()).toBe(true);
    expect(provider.retainForDeparture).toHaveBeenCalledOnce();
    expect(provider.stop).not.toHaveBeenCalled();

    await act(async () => { finishSave(saved); await saving; });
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

  it("offers a retry after an unmatched phrase without starting dictation or resurrecting an old attempt", async () => {
    const user = userEvent.setup();
    const onCaptured = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onTranscript={vi.fn()} />);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
    await screen.findByText(strings.dictationStudio.wakeListening);
    const attempt = wakeListeners[0]!;
    act(() => attempt.onUnmatchedSpeech());
    expect(screen.getByText(strings.dictationStudio.wakeRetry)).toBeInTheDocument();
    expect(onCaptured).not.toHaveBeenCalled();
    expect(constructed.every(provider => provider.start.mock.calls.length === 0)).toBe(true);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeDisarm }));
    act(() => attempt.onUnmatchedSpeech());
    expect(screen.queryByText(strings.dictationStudio.wakeRetry)).not.toBeInTheDocument();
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
    const stalePartial = "stale partial";
    act(() => active.onPartial?.(stalePartial));
    active.lastTurn = { blob: new Blob(["wav"], { type: "audio/wav" }), mimeType: "audio/wav", durationMs: 100, capturedAt: 1 };

    micPermission = "denied";
    rerender(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    expect(active.revokeMicrophonePermission).toHaveBeenCalledOnce();
    expect(screen.getByRole("alert")).toHaveTextContent(strings.dictationStudio.micPermissionDenied);
    expect(screen.queryByText(stalePartial)).not.toBeInTheDocument();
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

  it("keeps the active literal turn when permission arrives after the mode resets", async () => {
    const user = userEvent.setup();
    function Workspace({ literal }: { literal: boolean }) {
      const dictionary = useDictationDictionary();
      return <DictionaryRecorder onCaptured={() => {}} dictionary={{
        ...dictionary, prompt: () => literal ? undefined : "REST API.",
      }} />;
    }
    micPermission = "prompt";
    const { rerender } = renderWithProviders(<Workspace literal />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const active = constructed[0]!;
    expect(active.options?.vocabulary).toBeUndefined();
    expect(active.start).toHaveBeenCalledOnce();
    rerender(<Workspace literal={false} />);
    micPermission = "granted";
    rerender(<Workspace literal={false} />);
    expect(active.dispose).not.toHaveBeenCalled();
    expect(constructed).toHaveLength(1);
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

    expect(constructed[0]!.dispose).toHaveBeenCalledExactlyOnceWith({ cancel: true });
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

  it.each([undefined, "degraded"] as const)("keeps the %s suggestion out of committed text and captured transcript", async policy => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => provider.onReview?.("Thank you.", policy));
    await waitFor(() => expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" })));
    expect(onTranscript).not.toHaveBeenCalled();
    if (policy) expect(onReview).toHaveBeenCalledExactlyOnceWith("Thank you.", { unverified: true });
    else expect(onReview).toHaveBeenCalledExactlyOnceWith("Thank you.");
    expect(screen.queryByText(strings.dictationStudio.captureWithoutText)).toBeNull();
  });

  it.each([
    ["Do not approve.", "Approve.", { changedNegation: true }],
    ["Send 16.", "Send 60.", { changedNumber: true }],
  ] as const)("holds the conflicting final for %j without saving it as delivered", async (segment, final, flags) => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onReview={onReview} onTranscript={onTranscript} />);
    await userEvent.setup().click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => {
      provider.onSegmentFinal?.("Order update.", 0, "applied");
      provider.onSegmentFinal?.(segment, 1, "applied");
      provider.onResult?.("Order update. " + final);
      provider.onResult?.("Second final.");
    });
    await waitFor(() => expect(onCaptured).toHaveBeenCalledOnce());
    expect(onTranscript).not.toHaveBeenCalled();
    expect(onReview).toHaveBeenCalledExactlyOnceWith("Order update. " + final, flags);
    expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" }));
  });

  it("combines a revision with speaker review and ignores partial guesses on the next turn", async () => {
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={vi.fn()} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    act(() => {
      provider.onSegmentFinal?.("Do not send 8.", 0, "applied");
      provider.onReview?.("Send 9.", "degraded", "insufficient_speech");
    });
    expect(onReview).toHaveBeenCalledExactlyOnceWith("Send 9.", {
      changedNegation: true, changedNumber: true, unverified: true, speakerCause: "insufficient_speech",
    });
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(provider.start).toHaveBeenCalledTimes(2));
    act(() => {
      provider.onPartial?.("Do not send 8.");
      provider.onResult?.("Send 9.");
    });
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("Send 9.");
    expect(onReview).toHaveBeenCalledOnce();
  });

  it.each(["applied", "degraded"])("requires review of the %s remainder after a speaker exclusion", async policy => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => {
      provider.onSegmentRejected?.();
      provider.onSegmentFinal?.("Send the invoice.", 1, policy);
      provider.onResult?.("Send the invoice.");
    });
    await waitFor(() => expect(onCaptured).toHaveBeenCalledOnce());
    expect(onTranscript).not.toHaveBeenCalled();
    expect(onReview).toHaveBeenCalledExactlyOnceWith("Send the invoice.",
      policy === "degraded" ? { excluded: true, unverified: true } : { excluded: true });
    expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" }));
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(provider.start).toHaveBeenCalledTimes(2));
    act(() => provider.onResult?.("New instruction."));
    await waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(2));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("New instruction.");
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
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => {
      provider.onSegmentFinal?.("First.", 0, "degraded");
      provider.onSegmentFinal?.("Second.", 1, "applied");
      provider.onResult?.(final);
    });
    expect(onTranscript).not.toHaveBeenCalled();
    expect(onReview).toHaveBeenCalledExactlyOnceWith("First. Second.", { unverified: true });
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

  it.each(["", "The new schedule is ready. "])("holds a split quantity correction after %j until approval", async (prefix) => {
    function Notes() {
      const draft = useDictationNotes(undefined, true);
      return <>
        <textarea aria-label="Test notes" {...draft.fieldProps} value={draft.notes} readOnly />
        <DictationRecorder onCaptured={() => {}} onTurnStart={wake => draft.begin(wake)}
          onTranscript={text => draft.deliver(text, true)} onReview={(text, flags) => draft.review(text, flags)} />
        {draft.proposal && <button onClick={draft.applyProposal}>Accept correction</button>}
        {draft.undo && <button onClick={draft.undo}>Undo correction</button>}
      </>;
    }
    const user = userEvent.setup();
    renderWithProviders(<Notes />);
    const notes = screen.getByRole("textbox", { name: "Test notes" });
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onResult).toBeTruthy());
    const provider = constructed[0]!;
    act(() => provider.onSegmentFinal?.(prefix + "Reserve seventy two places. Sorry.", 0));
    expect(notes).toHaveValue("");
    act(() => provider.onSegmentFinal?.("Twenty seven places.", 1));
    expect(screen.queryByRole("button", { name: "Accept correction" })).toBeNull();
    act(() => provider.onResult?.(""));
    expect(notes).toHaveValue("");
    await user.click(await screen.findByRole("button", { name: "Accept correction" }));
    expect(notes).toHaveValue(prefix + "Reserve twenty seven places.");
    await user.click(screen.getByRole("button", { name: "Undo correction" }));
    expect(notes).toHaveValue("");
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

  it("explains a short rejected phrase without exposing the score or a remote error", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    const provider = constructed[0]!;
    act(() => provider.onSegmentRejected?.(0, 0.123, 0.4, "insufficient_speech"));
    expect(screen.getByText(strings.dictationStudio.excludeShortSpeech)).toHaveAttribute("data-speaker-policy", "rejected");
    expect(screen.queryByText(/0\.123/)).toBeNull();
    act(() => provider.onSegmentRejected?.(1, 0, 0, "private remote error"));
    expect(screen.getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
    expect(screen.queryByText(/private remote error/)).toBeNull();
  });

  it("keeps a positive speaker check with failed separation on the review path", async () => {
    const user = userEvent.setup();
    const onReview = vi.fn();
    const onTranscript = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onReview={onReview} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    act(() => constructed[0]!.onReview?.("Check this.", "degraded", "separation_unavailable"));
    expect(onReview).toHaveBeenCalledWith("Check this.", { unverified: true, speakerCause: "separation_unavailable" });
    expect(onTranscript).not.toHaveBeenCalled();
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

  it.each([
    ["Wait , please", "Wait, please"],
    ["Wait for me instead.", "Wait for me instead."],
  ])("delivers the whole turn once for final %j", async (final, expected) => {
    const onCaptured = vi.fn();
    const onTranscript = vi.fn();
    const onReview = vi.fn();
    const latePreview = "late preview";
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} onTranscript={onTranscript} onReview={onReview} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]?.onReview).toBeTruthy());
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    act(() => {
      provider.onSegmentFinal?.("Wait", 0);
      provider.onSegmentFinal?.(", please", 1);
      provider.onResult?.(final);
      provider.onResult?.("late final");
      provider.onPartial?.(latePreview);
      provider.onSegmentFinal?.("late segment", 2);
      provider.onReview?.("late review");
    });
    await waitFor(() => expect(onCaptured).toHaveBeenCalled());
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith(expected);
    expect(onReview).not.toHaveBeenCalled();
    expect(onCaptured).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ transcript: expected }));
    expect(screen.getByTestId(selectors.dictationStudio.finalTranscript).textContent).toBe(expected);
    expect(screen.queryByText(latePreview)).toBeNull();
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

  it.each(["microphone_access_lost", "retained_route_unavailable", "http_fallback_failed", "incomplete_coverage", "repetition_suppressed", "empty", "unvoiced", "recovering"])("keeps the stopped recording accessible after %s", async (outcome) => {
    const user = userEvent.setup();
    const onCaptured = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    if (outcome !== "microphone_access_lost") {
      await user.click(await screen.findByRole("button", { name: new RegExp(strings.dictationStudio.recordStop, "i") }));
    }
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    if (outcome === "empty" || outcome === "unvoiced" || outcome === "recovering") {
      const recovering = outcome === "recovering";
      if (recovering) onCaptured.mockReturnValue("recovering");
      provider.getDiagnostic = () => ({ capturedSamples: 16000, noSpeechDetected: outcome !== "empty" });
      act(() => provider.onResult?.(""));
      expect(await screen.findByText(recovering ? strings.dictationStudio.captureRetained : strings.dictationStudio.captureWithoutText)).toBeInTheDocument();
      if (recovering) expect(screen.queryByText(strings.dictationStudio.captureWithoutText)).toBeNull();
      expect(onCaptured.mock.calls[0]?.[0].manualNoSpeech).toBe(outcome !== "empty" ? true : undefined);
      expect(onCaptured).toHaveBeenCalledWith(expect.objectContaining({ transcript: "" }));
    } else {
      act(() => provider.onError?.({ message: "Route unavailable", code: outcome }));
      expect(await screen.findByRole("button", { name: strings.dictationStudio.downloadInterruptedAudio })).toBeEnabled();
      expect(screen.getByTestId(selectors.dictationStudio.recordError)).toHaveTextContent("Route unavailable");
      expect(onCaptured).not.toHaveBeenCalled();
    }
  });

  it.each([true, false])("preserves wake origin %s through retained transcription retries", async wake => {
    const user = userEvent.setup();
    const onCaptured = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={onCaptured} />);
    if (wake) {
      await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
      await screen.findByText(strings.dictationStudio.wakeListening);
      act(() => wakeListeners[0]!.onWakeWordDetected({} as MediaStream, { claim: vi.fn(), cancel: vi.fn() }));
    } else {
      await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    }
    await user.click(await screen.findByRole("button", { name: strings.dictationStudio.recordStop }));
    const provider = constructed[0]!;
    provider.lastTurn = {
      blob: { arrayBuffer: () => Promise.resolve(new ArrayBuffer(8)) } as unknown as Blob,
      mimeType: "audio/wav", durationMs: 1_000, capturedAt: 0,
    };
    provider.getDiagnostic = () => ({ capturedSamples: 16000, noSpeechDetected: true });
    provider.canRetryRetained.mockReturnValue(true);
    provider.retryRetained.mockReturnValue(true);
    const interrupted = () => screen.queryByRole("button", { name: strings.dictationStudio.downloadInterruptedAudio });
    for (let attempt = 0; attempt < 2; attempt++) {
      act(() => provider.onError?.({ message: "Offline", code: "http_fallback_failed" }));
      expect(Boolean(interrupted())).toBe(!wake);
      await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryTranscription }));
    }
    act(() => provider.onResult?.(""));
    await waitFor(() => expect(onCaptured).toHaveBeenCalledOnce());
    expect(onCaptured.mock.calls[0]?.[0].manualNoSpeech).toBe(wake ? undefined : true);
    expect(interrupted()).toBeNull();
    expect(provider.start).toHaveBeenCalledOnce();
  });

  it("uses retained speech on Retry without starting another microphone turn", async () => {
    const user = userEvent.setup();
    const onTranscript = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTranscript={onTranscript} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    provider.canRetryRetained.mockReturnValueOnce(true);
    provider.retryRetained.mockReturnValueOnce(true);
    act(() => provider.onError?.({ message: "Retained audio available" }));
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryTranscription }));
    expect(provider.retryRetained).toHaveBeenCalledOnce();
    expect(provider.start).toHaveBeenCalledOnce();
    expect(screen.getByTestId(selectors.dictationStudio.recordState)).toHaveAttribute("data-recorder-state", "transcribing");
    act(() => provider.onResult?.("Recovered draft"));
    expect(onTranscript).toHaveBeenCalledExactlyOnceWith("Recovered draft");
  });

  it("never opens the microphone if a retained turn becomes unavailable before retry", async () => {
    const user = userEvent.setup();
    const onTurnStart = vi.fn();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} onTurnStart={onTurnStart} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    const provider = constructed[0]!;
    await user.click(await screen.findByRole("button", { name: strings.dictationStudio.recordStop }));
    provider.canRetryRetained.mockReturnValueOnce(true);
    act(() => provider.onError?.({ message: "Offline", code: "http_fallback_failed" }));
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.retryTranscription }));
    expect(provider.retryRetained).toHaveBeenCalledOnce();
    expect(provider.start).toHaveBeenCalledOnce();
    expect(onTurnStart).toHaveBeenCalledOnce();
    expect(screen.getByTestId(selectors.dictationStudio.recordError)).toHaveTextContent(strings.dictationStudio.retryUnavailable);
    expect(screen.queryByRole("button", { name: strings.dictationStudio.retryTranscription })).toBeNull();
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

    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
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

    renderWithProviders(<DictationRecorder language="zh" onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]!.start).toHaveBeenCalledTimes(1));
    expect(fetchMock).toHaveBeenCalledWith("/corpus.wav", { credentials: "same-origin" });
    expect(constructed[0]!.preConnect).not.toHaveBeenCalled();
    expect(constructed[0]!.options?.language).toBe("zh");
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

  it.each(["processed", "result"] as const)("retires the backend wait message on %s", async (event) => {
    const internal = "internal durability update";
    const waiting = "Awaiting speech backend";
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    await waitFor(() => expect(constructed[0]).toBeTruthy());
    const provider = constructed[0]!;
    act(() => provider.onStatus?.({ code: "server_ack_pending", message: waiting }));
    expect(screen.getByText(waiting)).toBeInTheDocument();
    act(() => {
      if (event === "result") provider.onResult?.("Finished.");
      else provider.onStatus?.({ code: "processed_acknowledgement", message: internal });
    });
    expect(screen.queryByText(waiting)).not.toBeInTheDocument();
    expect(screen.queryByText(internal)).not.toBeInTheDocument();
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
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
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
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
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

it("can explicitly clear a corrupt dictionary and save a usable replacement", async () => {
  const { DICTIONARY_KEY } = await import("./useDictationDictionary");
  const user = userEvent.setup();
  localStorage.setItem(DICTIONARY_KEY, "{");
  try {
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    const labels = strings.dictationStudio;
    await user.click(screen.getByText(labels.dictionary));
    expect(screen.getByText(labels.dictionaryStorage)).toBeVisible();
    expect(localStorage.getItem(DICTIONARY_KEY)).toBe("{");
    await user.click(screen.getByText(labels.dictionaryClear));
    expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
    expect(screen.queryByText(labels.dictionaryStorage)).toBeNull();
    await user.type(screen.getByLabelText(labels.dictionaryHelp), "ThinkPad");
    await user.click(screen.getByText(labels.dictionarySave));
    expect(localStorage.getItem(DICTIONARY_KEY)).toContain("ThinkPad");
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(constructed.at(-1)?.options?.vocabulary).toBe("ThinkPad.");
  } finally {
    localStorage.removeItem(DICTIONARY_KEY);
  }
});

it("retires a warmed dictionary before recording if browser deletion fails", async () => {
  const { DICTIONARY_KEY } = await import("./useDictationDictionary");
  const user = userEvent.setup();
  const labels = strings.dictationStudio;
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ value: "ThinkPad", enabled: true }));
  const remove = vi.spyOn(Storage.prototype, "removeItem");
  try {
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    expect(constructed[0]?.options?.vocabulary).toBe("ThinkPad.");
    await user.click(screen.getByText(labels.dictionaryActive));
    remove.mockImplementationOnce(() => { throw new Error("blocked"); });
    await user.click(screen.getByText(labels.dictionaryClear));
    expect(screen.getByText(labels.dictionaryPaused)).toBeVisible();
    expect(screen.getByText(labels.dictionaryStorage)).toBeVisible();
    await user.click(screen.getByTestId(selectors.dictationStudio.recordStart));
    expect(constructed[0]?.dispose).toHaveBeenCalledOnce();
    expect(constructed[1]?.options?.vocabulary).toBeUndefined();
    expect(constructed[1]?.start).toHaveBeenCalledOnce();
  } finally {
    remove.mockRestore();
    localStorage.removeItem(DICTIONARY_KEY);
  }
});

describe("Capture handoff", () => {
  it("fences late wake callbacks after the listener has failed", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} />);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.wakeArm }));
    await screen.findByText(strings.dictationStudio.wakeListening);
    const listener = wakeListeners[0]!;
    act(() => listener.onError());
    expect(screen.getByRole("alert")).toHaveTextContent(strings.dictationStudio.wakeUnavailable);
    act(() => {
      listener.onError();
      listener.onMicReleased("ended");
      listener.onWakeWordDetected({} as MediaStream, { claim: vi.fn(), cancel: vi.fn() });
    });
    expect(listener.dispose).toHaveBeenCalledOnce();
    expect(constructed.every(provider => provider.start.mock.calls.length === 0)).toBe(true);
  });

  it("retains recording controls and displays a failed departure when the journal rejects", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationRecorder onCaptured={() => {}} renderControl={({ recording, disabled, toggle }) => (
      <button type="button" disabled={disabled} data-testid="pane-toggle" aria-pressed={recording} onClick={toggle} />
    )} />);
    const toggle = screen.getByTestId("pane-toggle");
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-pressed", "true");
    const provider = constructed[0]!;
    provider.retainForDeparture.mockRejectedValueOnce(new Error("quota"));
    await user.click(toggle);
    expect(toggle).toBeDisabled();
    const leave = new Event("beforeunload", { cancelable: true });
    act(() => { window.dispatchEvent(leave); });
    expect(leave.defaultPrevented).toBe(true);
    await screen.findByText(strings.dictationStudio.saveBeforeLeavingFailed);
    expect(provider.stop).toHaveBeenCalledOnce();
    expect(provider.retainForDeparture).toHaveBeenCalledOnce();
    expect(toggle).toBeEnabled();
  });
});
