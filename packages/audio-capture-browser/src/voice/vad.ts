// DOC: docs/internal/SEAMS.md#voice-input-provider-seam
//
// Voice Activity Detection (VAD) — pure functions with no external dependencies.
// All state is passed explicitly via VadRefs, making the state machine fully testable.

export type VadState = "idle" | "calibrating" | "waitingForSpeech" | "speechDetected" | "watchingSilence";

/** Action returned by vadTick. "segment-boundary" fires when silence exceeds
 *  segmentSilenceMs but hasn't yet reached the full stop threshold. */
export type VadAction = "stop" | "no-speech" | "segment-boundary";

export const VAD_CALIBRATION_MS = 500;
/**
 * Fallback silence timeout (ms). Used only before the workspace store has been
 * hydrated from audio-tools' stt_stream_config (`vad_silence_ms`) — the initial
 * paint, or while audio-tools is briefly unreachable. At runtime the hydrated
 * `vadSilenceTimeoutMs` always wins — see useHydrateVoiceConfig in the host.
 *
 * MUST equal audio-tools `internal/stt.DefaultVADSilenceMs` (1200) so this
 * fallback fires at the same instant the server cuts the segment — otherwise
 * the mic-button ring/state disagrees with the server ("button off but still
 * transcribing"). The audio server is the single source of truth; this is the
 * only client-side copy and is parity-checked in vad.test.ts and the Go
 * TestVADSilenceDefaultsSingleSource.
 */
export const VAD_FALLBACK_SILENCE_TIMEOUT_MS = 1200;
/**
 * Fallback segment-boundary silence (ms) for persistent mode. Same role and
 * same source of truth as VAD_FALLBACK_SILENCE_TIMEOUT_MS: the client collapses
 * both auto-stop and segment silence onto the one server lever
 * (`vad_silence_ms`), so this fallback matches it too.
 */
export const VAD_FALLBACK_SEGMENT_SILENCE_MS = 1200;
export const VAD_NO_SPEECH_TIMEOUT_MS = 15_000;
export const VAD_MIN_SILENCE_THRESHOLD = 0.02;
export const VAD_MIN_SPEECH_THRESHOLD = 0.02;
export const VAD_PASSIVE_MIN_SPEECH_THRESHOLD = 0.06;
export const VAD_SLIDING_WINDOW_SIZE = 30;     // ~2s at 15Hz
export const VAD_NOISE_FLOOR_DECAY_RATE = 0.5; // max floor decrease per second

// ── Noise Floor Cache ──
// DOC: docs/internal/VOICE-LATENCY.md#persistent-noise-floor-cache
//
// Persisting the noise floor across sessions lets subsequent recordings skip
// the 500ms calibration phase entirely. The sliding window adaptation still
// runs and will correct the thresholds if the environment has changed.

/** Maximum age of a cached noise floor before it is considered stale. */
export const VAD_FLOOR_CACHE_MAX_AGE_MS = 86_400_000; // 24 hours
export const VAD_FLOOR_CACHE_VERSION = 1 as const;

/** If the live noise floor diverges from the cached floor by more than this
 *  factor within the first 500ms, reset thresholds from live data. */
export const VAD_FLOOR_DRIFT_FACTOR = 3;
const VAD_DRIFT_MIN_SAMPLES = 4;

const NOISE_FLOOR_CACHE_KEY = "wc-noise-floor-cache";

/** Serializable snapshot of the VAD noise floor for localStorage persistence. */
export interface CachedNoiseFloor {
  version: typeof VAD_FLOOR_CACHE_VERSION;
  noiseFloor: number;
  timestamp: number;
}

export interface VadRefs {
  state: VadState;
  recordingStart: number;
  silenceStart: number;
  noiseFloor: number;
  noiseFloorSamples: number[];
  speechThreshold: number;
  silenceThreshold: number;
  slidingWindow: number[];
  slidingWindowIdx: number;
  lastFloorUpdateTime: number;
  /** When set, enables segment-boundary detection. Silence ≥ this threshold
   *  emits "segment-boundary" before the full stop timeout fires. */
  segmentSilenceMs: number;
  /** Whether segment-boundary was already emitted for the current silence gap.
   *  Reset when speech resumes. */
  segmentBoundaryEmitted: boolean;
  /** When true, disables the no-speech timeout (passive mode waits indefinitely). */
  passiveMode: boolean;
  /** When set, the VAD was initialized from a cached floor. The drift guard
   *  in vadTick compares live noise floor against this value during the first
   *  VAD_CALIBRATION_MS to detect environment changes. Cleared after check. */
  cachedFloorBaseline: number;
}

export function createVadRefs(): VadRefs {
  return {
    state: "idle",
    recordingStart: 0,
    silenceStart: 0,
    noiseFloor: 0,
    noiseFloorSamples: [],
    speechThreshold: VAD_MIN_SPEECH_THRESHOLD,
    silenceThreshold: VAD_MIN_SILENCE_THRESHOLD,
    slidingWindow: [],
    slidingWindowIdx: 0,
    lastFloorUpdateTime: 0,
    segmentSilenceMs: 0,
    segmentBoundaryEmitted: false,
    passiveMode: false,
    cachedFloorBaseline: 0,
  };
}

