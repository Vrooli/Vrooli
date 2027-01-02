import { publishTemporaryReview, reviewKeys, updateReviewKey } from "./recordingReview";
import { concatInt16, encodeWavFromPcm16, QuietPcmRetry, StreamingPcm16Resampler, TARGET_SAMPLE_RATE } from "./pcm";
import { createCanonicalPcmCapture, type PcmCapture } from "./pcmCapture";
import { digestAudio, newSessionIdentity } from "./streamIdentity";
import { IndexedDBTurnJournalStore, MemoryTurnJournalStore, TurnJournal } from "./turnJournal";
import { forgetUnfinishedSession, loadUnfinishedSession, rememberUnfinishedSession, type RecoverableSessionIdentity } from "./sessionIdentity";
import { speakerDeliveryFailure } from "./api/voiceTranscription";
import { speakerPolicyCauseFor, type SpeakerPolicyCause } from "./speakerPolicy";
import { dispatchStreamEvent, type StreamMessageHandlers } from "./streamMessages";
import { requireVoiceTransport, type VoiceAudioChunk, type VoiceStreamConnection, type VoiceStreamStart, type VoiceTransport, type VoiceTransportStatus } from "./transport";
import { monotonicNowMs, publishStreamDiagnostic, readStreamDiagnosticTelemetry, StreamDiagnosticRecorder, type StreamTurnDiagnostic } from "./streamDiagnostic";
import { RetainedPcmBuffer } from "./retainedPcmBuffer";
import { classifyPcmWriteFailure } from "./pcmWriteFailurePolicy";
import { ReconnectBackoff } from "./reconnectBackoff";
export { MAX_CONSECUTIVE_RECONNECTS, RECONNECT_BACKOFF_MS } from "./reconnectBackoff";
import { acquireMicStream, registerMicStream, releaseMicLease, type MicLease, type MicReleaseReason } from "./voice/micOwnership";
import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "./voice/audioConstraints";
import { getSharedAudioContext } from "./voice/sharedAudioContext";
import { classifyVoiceProviderFailure, createVoiceProviderFailure, type LastTurnAudio, type VoiceProviderFailure } from "./voice/types";
import type { WakeWordCaptureHandoff } from "./voice/wakeword/passiveListener";

export type SharedPcmCaptureFactory = (
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
) => PcmCapture | Promise<PcmCapture>;

export interface SharedPcmVoiceStreamProviderOptions {
  readonly transport?: VoiceTransport;
  readonly language?: string;
  readonly dictation?: boolean;
  readonly quietRetry?: boolean;
  /** Local decoder hints, scoped to new manual dictation turns only. */
  readonly vocabulary?: string;
  readonly getUserMedia?: () => Promise<MediaStream>;
  readonly getAudioContext?: () => AudioContext;
  readonly onStatus?: (status: VoiceTransportStatus) => void;
  readonly onResult?: (text: string) => void;
  readonly onError?: (failure: VoiceProviderFailure) => void;
  readonly onPartial?: (text: string, segmentLocal?: boolean) => void;
  readonly onSegmentFinal?: StreamMessageHandlers["onSegmentFinal"];
  readonly captureFactory?: SharedPcmCaptureFactory;
  readonly journalFactory?: (sessionId: string) => TurnJournal;
  readonly retainStream?: boolean;
  /** Optional qualification-only wire batch size; production defaults to 100 ms. */
  readonly wireBatchSamples?: number;
  /** Send a small first frame to reduce time-to-first-token on native streams. */
  readonly fastFirstWireBatch?: boolean;
  /** Optional test seam; production retains the fixed bounded recovery budget. */
  readonly maxRetainedTurnAudioBytes?: number;
}

export const PCM_WIRE_BATCH_SAMPLES = 1_600; // approximately 100 ms at 16 kHz
// Send the first voiced audio promptly so the native decoder can begin while
// the normal 100 ms batching policy continues to control steady-state wire
// overhead. This is intentionally a transport optimization, not a quality
// shortcut: the server still receives every sample with exact cursors.
export const PCM_FIRST_WIRE_BATCH_SAMPLES = 320; // approximately 20 ms at 16 kHz
export const PCM_WIRE_BATCH_FLUSH_MS = 100;
export const FALLBACK_MIN_DELAY_MS = 10_000;
const MAX_STARTUP_PCM_SAMPLES = 10 * TARGET_SAMPLE_RATE;
const CAPTURE_DIAGNOSTIC_INTERVAL_MS = 100;
/**
 * Whole-turn audio is retained only for the bounded unary recovery/retry path.
 * The streaming journal has the same 16 MiB ceiling; keeping a second,
 * unbounded PCM copy would make a long native-streaming turn grow with its
 * duration even when the server is healthy. Replay may use a suffix. Batch recovery
 * and downloads require the entire captured interval.
 */
export const MAX_RETAINED_TURN_AUDIO_BYTES = 16 * 1024 * 1024;

/** Give a stopped turn time to drain durable writes before HTTP recovery. */
export function fallbackDelayMs(capturedSamples: bigint, pendingWrites: number): number {
  const audioDurationMs = Number((capturedSamples * 1_000n) / BigInt(TARGET_SAMPLE_RATE));
  const backlogMs = Math.max(0, pendingWrites) * PCM_WIRE_BATCH_FLUSH_MS;
  return Math.max(FALLBACK_MIN_DELAY_MS, audioDurationMs + backlogMs);
}

export class PcmStreamWriteError extends Error {
  readonly code = "capture_write_failed";

  constructor(readonly cause: unknown) {
    super("Audio capture could not be persisted safely.");
    this.name = "PcmStreamWriteError";
  }
}

/** Shared durable PCM transport used by scenario adapters. */
export class PcmVoiceStreamProvider {
  private readonly options: SharedPcmVoiceStreamProviderOptions;
  private readonly wireBatchSamples: number;
  private readonly fastFirstWireBatch: boolean;
  private readonly maxRetainedTurnAudioBytes: number;
  private readonly retainedPcm: RetainedPcmBuffer;
  private transport: VoiceTransport;
  language = "en";
  // Assigned as soon as the transport opens so capture frames stay queued
  // while the voice stream is handshaking.
  private connection: VoiceStreamConnection | null = null;
  private capture: PcmCapture | null = null;
  private stream: MediaStream | null = null;
  private lease: MicLease | null = null;
  private micAcquisition: AbortController | undefined;
  private journal: TurnJournal | null = null;
  private reducedJournalRetirement: (() => Promise<void>) | undefined;
  // Admission may overlap durable recovery, but replay and PCM writes must not
  // begin until the journal has established the authoritative cursors.
  private journalReady = false;
  private writes: Promise<void> = Promise.resolve();
  private captureGeneration = 0;
  private captureSourceGeneration = 0;
  private queuedBytes = 0;
  private journalAcks: Promise<void> = Promise.resolve();
  private pendingWriteCount = 0;
  private pending: VoiceAudioChunk[] = [];
  private replaying = false;
  private batchSamples: Int16Array[] = [];
  private batchSampleCount = 0;
  private batchStartSample = 0n;
  private batchTimer: ReturnType<typeof setTimeout> | null = null;
  private sessionId = "";
  private resumeToken = "";
  private activationGeneration = -1;
  private connectionReady = false;
  private preconnectWarmed = false;
  private preconnectResumedSession = false;
  private sequence = 0n;
  private lastRecoveryProgressSequence = -1n;
  private sample = 0n;
  private readonly reconnectBackoff = new ReconnectBackoff();
  private recoverOnStop = false;
  private stopped = false;
  private turnPrompt?: string;
  private finalReceived = false;
  private retryableGeneration: number | null = null;
  private startRequestedAtMs: number | null = null;
  private captureReadyReported = false;
  private lastCaptureDiagnosticAtMs = -Infinity;
  private reacquiringGeneration: number | null = null;
  private speakerRejected = false;
  private withheldSegment: "speaker_rejected" | "speaker_review_required" | null = null;
  private speakerPolicyCause?: SpeakerPolicyCause;
  private speakerPolicyExpected = false;

  private readonly deliveredSegments = new Set<string>();
  private allStartedAt = 0;
  private tailDropArmed = false;
  private lastTurn: LastTurnAudio | null = null;
  private diagnostic = new StreamDiagnosticRecorder();
  private quietRetry?: QuietPcmRetry;
  private pcmResampler = new StreamingPcm16Resampler();
  private preconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private serverAckTimer: ReturnType<typeof setTimeout> | null = null;
  private finalPendingTimer: ReturnType<typeof setTimeout> | null = null;
  private fallbackTimer: ReturnType<typeof setTimeout> | null = null;
  private serverAcknowledged = false;
  private terminalFailure = false;
  private inputInterrupted = false;
  private endedConnection: VoiceStreamConnection | null = null;
  private micRecoveryAttempted = false;
  private trackHandlers: Array<{
    track: MediaStreamTrack;
    onended: () => void;
    onmute: () => void;
    onunmute: () => void;
  }> = [];
  captureFactory: SharedPcmCaptureFactory;
  retainStream = false;

