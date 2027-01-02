// DOC: docs/internal/SEAMS.md#voice-input-provider-seam
//
// Shared types, constants, and interfaces for the voice input system.

import type { QuietRetryPlan } from "../pcm";
import { parseSpeakerPolicyCause, type SpeakerPolicyCause } from "../speakerPolicy";
import type { StreamTurnDiagnostic } from "../streamDiagnostic";
import type { WakeWordCaptureHandoff } from "./wakeword/passiveListener";

/** 48kbps balances Whisper accuracy with minimal bandwidth (~6KB/s on localhost). */
export const AUDIO_BITRATE = 48_000;

/** Compute final transcription timeout: max(10s, 2x duration), capped at 60s. */
export function computeFinalTimeout(recordingDurationMs: number): number {
  return Math.min(60_000, Math.max(10_000, recordingDurationMs * 2));
}

const voiceProviderFailurePolicy = {
  microphone_permission_denied: { source: "capture", category: "authorization", retry: false, message: "Microphone access was denied. Allow microphone access and try again." },
  microphone_secure_context_required: { source: "capture", category: "dependency", retry: false, message: "Microphone access requires a secure HTTPS connection." },
  microphone_device_busy: { source: "capture", category: "dependency", retry: true, message: "The microphone is busy or held by another app or tab. Close the other user and try again." },
  microphone_device_missing: { source: "capture", category: "dependency", retry: false, message: "No usable microphone was found. Check the input device." },
  microphone_access_lost: { source: "capture", category: "dependency", retry: true, message: "Microphone access was lost and could not be reacquired." },
  microphone_permission_revoked: { source: "capture", category: "authorization", retry: false, message: "Microphone permission was revoked. Restore browser microphone access before starting a new turn." },
  capture_start_failed: { source: "capture", category: "internal", retry: true, message: "Voice input could not start. Check microphone access and try again." },
  capture_startup_buffer_full: { source: "capture", category: "resource_limit", retry: false, message: "Browser audio storage took too long to open. Try again." },
  capability_check_failed: { source: "transcription", category: "dependency", retry: true, message: "Voice service readiness could not be confirmed. Try again." },
  transcription_unavailable: { source: "transcription", category: "dependency", retry: true, message: "The speech service is unavailable. Try again when it recovers." },
  streaming_unavailable: { source: "transcription", category: "dependency", retry: false, message: "Persistent voice mode requires an available streaming speech backend." },
  retained_audio_budget_exceeded: { source: "capture", category: "resource_limit", retry: false, message: "This recording exceeds the retained-audio limit. Try a shorter turn." },
  audio_recovery_storage_failed: { source: "capture", category: "internal", retry: true, message: "Audio recovery storage failed. The captured turn was retained for recovery." },
  transcription_failed: { source: "transcription", category: "dependency", retry: true, message: "Durable transcription failed. The retained audio can be retried when the speech service is available." },
  composition_mismatch: { source: "transcription", category: "validation", retry: false, message: "The selected speech model changed during this turn. Start a new turn with the selected model." },
  repetition_suppressed: { source: "transcription", category: "validation", retry: true, message: "Recovery stopped because the transcript repeated a phrase. No replacement was inserted." },
  incomplete_coverage: { source: "transcription", category: "dependency", retry: true, message: "The speech service could not confirm the complete captured turn. Try again." },
  retained_route_unavailable: { source: "transcription", category: "dependency", retry: false, message: "Retained audio could not be sent because the exact recovery route is unavailable." },
  speaker_review_required: { source: "transcription", category: "dependency", retry: false, message: "The speaker could not be verified. No text was inserted." },
  speaker_rejected: { source: "transcription", category: "dependency", retry: false, message: "Speaker verification rejected this recording. No text was inserted." },
  no_recoverable_audio: { source: "transcription", category: "dependency", retry: false, message: "Streaming ended without recoverable audio. Start a new turn and try again." },
  http_fallback_failed: { source: "transcription", category: "dependency", retry: true, message: "Streaming transcription and retained-audio recovery both failed." },
  journal_restore_failed: { source: "capture", category: "internal", retry: true, message: "The previous voice session's recovery journal is unavailable. New audio could not be saved; check browser storage and retry." },
} as const;

