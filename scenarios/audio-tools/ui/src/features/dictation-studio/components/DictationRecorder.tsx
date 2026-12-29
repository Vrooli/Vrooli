import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { RotateCcw, X } from "lucide-react";
import { useOutletContext } from "react-router-dom";

import {
  PcmVoiceStreamProvider,
  MicReadinessIndicator,
  getSharedAudioContext,
  keepAudioContextAwake,
  preloadCanonicalPcmCapture,
} from "../../../audio-integration";
import { VoiceInputButton } from "@vrooli/react-component-library/VoiceInputButton/4";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { AppNavigationGuard } from "../../../components/AppShell";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { selectors } from "../../../consts/selectors";
import { useMicPermission } from "../../diagnostics/useMicPermission";
import { extractPcm16FromWav, pcm16DurationMs, type ExtractedPcm } from "../audioWav";
import type { ReplayHints } from "../localReplay";
import {
  armIdleSuspend,
  installVoiceHistoryDeparture,
  installVoicePageLifecycle,
  joinTranscriptText,
  TranscriptBuffer,
  type RevisionWarnings,
  loadWakeWordTemplate,
  PassiveListener,
  suspendSharedAudioContext,
  TurnJournal,
  type SpeakerPolicyCause,
  type MicReleaseReason,
  type QuietRetryPlan,
  type StreamTurnDiagnostic,
  type WakeWordCaptureHandoff,
} from "@vrooli/audio-capture-browser";
import { registerVoiceTransport } from "../../../audio-integration/registerVoiceTransport";
import { voiceCoreServices } from "../../../audio-integration/voiceCoreServices";
import { useDictationDictionary } from "../useDictationDictionary";
import { SpeakerNotices } from "./SpeakerNotices";
import { mergeWarnings, speakerWarning, type SpeakerWarnings } from "../speakerWarnings";
import { DictationDictionary } from "./DictationDictionary";
import { InterruptedRecordingRecovery } from "./InterruptedRecordingRecovery";

registerVoiceTransport();

type VirtualCaptureShape = "burst" | "chunked";

function virtualCaptureConfig(): { url: string; shape: VirtualCaptureShape; targetSamples: number } | null {
  if (typeof window === "undefined") return null;
  const params = new URLSearchParams(window.location.search);
  if (params.get("stt_test_mode") !== "1" || params.get("stt_capture_source") !== "virtual") return null;
  const url = params.get("stt_corpus_url");
  if (!url) return null;
  const shape = params.get("stt_capture_shape") === "chunked" ? "chunked" : "burst";
  const targetSamples = Number(params.get("stt_virtual_samples") ?? "0");
  if (!Number.isSafeInteger(targetSamples) || targetSamples <= 0) return null;
  return { url, shape, targetSamples };
}

function emptyMediaStream(): MediaStream {
  return { getTracks: () => [] } as unknown as MediaStream;
}

function createVirtualCapture(
  config: { shape: VirtualCaptureShape; targetSamples: number },
  { pcm, sampleRateHz }: ExtractedPcm,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
): { stop(): void } {
  const view = new DataView(pcm.buffer, pcm.byteOffset, pcm.byteLength);
  const baseSamples = pcm.byteLength / 2;
  const frameSamples = config.shape === "chunked" ? 1_600 : baseSamples;
  let stopped = false;
  let offset = 0;
  const pump = () => {
    if (stopped) return;
    // Yield between bounded batches. The provider must be able to open the
    // WebSocket and receive processed acknowledgements while a large
    // accelerated turn is being journaled; generating the whole turn in one
    // synchronous callback queues every IndexedDB append ahead of compaction.
    for (let batch = 0; batch < 256 && offset < config.targetSamples; batch += 1) {
      const length = Math.min(frameSamples, config.targetSamples - offset);
      const samples = new Float32Array(length);
      for (let index = 0; index < length; index += 1) {
        samples[index] = view.getInt16(((offset + index) % baseSamples) * 2, true) / 32_768;
      }
      onFrame(samples, sampleRateHz);
      offset += length;
    }
    if (offset < config.targetSamples) setTimeout(pump, 0);
  };
  setTimeout(pump, 0);
  return { stop: () => { stopped = true; } };
}

export interface CapturedClip extends ReplayHints {
  manualNoSpeech?: boolean;
  quietRetry?: QuietRetryPlan;
  /** raw signed-16-bit little-endian PCM */
  audio: Uint8Array;
  durationMs: number;
  sampleRateHz: number;
  /** the streamed batch transcript for this turn */
  transcript: string;
}

export type { SpeakerWarnings } from "../speakerWarnings";
export type ReviewHandler = (text: string, warnings?: SpeakerWarnings & RevisionWarnings) => void;

interface Props {
  language?: string;
  onTurnStart?: (wake: boolean) => void;
  renderControl?: (controls: { recording: boolean; disabled: boolean; toggle: () => void }) => React.ReactNode;
  /** Return "recovering" when the parent owns the empty transcript status. */
  onCaptured: ((clip: CapturedClip) => void) | ((clip: CapturedClip) => "recovering" | undefined);
  /** Receives streamed text even when the bounded replay copy is unavailable. */
  onTranscript?: (text: string) => void;
  onReview?: ReviewHandler;
}