  onLocalCaptureReady: ((stream: MediaStream, stopInput: () => void) => void) | null = null;
  onResult: ((text: string) => void) | null = null;
  /** Explicit opt-in. A suggestion must never enter the commit callback. */
  onReview: ((text: string, speakerPolicy?: "degraded", cause?: SpeakerPolicyCause) => void) | null = null;
  onError: ((error: VoiceProviderFailure) => void) | null = null;
  onStatus: ((status: VoiceTransportStatus) => void) | null = null;
  onDiagnostic: ((diagnostic: StreamTurnDiagnostic) => void) | null = null;
  onPartial: ((text: string, segmentLocal?: boolean) => void) | null = null;
  onSegmentFinal: StreamMessageHandlers["onSegmentFinal"] | null = null;
  onSegmentAccepted: ((segmentIndex: number, score: number, threshold: number) => void) | null = null;
  onSegmentRejected: StreamMessageHandlers["onSegmentRejected"] | null = null;
  onSpeakerStatus: ((enabled: boolean, profileConfigured: boolean) => void) | null = null;
  onVadState: ((snapshot: { voiced: boolean; silenceElapsedMs: number; silenceTimeoutMs: number; tickSeq: number; silenceTimedOut: boolean }) => void) | null = null;

  constructor(options: SharedPcmVoiceStreamProviderOptions = {}) {
    this.options = options;
    this.wireBatchSamples = Number.isSafeInteger(options.wireBatchSamples) && (options.wireBatchSamples ?? 0) > 0
      ? options.wireBatchSamples!
      : PCM_WIRE_BATCH_SAMPLES;
    this.fastFirstWireBatch = options.fastFirstWireBatch ?? false;
    this.maxRetainedTurnAudioBytes = Number.isSafeInteger(options.maxRetainedTurnAudioBytes) && (options.maxRetainedTurnAudioBytes ?? 0) > 0
      ? options.maxRetainedTurnAudioBytes!
      : MAX_RETAINED_TURN_AUDIO_BYTES;
    this.retainedPcm = new RetainedPcmBuffer(this.maxRetainedTurnAudioBytes);
    this.transport = options.transport ?? requireVoiceTransport();
    this.language = options.language ?? "en";
    this.captureFactory = options.captureFactory ?? ((stream, onFrame) => {
      if (typeof AudioContext === "undefined") return { stop: () => {} };
      return createCanonicalPcmCapture(this.options.getAudioContext?.() ?? getSharedAudioContext(), stream, onFrame, TARGET_SAMPLE_RATE);
    });
    this.retainStream = options.retainStream ?? false;
    this.onStatus = options.onStatus ?? null;
    this.onResult = options.onResult ?? null;
    this.onError = options.onError ?? null;
    this.onPartial = options.onPartial ?? null;
    this.onSegmentFinal = options.onSegmentFinal ?? null;
  }

  getStream(): MediaStream | null { return this.stream; }

  /** True when the permission-warmed voice stream can accept capture frames. */
  isStreamConnected(): boolean {
    return this.connectionReady && (this.connection?.isOpen() ?? false);
  }

  getDiagnostic(): StreamTurnDiagnostic { return this.diagnostic.read(); }
  exportDiagnostic(): string { return this.diagnostic.exportJSON(); }
  /** Preserve the consumer's user-action timestamp across asynchronous startup. */
  markStartRequested(atMs?: number): void {
    const now = monotonicNowMs();
    this.startRequestedAtMs = Number.isFinite(atMs) && atMs! >= 0 ? atMs! : now;
  }
  /** Records one transcript revision after the consuming UI committed it. */
  recordVisibleTranscriptRevision(): void {
    this.diagnostic.partial();
    this.diagnostic.visibleRevisionRendered();
    this.publishDiagnostic();
  }
  // Both retry paths use the original turn's local-only vocabulary and
  // the same two-second minimum as the streaming decoder.
  private recoveryPrompt(samples: number) {
    return samples >= 2 * TARGET_SAMPLE_RATE ? this.turnPrompt : undefined;
  }

  getLastTurnAudio(): LastTurnAudio | null { return this.lastTurn; }
  disposeLastTurn(): void { this.lastTurn = null; }
  private publishDiagnostic(): void {
    const diagnostic = this.diagnostic.read();
    publishStreamDiagnostic(diagnostic);
    this.onDiagnostic?.(diagnostic);
  }

  private markCaptureReady(): void {
    if (this.captureReadyReported || !this.connectionReady || !this.journalReady || !this.capture || this.stopped) return;
    this.captureReadyReported = true;
    this.diagnostic.captureReady();
    this.publishDiagnostic();
    this.startRequestedAtMs = null;
  }

  private downgradePersistentJournal(): TurnJournal | null {
    if (!this.journal) return null;
    const snapshot = this.journal.read();
    if (snapshot.durability !== "persistent") return null;
    this.reducedJournalRetirement = this.journal.retirementForCurrentKey();
    const reduced = new TurnJournal(
      new MemoryTurnJournalStore(),
      snapshot.sessionId,
      snapshot.generation,
      16 * 1024 * 1024,
      "reduced",
    );
    reduced.seed(snapshot);
    this.journal = reduced;
    this.diagnostic.durability("reduced");
    this.status("durability_reduced", "Persistent recovery storage became unavailable; the active turn remains recoverable in bounded memory.");
    return reduced;
  }
  private status(code: string, message: string): void { this.diagnostic.status(code); this.publishDiagnostic(); this.onStatus?.({ code, message }); }
  private handleWriteFailure(error: unknown): void {
    if (this.terminalFailure) return;
    const typed = error instanceof PcmStreamWriteError ? error : new PcmStreamWriteError(error);
    this.terminalFailure = true;
    this.capture?.stop();
    this.capture = null;
    this.releaseOwnStream("manual-stop");
    this.diagnostic.error(typed.code);
    // Keep the public diagnostic metadata-only, but retain the browser error
    // class so qualification can distinguish quota, transaction, and
    // sequencing failures without exposing an audio payload or exception
    // message. This is especially important for accelerated journal soak.
    const cause = typed.cause as { name?: unknown } | null | undefined;
    if (typeof cause?.name === "string" && /^[A-Za-z][A-Za-z0-9_]*$/.test(cause.name)) {
      this.diagnostic.error(`${typed.code}:${cause.name}`);
    }
    const message = typed.cause instanceof Error ? typed.cause.message : String(typed.cause ?? "");
    const classification = classifyPcmWriteFailure(typeof cause?.name === "string" ? cause.name : "", message);
    this.diagnostic.error(`${typed.code}:${classification.reason}`);
    if (classification.sequenceDetail) {
      const [expectedSequence, expectedSample, actualSequence, actualSample] = classification.sequenceDetail;
      this.diagnostic.error(`${typed.code}:cursor_${expectedSequence}_got_${actualSequence}`);
      this.diagnostic.error(`${typed.code}:sample_${expectedSample}_got_${actualSample}`);
    }
    this.diagnostic.terminal("failed", typed.code);
    this.publishDiagnostic();
    this.status(typed.code, "Audio recovery storage failed; the captured turn was retained for recovery.");
    this.onError?.(createVoiceProviderFailure("audio_recovery_storage_failed"));
  }

  private hasRetainedTurnAudio(): boolean {
    if (this.retainedPcm.hasCompleteAudio) return true;
    return (this.journal?.retainedBytes ?? 0) > 0;
  }

  // A restored journal can begin after an acknowledged prefix. Audio
  // acquired since reload is then only a suffix, even within the copy budget.
  private hasWholeTurn(): boolean {
    return this.retainedPcm.hasCompleteAudio && BigInt(this.retainedPcm.byteLength / 2) === this.sample;
  }

  private wholeTurn(): Int16Array | null {
    return this.hasWholeTurn() ? this.retainedPcm.snapshot() : null;
  }

  private recoveryPcm(): Int16Array | null {
    const copy = this.wholeTurn();
    if (copy) return copy;
    const journal = this.journal;
    if (!journal?.hasWholeTurn || journal.nextSample !== this.sample) return null;
    return concatInt16(journal.read().chunks.map(chunk => new Int16Array(chunk.audio)));
  }