export type VoiceProviderFailureCode = keyof typeof voiceProviderFailurePolicy;
export type VoiceProviderFailure = {
  [Code in VoiceProviderFailureCode]: Readonly<{ code: Code; speakerPolicyCause?: SpeakerPolicyCause } & typeof voiceProviderFailurePolicy[Code]>;
}[VoiceProviderFailureCode];

/** Construct the curated, privacy-safe error record emitted by a provider. */
export function createVoiceProviderFailure(code: VoiceProviderFailureCode, cause?: SpeakerPolicyCause): VoiceProviderFailure {
  const speakerPolicyCause = code === "speaker_review_required" || code === "speaker_rejected"
    ? parseSpeakerPolicyCause(cause) : undefined;
  return { code, ...voiceProviderFailurePolicy[code], ...(speakerPolicyCause && { speakerPolicyCause }) } as VoiceProviderFailure;
}

/** Map service codes through the allowlist; unrecognized values never escape. */
export function classifyVoiceProviderFailure(code: string, cause?: SpeakerPolicyCause): VoiceProviderFailure {
  if (code === "retained_audio_budget_exceeded") {
    return createVoiceProviderFailure(code);
  }
  const policy = Object.prototype.hasOwnProperty.call(voiceProviderFailurePolicy, code)
    ? voiceProviderFailurePolicy[code as VoiceProviderFailureCode]
    : undefined;
  return policy?.source === "transcription"
    ? createVoiceProviderFailure(code as VoiceProviderFailureCode, cause)
    : createVoiceProviderFailure("transcription_failed");
}

/** Preserve provider-owned startup codes; classify browser capture errors by DOMException name. */
export function classifyProviderStartFailure(error: unknown): VoiceProviderFailure {
  const code = typeof error === "object" && error !== null && "code" in error
    ? (error as { code?: unknown }).code
    : undefined;
  return typeof code === "string" && Object.prototype.hasOwnProperty.call(voiceProviderFailurePolicy, code)
    ? createVoiceProviderFailure(code as VoiceProviderFailureCode)
    : classifyMicFailure(error);
}

/** Classify a getUserMedia rejection by the browser's stable exception name. */
export function classifyMicFailure(err: unknown): VoiceProviderFailure {
  const mediaDevices = typeof navigator !== "undefined" ? navigator.mediaDevices : undefined;
  const insecure =
    (typeof window !== "undefined" && window.isSecureContext === false) ||
    !mediaDevices ||
    typeof mediaDevices.getUserMedia !== "function";
  if (insecure) return createVoiceProviderFailure("microphone_secure_context_required");

  const name =
    err instanceof DOMException
      ? err.name
      : typeof err === "object" && err !== null && "name" in err
        ? String((err as { name: unknown }).name)
        : "";
  switch (name) {
    case "NotAllowedError":
    case "SecurityError":
      return createVoiceProviderFailure("microphone_permission_denied");
    case "NotReadableError":
    case "AbortError":
      return createVoiceProviderFailure("microphone_device_busy");
    case "NotFoundError":
    case "OverconstrainedError":
      return createVoiceProviderFailure("microphone_device_missing");
    default:
      return createVoiceProviderFailure("capture_start_failed");
  }
}

export type VoiceBackend = "whisper" | "none";

/** Explicit state machine replacing the old isRecording/isTranscribing boolean combo.
 *  "listening" is the persistent voice mode equivalent of "recording" — the mic
 *  stays active until the user taps it again. Passive wake-word listening is
 *  represented by `passiveListeningActive`, not a workflow state. */
export type VoiceState = "idle" | "preparing" | "recording" | "listening" | "transcribing";

/** The voice input mode — one-shot records a single utterance, persistent
 *  stays active with segment-boundary detection until manually stopped. */
export type VoiceMode = "one-shot" | "persistent";

export type VoiceActivityPhase = "idle" | "calibrating" | "waiting-for-speech" | "speech" | "silence";