type RecorderState = "idle" | "preparing" | "recording" | "transcribing" | "captured" | "failed" | "cancelled";

// DictationRecorder reuses PcmVoiceStreamProvider — the same WebSocket capture
// path the diagnostics LiveTry uses — to record one turn, surface the batch
// transcript, and hand the retained PCM (via getLastTurnAudio) up for
// corpus storage. It never touches MediaRecorder directly.
export function DictationRecorder(props: Props) {
  const dictionary = useDictationDictionary();
  return <DictionaryRecorder {...props} dictionary={dictionary} />;
}

export function DictionaryRecorder({ dictionary, language = "en", onCaptured, onTranscript, onReview, onTurnStart, renderControl }:
  Props & { dictionary: ReturnType<typeof useDictationDictionary> }) {
  const callbacks = useRef({ onCaptured, onTranscript, onReview, onTurnStart });
  useLayoutEffect(() => { callbacks.current = { onCaptured, onTranscript, onReview, onTurnStart }; }, [onCaptured, onTranscript, onReview, onTurnStart]);
  const { t } = useTranslation();
  const virtualCapture = virtualCaptureConfig();
  const virtualCaptureEnabled = virtualCapture !== null;
  const navigationGuard = useOutletContext<AppNavigationGuard | null>();
  const providerRef = useRef<PcmVoiceStreamProvider | null>(null);
  const pendingCapture = useRef<PcmVoiceStreamProvider | null>(null);
  const readyCapture = useRef<{ provider: PcmVoiceStreamProvider; recording: boolean } | null>(null);
  const departureAttempt = useRef<{ saved: Promise<boolean> } | null>(null);
  const rafRef = useRef<number>(0);
  const audioNodesRef = useRef<AudioNode[]>([]);
  const audioLevelRef = useRef(0);
  const lastAudioLevelUpdateAtMsRef = useRef(Number.NEGATIVE_INFINITY);
  const noAudioTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [state, setState] = useState<RecorderState>("idle");
  const [audioLevel, setAudioLevel] = useState(0);
  const [partial, setPartial] = useState("");
  const [finalText, setFinalText] = useState("");
  const [canRetry, setCanRetry] = useState(false);
  const [error, setError] = useState("");
  const [streamStatus, setStreamStatus] = useState<{ code: string; message: string } | null>(null);
  const acknowledgeStream = () => setStreamStatus(current =>
    current?.code === "server_ack_pending" ? null : current);
  // Segment and terminal events can arrive before React renders the warning.
  const turnWarnings = useRef<SpeakerWarnings>({});
  const [visibleWarnings, showWarnings] = useState<SpeakerWarnings>({});
  const warn = (kind: "unverified" | "excluded", cause?: SpeakerPolicyCause) => {
    turnWarnings.current = mergeWarnings(turnWarnings.current, speakerWarning(kind, cause));
    showWarnings(turnWarnings.current);
  };
  const [captureMissing, setCaptureMissing] = useState(false);
  const [capture, setCapture] = useState<{ seconds: number; empty: boolean } | null>(null);
  const [noAudioDetected, setNoAudioDetected] = useState(false);
  const [diagnostic, setDiagnostic] = useState<StreamTurnDiagnostic | null>(null);
  const transcriptBuffer = useRef(new TranscriptBuffer());
  const visibleTranscriptRef = useRef("");
  const micPermission = useMicPermission();
  const wakeAttempt = useRef<{ listener: PassiveListener | null } | null>(null);
  // Wake listening ends on failure. The original capture intent still
  // governs quiet-speech recovery across subsequent transcription attempts.
  const manualCapture = useRef(false);
  const wakeTurn = useRef(false);
  const requestWakeRevocation = useRef(() => {});
  const [wakeStatus, setWakeStatus] = useState<"off" | "starting" | "listening" | "retry">("off");
  const [wakeInterruption, setWakeInterruption] = useState<"permission" | "ended" | null>(null);
  const [interruptedAudio, setInterruptedAudio] = useState<{ blob: Blob; key?: string } | null>(null);
  const [departureStatus, setDepartureStatus] = useState<"saving" | "saved" | "failed" | null>(null);

  const disarmWake = useCallback((reason: MicReleaseReason) => {
    const attempt = wakeAttempt.current;
    wakeAttempt.current = null;
    attempt?.listener?.dispose(reason);
    if (attempt) armIdleSuspend();
    if (reason !== "unmount") setWakeStatus("off");
  }, []);

  useEffect(() => {
    if (micPermission === "denied") {
      requestWakeRevocation.current();
      if (wakeAttempt.current) {
        disarmWake("permission-revoked");
        setWakeInterruption("permission");
      } else {
        // A native track may end before the Permissions API reports denial.
        setWakeInterruption((current) => current === "ended" ? "permission" : current);
      }
    } else if (micPermission === "granted") {
      setWakeInterruption((current) => current === "permission" ? null : current);
    }
  }, [disarmWake, micPermission]);

  const finishWakeTurn = useCallback(() => {
    if (!wakeTurn.current) return;
    wakeTurn.current = false;
    armIdleSuspend();
  }, []);

  const stopLevelMonitor = useCallback(() => {
    cancelAnimationFrame(rafRef.current);
    rafRef.current = 0;
    audioLevelRef.current = 0;
    lastAudioLevelUpdateAtMsRef.current = Number.NEGATIVE_INFINITY;
    setAudioLevel(0);
    for (const node of audioNodesRef.current) {
      try {
        node.disconnect();
      } catch {
        // Already disconnected.
      }
    }
    audioNodesRef.current = [];
    if (noAudioTimerRef.current) {
      clearTimeout(noAudioTimerRef.current);
      noAudioTimerRef.current = null;
    }
  }, []);

  const stopRecording = useCallback(() => {
    const capture = readyCapture.current;
    if (!capture?.recording) return;
    capture.recording = false;
    setState("transcribing");
    stopLevelMonitor();
    // Freeze the accepted sample boundary and let the normal stop drain finish.
    capture.provider.markStopRequested();
    capture.provider.stop();
  }, [stopLevelMonitor]);

  const offerInterruptedAudio = useCallback((provider: PcmVoiceStreamProvider) => {
    const retained = provider.getLastTurnAudio();
    if (!retained) return;
    const turn = provider.getDiagnostic();
    setInterruptedAudio({
      blob: retained.blob,
      key: turn.sessionId ? TurnJournal.key(turn.sessionId, BigInt(turn.generation)) : undefined,
    });
  }, []);

  const saveBeforeLeaving = useCallback(() => {
    if (departureAttempt.current) return departureAttempt.current.saved;
    const provider = readyCapture.current?.provider;
    if (wakeTurn.current || !provider || providerRef.current !== provider ||
        provider.getDiagnostic().capturedSamples === 0) return;
    readyCapture.current = null;
    providerRef.current = null;
    stopLevelMonitor();
    setPartial("");
    setStreamStatus(null);
    setState("cancelled");
    setDepartureStatus("saving");
    const saved = provider.retainForDeparture().catch(() => false);
    const attempt = { saved };
    departureAttempt.current = attempt;
    offerInterruptedAudio(provider);
    void saved.then((committed) => {
      if (departureAttempt.current !== attempt) return;
      departureAttempt.current = null;
      setDiagnostic(provider.getDiagnostic());
      setDepartureStatus(committed ? "saved" : "failed");
    });
    return saved;
  }, [offerInterruptedAudio, stopLevelMonitor]);

  useEffect(() => navigationGuard?.registerBeforePageChange(() => !!saveBeforeLeaving()), [navigationGuard, saveBeforeLeaving]);
  useEffect(() => installVoiceHistoryDeparture(saveBeforeLeaving), [saveBeforeLeaving]);

  useEffect(() => {
    if ((state !== "recording" && state !== "transcribing" && departureStatus !== "saving") || wakeTurn.current) return;
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (!saveBeforeLeaving()) return;
      event.preventDefault();
    };
    window.addEventListener("beforeunload", beforeUnload);
    return () => window.removeEventListener("beforeunload", beforeUnload);
  }, [departureStatus, saveBeforeLeaving, state]);

  const startLevelMonitor = (stream: MediaStream | null) => {
    stopLevelMonitor();
    const win = window as Window & {
      AudioContext?: typeof AudioContext;
      webkitAudioContext?: typeof AudioContext;
    };
    const AudioContextCtor = win.AudioContext ?? win.webkitAudioContext;
    if (!stream || !AudioContextCtor || virtualCaptureConfig()) return;

    try {
      const ctx = wakeTurn.current ? getSharedAudioContext() : new AudioContextCtor();
      void ctx.resume().catch(() => undefined);
      const source = ctx.createMediaStreamSource(stream);
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 512;
      source.connect(analyser);
      audioNodesRef.current = [source, analyser];
      const data = new Uint8Array(analyser.frequencyBinCount);

      const tick = (atMs: number) => {
        analyser.getByteTimeDomainData(data);
        let sum = 0;
        for (const point of data) {
          const normalized = (point - 128) / 128;
          sum += normalized * normalized;
        }
        const nextLevel = Math.min(1, Math.sqrt(sum / data.length) * 4);
        audioLevelRef.current = nextLevel;
        // Keep analysis at the audio/render cadence for reliable silence
        // detection, but limit React updates to 20 Hz. Updating the entire
        // recorder tree on every display frame competes with transcript
        // rendering while the stream is producing partials.
        if (atMs - lastAudioLevelUpdateAtMsRef.current >= 50) {
          lastAudioLevelUpdateAtMsRef.current = atMs;
          setAudioLevel(nextLevel);
        }
        rafRef.current = requestAnimationFrame(tick);
      };
      rafRef.current = requestAnimationFrame(tick);
      noAudioTimerRef.current = setTimeout(() => {
        if (audioLevelRef.current < 0.01) {
          setNoAudioDetected(true);
        }
      }, 2_000);
    } catch {
      stopLevelMonitor();
    }
  };

  const captureTurn = async (text: string, empty: boolean, manualNoSpeech: boolean) => {
    const provider = providerRef.current;
    if (!provider) return;
    const last = provider.getLastTurnAudio();
    if (!last) {
      setCaptureMissing(true);
      // A bounded whole-turn replay copy is deliberately not retained forever.
      // The stream may still have delivered a complete transcript, so do not
      // leave the recorder in "transcribing" with no recoverable outcome.
      setState("failed");
      return;
    }
    try {
      const buf = await last.blob.arrayBuffer();
      // Cancellation may dispose this provider while the retained audio is
      // being read. Do not publish a result from a turn the user cancelled.
      if (providerRef.current !== provider) return;
      const { pcm, sampleRateHz } = extractPcm16FromWav(buf);
      const durationMs = pcm16DurationMs(pcm.byteLength, sampleRateHz);
      setInterruptedAudio(previous => previous?.blob === last.blob ? null : previous);
      setCaptureMissing(false);
      setState("captured");
      const disposition = callbacks.current.onCaptured({ audio: pcm, durationMs, sampleRateHz, transcript: text,
        ...(empty && manualNoSpeech ? { manualNoSpeech: true, quietRetry: last.quietRetry, initialPrompt: last.initialPrompt, language: provider.language } : {}),
      });
      setCapture({ seconds: Math.round(durationMs / 100) / 10, empty: empty && disposition !== "recovering" });
    } catch {
      if (providerRef.current !== provider) return;
      setCaptureMissing(true);
      setState("failed");
    }
  };

  const providerVocabulary = useRef<string | undefined>(undefined);

  function ensureProvider(): PcmVoiceStreamProvider {
    const vocabulary = dictionary.prompt();
    // The socket fixes its decoder hints at handshake. Only a new turn can
    // replace it. Retained retries keep the failed turn's original hints.
    if (providerRef.current && (providerVocabulary.current !== vocabulary || providerRef.current.language !== language)) {
      const previous = providerRef.current;
      providerRef.current = null;
      readyCapture.current = null;
      previous.dispose();
    }
    if (providerRef.current === null) {
      providerVocabulary.current = vocabulary;
      const virtual = virtualCapture;
      const sources = new WeakMap<MediaStream, ExtractedPcm>();
      const p = new PcmVoiceStreamProvider(virtual ? {
        dictation: true, vocabulary, language,
        fastFirstWireBatch: true,
        getUserMedia: async () => {
          const response = await fetch(virtual.url, { credentials: "same-origin" });
          if (!response.ok) throw new Error(`virtual corpus request failed (${response.status})`);
          const pcm = extractPcm16FromWav(await response.arrayBuffer());
          const stream = emptyMediaStream();
          sources.set(stream, pcm);
          return stream;
        },
        captureFactory: (stream, onFrame) => {
          const pcm = sources.get(stream);
          if (!pcm) throw new Error("virtual corpus audio is unavailable");
          return createVirtualCapture(virtual, pcm, onFrame);
        },
        // The accelerated source is not a realtime/device claim. Preserve
        // exact sample-range accounting while reducing browser persistence
        // overhead from 100 ms to 1 s wire batches. Real microphone and Device Control
        // fake-media runs use the audio-tools host's responsive 50 ms cadence.
        wireBatchSamples: 16_000,
      } : { dictation: true, vocabulary, language, wireBatchSamples: 800, quietRetry: true });
      const complete = (text: string, review?: string, policy?: "degraded", cause?: SpeakerPolicyCause) => {
        if (providerRef.current !== p) return;
        const draft = transcriptBuffer.current.finishForReview(text, review);
        if (draft === null) return;
        acknowledgeStream();
        if (policy === "degraded") warn("unverified", cause);
        readyCapture.current = null;
        const manualNoSpeech = manualCapture.current && p.getDiagnostic().noSpeechDetected === true;
        finishWakeTurn();
        setPartial("");
        const { onReview, onTranscript } = callbacks.current;
        const { text: suggestion, revision } = draft;
        // Speaker approval alone cannot establish that a rewritten or
        // filtered final still means what the settled segments said.
        const warnings = turnWarnings.current;
        const needsReview = warnings.unverified || warnings.excluded || revision !== null;
        const committed = review || (onReview && needsReview) ? "" : suggestion;
        setFinalText(committed);
        stopLevelMonitor();
        if (!committed && suggestion && onReview) {
          if (needsReview) {
            onReview(suggestion, { ...warnings, ...revision });
            showWarnings({}); // The review now owns the warning.
          } else onReview(suggestion);
        } else onTranscript?.(committed);
        void captureTurn(committed, !suggestion, manualNoSpeech);
      };
      p.onResult = (text) => complete(text);
      if (callbacks.current.onReview) p.onReview = (text, policy?: "degraded", cause?: SpeakerPolicyCause) => {
        complete("", text, policy, cause);
      };
      p.onError = (msg) => {
        if (providerRef.current !== p) return;
        setCanRetry(p.canRetryRetained());
        const stopped = readyCapture.current;
        const recoveryFailed = msg.code === "retained_route_unavailable" ||
          msg.code === "http_fallback_failed" || msg.code === "incomplete_coverage" || msg.code === "repetition_suppressed";
        if (manualCapture.current && stopped?.provider === p &&
            (msg.code === "microphone_access_lost" || (recoveryFailed && !stopped.recording))) {
          offerInterruptedAudio(p);
        }
        readyCapture.current = null;
        finishWakeTurn();
        if (msg.code === "speaker_rejected" && msg.speakerPolicyCause) {
          warn("excluded", msg.speakerPolicyCause);
          setError("");
        } else {
          setError(msg.message);
        }
        setState("failed");
        stopLevelMonitor();
      };
      p.onPartial = (text, segmentLocal) => {
        if (providerRef.current !== p) return;
        setPartial(transcriptBuffer.current.partial(text, segmentLocal).interimText);
      };
      p.onSegmentRejected = (_index, _score, _threshold, cause) => {
        if (providerRef.current === p) warn("excluded", cause);
      };
      p.onSegmentFinal = (text, segmentIndex, speakerPolicy, _endSample, cause) => {
        if (providerRef.current !== p) return;
        const transcript = transcriptBuffer.current.segmentFinal(text, segmentIndex);
        if (!transcript.accepted) return;
        if (speakerPolicy === "degraded") warn("unverified", cause);
        setFinalText(transcript.committedText);
        setPartial(transcript.interimText);
      };

      p.onStatus = ({ code, message }) => {
        if (providerRef.current !== p) return;
        if (code === "mic_permission_revoked") {
          readyCapture.current = null;
          providerRef.current = null;
          finishWakeTurn();
          stopLevelMonitor();
          offerInterruptedAudio(p);
          transcriptBuffer.current.reset();
          visibleTranscriptRef.current = "";
          setPartial("");
          setFinalText("");
          setError("");
          setStreamStatus(null);
          setWakeInterruption("permission");
          setState("cancelled");
          return;
        }
        // Processed coverage is a durability signal consumed by the
        // diagnostic ledger. It must not replace the user-facing connection
        // state while a deterministic or real microphone turn is running.
        if (code === "processed_acknowledgement") acknowledgeStream();
        else setStreamStatus({ code, message });
      };
      p.onDiagnostic = (next) => {
        if (providerRef.current === p) setDiagnostic(next);
      };
      providerRef.current = p;
    }
    return providerRef.current;
  }

  useEffect(() => {
    const uninstall = installVoicePageLifecycle({
      onVisibilityChange: () => {},
      cancelPendingStarts: (reason) => {
        const pending = pendingCapture.current;
        if (!pending && !wakeAttempt.current && !wakeTurn.current) return;
        disarmWake(reason);
        if (pending && providerRef.current === pending) {
          pendingCapture.current = null;
          providerRef.current = null;
          pending.dispose({ cancel: true });
          finishWakeTurn();
          stopLevelMonitor();
          setStreamStatus(null);
          setState("cancelled");
        }
        suspendSharedAudioContext();
      },
      isActiveRecording: () => wakeTurn.current || readyCapture.current?.recording === true,
      stopActiveRecording: () => {
        if (!wakeTurn.current) {
          stopRecording();
          suspendSharedAudioContext();
          return;
        }
        readyCapture.current = null;
        finishWakeTurn();
        providerRef.current?.dispose({ cancel: true });
        providerRef.current = null;
        stopLevelMonitor();
        setPartial("");
        setState("cancelled");
      },
      suspendAudio: () => {},
    });
    return () => {
      uninstall();
      disarmWake("unmount");
      pendingCapture.current = null;
      readyCapture.current = null;
      departureAttempt.current = null;
      providerRef.current?.dispose();
      providerRef.current = null;
      stopLevelMonitor();
    };
  }, [disarmWake, finishWakeTurn, stopLevelMonitor, stopRecording]);

  // Keep the standalone Dictation Studio recorder on the same warm path as
  // the diagnostics voice hook. Once permission is granted, opening the
  // transport ahead of the click removes WebSocket negotiation from the
  // user's first spoken turn. The provider now reuses this socket in start().
  //
  // Route through a ref: ensureProvider is re-created every render, and
  // including it in the deps below would call preConnect again on every
  // parent render instead of only when permission changes.
  const ensureProviderRef = useRef(ensureProvider);
  ensureProviderRef.current = ensureProvider;
  requestWakeRevocation.current = () => {
    if (wakeTurn.current) providerRef.current?.revokeMicrophonePermission();
  };
  useEffect(() => {
    // The first grant can arrive after start() has captured this turn's
    // vocabulary. Only a new recording may replace that provider or its retry.
    if (micPermission === "granted" && !virtualCaptureEnabled && !providerRef.current) {
      const provider = ensureProviderRef.current();
      provider.preConnect(provider.language);
    }
  }, [micPermission, virtualCaptureEnabled]);

  const retryTranscription = () => {
    // The retained turn may expire between rendering and clicking. Only
    // the explicit microphone control can start a new recording.
    setCanRetry(false);
    setError("");
    setState("transcribing");
    if (!providerRef.current?.retryRetained()) {
      setState("failed");
      setError(t(strings.dictationStudio.retryUnavailable));
    }
  };

  const start = async (handoff?: WakeWordCaptureHandoff) => {
    if (pendingCapture.current || departureAttempt.current || state === "recording" || state === "transcribing") {
      handoff?.cancel();
      return;
    }
    if (!handoff) disarmWake("owner-replaced");
    setCanRetry(false);
    callbacks.current.onTurnStart?.(!!handoff);
    manualCapture.current = !handoff;
    wakeTurn.current = !!handoff;
    setDepartureStatus(null);
    setWakeInterruption(null);
    setError("");
    // Surface the attempt immediately. Some backends emit their first status
    // only after media negotiation, but the UI must not look inert while that
    // negotiation is in progress.
    setPartial("");
    setFinalText("");
    transcriptBuffer.current.reset();
    visibleTranscriptRef.current = "";
    setCaptureMissing(false);
    setCapture(null);
    turnWarnings.current = {};
    showWarnings({});
    setNoAudioDetected(false);
    setDiagnostic(null);
    setState("preparing");

    // This handler is still running in the microphone-button gesture. Resume
    // the shared context and start loading the capture worklet before the
    // first await below. If this is deferred until provider.start() reaches
    // makeCapture(), mobile browsers can lose the gesture activation and the
    // first voiced frame pays the full context/worklet startup cost.
    try {
      keepAudioContextAwake();
      const context = getSharedAudioContext();
      if (context.state !== "running") void context.resume().catch(() => undefined);
      void preloadCanonicalPcmCapture(context).catch(() => undefined);
    } catch {
      // Capture still has the ScriptProcessor fallback when the browser does
      // not expose AudioContext or AudioWorklet.
    }
    let provider: PcmVoiceStreamProvider | undefined;
    try {
      provider = ensureProviderRef.current();
      pendingCapture.current = provider;
      // Permission may still be unknown on the first press, so the readiness
      // effect above cannot always warm the transport in time. Start the
      // handshake in parallel with getUserMedia; preConnect only admits the
      // stream transport and does not transmit or reserve audio capacity.
      // A virtual turn validates its WAV during acquisition. Delay admission
      // until the validation succeeds so rejected fixtures occupy no slots.
      if (!virtualCaptureEnabled) provider.preConnect(provider.language);
      // A permission-warmed socket may already be open before the button
      // press. Do not overwrite its connected status with the initial
      // connecting label; doing so made the voice button look stalled even
      // though the transport was ready and capture had begun.
      if (typeof provider.isStreamConnected !== "function" || !provider.isStreamConnected()) {
        setStreamStatus({ code: "connecting", message: "Connecting to speech stream…" });
      }
      if (handoff) await provider.start(handoff);
      else await provider.start();
      if (providerRef.current !== provider) return;
      if (provider.getDiagnostic().terminalReason === "composition_mismatch") return;
      startLevelMonitor(provider.getStream());
      readyCapture.current = { provider, recording: true };
      setState("recording");
    } catch (e) {
      handoff?.cancel();
      if (provider && providerRef.current !== provider) return;
      if (handoff) {
        provider?.dispose();
        providerRef.current = null;
        finishWakeTurn();
      }
      const permissionDenied = e instanceof DOMException &&
        (e.name === "NotAllowedError" || e.name === "PermissionDeniedError");
      setError(permissionDenied
        ? t(strings.dictationStudio.micPermissionDenied)
        : (e as Error).message || t(strings.dictationStudio.saveError));
      setState("failed");
      stopLevelMonitor();
    } finally {
      if (pendingCapture.current === provider) pendingCapture.current = null;
    }
  };

  const toggleWake = async () => {
    if (wakeAttempt.current) {
      disarmWake("manual-stop");
      return;
    }
    setError("");
    if (micPermission === "denied") {
      setWakeInterruption("permission");
      return;
    }
    setWakeInterruption(null);
    setWakeStatus("starting");
    const attempt: { listener: PassiveListener | null } = { listener: null };
    wakeAttempt.current = attempt;
    try {
      keepAudioContextAwake();
      const context = getSharedAudioContext();
      if (context.state !== "running") void context.resume().catch(() => undefined);
      const { engine, template } = await loadWakeWordTemplate(voiceCoreServices, null, undefined, () => {});
      if (wakeAttempt.current !== attempt) return;
      if (!engine || !template) {
        disarmWake("manual-stop");
        setError(t(strings.wakeWordAdmin.noTemplate));
        return;
      }
      attempt.listener = new PassiveListener({
        engine,
        template,
        audioContext: context,
        captureCommand: true,
        onUnmatchedSpeech: () => {
          if (wakeAttempt.current === attempt) setWakeStatus("retry");
        },
        onWakeWordDetected: (_stream, handoff) => {
          if (wakeAttempt.current !== attempt || !handoff) return;
          wakeAttempt.current = null;
          setWakeStatus("off");
          void start(handoff);
        },
        onError: () => {
          if (wakeAttempt.current !== attempt) return;
          disarmWake("setup-error");
          setError(t(strings.dictationStudio.wakeUnavailable));
        },
        onMicReleased: (reason) => {
          if (wakeAttempt.current !== attempt) return;
          disarmWake(reason);
          if (reason === "ended") setWakeInterruption("ended");
        },
      });
      await attempt.listener.start();
      if (wakeAttempt.current !== attempt) return;
      setWakeStatus("listening");
    } catch {
      if (wakeAttempt.current !== attempt) return;
      disarmWake("setup-error");
      setError(t(strings.dictationStudio.wakeUnavailable));
    }
  };

  // Measure at the consumer seam: React has committed the current transcript
  // DOM before this layout effect runs. Provider callback timestamps alone
  // would hide rendering and main-thread delay from the visible-update gap.
  useLayoutEffect(() => {
    const visibleText = joinTranscriptText(finalText, partial);
    if (!visibleText || visibleText === visibleTranscriptRef.current) return;
    visibleTranscriptRef.current = visibleText;
    providerRef.current?.recordVisibleTranscriptRevision();
  }, [partial, finalText]);

  const cancel = () => {
    if (state !== "transcribing") return;
    const provider = providerRef.current;
    if (provider && manualCapture.current) offerInterruptedAudio(provider);
    provider?.dispose({ cancel: true });
    providerRef.current = null;
    readyCapture.current = null;
    finishWakeTurn();
    setPartial("");
    setState("cancelled");
    stopLevelMonitor();
  };

  const download = (blob: Blob, filename: string) => {
    const href = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = href;
    link.download = filename;
    link.click();
    URL.revokeObjectURL(href);
  };
  const exportDiagnostic = () => {
    const exported = providerRef.current?.exportDiagnostic() ??
      (diagnostic ? JSON.stringify(diagnostic) : null);
    if (!exported || typeof document === "undefined") return;
    download(new Blob([exported], { type: "application/json" }), "dictation-turn-diagnostic.json");
  };
  const stateLabel =
    state === "preparing"
      ? t(strings.dictationStudio.preparing)
      : state === "recording"
        ? t(strings.dictationStudio.recording)
        : state === "transcribing"
          ? t(strings.dictationStudio.transcribing)
          : state === "captured"
            ? t(strings.dictationStudio.captured)
            : state === "cancelled"
              ? t(strings.dictationStudio.cancelled)
              : state === "failed"
                ? t(strings.dictationStudio.failed)
                : t(strings.dictationStudio.ready);

  const wakeError = wakeInterruption === "permission"
    ? t(strings.dictationStudio.micPermissionDenied)
    : wakeInterruption === "ended" ? t(strings.dictationStudio.wakeInterrupted) : "";
  const visibleError = error || wakeError;
  const savingDeparture = departureStatus === "saving";
  const departureMessage = departureStatus === "saving" ? t(strings.dictationStudio.savingBeforeLeaving)
    : departureStatus === "saved" ? t(strings.dictationStudio.savedBeforeLeaving)
      : departureStatus === "failed" ? t(strings.dictationStudio.saveBeforeLeavingFailed) : "";

  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-app-muted-foreground">{t(strings.dictationStudio.recordHint)}</p>
      <div className="flex items-center gap-3">
        {renderControl ? renderControl({
          recording: state === "recording",
          disabled: state === "preparing" || state === "transcribing" || savingDeparture,
          toggle: state === "recording" ? stopRecording : () => void start(),
        }) : <VoiceInputButton
          data-testid={selectors.dictationStudio.recordStart}
          state={state === "recording" ? "recording" : state === "preparing" ? "preparing" : state === "transcribing" ? "transcribing" : state === "failed" ? "error" : "idle"}
          level={audioLevel}
          aria-label={state === "recording" ? t(strings.dictationStudio.recordStop) : t(strings.dictationStudio.recordStart)}
          disabled={state === "preparing" || state === "transcribing" || savingDeparture}
          onStart={() => void start()}
          onStop={stopRecording}
        />}
        {!virtualCaptureEnabled ? (
          <Button
            type="button"
            variant="secondary"
            aria-pressed={wakeStatus !== "off"}
            disabled={state === "preparing" || state === "recording" || state === "transcribing" || savingDeparture}
            onClick={() => void toggleWake()}
          >
            {t(wakeStatus !== "off" ? strings.dictationStudio.wakeDisarm : strings.dictationStudio.wakeArm)}
          </Button>
        ) : null}
        {state === "transcribing" ? (
          <Button
            type="button"
            variant="secondary"
            data-testid={selectors.dictationStudio.recordCancel}
            onClick={cancel}
          >
            <X className="h-4 w-4" aria-hidden="true" />
            {t(strings.dictationStudio.cancelTranscription)}
          </Button>
        ) : null}
        {state === "failed" && canRetry ? (
          <Button type="button" variant="secondary" onClick={retryTranscription} disabled={savingDeparture}>
            <RotateCcw className="h-4 w-4" aria-hidden="true" />
            {t(strings.dictationStudio.retryTranscription)}
          </Button>
        ) : null}
        <MicReadinessIndicator state={micPermission} />
      </div>
      {wakeStatus === "listening" || wakeStatus === "retry" ? (
        <p role="status" className="text-sm text-app-muted-foreground">
          {t(wakeStatus === "retry" ? strings.dictationStudio.wakeRetry : strings.dictationStudio.wakeListening)}
        </p>
      ) : null}
      {departureMessage ? (
        <p role={departureStatus === "failed" ? "alert" : "status"} className="text-sm text-app-muted-foreground">{departureMessage}</p>
      ) : null}
      <DictationDictionary
        dictionary={dictionary}
        download={download}
        disabled={savingDeparture || wakeStatus !== "off" || state === "preparing" || state === "recording" || state === "transcribing"}
      />
      <InterruptedRecordingRecovery current={interruptedAudio} onDownload={download} />

      <div className="flex flex-col gap-1" data-testid={selectors.dictationStudio.recordState} data-recorder-state={state}>
        {departureMessage ? null : <p className="text-sm text-app-muted-foreground">{stateLabel}</p>}
        <div
          className="h-2 w-full overflow-hidden rounded-full bg-app-surface-muted"
          role="meter"
          aria-label={t(strings.dictationStudio.audioLevel)}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(audioLevel * 100)}
          data-testid={selectors.dictationStudio.audioMeter}
        >
          <div className="h-full bg-app-primary transition-[width]" style={{ width: `${Math.round(audioLevel * 100)}%` }} />
        </div>
      </div>
      {noAudioDetected && state === "recording" ? (
        <p className="text-sm text-app-warning">{t(strings.dictationStudio.noAudioDetected)}</p>
      ) : null}
      {visibleError ? <p role="alert" className="text-sm text-app-danger" data-testid={selectors.dictationStudio.recordError}>{visibleError}</p> : null}
      {streamStatus?.message && !error ? <p className="text-sm text-app-muted-foreground" aria-live="polite" data-testid={selectors.dictationStudio.streamStatus}>{streamStatus.message}</p> : null}
      {state !== "cancelled" && <SpeakerNotices warnings={visibleWarnings} />}
      {captureMissing ? (
        <p className="text-sm text-app-warning">{t(strings.dictationStudio.captureMissing)}</p>
      ) : null}
      {capture ? (
        <p role="status" className="text-xs text-app-muted-foreground">
          {t(capture.empty && !visibleWarnings.excluded ? strings.dictationStudio.captureWithoutText : strings.dictationStudio.captureRetained,
            { seconds: capture.seconds })}
        </p>
      ) : null}
      {diagnostic ? (
        <details className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm" data-testid={selectors.dictationStudio.turnDetails}>
          <summary className="cursor-pointer font-medium">{t(strings.dictationStudio.turnDetails)}</summary>
          <span
            className="sr-only"
            data-testid={selectors.dictationStudio.turnCaptureStatus}
            data-has-captured-audio={diagnostic.capturedSequence >= 0 ? "true" : "false"}
          />
          <span
            className="sr-only"
            data-testid={selectors.dictationStudio.turnSentStatus}
            data-has-sent-audio={diagnostic.sentSequence >= 0 ? "true" : "false"}
          />
          <span
            className="sr-only"
            data-testid={selectors.dictationStudio.turnDoneStatus}
            data-done-sent={diagnostic.doneSent ? "true" : "false"}
          />
          {diagnostic.doneSent ? <span className="sr-only" data-testid={selectors.dictationStudio.turnDoneReady} /> : null}
          <span
            className="sr-only"
            data-testid={selectors.dictationStudio.turnProcessedStatus}
            data-has-processed-audio={diagnostic.processedSequence >= 0 ? "true" : "false"}
            data-retained-bytes={String(diagnostic.retainedBytes)}
            data-first-partial-latency-ms={diagnostic.firstPartialLatencyMs === null ? "" : String(diagnostic.firstPartialLatencyMs)}
            data-committed-text-lag-ms={diagnostic.committedTextLagMs === null ? "" : String(diagnostic.committedTextLagMs)}
          />
          {diagnostic.state !== "preparing" && diagnostic.state !== "recording" && diagnostic.capturedSequence >= 0 && diagnostic.processedSequence + 1 >= diagnostic.capturedSequence ? <span className="sr-only" data-testid={selectors.dictationStudio.turnProcessedReady} /> : null}
          <dl className="mt-2 grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
            <dt className="text-app-muted-foreground">{t(strings.dictationStudio.turnState)}</dt><dd>{diagnostic.state}</dd>
            <dt className="text-app-muted-foreground">{t(strings.dictationStudio.turnDurability)}</dt><dd>{diagnostic.durability}</dd>
            <dt className="text-app-muted-foreground">{t(strings.dictationStudio.turnCapturedChunks)}</dt><dd>{Math.max(0, diagnostic.capturedSequence + 1)}</dd>
            <dt className="text-app-muted-foreground">{t(strings.dictationStudio.turnProcessedChunks)}</dt><dd>{Math.max(0, diagnostic.processedSequence + 1)}</dd>
            <dt className="text-app-muted-foreground">{t(strings.dictationStudio.turnTerminalOutcome)}</dt><dd>{diagnostic.terminalReason ?? t(strings.dictationStudio.turnInProgress)}</dd>
          </dl>
          <p className="mt-2 text-xs text-app-muted-foreground">{t(strings.dictationStudio.turnDiagnosticPrivacy)}</p>
          <Button type="button" variant="secondary" className="mt-2" data-testid={selectors.dictationStudio.exportDiagnostic} onClick={exportDiagnostic}>
            {t(strings.dictationStudio.exportDiagnostic)}
          </Button>
        </details>
      ) : null}

      {partial ? (
        <div className="rounded-control border border-app-border bg-app-surface-muted/60 p-3 text-sm italic opacity-80">
          <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">
            {t(strings.dictationStudio.partialLabel)}
          </p>
          <p className="whitespace-pre-wrap" data-testid={selectors.dictationStudio.interimTranscript}>{partial}</p>
        </div>
      ) : null}
      {finalText && (!renderControl || state === "recording" || state === "transcribing") ? (
        <div className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
          <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">
            {t(strings.dictationStudio.finalLabel)}
          </p>
          <p className="whitespace-pre-wrap font-mono text-sm" data-testid={selectors.dictationStudio.finalTranscript}>{finalText}</p>
        </div>
      ) : null}
    </div>
  );
}