  private deliverTerminal(text: string, reason: "final" | "http_fallback", review?: string): void {
    // Result delivery may synchronously dispose the provider. Keep the exact
    // completed turn and its outstanding writes before invoking consumer code.
    const sessionId = this.sessionId;
    const journal = this.journal;
    const writes = this.writes;
    const acknowledgements = this.journalAcks;
    this.journal = null;
    if (loadUnfinishedSession()?.sessionId === sessionId) forgetUnfinishedSession();
    this.diagnostic.terminal("completed", reason);
    this.publishDiagnostic();
    if (journal && reason === "http_fallback") publishTemporaryReview(journal.key);
    if (review && (reason === "http_fallback" || this.withheldSegment === "speaker_review_required")) {
      this.onReview?.(review, "degraded", ...(this.speakerPolicyCause ? [this.speakerPolicyCause] : []));
    } else if (review) this.onReview?.(review);
    else this.onResult?.(text);
    if (!journal) return;
    void Promise.all([writes, acknowledgements])
      .then(() => journal.discard())
      .then(() => {
        if (reason === "http_fallback" && reviewKeys().includes(journal.key)) {
          updateReviewKey(journal.key, false);
        }
        if (this.sessionId !== sessionId) return;
        this.diagnostic.retained(0);
        if (readStreamDiagnosticTelemetry()?.latest.sessionId === sessionId) this.publishDiagnostic();
      })
      .catch(() => {
        if (this.sessionId !== sessionId) return;
        this.diagnostic.retained(journal.retainedBytes);
        if (readStreamDiagnosticTelemetry()?.latest.sessionId === sessionId) {
          this.status("durability_cleanup_failed", "Completed speech was delivered, but local recovery storage could not be cleaned up.");
        }
      });
  }

  private selectSession(recovered: RecoverableSessionIdentity | null): void {
    // A warmed socket can already have received decisions for this session.
    // Only a different turn (including expiry) can clear them.
    if (!recovered || recovered.sessionId !== this.sessionId) {
      this.deliveredSegments.clear();
      this.speakerRejected = false;
      this.withheldSegment = null;
      this.speakerPolicyCause = undefined;
      this.speakerPolicyExpected = false;
    }
    this.sessionId = recovered?.sessionId ?? newSessionIdentity();
    this.resumeToken = recovered?.resumeToken ?? newSessionIdentity();
  }

  private recordSpeakerGap(decision: "excluded" | "speaker_rejected" | "speaker_review_required", cause?: SpeakerPolicyCause): void {
    // A final can rewrite any interval. Give it a single reason only when
    // every affected interval agrees, including across reconnects.
    const hadGap = this.speakerRejected || this.withheldSegment;
    this.speakerPolicyCause = hadGap && cause !== this.speakerPolicyCause ? undefined : cause;
    // A standalone rejection already excludes its interval from the final.
    // A verdict on actual words also blocks subsequent incremental delivery.
    if (decision !== "speaker_review_required") this.speakerRejected = true;
    if (decision !== "excluded" && this.withheldSegment !== "speaker_rejected") this.withheldSegment = decision;
    // A reload loses the in-memory policy. Never resume this turn as trusted.
    if (loadUnfinishedSession()?.sessionId === this.sessionId) forgetUnfinishedSession();
  }

  private clearTurnTimers(): void {
    for (const timer of [this.preconnectTimer, this.serverAckTimer, this.finalPendingTimer, this.fallbackTimer]) {
      if (timer) clearTimeout(timer);
    }
  }

  private failRecovery(code: string): void {
    if (this.finalReceived || this.terminalFailure) return;
    this.terminalFailure = true;
    this.clearTurnTimers();
    void this.publishRecoveryFailure(code);
  }

  private async publishRecoveryFailure(code: string): Promise<void> {
    if (code === "speaker_review_required" || code === "speaker_rejected" || code === "repetition_suppressed") {
      // Error handlers may immediately dispose this provider or reload the page.
      // Finish the local recording and its tab index before publishing the error.
      const generation = this.captureGeneration;
      await this.retireLocalTurn("review", code === "repetition_suppressed");
      if (this.captureGeneration !== generation) return;
      if (code === "repetition_suppressed") this.retryableGeneration = generation;
    }
    const failure = classifyVoiceProviderFailure(code, this.speakerPolicyCause);
    this.diagnostic.error(failure.code);
    this.diagnostic.terminal("failed", failure.code);
    this.publishDiagnostic();
    this.onError?.(failure);
  }

  private retainPcm(samples: Int16Array): void {
    this.retainedPcm.append(samples);
  }

  private async acquireStream(): Promise<MicLease> {
    const attempt = new AbortController();
    this.micAcquisition = attempt;
    try {
      return await acquireMicStream("voice-stream", { audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS }, {
        signal: attempt.signal,
        getUserMedia: this.options.getUserMedia,
      });
    } finally {
      if (this.micAcquisition === attempt) this.micAcquisition = undefined;
    }
  }

  private recordCaptureSource(stream: MediaStream, speechProcessingRequested = true): void {
    let settings: MediaTrackSettings | undefined;
    try {
      settings = stream.getAudioTracks()[0]?.getSettings?.();
    } catch {
      // Some browser/device implementations do not expose effective settings.
    }
    this.diagnostic.captureSource(settings, speechProcessingRequested);
  }

  private releaseOwnStream(reason: MicReleaseReason): void {
    this.unbindTracks();
    releaseMicLease(this.lease, reason);
    this.lease = null;
    this.stream = null;
  }

  private bindTracks(stream: MediaStream): void {
    this.unbindTracks();
    for (const track of stream.getTracks()) {
      const onended = () => {
        if (this.stopped || this.finalReceived || !this.journalReady || this.micRecoveryAttempted) return;
        this.micRecoveryAttempted = true;
        void this.reacquire();
      };
      const onmute = () => {
        if (this.stopped || this.finalReceived) return;
        this.status("mic_muted", "The microphone is muted; the stream remains open.");
      };
      const onunmute = () => {
        if (this.stopped || this.finalReceived) return;
        this.status("mic_unmuted", "The microphone is active again.");
      };
      track.onended = onended;
      track.onmute = onmute;
      track.onunmute = onunmute;
      this.trackHandlers.push({ track, onended, onmute, onunmute });
    }
  }

  private unbindTracks(): void {
    for (const { track, onended, onmute, onunmute } of this.trackHandlers) {
      if (track.onended === onended) track.onended = null;
      if (track.onmute === onmute) track.onmute = null;
      if (track.onunmute === onunmute) track.onunmute = null;
    }
    this.trackHandlers = [];
  }

  private async reacquire(): Promise<void> {
    if (this.stopped || this.reacquiringGeneration === this.captureGeneration || !this.journalReady || !this.capture) return;
    const recoveryGeneration = this.captureGeneration;
    this.reacquiringGeneration = recoveryGeneration;
    this.captureSourceGeneration += 1;
    this.capture.stop(); this.capture = null;
    this.releaseOwnStream("ended");
    try {
      // A browser can end its track before the host's permission observer
      // paints. Check denial before attempting to reacquire an ended device.
      const permission = await globalThis.navigator?.permissions?.query?.({ name: "microphone" as PermissionName }).catch(() => undefined);
      if (this.stopped || recoveryGeneration !== this.captureGeneration) return;
      if (permission?.state === "denied") {
        this.revokeMicrophonePermission();
        return;
      }
      this.status("mic_reacquiring", "The microphone ended; reacquiring the input while preserving the turn journal.");
      const lease = await this.acquireStream();
      if (this.stopped || recoveryGeneration !== this.captureGeneration) {
        releaseMicLease(lease, "ended");
        return;
      }
      this.lease = lease;
      this.stream = lease.stream; this.bindTracks(lease.stream);
      this.recordCaptureSource(lease.stream);
      const capture = await this.makeCapture(lease.stream);
      if (this.stopped || recoveryGeneration !== this.captureGeneration) {
        capture.stop();
        if (this.lease === lease) this.releaseOwnStream("ended");
        else releaseMicLease(lease, "ended");
        return;
      }
      this.capture = capture;
      this.micRecoveryAttempted = false;
      this.status("mic_reacquired", "Microphone reacquired; the active stream and recovery journal were preserved.");
    } catch (error) {
      if (this.stopped || recoveryGeneration !== this.captureGeneration) return;
      if (error instanceof DOMException && (error.name === "NotAllowedError" || error.name === "PermissionDeniedError")) {
        this.revokeMicrophonePermission();
        return;
      }
      // The lease is installed before makeCapture(), which may reject while
      // constructing the worklet/ScriptProcessor graph. A failed recovery is
      // terminal, so release any newly acquired stream before reporting it.
      this.interruptInput("provider-error");
      void this.retireLocalTurn("interruption");
      this.diagnostic.error("mic_source_lost");
      this.diagnostic.terminal("failed", "mic_source_lost");
      this.publishDiagnostic();
      this.status("mic_source_lost", "Microphone access was lost and could not be reacquired; the recovery journal was retained.");
      this.onError?.(createVoiceProviderFailure("microphone_access_lost"));
    } finally {
      if (this.reacquiringGeneration === recoveryGeneration) this.reacquiringGeneration = null;
    }
  }

  private async makeCapture(
    stream: MediaStream,
    captureFactory = this.captureFactory,
    onPcm = (samples: Int16Array, capturedAtMs: number) => this.queue(samples, capturedAtMs),
  ): Promise<PcmCapture> {
    const generation = this.captureGeneration;
    const sourceGeneration = ++this.captureSourceGeneration;
    return captureFactory(stream, (samples, rate) => {
      const callbackStartedAtMs = monotonicNowMs();
      if (generation !== this.captureGeneration
        || sourceGeneration !== this.captureSourceGeneration
        || this.stopped
        || this.terminalFailure) return;
      this.diagnostic.captureRate(rate);
      onPcm(this.pcmResampler.process(samples, rate), callbackStartedAtMs);
      const callbackEndedAtMs = monotonicNowMs();
      this.diagnostic.captureCallbackCost(callbackEndedAtMs - callbackStartedAtMs, samples.length * 1_000 / rate);
    });
  }

