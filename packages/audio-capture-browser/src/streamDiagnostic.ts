const STREAM_PROTOCOL_VERSION = 2;
import type { DurabilityLevel } from "./turnJournal";
import { TARGET_SAMPLE_RATE } from "./pcm";

/**
 * Metadata-only record of one browser dictation turn.
 *
 * This deliberately has no transcript, audio bytes, URLs, or server error
 * message fields. It can therefore be rendered or exported as a user-facing
 * support bundle without turning recovery diagnostics into an audio store.
 */
export interface StreamTurnDiagnostic {
  schemaVersion: 1;
  sessionId: string;
  generation: number;
  protocolVersion: number;
  durability: DurabilityLevel;
  state: "preparing" | "recording" | "reconnecting" | "recovering" | "completed" | "failed" | "cancelled";
  capturedSequence: number;
  capturedSamples: number;
  /** Sample rate reported by the browser capture graph for this turn. */
  captureSampleRate?: number;
  /** Number of accepted capture callbacks with a valid processing-cost sample. */
  captureCallbackCount: number;
  /** Worst callback processing time divided by that callback's source-audio duration. */
  captureCallbackMaxCostRatio: number | null;
  /** Bounded history of the most recent input streams; never includes device IDs or labels. */
  captureSources: CaptureSourceDiagnostic[];
  /** Total input streams observed; exceeds captureSources.length when older entries were evicted. */
  captureSourceCount: number;
  /** Number of canonical PCM samples summarized below. */
  captureLevelSampleCount: number;
  /** Peak and RMS PCM amplitude, normalized to [0, 1]. */
  capturePeakLevel: number;
  captureRmsLevel: number;
  /** Fraction of samples at or below the existing signal-detection threshold (256/32768). */
  captureSilentSampleRatio: number;
  /** Fraction of samples at or above the near-full-scale clipping threshold (32700/32768). */
  captureClippedSampleRatio: number;
  /** Canonical stream rate used by captured/committed sample positions. */
  streamSampleRateHz: number;
  /** True once a captured frame contains non-trivial PCM amplitude. */
  signalObserved?: boolean;
  /** Metadata-only monotonic milestones used to decompose startup latency. */
  /** Timestamp when the consumer accepted the user's start action. */
  startRequestedAtMs?: number | null;
  /** First point capture graph and streaming session were both ready. */
  captureReadyAtMs?: number | null;
  /** startRequestedAtMs to captureReadyAtMs, when both were observed. */
  startToCaptureReadyMs?: number | null;
  captureStartedAtMs?: number | null;
  /** User/automatic stop action marker, before any capture settle delay. */
  stopRequestedAtMs?: number | null;
  /** Completion time of a real streaming final received after stop. */
  finalTailAtMs?: number | null;
  /** stopRequestedAtMs to finalTailAtMs; null means no qualifying final. */
  stopToFinalTailMs?: number | null;
  firstCaptureAtMs?: number | null;
  lastCaptureAtMs?: number | null;
  firstSignalAtMs?: number | null;
  /** Exact canonical sample cursor where the first above-threshold signal began. */
  firstSignalSample?: number | null;
  firstSentAtMs?: number | null;
  firstPartialAtMs?: number | null;
  /** Captured sample cursor when the first transcript revision became visible. */
  firstPartialCapturedSamples?: number | null;
  /** Post-onset audio duration already captured when the first partial became visible. */
  firstPartialAvailableAudioMs?: number | null;
  /** Wall latency minus available post-onset audio span; estimates lag beyond audio accumulation. */
  firstPartialExcessLatencyMs?: number | null;
  sentSequence: number;
  processedSequence: number;
  processedEndSample: number | null;
  /** Highest end-sample position covered by committed text, when provided. */
  committedSamples: number | null;
  retainedBytes: number;
  /** Audio backlog from captured to committed coverage, in milliseconds. */
  firstPartialLatencyMs: number | null;
  /** Gaps between transcript revisions after React committed them to the DOM. */
  visibleUpdateGapsMs: number[];
  visibleRevisionCount: number;
  committedTextLagMs: number | null;
  providerId?: string;
  modelId?: string;
  providerTier?: string;
  doneSent: boolean;
  terminalReason?: string;
  /** A covered turn ended before recognition because VAD detected no speech. */
  noSpeechDetected?: boolean;
  statusCodes: string[];
  errorCodes: string[];
  events: StreamDiagnosticEvent[];
}