/** Create VAD refs configured for passive wake word listening.
 *  Disables no-speech timeout and uses shorter segment silence for quick detection. */
export const VAD_PASSIVE_SEGMENT_SILENCE_MS = 800;

export function createPassiveVadRefs(): VadRefs {
  const vad: VadRefs = {
    ...createVadRefs(),
    segmentSilenceMs: VAD_PASSIVE_SEGMENT_SILENCE_MS,
    passiveMode: true,
  };
  applyNoiseFloor(vad, vad.noiseFloor);
  return vad;
}

function applyNoiseFloor(vad: VadRefs, noiseFloor: number): void {
  vad.noiseFloor = noiseFloor;
  vad.silenceThreshold = Math.max(VAD_MIN_SILENCE_THRESHOLD, noiseFloor * 1.5);
  const minimumSpeechThreshold = vad.passiveMode
    ? VAD_PASSIVE_MIN_SPEECH_THRESHOLD
    : VAD_MIN_SPEECH_THRESHOLD;
  vad.speechThreshold = Math.max(minimumSpeechThreshold, noiseFloor * 3);
}

// ── Noise Floor Cache Helpers ──
// DOC: docs/internal/VOICE-LATENCY.md#persistent-noise-floor-cache

/** Load a previously saved noise floor from localStorage. Returns null if
 *  no cache exists, or the cache is malformed. Does NOT check age — callers
 *  should compare `cached.timestamp` against `VAD_FLOOR_CACHE_MAX_AGE_MS`. */
export function loadNoiseFloorCache(): CachedNoiseFloor | null {
  try {
    const raw = localStorage.getItem(NOISE_FLOOR_CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<CachedNoiseFloor>;
    if (
      parsed.version !== VAD_FLOOR_CACHE_VERSION ||
      typeof parsed.noiseFloor !== "number" || !Number.isFinite(parsed.noiseFloor) || parsed.noiseFloor < 0 ||
      typeof parsed.timestamp !== "number" || !Number.isFinite(parsed.timestamp) || parsed.timestamp <= 0
    ) {
      return null;
    }
    return { version: parsed.version, noiseFloor: parsed.noiseFloor, timestamp: parsed.timestamp };
  } catch {
    return null;
  }
}

/** Persist the current noise floor to localStorage for use in future sessions. */
export function saveNoiseFloorCache(floor: CachedNoiseFloor): void {
  try {
    localStorage.setItem(NOISE_FLOOR_CACHE_KEY, JSON.stringify(floor));
  } catch {
    // localStorage full or unavailable — silently skip.
  }
}

/** Extract the current thresholds from a VadRefs instance for persistence. */
export function extractCacheableFloor(vad: VadRefs): CachedNoiseFloor {
  return {
    version: VAD_FLOOR_CACHE_VERSION,
    noiseFloor: vad.noiseFloor,
    timestamp: Date.now(),
  };
}

/**
 * Create VAD refs pre-seeded with cached thresholds, skipping the 500ms
 * calibration phase. The VAD starts directly in "waitingForSpeech" state.
 *
 * The sliding window noise floor adaptation still runs, so if the environment
 * has changed since the cache was written, thresholds will self-correct within
 * a few seconds.
 *
 * A drift guard is built into vadTick: if the live noise floor diverges from
 * the cached floor by more than VAD_FLOOR_DRIFT_FACTOR within the first
 * VAD_CALIBRATION_MS, thresholds are reset from live data immediately.
 *
 * DOC: docs/internal/VOICE-LATENCY.md#persistent-noise-floor-cache
 */
export function createVadRefsFromCache(cached: CachedNoiseFloor): VadRefs {
  const vad: VadRefs = {
    ...createVadRefs(),
    state: "waitingForSpeech",
    // The cached raw floor is the single source for both thresholds and the
    // drift baseline; threshold policy can change without cache drift.
    cachedFloorBaseline: cached.noiseFloor,
  };
  applyNoiseFloor(vad, cached.noiseFloor);
  return vad;
}

/**
 * Compute an updated noise floor from a sliding window of RMS samples.
 * Uses the 25th percentile to ignore speech spikes. Rising noise is adopted
 * immediately; falling noise decays at most `decayRate` per second (hysteresis).
 */
export function computeSlidingNoiseFloor(
  samples: number[],
  currentFloor: number,
  elapsedSec: number,
  decayRate: number,
): number {
  if (samples.length === 0) return currentFloor;
  const percentile = estimateNoiseFloor(samples);

  if (percentile >= currentFloor) {
    // Noise rose -- adopt immediately
    return percentile;
  }
  // Noise fell -- decay gradually
  const maxDrop = decayRate * elapsedSec;
  return Math.max(percentile, currentFloor - maxDrop);
}

function estimateNoiseFloor(samples: number[]): number {
  const sorted = [...samples].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length * 0.25)] ?? 0;
}