  private queue(samples: Int16Array, capturedAtMs?: number): void {
    if (samples.length === 0 || this.tailDropArmed || this.terminalFailure) return;
    if (this.queuedBytes + this.batchSampleCount * 2 + samples.byteLength + (this.journal?.retainedBytes ?? 0) > MAX_RETAINED_TURN_AUDIO_BYTES) {
      this.handleWriteFailure(new Error("journal quota exhausted before capture; audio was not discarded"));
      return;
    }
    const startSample = this.sample;
    this.sample += BigInt(samples.length);
		this.retainPcm(samples);
    if (capturedAtMs !== undefined) this.diagnostic.capturePcm(samples, startSample, capturedAtMs);
		this.diagnostic.capturedSamples(this.sample);
		if (this.batchSampleCount === 0) this.batchStartSample = startSample;
    let offset = 0;
    while (offset < samples.length) {
      const room = this.wireBatchLimit() - this.batchSampleCount;
      const take = Math.min(room, samples.length - offset);
      this.batchSamples.push(samples.slice(offset, offset + take));
      this.batchSampleCount += take;
      offset += take;
      if (this.batchSampleCount === this.wireBatchLimit()) this.flushBatch();
    }
    if (this.batchSampleCount > 0 && this.batchTimer === null) {
      this.batchTimer = setTimeout(() => {
        this.batchTimer = null;
        this.flushBatch();
			}, PCM_WIRE_BATCH_FLUSH_MS);
		}
		// Report the last wire interval touched by this capture callback. A
		// large virtual-corpus callback may flush many intervals, so publishing
		// before batching would incorrectly leave capturedSequence at zero while
		// the transport sends a much larger sequence range.
		const lastCaptured = this.batchSampleCount === 0 && this.sequence > 0n ? this.sequence - 1n : this.sequence;
		this.diagnostic.captured(lastCaptured);
    // Worklet audio can arrive hundreds of times per second. Keep the exact
    // counters in memory without cloning the timeline and rerendering the
    // host on every PCM callback. Text and terminal events publish separately.
    if (capturedAtMs !== undefined && capturedAtMs - this.lastCaptureDiagnosticAtMs >= CAPTURE_DIAGNOSTIC_INTERVAL_MS) {
      this.lastCaptureDiagnosticAtMs = capturedAtMs;
      this.publishDiagnostic();
    }
  }

  private flushBatch(): void {
    if (this.batchSampleCount === 0) return;
    if (this.batchTimer) {
      clearTimeout(this.batchTimer);
      this.batchTimer = null;
    }
    const audio = concatInt16(this.batchSamples);
    const sequence = this.sequence++;
    const startSample = this.batchStartSample;
    const endSample = startSample + BigInt(this.batchSampleCount);
    this.batchSamples = [];
    this.batchSampleCount = 0;
    this.batchStartSample = endSample;
    const bytes = new Uint8Array(audio.byteLength);
    bytes.set(new Uint8Array(audio.buffer, audio.byteOffset, audio.byteLength));
    const generation = this.captureGeneration;
    const journal = this.journal;
    this.queuedBytes += bytes.byteLength;
    this.pendingWriteCount += 1;
    this.writes = this.writes.then(async () => {
      try {
        if (generation !== this.captureGeneration || this.terminalFailure || !journal) return;
    const sha256 = await digestAudio(bytes.buffer);
        if (generation !== this.captureGeneration || this.terminalFailure) return;
        const journalChunk = { sequence, startSample, endSample, audio: bytes.buffer, sha256 };
        const chunk: VoiceAudioChunk = { ...journalChunk, audio: new Uint8Array(bytes.buffer), sha256: new Uint8Array(sha256) };
        try {
          await (this.journal ?? journal).append(journalChunk);
        } catch (error) {
          if (generation !== this.captureGeneration || this.terminalFailure) return;
          const reduced = this.downgradePersistentJournal();
          if (!reduced) throw error;
          await reduced.append(journalChunk);
        }
        if (generation !== this.captureGeneration || this.terminalFailure) return;
        this.diagnostic.retained(this.journal?.retainedBytes ?? 0);
        if (this.inputInterrupted) return;
        if (this.connection?.isOpen() && !this.replaying && this.pending.length === 0) {
          this.connection.sendAudio(chunk);
          this.diagnostic.sent(sequence);
          this.publishDiagnostic();
        } else {
          this.pending.push(chunk);
        }
      } catch (error) {
        if (generation === this.captureGeneration) this.handleWriteFailure(error);
      } finally {
        if (generation === this.captureGeneration) {
          this.queuedBytes -= bytes.byteLength;
          this.pendingWriteCount = Math.max(0, this.pendingWriteCount - 1);
        }
      }
    });
  }

  private wireBatchLimit(): number {
    return this.fastFirstWireBatch && this.sequence === 0n
      ? Math.min(this.wireBatchSamples, PCM_FIRST_WIRE_BATCH_SAMPLES)
      : this.wireBatchSamples;
  }

  private streamStart(): VoiceStreamStart {
    return {
      language: this.language,
      dictation: this.options.dictation,
      ...(this.turnPrompt ? { initialPrompt: this.turnPrompt } : {}),
      sessionId: this.sessionId,
      resumeToken: this.resumeToken,
      protocolVersion: 2,
      generation: 0n,
      inputFormat: "pcm_s16le",
      sampleRateHz: TARGET_SAMPLE_RATE,
    };
  }