export interface CaptureSourceDiagnostic {
  sourceIndex: number;
  requested?: {
    echoCancellation?: true;
    noiseSuppression?: true;
    autoGainControl?: true;
  };
  reported: {
    sampleRateHz?: number;
    channelCount?: number;
    echoCancellation?: boolean;
    noiseSuppression?: boolean;
    autoGainControl?: boolean;
  };
}

export interface StreamDiagnosticEvent {
  atMs: number;
  kind: "state" | "status" | "error" | "terminal";
  code: string;
}

/**
 * Metadata-only telemetry channel for automated product-path qualification.
 * The browser exposes only the latest bounded diagnostic snapshot; it never
 * exposes transcript text, audio bytes, URLs, or backend error payloads.
 *
 * BAS and other browser-owned harnesses read the global channel while a run is
 * active. Normal product code may subscribe without changing user-visible
 * state. Keeping this channel beside the diagnostic recorder makes the
 * machine-readable path available without making the recovery banner a test
 * control.
 */
export interface StreamDiagnosticTelemetry {
  schemaVersion: 1;
  updatedAtMs: number;
  latest: StreamTurnDiagnostic;
}

export const STREAM_DIAGNOSTIC_GLOBAL = "__VROOLI_AUDIO_STREAM_DIAGNOSTIC__" as const;

// Latency milestones are local durations/offsets. Keep them on the monotonic
// performance clock so NTP or manual wall-clock changes cannot skew latency.
export function monotonicNowMs(): number {
  return typeof globalThis.performance?.now === "function" ? globalThis.performance.now() : Date.now();
}

let latestTelemetry: StreamDiagnosticTelemetry | null = null;
const telemetrySubscribers = new Set<(telemetry: StreamDiagnosticTelemetry) => void>();

export function publishStreamDiagnostic(diagnostic: StreamTurnDiagnostic): void {
  const telemetry: StreamDiagnosticTelemetry = {
    schemaVersion: 1,
    // This is an export/update timestamp, so keep its epoch semantics separate
    // from the monotonic clock used for within-turn latency measurements.
    updatedAtMs: Date.now(),
    latest: {
      ...diagnostic,
      captureSources: diagnostic.captureSources.map((source) => ({
        ...source,
        ...(source.requested ? { requested: { ...source.requested } } : {}),
        reported: { ...source.reported },
      })),
      visibleUpdateGapsMs: [...diagnostic.visibleUpdateGapsMs],
      statusCodes: [...diagnostic.statusCodes],
      errorCodes: [...diagnostic.errorCodes],
      events: diagnostic.events.map((event) => ({ ...event })),
    },
  };
  latestTelemetry = telemetry;

  // The global is intentionally a plain metadata snapshot so browser
  // automation can collect it through page.evaluate without a test-only
  // bundle or a product-side network endpoint.
  if (typeof globalThis === "object") {
    (globalThis as typeof globalThis & { [STREAM_DIAGNOSTIC_GLOBAL]?: StreamDiagnosticTelemetry })[
      STREAM_DIAGNOSTIC_GLOBAL
    ] = telemetry;
  }
  for (const subscriber of telemetrySubscribers) subscriber(telemetry);
}

export function readStreamDiagnosticTelemetry(): StreamDiagnosticTelemetry | null {
  return latestTelemetry ? {
    ...latestTelemetry,
    latest: {
      ...latestTelemetry.latest,
      captureSources: latestTelemetry.latest.captureSources.map((source) => ({
        ...source,
        ...(source.requested ? { requested: { ...source.requested } } : {}),
        reported: { ...source.reported },
      })),
      visibleUpdateGapsMs: [...latestTelemetry.latest.visibleUpdateGapsMs],
      statusCodes: [...latestTelemetry.latest.statusCodes],
      errorCodes: [...latestTelemetry.latest.errorCodes],
      events: latestTelemetry.latest.events.map((event) => ({ ...event })),
    },
  } : null;
}