/**
 * Run one VAD tick. Returns a VadAction if an event occurred, or null to continue.
 *
 * - `"stop"`: silence exceeded the full stop timeout — recording should end.
 * - `"segment-boundary"`: silence exceeded `segmentSilenceMs` — a segment
 *   boundary was detected (only when `vad.segmentSilenceMs > 0`).
 * - `"no-speech"`: no speech detected within the no-speech timeout.
 *
 * Pure function -- all inputs are explicit parameters with no external dependencies.
 */
export function vadTick(vad: VadRefs, rms: number, now: number, silenceTimeoutMs: number = VAD_FALLBACK_SILENCE_TIMEOUT_MS): VadAction | null {
  if (vad.state === "idle") return null;

  if (vad.state === "calibrating") {
    vad.noiseFloorSamples.push(rms);
    if (now - vad.recordingStart >= VAD_CALIBRATION_MS) {
      // The 25th percentile rejects brief speech onsets during startup.
      const noiseFloor = computeSlidingNoiseFloor(vad.noiseFloorSamples, 0, 0, VAD_NOISE_FLOOR_DECAY_RATE);
      applyNoiseFloor(vad, noiseFloor);
      vad.state = "waitingForSpeech";
    }
    return null;
  }

  // --- Sliding window noise floor update ---
  // During ordinary speech, high RMS values must not inflate the noise floor.
  // A cached floor is the exception during its short startup warmup: retain a
  // few samples even if the old threshold tentatively classified them as
  // speech, so a changed environment can invalidate that classification.
  const cachedFloorWarmup =
    vad.cachedFloorBaseline > 0 && now - vad.recordingStart <= VAD_CALIBRATION_MS;
  if (vad.state !== "speechDetected" || cachedFloorWarmup) {
    if (vad.slidingWindow.length < VAD_SLIDING_WINDOW_SIZE) {
      vad.slidingWindow.push(rms);
    } else {
      vad.slidingWindow[vad.slidingWindowIdx % VAD_SLIDING_WINDOW_SIZE] = rms;
    }
    vad.slidingWindowIdx++;
  }

  // Normal adaptation waits for a full ~2s window. A cached floor needs a
  // smaller warmup estimate so its documented startup drift guard can run.
  // Four samples tolerate a single transient spike within the 500ms window.
  if (
    vad.cachedFloorBaseline > 0 &&
    now - vad.recordingStart <= VAD_CALIBRATION_MS &&
    vad.slidingWindow.length >= VAD_DRIFT_MIN_SAMPLES
  ) {
    const liveFloor = estimateNoiseFloor(vad.slidingWindow);
    const ratio = liveFloor / vad.cachedFloorBaseline;
    if (ratio > VAD_FLOOR_DRIFT_FACTOR || ratio < 1 / VAD_FLOOR_DRIFT_FACTOR) {
      applyNoiseFloor(vad, liveFloor);
      vad.cachedFloorBaseline = 0;
      vad.state = "waitingForSpeech";
    }
  }

  // Recompute noise floor when buffer is full
  if (vad.slidingWindow.length >= VAD_SLIDING_WINDOW_SIZE) {
    const elapsed = vad.lastFloorUpdateTime > 0
      ? (now - vad.lastFloorUpdateTime) / 1000
      : 0;
    const newFloor = computeSlidingNoiseFloor(
      vad.slidingWindow,
      vad.noiseFloor,
      elapsed,
      VAD_NOISE_FLOOR_DECAY_RATE,
    );
    applyNoiseFloor(vad, newFloor);
    vad.lastFloorUpdateTime = now;

    // Clear the drift guard after the calibration window regardless
    if (vad.cachedFloorBaseline > 0 && now - vad.recordingStart > VAD_CALIBRATION_MS) {
      vad.cachedFloorBaseline = 0;
    }
  }

  if (vad.state === "waitingForSpeech") {
    if (rms > vad.speechThreshold) {
      vad.state = "speechDetected";
      return null;
    }
    if (!vad.passiveMode && now - vad.recordingStart > VAD_NO_SPEECH_TIMEOUT_MS) {
      return "no-speech";
    }
    return null;
  }

  if (vad.state === "speechDetected") {
    if (rms < vad.silenceThreshold) {
      vad.state = "watchingSilence";
      vad.silenceStart = now;
      vad.segmentBoundaryEmitted = false;
    }
    return null;
  }

  // vad.state === "watchingSilence" (only remaining branch in the state machine)
  {
    if (rms > vad.speechThreshold) {
      vad.state = "speechDetected";
      return null;
    }
    const elapsed = now - vad.silenceStart;
    // Segment boundary fires once per silence gap, before the full stop timeout
    if (vad.segmentSilenceMs > 0 && !vad.segmentBoundaryEmitted && elapsed >= vad.segmentSilenceMs) {
      vad.segmentBoundaryEmitted = true;
      return "segment-boundary";
    }
    if (elapsed >= silenceTimeoutMs) {
      return "stop";
    }
    return null;
  }

  return null;
}