  /** Bind one voice stream to this provider; callbacks are fenced by identity. */
  private install(reconnecting: boolean): void {
    const slot: { connection: VoiceStreamConnection | null } = { connection: null };
    // Closing the event stream and accepting a turn are distinct. A final
    // may still fail coverage validation and require retained-audio recovery.
    let streamEnded = false;
    const openedAt = monotonicNowMs();
    let admissionTimedOut = false;
    const connectionIsCurrent = () => slot.connection !== null && this.connection === slot.connection;
    const handlers = {
      onReady: () => {
        if (!connectionIsCurrent() || this.terminalFailure) {
          slot.connection?.close();
          return;
        }
        this.connectionReady = true;
        this.markCaptureReady();
        if (this.journalReady) this.activateConnection(slot.connection!, reconnecting);
      },
      onEvent: (event: import("./streamMessages").StreamMessage) => {
        if (!connectionIsCurrent() || streamEnded || this.finalReceived || this.terminalFailure) return;
        if (event.type === "final") streamEnded = true;
        const generation = this.captureGeneration;
        dispatchStreamEvent(event, {
          onPartial: (...partial) => {
            if (!this.withheldSegment) this.onPartial?.(...partial);
          },
          onSegmentFinal: (...segment) => {
            const [, , speakerPolicy, endSample, cause] = segment;
            this.diagnostic.committed(endSample);
            this.publishDiagnostic();
            this.speakerPolicyExpected ||= Boolean(speakerPolicy);
            const failure = speakerDeliveryFailure(speakerPolicy, this.speakerPolicyExpected);
            // A later segment or final can repeat or rewrite earlier words.
            // Only the complete final can go to a mounted review handler.
            if (failure) this.recordSpeakerGap(failure, cause);
            if (!this.withheldSegment) this.onSegmentFinal?.(...segment);
          },
          onSegmentAccepted: (index, score, threshold) => this.onSegmentAccepted?.(index, score, threshold),
          onSegmentRejected: (...rejection) => {
            this.recordSpeakerGap("excluded", rejection[3]);
            this.onSegmentRejected?.(...rejection);
          },
          onProviderIdentity: (identity) => {
            this.diagnostic.providerIdentity(identity.providerId, identity.modelId, identity.providerTier);
            this.publishDiagnostic();
          },
          onSpeakerStatus: (enabled, profileConfigured) => {
            this.speakerPolicyExpected ||= enabled;
            this.onSpeakerStatus?.(enabled, profileConfigured);
          },
          onVadState: (snapshot) => this.onVadState?.(snapshot),
          onStatus: (code, text, processed, providerIdentity) => {
            this.diagnostic.providerIdentity(providerIdentity?.providerId, providerIdentity?.modelId, providerIdentity?.providerTier);
            this.serverAcknowledged = true;
            if (this.serverAckTimer) clearTimeout(this.serverAckTimer);
            if (processed !== undefined) {
              this.diagnostic.processed(processed);
              this.diagnostic.retained(this.journal?.retainedBytes ?? 0);
              this.publishDiagnostic();
              const journal = this.journal;
              this.journalAcks = this.journalAcks
                .then(async () => {
                  if (generation !== this.captureGeneration || this.terminalFailure || !journal) return;
                  await journal.acknowledgeProcessed(processed);
                  if (generation !== this.captureGeneration || this.terminalFailure || this.journal !== journal) return;
                  // A ready handshake alone is not evidence that a reconnect
                  // recovered any audio. Reset the retry budget only after a
                  // newly processed cursor has been durably compacted; repeated
                  // ready-then-close sockets with no progress must exhaust.
                  if (processed > this.lastRecoveryProgressSequence) {
                    this.lastRecoveryProgressSequence = processed;
                    this.reconnectBackoff.reset();
                  }
                  this.diagnostic.retained(this.journal?.retainedBytes ?? 0);
                  this.publishDiagnostic();
                })
                .catch(() => {
                  if (generation !== this.captureGeneration) return;
                  this.diagnostic.durability("reduced");
                  this.status("durability_reduced", "Audio recovery acknowledgement could not be persisted.");
                });
            }
            this.status(code, text);
          },
          onFinal: (text, coverage) => {
            if (this.terminalFailure) return;
            if (!this.stopped) {
              this.status("backend_degraded", "The speech backend ended the stream while recording; recovering retained audio.");
              slot.connection?.close();
              return;
            }
            void this.writes.then(() => {
              if (generation !== this.captureGeneration || this.terminalFailure || this.finalReceived || this.inputInterrupted) return;
              const speakerReview = this.withheldSegment === "speaker_review_required" && this.onReview
                ? text.trim() : undefined;
              if (this.withheldSegment && !speakerReview) {
                this.failRecovery(this.withheldSegment);
                return;
              }
              if (coverage) {
                this.diagnostic.finalCoverage(coverage.endSample);
                this.publishDiagnostic();
                if (coverage.endSample !== Number(this.sample) || coverage.sequence !== Number(this.sequence - 1n)) {
                  this.status("incomplete_coverage", "The speech server did not confirm the full recording; trying retained audio.");
                  void this.fallback();
                  return;
                }
              }
              const emptyTurn = !text.trim() && !this.deliveredSegments.size && !this.speakerRejected;
              const review = speakerReview || (this.onReview && emptyTurn ? coverage?.reviewText?.trim() : undefined);
              // No recognizer ran on a covered, unvoiced turn. Without an
              // identified model there is no exact route to retry. Preserve
              // normal recovery for unknown empty finals and pinned models.
              const unvoiced = coverage?.noSpeechDetected && !this.diagnostic.read().modelId;
              if (emptyTurn && !review && !unvoiced && this.hasRetainedTurnAudio()) {
                void this.fallback();
                return;
              }
              if (emptyTurn && !review && this.retainedPcm.isOverflowed) {
                this.failRecovery("retained_audio_budget_exceeded");
                return;
              }
              this.finalReceived = true;
              this.diagnostic.streamingFinalReceived(emptyTurn && !review && unvoiced);
              this.unbindTracks();
              this.clearTurnTimers();
              this.deliverTerminal(text, "final", review);
            });
          },
          onError: (code, _text, route) => {
            if (code === "composition_mismatch") {
              this.stopped = true;
              this.capture?.stop();
              this.capture = null;
              this.unbindTracks();
              this.releaseOwnStream("provider-error");
              this.failRecovery(code);
              return;
            }
            // Admission timed out before this socket could accept PCM. The
            // close callback owns bounded reconnect and journal replay.
            if (!this.connectionReady && code === "stream_deadline_exceeded") {
              admissionTimedOut = true;
              this.status(code, "Still waiting for the speech service. Recording retained locally.");
              return;
            }
            if (code === "backend_restart") {
              this.diagnostic.status(code);
              this.publishDiagnostic();
              this.status(code, "Speech backend restarted; reconnecting.");
              return;
            }
            if (this.stopped && this.hasWholeTurn() &&
                ["backend_starting", "backend_unavailable", "backend_degraded", "stt_busy", "provider_failure", "incomplete_coverage"].includes(code)) {
              const primary = this.diagnostic.read();
              // A failed terminal may be the first message naming the decoder.
              // Never combine partial identities or override an established route.
              const exactLocal = route
                ? route.providerTier === "local" && route.providerId && route.modelId
                  && (!primary.providerTier || primary.providerTier === route.providerTier)
                  && (!primary.providerId || primary.providerId === route.providerId)
                  && (!primary.modelId || primary.modelId === route.modelId)
                : primary.providerTier === "local" && primary.modelId;
              if (this.transport.retainedRoutePolicy === "exact-model" && exactLocal) {
                if (route) this.diagnostic.providerIdentity(route.providerId, route.modelId, route.providerTier);
                void this.fallback();
                return;
              }
            }
            this.failRecovery(code);
          },
        }, this.deliveredSegments);
      },
      onClose: (error?: unknown) => {
        if (!connectionIsCurrent()) return;
        const failedBeforeAdmission = error != null && !this.connectionReady;
        this.connectionReady = false;
        this.activationGeneration = -1;
        if (this.connection === slot.connection) this.connection = null;
        if (this.endedConnection === slot.connection) this.endedConnection = null;
        this.flushBatch();
        if (failedBeforeAdmission && !this.terminalFailure) {
          this.status("stream_admission_failed", "The speech server did not accept the streaming session; retained audio is protected while automatic recovery retries.");
        }
        this.handleConnectionClosed(admissionTimedOut ? monotonicNowMs() - openedAt : 0);
      },
    };
    const connection = this.transport.openStream(this.streamStart(), handlers);
    slot.connection = connection;
    this.connection = connection;
  }

  private activateConnection(connection: VoiceStreamConnection, reconnecting = false): void {
    // A slow first handshake can accumulate journal frames. Drain them just
    // like recovery, but only a replacement socket proves a reconnect.
    const replay = reconnecting || this.sequence > 0n;
    const generation = this.captureGeneration;
    if (!this.journalReady || this.activationGeneration === generation || this.connection !== connection || this.terminalFailure) return;
    this.activationGeneration = generation;
    this.replaying = replay;
    if (!replay) this.flushBatch();
    this.serverAcknowledged = false;
    if (this.serverAckTimer) clearTimeout(this.serverAckTimer);
    this.serverAckTimer = setTimeout(() => {
      if (!this.serverAcknowledged && !this.finalReceived) this.status("server_ack_pending", "Waiting for the speech backend to acknowledge the stream.");
    }, 1_000);

    void this.writes.then(async () => {
      if (generation !== this.captureGeneration || this.terminalFailure || this.connection !== connection || !connection.isOpen()) return;
      if (replay) {
        const replayFloor = this.journal?.nextSequence ?? this.sequence;
        this.pending = this.pending.filter((item) => item.sequence >= replayFloor);
        for (const chunk of this.journal?.replayAfter(-1n) ?? []) {
          connection.sendAudio({ sequence: chunk.sequence, startSample: chunk.startSample, endSample: chunk.endSample, audio: new Uint8Array(chunk.audio), sha256: new Uint8Array(chunk.sha256) });
          this.diagnostic.sent(chunk.sequence);
        }
      }
      this.replaying = false;
      for (const item of this.pending.sort((a, b) => Number(a.sequence - b.sequence))) {
        if (!connection.isOpen()) break;
        connection.sendAudio(item);
        this.diagnostic.sent(item.sequence);
      }
      if (this.pending.length > 0) this.diagnostic.sent(this.sequence - 1n);
      this.pending = [];
      this.publishDiagnostic();
      if (this.stopped) this.finishConnection(connection, generation);
      this.status(reconnecting ? "replaying" : "stream_connected", reconnecting ? "Replaying retained audio after reconnect." : "Streaming transcription connected.");
    });
  }

  private finishConnection(connection: VoiceStreamConnection, generation: number): void {
    const writes = this.writes;
    void writes.then(() => {
      if (generation !== this.captureGeneration || this.terminalFailure || this.finalReceived ||
          this.connection !== connection || !connection.isOpen() || this.endedConnection === connection || this.replaying) return;
      if (writes !== this.writes) {
        this.finishConnection(connection, generation);
        return;
      }
      // A reconnect may become ready before Stop adds the final encoder batch.
      // End follows that durable tail and replay on the current attachment.
      this.endedConnection = connection;
      connection.end();
      this.diagnostic.done();
      this.publishDiagnostic();
      if (this.connection === connection && !this.finalReceived) this.scheduleStoppedFallback();
    });
  }

  private scheduleStoppedFallback(): void {
    if (this.fallbackTimer) clearTimeout(this.fallbackTimer);
    this.fallbackTimer = setTimeout(() => { void this.fallback(); }, fallbackDelayMs(this.sample, this.pendingWriteCount));
  }