export function subscribeStreamDiagnosticTelemetry(
  subscriber: (telemetry: StreamDiagnosticTelemetry) => void,
): () => void {
  telemetrySubscribers.add(subscriber);
  return () => telemetrySubscribers.delete(subscriber);
}

/** Test-only reset so one browser test cannot credit another run. */
export function _resetStreamDiagnosticTelemetryForTesting(): void {
  latestTelemetry = null;
  if (typeof globalThis === "object") {
    delete (globalThis as typeof globalThis & { [STREAM_DIAGNOSTIC_GLOBAL]?: StreamDiagnosticTelemetry })[
      STREAM_DIAGNOSTIC_GLOBAL
    ];
  }
  telemetrySubscribers.clear();
}

const MAX_EVENTS = 32;
const MAX_CODES = 12;
const MAX_CAPTURE_SOURCES = 4;
const SILENCE_THRESHOLD = 256;
const CLIPPING_THRESHOLD = 32_700;

/** A bounded in-memory recorder; persistence remains the host's policy. */
export class StreamDiagnosticRecorder {
  private snapshot: StreamTurnDiagnostic;
  private firstCaptureAtMs: number | null = null;
  private firstSignalAtMs: number | null = null;
  private committedSample: number | null = null;
  private lastVisibleRevisionAtMs: number | null = null;
  private levelSampleCount = 0;
  private levelSquaredSum = 0;
  private levelPeak = 0;
  private silentSampleCount = 0;
  private clippedSampleCount = 0;
  private readonly now: () => number;

  constructor(sessionId = "", generation = 0, durability: DurabilityLevel = "reduced", now = monotonicNowMs) {
    this.now = now;
    this.snapshot = {
      schemaVersion: 1,
      sessionId,
      generation,
      protocolVersion: STREAM_PROTOCOL_VERSION,
      durability,
      state: "preparing",
      capturedSequence: -1,
      capturedSamples: 0,
      captureSampleRate: undefined,
      captureCallbackCount: 0,
      captureCallbackMaxCostRatio: null,
      captureSources: [],
      captureSourceCount: 0,
      captureLevelSampleCount: 0,
      capturePeakLevel: 0,
      captureRmsLevel: 0,
      captureSilentSampleRatio: 0,
      captureClippedSampleRatio: 0,
      streamSampleRateHz: TARGET_SAMPLE_RATE,
      signalObserved: false,
      startRequestedAtMs: null,
      captureReadyAtMs: null,
      startToCaptureReadyMs: null,
      captureStartedAtMs: null,
      stopRequestedAtMs: null,
      finalTailAtMs: null,
      stopToFinalTailMs: null,
      firstCaptureAtMs: null,
      lastCaptureAtMs: null,
      firstSignalAtMs: null,
      firstSignalSample: null,
      firstSentAtMs: null,
      firstPartialAtMs: null,
      firstPartialCapturedSamples: null,
      firstPartialAvailableAudioMs: null,
      firstPartialExcessLatencyMs: null,
      sentSequence: -1,
      processedSequence: -1,
      processedEndSample: null,
      committedSamples: null,
      retainedBytes: 0,
      firstPartialLatencyMs: null,
      visibleUpdateGapsMs: [],
      visibleRevisionCount: 0,
      committedTextLagMs: null,
      doneSent: false,
      statusCodes: [],
      errorCodes: [],
      events: [],
    };
  }

  reset(sessionId: string, generation: number, durability: DurabilityLevel): void {
    const fresh = new StreamDiagnosticRecorder(sessionId, generation, durability, this.now);
    this.snapshot = fresh.read();
    this.firstCaptureAtMs = null;
    this.firstSignalAtMs = null;
    this.committedSample = null;
    this.lastVisibleRevisionAtMs = null;
    this.levelSampleCount = 0;
    this.levelSquaredSum = 0;
    this.levelPeak = 0;
    this.silentSampleCount = 0;
    this.clippedSampleCount = 0;
  }