export interface VoiceActivitySnapshot {
  phase: VoiceActivityPhase;
  audioLevel: number;
  rms: number;
  speechThreshold: number;
  silenceThreshold: number;
  silenceElapsedMs: number;
  silenceTimeoutMs: number;
  autoStopProgress: number;
  autoStopVisible: boolean;
}

/** Tracks a single speech segment within a persistent voice session. */
export interface VoiceSegment {
  text: string;
  isFinal: boolean;
}

/**
 * Snapshot of the last completed recording turn's audio, retained by the
 * provider until explicitly disposed. The hook retrieves this via
 * `TranscriptionProvider.getLastTurnAudio()` when a rejection occurs, so
 * the user can retry transcription with the speaker-verification filter
 * bypassed without re-recording.
 *
 */
export interface LastTurnAudio {
  repetitionSuppressed?: true;
  /** Optional amplified local copy, never the original or recovery payload. */
  quietRetry?: QuietRetryPlan;
  /** Original local recognition hints for the in-memory quiet copy only. */
  initialPrompt?: string;
  blob: Blob;
  mimeType: string;
  durationMs: number;
  capturedAt: number;
}

/**
 * Why a turn surfaced a retryable banner:
 *   - "speaker-rejected": speaker verification rejected the audio. Retry
 *     re-transcribes with the verification filter bypassed.
 *   - "empty-transcript": the turn completed but no text was delivered (an
 *     empty `final`, an empty HTTP-fallback result, or a streaming session
 *     that dropped mid-turn and lost context). The audio is intact, so retry
 *     re-transcribes the full retained turn via the plain HTTP batch path —
 *     which often recovers a message the streaming path silently lost.
 */
export type VoiceRejectionCause = "speaker-rejected" | "empty-transcript";

/**
 * A retryable/explanatory notice surfaced to the UI when a turn did not
 * deliver usable text.
 *
 * `retryable` is emitted when the provider retained the turn's audio — the UI
 * can offer a one-tap retry (see `cause` for what the retry does). `explanatory`
 * is emitted when the provider cannot retain the raw bytes; the UI shows the
 * reason but hides the retry action.
 *
 * Discriminated union enforces at compile time that every consumer handles
 * both kinds.
 */
export type VoiceRejection =
  | {
      kind: "retryable";
      /** What produced this banner — drives both the copy and the retry path. */
      cause: VoiceRejectionCause;
      speakerPolicyCause?: SpeakerPolicyCause;
      repetitionSuppressed?: true;
      id: string;
      blob: Blob;
      mimeType: string;
      durationMs: number;
      score: number;
      threshold: number;
      createdAt: number;
      status: "idle" | "retrying" | "failed";
      errorMessage?: string;
    }
  | {
      kind: "explanatory";
      speakerPolicyCause?: SpeakerPolicyCause;
      id: string;
      reason: string;
      score: number;
      threshold: number;
      createdAt: number;
    };

export interface VoiceInputState {
  supported: boolean;
  backend: VoiceBackend;
  /** Provider health detail shown when the mic is disabled. */
  capabilityReason?: string;
  /** Operator recovery command shown with the provider detail. */
  operatorCommand?: string;
  voiceState: VoiceState;
  error: string | null;
  /** 0-1 audio level from the microphone while recording */
  audioLevel: number;
  /** UI-safe VAD snapshot derived from the same sample as audioLevel. */
  voiceActivity: VoiceActivitySnapshot;
  /** Transient, user-visible notice for a degradation or terminal reason. */
  fallbackNotice: string | null;
  /** Optional host-facing notice when a streaming turn degrades to buffering. */
  streamingDegradationNotice?: string | null;
  /** Partial transcript from streaming transcription. */
  partialTranscript: string;
  /** Active voice mode for the current session. */
  voiceMode: VoiceMode;
  /** Accumulated segment texts during persistent mode. */
  segments: VoiceSegment[];
  /** Current command suggestion awaiting user confirmation, or null. */
  commandSuggestion: CommandSuggestion | null;
  /** Whether a wake word template is configured and detection is available. */
  wakeWordConfigured: boolean;
  /**
   * Whether the passive wake-word listener currently holds the microphone.
   * Drives the mic control's honest "passively listening" presentation — the
   * UI must never report ordinary idle/off while this is true. Released (set
   * false) by user exit, active recording takeover, or page-hidden lifecycle
   * cleanup.
   */
  passiveListeningActive: boolean;
  /**
   * True when the mic ownership registry holds a live lease that the workflow
   * should NOT be holding (UI idle/off while the OS mic is still on — the
   * iOS-PWA "stuck indicator" violation). The hook self-heals by releasing the
   * orphaned lease; this flag drives the user-facing "release microphone"
   * recovery affordance for the window where a mismatch is observed. Hardware
   * truth comes from the registry, never from `voiceState`.
   */
  staleLiveMicLease: boolean;
  /**
   * The most recent speaker-verification rejection that still has user-visible
   * state (banner open, retry available). Single slot — a new rejection
   * replaces the previous one. Cleared by `dismissRejection()`, successful
   * retry, or the retention TTL.
   */
  rejectedAudio: VoiceRejection | null;
  /** Whether speaker verification is enabled and configured for the current session. */
  speakerVerificationEnabled: boolean;
  speakerProfileConfigured: boolean;
  /** Latest metadata-only streaming record, retained after a failed turn for safe export. */
  turnDiagnostic: StreamTurnDiagnostic | null;
}