  private handleConnectionClosed(admissionWaitMs: number): void {
    if (!this.journalReady) return;
    const reconnectAfterStop = this.stopped && !this.finalReceived && !this.terminalFailure && this.hasRetainedTurnAudio();
    if (this.finalReceived || this.terminalFailure || (!this.capture && !reconnectAfterStop)) {
      if (this.stopped && !this.finalReceived && !this.terminalFailure && this.retainedPcm.isOverflowed) {
        this.failRecovery("retained_audio_budget_exceeded");
      }
      return;
    }
    // A stopped turn may still be waiting for its final. If that socket closes,
    // preserve the bounded reconnect budget and replay every unacknowledged
    // interval before considering unary recovery. Some selected native models
    // are streaming-only and cannot serve the retained-audio batch path.
    if (reconnectAfterStop && this.fallbackTimer) {
      clearTimeout(this.fallbackTimer);
      this.fallbackTimer = null;
    }
    const delay = this.reconnectBackoff.nextDelay(admissionWaitMs);
    if (delay === null) {
      // Reaching a network limit is not permission to end a live turn.
      this.recoverOnStop = !this.stopped;
      this.status("reconnect_exhausted", this.stopped
        ? "Streaming recovery attempts were exhausted. Recovering retained audio."
        : "Connection lost. Recording continues locally until you stop.");
      if (this.stopped) void this.fallback();
      return;
    }
    this.status("reconnecting", "Connection interrupted; replaying retained audio.");
    const generation = this.captureGeneration;
    setTimeout(() => {
      const stoppedTurnRetained = this.stopped && !this.finalReceived && !this.terminalFailure && this.hasRetainedTurnAudio();
      if (generation === this.captureGeneration && !this.terminalFailure && (!this.stopped || stoppedTurnRetained)) this.connect(true);
    }, delay);
  }

  private connect(reconnecting: boolean): void {
    if (this.inputInterrupted) return;
    this.connectionReady = false;
    this.replaying = reconnecting || this.sequence > 0n;
    this.install(reconnecting);
  }

  preConnect(language: string): void {
    // Vocabulary belongs to a deliberate recording, never a speculative socket.
    if (this.options.vocabulary) return;
    if (this.connection || this.inputInterrupted) return;
    this.language = language;
    const recovered = loadUnfinishedSession();
    this.preconnectResumedSession = recovered !== null;
    this.selectSession(recovered);
    // A warm socket can identify its decoder before microphone startup.
    this.diagnostic.reset(this.sessionId, 0, "reduced");
    this.preconnectWarmed = true;
    this.connect(false);
    this.preconnectTimer = setTimeout(() => {
      if (!this.capture) {
        this.connection?.close();
        this.connection = null;
        this.connectionReady = false;
        this.preconnectWarmed = false;
        this.preconnectResumedSession = false;
      }
    }, 30_000);
  }

  dropTail(): void { this.tailDropArmed = true; }

  markStopRequested(atMs?: number): void {
    this.diagnostic.stopRequested(atMs);
    this.publishDiagnostic();
  }

  private sealCapture(): void {
    this.stopped = true;
    this.capture?.stop();
    this.capture = null;
    // The held point belongs to the last callback, not the Stop timestamp.
    const tail = this.pcmResampler.finish();
    if (this.journalReady) this.queue(tail);
    this.flushBatch();
  }

  // Retry only a failed exact-route request with the complete original turn.
  // A journal suffix cannot safely replace the entire draft.
  canRetryRetained(): boolean {
    return this.retryableGeneration === this.captureGeneration && this.stopped &&
      !this.inputInterrupted && !this.terminalFailure && this.hasWholeTurn();
  }

  retryRetained(): boolean {
    if (!this.canRetryRetained()) return false;
    this.retryableGeneration = null;
    this.finalReceived = false;
    void this.fallback();
    return true;
  }

  private async fallback(): Promise<void> {
    if (!this.stopped || this.finalReceived || this.terminalFailure || this.inputInterrupted) return;
    const generation = this.captureGeneration;
    this.clearTurnTimers();
    this.diagnostic.state("recovering");
    this.publishDiagnostic();
    if (!this.hasRetainedTurnAudio()) {
      this.failRecovery(this.retainedPcm.isOverflowed ? "retained_audio_budget_exceeded" : "no_recoverable_audio");
      return;
    }
    let requesting = false;
    try {
      await this.writes;
      if (generation !== this.captureGeneration || this.terminalFailure || this.inputInterrupted || this.finalReceived) return;
      // Whole-turn replay includes rejected ranges. A second recognition
      // cannot supersede an explicit speaker decision from this turn.
      if (this.speakerRejected || this.withheldSegment) {
        this.failRecovery(this.speakerRejected ? "speaker_rejected" : this.withheldSegment!);
        return;
      }
      const pcm = this.recoveryPcm();
      if (!pcm) {
        this.failRecovery("incomplete_coverage");
        return;
      }
      // Claim terminal delivery before starting HTTP. Fence the old socket
      // so a late result cannot race the retry or mutate the selected route.
      this.finalReceived = true;
      const connection = this.connection;
      this.connection = null;
      connection?.close();
      if (this.finalPendingTimer) clearTimeout(this.finalPendingTimer);
      this.status("buffered_recovery", "Streaming degraded; recovering retained audio through bounded batch transcription.");
      const retained = encodeWavFromPcm16(pcm, TARGET_SAMPLE_RATE);
      const primary = this.diagnostic.read();
      if (this.transport.retainedRoutePolicy !== "exact-model"
        || primary.providerTier !== "local"
        || !primary.modelId) {
        throw new Error("retained_route_unavailable");
      }
      const route = {
        providerTier: "local" as const,
        providerId: primary.providerId,
        modelId: primary.modelId,
        initialPrompt: this.recoveryPrompt(pcm.length),
      };
      requesting = true;
      const recovered = this.transport.transcribeRetainedWithIdentity
        ? await this.transport.transcribeRetainedWithIdentity(retained, this.language, route)
        : { text: await this.transport.transcribeRetained(retained, this.language, route) };
      requesting = false;
      if (generation !== this.captureGeneration || this.terminalFailure || this.inputInterrupted) return;
      // The exact selected model remains the authority for this turn's route.
      // Keep the streaming identity as the provider-cell diagnostic even if
      // the unary adapter reports a different internal implementation name.
      const primaryIdentity = this.diagnostic.read();
      if (!primaryIdentity.providerId && !primaryIdentity.modelId) {
        this.diagnostic.providerIdentity(recovered.providerIdentity?.providerId, recovered.providerIdentity?.modelId);
      }
      this.speakerPolicyExpected ||= Boolean(recovered.speakerPolicy);
      const failure = speakerDeliveryFailure(recovered.speakerPolicy, this.speakerPolicyExpected);
      this.speakerPolicyCause = speakerPolicyCauseFor(recovered.speakerPolicy, recovered.speakerPolicyCause);
      const transcript = recovered.text.trim();
      if (failure && (failure === "speaker_rejected" || !this.onReview || !transcript)) {
        this.publishRecoveryFailure(failure);
        return;
      }
      const review = failure ? transcript : undefined;
      // Silence can legitimately yield an empty turn. Policy suppression
      // or earlier accepted words rule out committing silence and erasing the journal.
      if (!transcript && (recovered.repetitionSuppressed || this.deliveredSegments.size > 0)) {
        if (!recovered.repetitionSuppressed) this.retryableGeneration = generation;
        await this.publishRecoveryFailure(recovered.repetitionSuppressed ? "repetition_suppressed" : "incomplete_coverage");
        return;
      }
      const provider = recovered.providerIdentity?.providerId;
      const model = recovered.providerIdentity?.modelId;
      const identity = provider || model ? ` with ${provider ?? "unknown provider"}${model ? ` (${model})` : ""}` : "";
      this.status("buffered_recovery_completed", `Buffered recovery completed${identity}.`);
      // Bounded HTTP recovery is itself the terminal text commit for routes
      // that never emit a streaming final. Record the same stop-to-result lag
      // as the native terminal path before publishing the terminal state.
      if (this.diagnostic.read().committedTextLagMs === null) {
        this.diagnostic.committed(Number(this.sample));
        this.publishDiagnostic();
      }
      this.deliverTerminal(transcript, "http_fallback", review);
    } catch (err) {
      if (generation !== this.captureGeneration || this.inputInterrupted) return;
      const code = err instanceof Error && err.message === "retained_route_unavailable"
        ? "retained_route_unavailable"
        : "http_fallback_failed";
      if (requesting && code === "http_fallback_failed") this.retryableGeneration = generation;
      this.publishRecoveryFailure(code);
    }
  }