  state(state: StreamTurnDiagnostic["state"], code: string = state): void {
    this.snapshot.state = state;
    this.event("state", code);
  }

  captured(sequence: bigint): void {
    this.snapshot.capturedSequence = Number(sequence);
  }

  capturedSamples(samples: bigint): void {
    this.snapshot.capturedSamples = Number(samples);
    this.updateCommittedBacklog();
  }

  captureRate(rate: number): void {
    if (Number.isFinite(rate) && rate > 0) this.snapshot.captureSampleRate = rate;
  }

  captureSource(settings: unknown, speechProcessingRequested = true): void {
    const value = settings && typeof settings === "object" ? settings as Record<string, unknown> : {};
    const reported: CaptureSourceDiagnostic["reported"] = {};
    for (const key of ["sampleRate", "channelCount"] as const) {
      const setting = value[key];
      if (typeof setting === "number" && Number.isFinite(setting) && setting > 0) {
        reported[key === "sampleRate" ? "sampleRateHz" : "channelCount"] = setting;
      }
    }
    for (const key of ["echoCancellation", "noiseSuppression", "autoGainControl"] as const) {
      const setting = value[key];
      if (typeof setting === "boolean") reported[key] = setting;
    }
    const source: CaptureSourceDiagnostic = {
      sourceIndex: this.snapshot.captureSourceCount,
      reported,
      ...(speechProcessingRequested ? {
        requested: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      } : {}),
    };
    this.snapshot.captureSourceCount += 1;
    this.snapshot.captureSources.push(source);
    if (this.snapshot.captureSources.length > MAX_CAPTURE_SOURCES) this.snapshot.captureSources.shift();
  }

  /** Summarize canonical PCM without retaining or exporting any audio samples. */
  capturePcm(samples: Int16Array, startSample: bigint, capturedAtMs: number): void {
    if (samples.length === 0) return;
    let firstSignalIndex = -1;
    for (let index = 0; index < samples.length; index += 1) {
      const value = samples[index] ?? 0;
      const amplitude = Math.abs(value);
      this.levelPeak = Math.max(this.levelPeak, amplitude);
      this.levelSquaredSum += value * value;
      if (amplitude <= SILENCE_THRESHOLD) this.silentSampleCount += 1;
      if (amplitude >= CLIPPING_THRESHOLD) this.clippedSampleCount += 1;
      if (firstSignalIndex < 0 && amplitude > SILENCE_THRESHOLD) firstSignalIndex = index;
    }
    this.levelSampleCount += samples.length;
    this.snapshot.captureLevelSampleCount = this.levelSampleCount;
    this.snapshot.capturePeakLevel = this.levelPeak / 32_768;
    this.snapshot.captureRmsLevel = Math.sqrt(this.levelSquaredSum / this.levelSampleCount) / 32_768;
    this.snapshot.captureSilentSampleRatio = this.silentSampleCount / this.levelSampleCount;
    this.snapshot.captureClippedSampleRatio = this.clippedSampleCount / this.levelSampleCount;
    if (firstSignalIndex >= 0) {
      const samplesFromSignalToCallbackEnd = samples.length - firstSignalIndex - 1;
      this.signalObserved(samplesFromSignalToCallbackEnd * 1_000 / this.snapshot.streamSampleRateHz, startSample + BigInt(firstSignalIndex), capturedAtMs);
    }
    this.captureObserved(capturedAtMs);
  }

  startRequested(atMs = this.now()): void {
    if (Number.isFinite(atMs) && atMs >= 0 && this.snapshot.startRequestedAtMs == null) {
      this.snapshot.startRequestedAtMs = atMs;
      this.event("state", "start_requested");
    }
  }

  captureReady(): void {
    if (this.snapshot.captureReadyAtMs != null) return;
    const now = this.now();
    this.snapshot.captureReadyAtMs = now;
    const requestedAt = this.snapshot.startRequestedAtMs;
    if (requestedAt != null) this.snapshot.startToCaptureReadyMs = Math.max(0, now - requestedAt);
    this.event("state", "capture_ready");
  }