/** A voice command detected from a segment-final transcript. */
export interface CommandSuggestion {
  id: string;
  commandId: string;
  description: string;
  confidence: number;
  rawText: string;
  timestamp: number;
  /** Parsed arguments from the command (e.g., { number: 3 } for "switch tab 3"). */
  args: Record<string, unknown>;
}

export interface StartRecordingOpts {
  /** When true, VAD will auto-stop recording after silence. */
  vadEnabled?: boolean;
}

export interface TranscriptionProvider {
  /**
   * Start recording. Providers may accept a live pre-warmed stream from a
   * host, but remain responsible for registering/releasing any stream they
   * actually use. The optional argument preserves the consumer adapter seam
   * while the shared package owns the lifecycle contract.
   */
  start(preWarmedStream?: MediaStream | WakeWordCaptureHandoff): void | Promise<void>;
  /** Preserve the consumer's user-action timestamp for start-to-ready diagnostics. */
  markStartRequested?(atMs: number): void;
  stop(): void;
  /** Mark the shared user/automatic stop action before any encoder settle delay. */
  markStopRequested?(atMs?: number): void;
  dispose(): void;
  getStream(): MediaStream | null;
  /**
   * Retrieve the most recent completed turn's audio, or null if none is
   * retained. Providers that cannot produce a blob (e.g. Web Speech API)
   * always return null. The blob stays valid until `disposeLastTurn()` or
   * the next `start()` (which auto-disposes).
   */
  getLastTurnAudio(): LastTurnAudio | null;
  /** Drop the retained turn's audio; subsequent `getLastTurnAudio()` returns null. */
  disposeLastTurn(): void;
  /**
   * Arm in-flight audio drop. After calling, the provider must:
   *  - drop any subsequent encoder chunk instead of forwarding to the transport
   *  - on `stop()`, signal end-of-utterance immediately and skip tail retention
   * Used by the auto-stop path so words spoken after the server-VAD verdict
   * do not leak into the transcription. Reset on the next `start()`.
   */
  dropTail(): void;
  /**
   * Delivers the final transcript for a turn. CONTRACT: a provider must call
   * `onResult` exactly once per completed turn whose audio was not entirely
   * dropped — **including with an empty string** when transcription produced
   * no text. This is what lets the host distinguish "turn ended, nothing came
   * back" (a recoverable silent loss) from "turn still in flight". A provider
   * that returns early on empty text leaves the UI wedged in "transcribing".
   */
  onResult: ((text: string) => void) | null;
  /** Terminal failure with stable classification and curated user-facing copy. */
  onError: ((error: VoiceProviderFailure) => void) | null;
  onPartial?: ((text: string, segmentLocal?: boolean) => void) | null;
  onStatus?: ((status: { code: string; message: string }) => void) | null;
  onDiagnostic?: ((diagnostic: StreamTurnDiagnostic) => void) | null;
  getDiagnostic?(): StreamTurnDiagnostic;
  exportDiagnostic?(): string;
}