  async start(input?: MediaStream | WakeWordCaptureHandoff): Promise<void> {
    if (this.inputInterrupted) {
      const interruptedGeneration = this.captureGeneration;
      await this.writes;
      if (interruptedGeneration !== this.captureGeneration) return;
    }
    this.micAcquisition?.abort();
    this.inputInterrupted = false;
    this.recoverOnStop = false;
    this.lastTurn = null;
    this.captureGeneration += 1;
    const startGeneration = this.captureGeneration;
    this.journalReady = false;
    this.clearTurnTimers();
	let warmedConnection = this.preconnectWarmed ? this.connection : null;
	this.preconnectWarmed = false;
	const preconnectResumedSession = this.preconnectResumedSession;
	this.preconnectResumedSession = false;
	let preconnected = warmedConnection !== null
      && this.sessionId !== ""
      && this.resumeToken !== "";
	if (!preconnected && this.connection) {
		// Only a stream opened explicitly by preConnect belongs to this turn.
		// Fence a prior turn's queued callbacks before replacing its connection.
		const previous = this.connection;
		this.connection = null;
		this.connectionReady = false;
		previous.close();
	}
	this.stopped = false; this.finalReceived = false; this.terminalFailure = false; this.endedConnection = null; this.reconnectBackoff.reset(); this.lastRecoveryProgressSequence = -1n; this.micRecoveryAttempted = false; this.pending = []; this.replaying = false; this.batchSamples = []; this.batchSampleCount = 0; this.batchStartSample = 0n; this.journalAcks = Promise.resolve(); this.writes = Promise.resolve(); this.queuedBytes = 0; this.pendingWriteCount = 0; this.retainedPcm.clear();
    this.reducedJournalRetirement = undefined;
	this.quietRetry = this.options.quietRetry && !input ? new QuietPcmRetry() : undefined;
    this.pcmResampler = new StreamingPcm16Resampler(this.quietRetry);
    const recovered = loadUnfinishedSession();
    const requiresRecoveredJournal = preconnected ? preconnectResumedSession : recovered !== null;
    if (!preconnected) {
      this.selectSession(recovered);
      this.sequence = 0n;
      this.sample = 0n;
    }
    // A restored journal predates the current editor. Never attach a new
    // dictionary to old audio, a passive handoff, or a generic transport.
    this.turnPrompt = !requiresRecoveredJournal && !input && this.options.dictation &&
      this.transport.localDictationVocabulary ? this.options.vocabulary : undefined;
    // Publish the session before touching browser microphone APIs. A denied,
    // busy, or disappeared device must leave a machine-readable terminal
    // diagnostic; otherwise hosts can remain in "preparing" with no evidence
    // explaining why recording never reached the wire.
    if (!preconnected) this.diagnostic.reset(this.sessionId, 0, "reduced");
    this.captureReadyReported = false;
    this.lastCaptureDiagnosticAtMs = -Infinity;
    if (this.startRequestedAtMs == null) {
      this.startRequestedAtMs = monotonicNowMs();
    }
    this.diagnostic.startRequested(this.startRequestedAtMs);
    this.diagnostic.status("capture_starting");
    this.publishDiagnostic();
    const persistent = this.options.journalFactory?.(this.sessionId) ?? new TurnJournal(new IndexedDBTurnJournalStore(), this.sessionId, 0n, this.maxRetainedTurnAudioBytes, "persistent");
    // Restore can involve several IndexedDB transactions and replay records.
    // Start it alongside microphone acquisition so an already-authorized mic
    // does not pay journal latency serially. The later readiness gate still
    // prevents any replay or new PCM from reaching the server early.
    const restoreResult = persistent.restore().then(
      (snapshot) => ({ snapshot, error: null as unknown }),
      (error: unknown) => ({ snapshot: undefined, error }),
    );
    let lease: MicLease;
    let wakeCapture: SharedPcmCaptureFactory | undefined;
    try {
      if (input && "claim" in input) {
        const wake = input.claim();
        if (!wake) throw new Error("The wake-word microphone is no longer available.");
        lease = wake.lease;
        wakeCapture = wake.captureFactory;
      } else {
        lease = input ? registerMicStream("voice-stream", input) : await this.acquireStream();
      }
    } catch (error) {
      if (this.stopped || startGeneration !== this.captureGeneration) return;
      this.stopped = true;
      const connection = this.connection;
      this.connection = null;
      this.connectionReady = false;
      connection?.close();
      this.diagnostic.error("capture_start_failed");
      this.diagnostic.terminal("failed", "capture_start_failed");
      this.publishDiagnostic();
      this.startRequestedAtMs = null;
      throw error;
    }
    if (this.stopped || startGeneration !== this.captureGeneration) {
      releaseMicLease(lease, "manual-stop");
      return;
    }
    this.lease = lease;
    this.stream = this.lease.stream; this.bindTracks(this.stream);
    const adoptedWakeCapture = input !== undefined && "claim" in input;
    this.recordCaptureSource(this.stream, input === undefined || adoptedWakeCapture);
    this.tailDropArmed = false;
    this.allStartedAt = Date.now();
    // Open admission and start the capture graph while storage recovery runs.
    // PCM stays bounded in memory until the recovered cursors are installed.
    if (!(preconnected && warmedConnection)) this.connect(false);
    const startupPcm: Array<{ samples: Int16Array; capturedAtMs: number }> = [];
    let startupSamples = 0;
    let startupOverflowed = false;
    let rejectStartup!: (error: Error) => void;
    const startupFailure = new Promise<never>((_resolve, reject) => { rejectStartup = reject; });
    const captureStartup = this.makeCapture(this.stream, wakeCapture, (samples, capturedAtMs) => {
      if (this.journalReady) {
        this.queue(samples, capturedAtMs);
      } else if (samples.length > 0) {
        if (startupOverflowed) return;
        if (startupSamples + samples.length > MAX_STARTUP_PCM_SAMPLES) {
          startupOverflowed = true;
          rejectStartup(new Error("Browser audio storage took too long to open. This recording could not be saved. Try again."));
          return;
        }
        startupPcm.push({ samples, capturedAtMs });
        startupSamples += samples.length;
      }
    }).then((capture) => {
      if (this.stopped || this.terminalFailure || startGeneration !== this.captureGeneration) {
        capture.stop();
        return;
      }
      this.capture = capture;
      this.onLocalCaptureReady?.(lease.stream, () => capture.stop());
      this.markCaptureReady();
    }).catch((error: Error) => {
      rejectStartup(error);
      return startupError;
    });
    const startupError = startupFailure.catch((error: Error) => {
      if (this.stopped || startGeneration !== this.captureGeneration) return;
      this.stopped = true;
      this.terminalFailure = true;
      this.capture?.stop();
      this.capture = null;
      this.releaseOwnStream("provider-error");
      const connection = this.connection;
      this.connection = null;
      this.connectionReady = false;
      connection?.close();
      const code = startupOverflowed ? "capture_startup_buffer_full" : "capture_start_failed";
      this.diagnostic.error(code);
      this.diagnostic.terminal("failed", code);
      this.publishDiagnostic();
      this.onError?.(createVoiceProviderFailure(startupOverflowed ? "capture_startup_buffer_full" : "capture_start_failed"));
      throw error;
    });
    this.diagnostic.state("recording");
    this.diagnostic.captureStarted();
    this.publishDiagnostic();
    const restored = await Promise.race([restoreResult, startupError]);
    if (!restored || this.stopped || this.terminalFailure || startGeneration !== this.captureGeneration) return;
    const missingRecoveredState = !restored.snapshot || (
      !persistent.hasRestoredDurableState() && !persistent.wasExpiredOnRestore()
    );
    if (requiresRecoveredJournal && (restored.error || missingRecoveredState)) {
		// The server may already have accepted intervals under this identity.
		// Without its durable client cursor, sequence zero is not a safe resume
		// point. Keep the opaque identity for a later retry and refuse to start a
		// reduced-memory turn that could conflict with the server ledger.
		this.stopped = true;
		this.terminalFailure = true;
		this.journal = null;
		this.capture?.stop();
		this.capture = null;
		this.releaseOwnStream("provider-error");
		const connection = this.connection;
		this.connection = null;
		this.connectionReady = false;
		connection?.close();
		if (this.serverAckTimer) clearTimeout(this.serverAckTimer);
		this.diagnostic.error("journal_restore_failed");
		this.diagnostic.terminal("failed", "journal_restore_failed");
		this.publishDiagnostic();
		const failure = createVoiceProviderFailure("journal_restore_failed");
		this.status("journal_restore_failed", failure.message);
		throw Object.assign(new Error(failure.message), { code: failure.code });
	}
    if (!restored.error && restored.snapshot) {
      const snapshot = restored.snapshot;
      if (persistent.wasExpiredOnRestore()) {
        const staleConnection = this.connection;
        this.connection = null;
        this.connectionReady = false;
        staleConnection?.close();
        warmedConnection = null;
        preconnected = false;
        this.preconnectWarmed = false;
        forgetUnfinishedSession();
        this.selectSession(null);
        rememberUnfinishedSession({ sessionId: this.sessionId, resumeToken: this.resumeToken });
        persistent.rebindAfterExpiry(this.sessionId, 0n);
        this.diagnostic.reset(this.sessionId, 0, "reduced");
        if (this.stream) this.recordCaptureSource(this.stream, input === undefined || adoptedWakeCapture);
        this.diagnostic.startRequested(this.startRequestedAtMs ?? undefined);
        this.diagnostic.state("recording");
        this.diagnostic.captureStarted();
        this.publishDiagnostic();
        this.status("retention_expired", "The previous recording is no longer available for automatic resume. Starting a new session.");
      }
      this.journal = persistent;
      this.diagnostic.durability(snapshot.durability);
      this.sequence = snapshot.nextSequence;
      this.sample = snapshot.nextSample;
      this.batchStartSample = snapshot.nextSample;
      // Seed the bounded copy before new audio or acknowledgements arrive.
      if (persistent.hasWholeTurn) {
        for (const chunk of snapshot.chunks) this.retainPcm(new Int16Array(chunk.audio));
      }
    } else {
      this.journal = new TurnJournal(new MemoryTurnJournalStore(), this.sessionId, 0n, 16 * 1024 * 1024, "reduced");
      this.status("durability_reduced", "Persistent audio recovery is unavailable in this browser.");
    }
    if (this.stopped || startGeneration !== this.captureGeneration) return;
    // The transport can open early, but an abandoned start must not leave a
    // resumable identity until both microphone ownership and journal readiness.
    if (!requiresRecoveredJournal && !this.withheldSegment && !this.speakerRejected) {
      rememberUnfinishedSession({ sessionId: this.sessionId, resumeToken: this.resumeToken });
    }
    this.journalReady = true;
    // Activate after recovery so accepted startup audio follows replay exactly.
    if (preconnected && warmedConnection) {
      // The warmed stream retains its callbacks, which read the current
      // capture generation and fence by active connection identity.
      this.activationGeneration = -1;
      if (this.connectionReady) this.activateConnection(warmedConnection);
    } else if (!this.connection) {
      this.connect(false);
    } else if (this.connectionReady) {
      this.activateConnection(this.connection);
    }
    for (const { samples, capturedAtMs } of startupPcm) this.queue(samples, capturedAtMs);
    startupPcm.length = 0;
    await Promise.race([captureStartup, startupError]);
    if (this.terminalFailure || this.stopped || startGeneration !== this.captureGeneration) return;
    this.markCaptureReady();
    if (this.stream?.getTracks().some((track) => track.readyState === "ended")) {
      this.micRecoveryAttempted = true;
      void this.reacquire();
    }
  }