  captureCallbackCost(processingMs: number, audioDurationMs: number): void {
    if (!Number.isFinite(processingMs) || processingMs < 0 || !Number.isFinite(audioDurationMs) || audioDurationMs <= 0) return;
    const ratio = processingMs / audioDurationMs;
    this.snapshot.captureCallbackCount += 1;
    this.snapshot.captureCallbackMaxCostRatio = Math.max(this.snapshot.captureCallbackMaxCostRatio ?? 0, ratio);
  }

  signalObserved(samplesFromSignalToCallbackEnd = 0, signalSample?: bigint, capturedAtMs = this.now()): void {
    this.snapshot.signalObserved = true;
    if (this.firstSignalAtMs === null) {
      // Capture callbacks deliver a block after its samples were recorded.
      // Backdate the first threshold-crossing sample within that block so
      // leading silence in the same callback does not disappear from latency.
      const sampleOffsetMs = Number.isFinite(samplesFromSignalToCallbackEnd)
        ? Math.max(0, samplesFromSignalToCallbackEnd)
        : 0;
      this.firstSignalAtMs = capturedAtMs - sampleOffsetMs;
      this.snapshot.firstSignalAtMs = this.firstSignalAtMs;
      if (signalSample !== undefined && signalSample <= BigInt(Number.MAX_SAFE_INTEGER)) {
        this.snapshot.firstSignalSample = Number(signalSample);
      }
    }
  }

  sent(sequence: bigint): void {
    this.snapshot.sentSequence = Math.max(this.snapshot.sentSequence, Number(sequence));
    if (this.snapshot.firstSentAtMs === null) this.snapshot.firstSentAtMs = this.now();
  }

  processed(sequence: bigint): void {
    this.snapshot.processedSequence = Math.max(this.snapshot.processedSequence, Number(sequence));
  }

  retained(bytes: number): void {
    this.snapshot.retainedBytes = Math.max(0, bytes);
  }

  durability(level: DurabilityLevel): void {
    this.snapshot.durability = level;
  }

  partial(): void {
    if (this.snapshot.firstPartialLatencyMs !== null) return;
    // Interactive latency is speech-to-visible-partial latency. Capture can
    // begin with device warm-up or leading silence, so do not substitute the
    // first PCM callback when the signal threshold was never observed.
    const speechStartedAt = this.firstSignalAtMs;
    const now = this.now();
    this.snapshot.firstPartialLatencyMs = speechStartedAt !== null
      ? Math.max(0, now - speechStartedAt)
      : null;
    this.snapshot.firstPartialAtMs = now;
    const firstSignalSample = this.snapshot.firstSignalSample;
    if (speechStartedAt !== null && typeof firstSignalSample === "number") {
      const capturedSamples = this.snapshot.capturedSamples;
      this.snapshot.firstPartialCapturedSamples = capturedSamples;
      const availableAudioMs = Math.max(0, capturedSamples - firstSignalSample)
        * 1_000 / this.snapshot.streamSampleRateHz;
      this.snapshot.firstPartialAvailableAudioMs = availableAudioMs;
      if (this.snapshot.firstPartialLatencyMs !== null) {
        this.snapshot.firstPartialExcessLatencyMs = this.snapshot.firstPartialLatencyMs - availableAudioMs;
      }
    }
  }

  /** Call only after a non-empty transcript revision has committed visibly. */
  visibleRevisionRendered(): void {
    const now = this.now();
    if (this.lastVisibleRevisionAtMs !== null) {
      const gap = now - this.lastVisibleRevisionAtMs;
      if (Number.isFinite(gap) && gap >= 0) {
        this.snapshot.visibleUpdateGapsMs.push(gap);
        // Keep the export bounded even for very long dictation turns.
        if (this.snapshot.visibleUpdateGapsMs.length > 10_000) this.snapshot.visibleUpdateGapsMs.shift();
      }
    }
    this.lastVisibleRevisionAtMs = now;
    this.snapshot.visibleRevisionCount += 1;
  }

  finalCoverage(endSample: number): void {
    this.snapshot.processedEndSample = endSample;
  }

  committed(endSample?: number): void {
    if (endSample === undefined || !Number.isSafeInteger(endSample) || endSample <= 0) return;
    this.committedSample = Math.max(this.committedSample ?? 0, endSample);
    this.snapshot.committedSamples = this.committedSample;
    this.updateCommittedBacklog();
  }

  providerIdentity(providerId?: string, modelId?: string, providerTier?: string): void {
    if (providerId) this.snapshot.providerId = providerId;
    if (modelId) this.snapshot.modelId = modelId;
    if (providerTier === "local" || providerTier === "byok" || providerTier === "vrooli") {
      this.snapshot.providerTier = providerTier;
    }
  }

  captureStarted(): void {
    this.snapshot.captureStartedAtMs = this.now();
    this.event("state", "capture_started");
  }

  stopRequested(atMs = this.now()): void {
    if (this.snapshot.stopRequestedAtMs != null) return;
    this.snapshot.stopRequestedAtMs = atMs;
    this.event("state", "stop_requested");
  }

  streamingFinalReceived(noSpeechDetected = false): void {
    if (noSpeechDetected) this.snapshot.noSpeechDetected = true;
    const stoppedAtMs = this.snapshot.stopRequestedAtMs;
    if (stoppedAtMs == null || this.snapshot.finalTailAtMs != null) return;
    const now = this.now();
    this.snapshot.finalTailAtMs = now;
    this.snapshot.stopToFinalTailMs = Math.max(0, now - stoppedAtMs);
    this.event("state", "stream_final_tail");
  }

  captureObserved(now = this.now()): void {
    if (this.firstCaptureAtMs === null) {
      this.firstCaptureAtMs = now;
      this.snapshot.firstCaptureAtMs = now;
    }
    this.snapshot.lastCaptureAtMs = now;
    this.event("state", "captured");
  }

  done(): void {
    this.snapshot.doneSent = true;
  }

  status(code: string): void {
    this.remember(this.snapshot.statusCodes, code);
    this.event("status", code);
  }

  error(code: string): void {
    this.remember(this.snapshot.errorCodes, code);
    this.event("error", code);
  }

  terminal(state: Extract<StreamTurnDiagnostic["state"], "completed" | "failed" | "cancelled">, reason: string): void {
    this.snapshot.state = state;
    this.snapshot.terminalReason = reason;
    this.event("terminal", reason);
  }

  read(): StreamTurnDiagnostic {
    return {
      ...this.snapshot,
      captureSources: this.snapshot.captureSources.map((source) => ({
        ...source,
        ...(source.requested ? { requested: { ...source.requested } } : {}),
        reported: { ...source.reported },
      })),
      visibleUpdateGapsMs: [...this.snapshot.visibleUpdateGapsMs],
      statusCodes: [...this.snapshot.statusCodes],
      errorCodes: [...this.snapshot.errorCodes],
      events: this.snapshot.events.map((event) => ({ ...event })),
    };
  }

  /** Stable JSON export with only the allow-listed metadata above. */
  exportJSON(): string {
    return JSON.stringify(this.read(), null, 2);
  }

  private remember(target: string[], code: string): void {
    if (!code || target.includes(code)) return;
    target.push(code);
    if (target.length > MAX_CODES) target.splice(0, target.length - MAX_CODES);
  }

  private event(kind: StreamDiagnosticEvent["kind"], code: string): void {
    if (!code) return;
    this.snapshot.events.push({ atMs: this.now(), kind, code });
    if (this.snapshot.events.length > MAX_EVENTS) {
      this.snapshot.events.splice(0, this.snapshot.events.length - MAX_EVENTS);
    }
  }

  private updateCommittedBacklog(): void {
    if (this.committedSample === null) {
      this.snapshot.committedTextLagMs = null;
      return;
    }
    const uncoveredSamples = Math.max(0, this.snapshot.capturedSamples - this.committedSample);
    this.snapshot.committedTextLagMs = uncoveredSamples * 1_000 / this.snapshot.streamSampleRateHz;
  }
}