  stop(): void {
    if (this.stopped || this.inputInterrupted) return;
    this.micAcquisition?.abort();
    if (this.serverAckTimer) clearTimeout(this.serverAckTimer);
    this.sealCapture();
	const stoppedAt = Date.now();
	const fullTurnRecovery = this.wholeTurn();
	this.lastTurn = this.tailDropArmed || !fullTurnRecovery
		? null
	  : { blob: encodeWavFromPcm16(fullTurnRecovery, TARGET_SAMPLE_RATE), mimeType: "audio/wav", durationMs: stoppedAt - this.allStartedAt, capturedAt: stoppedAt };
    if (this.lastTurn && fullTurnRecovery && this.quietRetry) {
      const retry = this.quietRetry.take(fullTurnRecovery);
      if (retry) {
        this.lastTurn.quietRetry = retry;
        this.lastTurn.initialPrompt = this.recoveryPrompt(retry.amplified.length);
      }
    }
    this.quietRetry?.clear();
    this.releaseOwnStream("manual-stop");
    if (this.recoverOnStop) {
      void this.fallback();
      return;
    }
    // PCM frames are appended through `writes`; sending `done` synchronously
    // here can overtake the final frame when the encoder callback and stop
    // button land in the same turn. Drain the write chain first so the server
    // can account for every captured chunk before it evaluates coverage.
    const generation = this.captureGeneration;
    if (this.connection?.isOpen()) {
      const connection = this.connection;
      this.finishConnection(connection, generation);
    }
	if (this.hasRetainedTurnAudio() && !this.finalReceived && !this.terminalFailure) {
      this.finalPendingTimer = setTimeout(() => this.status("final_pending", "Waiting for the speech service to finish transcription."), 3_000);
      this.scheduleStoppedFallback();
    }
  }

  /** End this microphone turn without dispatching further audio or replay. */
  revokeMicrophonePermission(): void {
    if (this.stopped || this.finalReceived || this.terminalFailure) return;
    this.interruptInput("permission-revoked");
    this.retireLocalTurn("permission");
    this.diagnostic.terminal("cancelled", "mic_permission_revoked");
    const failure = createVoiceProviderFailure("microphone_permission_revoked");
    this.status("mic_permission_revoked", failure.message);
    this.onError?.(failure);
  }

  private retireLocalTurn(reason: "permission" | "interruption" | "review", offerDownload = false): Promise<void> {
    const complete = reason !== "permission" && !this.tailDropArmed ? this.wholeTurn() : null;
    const sessionId = this.sessionId;
    const journal = this.journal;
    const retireReduced = this.reducedJournalRetirement;
    const offerTemporary = () => {
      if (offerDownload && complete?.length && journal && this.sessionId === sessionId) {
        publishTemporaryReview(journal.key, () => encodeWavFromPcm16(complete, TARGET_SAMPLE_RATE));
      }
    };
    if (retireReduced || journal) {
      this.writes = Promise.allSettled([this.writes, this.journalAcks])
        .then(async () => {
          if (retireReduced) await retireReduced();
          else await journal?.retire(complete);
        })
        .then(() => {
          if (offerDownload && (retireReduced || !journal?.retirementForCurrentKey())) offerTemporary();
          if (reason === "review" && (retireReduced || journal?.retirementForCurrentKey())) {
            updateReviewKey(journal?.key ?? TurnJournal.key(sessionId, 0n), true);
          }
        })
        .catch(() => {
          offerTemporary();
          if (readStreamDiagnosticTelemetry()?.latest.sessionId === sessionId) {
            this.status("journal_retirement_failed", "Could not confirm local audio retention or expiry.");
          }
        });
    }
    if (loadUnfinishedSession()?.sessionId === sessionId) forgetUnfinishedSession();
    return this.writes;
  }

  /** Stop acquiring or sending PCM and persist the accepted tail for local download. */
  async retainForDeparture(): Promise<boolean> {
    if (this.inputInterrupted || this.terminalFailure || !this.journal) return false;
    const generation = this.captureGeneration;
    const sessionId = this.sessionId;
    const journal = this.journal;
    this.interruptInput("manual-stop");
    await Promise.allSettled([this.writes, this.journalAcks]);
    if (generation !== this.captureGeneration || this.terminalFailure || !journal ||
        journal !== this.journal || !journal.retirementForCurrentKey() ||
        this.sample === 0n || journal.nextSample !== this.sample) return false;
    // Compaction may already have dropped the entire acknowledged prefix.
    // A retained tail is useful, but cannot confirm a saved recording.
    const saved = await journal.retire(journal.hasWholeTurn ? null : this.wholeTurn());
    if (generation !== this.captureGeneration) return false;
    if (loadUnfinishedSession()?.sessionId === sessionId) forgetUnfinishedSession();
    this.diagnostic.terminal("cancelled", saved ? "saved_for_departure" : "incomplete_coverage");
    this.publishDiagnostic();
    return saved;
  }

  private interruptInput(reason: MicReleaseReason): void {
    this.quietRetry?.clear();
    this.inputInterrupted = true;
    this.micAcquisition?.abort();
    const connection = this.connection;
    this.connection = null;
    this.connectionReady = false;
    connection?.close();
    // Keep the complete accepted interval local after input is interrupted.
    this.sealCapture();
    this.releaseOwnStream(reason);
    this.clearTurnTimers();
    this.pending = [];
    const retained = this.wholeTurn();
    const stoppedAt = Date.now();
    this.lastTurn = retained
      ? { blob: encodeWavFromPcm16(retained, TARGET_SAMPLE_RATE), mimeType: "audio/wav", durationMs: stoppedAt - this.allStartedAt, capturedAt: stoppedAt }
      : null;
  }

  dispose({ cancel = false }: { cancel?: boolean } = {}): void {
    // Explicit cancellation retires the identity synchronously. A plain
    // teardown still supports automatic resume after an unexpected reload.
    if (cancel && this.journal && !this.inputInterrupted) {
      const generation = this.captureGeneration;
      this.interruptInput("manual-stop");
      const retired = this.retireLocalTurn("interruption");
      this.diagnostic.terminal("cancelled", "cancelled");
      this.publishDiagnostic();
      void retired.then(() => {
        if (generation === this.captureGeneration) this.dispose();
      });
      return;
    }
    this.quietRetry?.clear();
    this.stop();
    if ((this.speakerRejected || this.withheldSegment) && !this.finalReceived && !this.terminalFailure && !this.inputInterrupted) {
      this.retireLocalTurn("review");
    }
    // An admitted turn that captured nothing has no recovery work. Leaving
    // its identity behind can wedge the next start in browsers without IDB.
    if (this.journalReady && this.sample === 0n && loadUnfinishedSession()?.sessionId === this.sessionId) {
      forgetUnfinishedSession();
    }
    this.captureGeneration += 1;
    this.clearTurnTimers();
    this.unbindTracks();
    this.connection?.close();
    this.connection = null;
    this.endedConnection = null;
    this.connectionReady = false;
    if (this.batchTimer) clearTimeout(this.batchTimer);
    this.batchTimer = null;
	this.journal = null; this.pending = []; this.retainedPcm.clear(); this.lastTurn = null;
  }
}
