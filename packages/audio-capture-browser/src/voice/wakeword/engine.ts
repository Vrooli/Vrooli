// DOC: docs/internal/SEAMS.md#wake-word-engine-seam
//
// Concrete WakeWordEngine implementation wiring MFCC extraction + DTW matching.
// This is the single point of change for swapping to a neural engine later.

import type { AudioFeatures, EngineCalibration, MatchResult, WakeWordEngine, WakeWordTemplate } from "./types";
import { FRAME_HOP_MS, FRAME_LENGTH_MS, MAX_ENROLLMENT_SAMPLES, MIN_ENROLLMENT_SAMPLES, SIGMA_FLOOR } from "./types";
import { extractMfcc, validSampleRate } from "./mfcc";
import { dtwDistance, halfDifference, uncalibratedScore, type AlignmentEdges } from "./dtw";
import { speechBounds, trimSilence } from "./trim";

/** Variance floor for CMVN — avoids divide-by-zero on a silent/constant coeff. */
const CMVN_STD_FLOOR = 1e-6;
// Enrollment and the microphone test allow up to 5 seconds. Allow container
// padding while bounding MFCC extraction and DTW on externally stored samples.
const MAX_ANALYSIS_SECONDS = 6;
const MAX_ANALYSIS_FRAMES = MAX_ANALYSIS_SECONDS * 1_000 / FRAME_HOP_MS;
const MIN_SIGNAL_PEAK = 1e-4;
const SMOOTH_RADIUS = 2;
// The complete alignment preserves the middle of the phrase. Give each
// edge its own veto so a shared greeting cannot mask a different last word.
const EDGE_FRACTION = 0.4;
const FULL_WEIGHT = 0.85;
const MIN_TEMPO_RATIO = 0.55;
// The search tests multiple possible end points for one candidate.
const PREFIX_TEMPO_RANGE = 0.18;
const PREFIX_MAX_COMPARISONS = 18;
const PREFIX_MIN_SCORE = 0.992;
// One feature frame covers this boundary. Keep it ahead of the selected
// endpoint so the first command consonant survives frame quantization.
const COMMAND_BOUNDARY_MARGIN_MS = FRAME_LENGTH_MS;

interface Phrase {
  frames: number[][];
  start: number[][];
  end: number[][];
  centroid: number[];
  variance: number;
}

// Smooth five adjacent frames. Keep spectral shape and the differences
// between sounds in the word. Per-coefficient variance normalization can
// amplify almost constant bands until they dominate a short utterance.
function smooth(frame: number[], i: number, data: number[][]): number[] {
  return frame.map((_, j) => {
    if (j === 0) return 0; // c0 is gain
    let sum = 0;
    for (let k = -SMOOTH_RADIUS; k <= SMOOTH_RADIUS; k++) {
      sum += (data[i + k] ?? data[k < 0 ? 0 : data.length - 1])![j]!;
    }
    return sum / (2 * SMOOTH_RADIUS + 1);
  });
}

function describe(data: number[][], shared?: number[][]): Phrase {
  const n = data.length;
  const centroid = data[0]!.map(() => 0);
  let variance = 0;
  const frames = data.map((frame, i) => {
    const values = shared && i < n - SMOOTH_RADIUS
      ? (shared[i] ??= smooth(frame, i, data))
      : smooth(frame, i, data);
    for (let j = 1; j < values.length; j++) {
      const value = values[j]!;
      centroid[j] = centroid[j]! + value / n;
      variance += value * value / n;
    }
    return values;
  });
  for (const mean of centroid) variance -= mean * mean;
  const edge = Math.ceil(n * EDGE_FRACTION);
  return { frames, start: frames.slice(0, edge), end: frames.slice(-edge), centroid, variance };
}

function comparable(a: Phrase, b: Phrase): boolean {
  const tempo = a.frames.length / b.frames.length;
  return tempo >= MIN_TEMPO_RATIO && tempo <= 1 / MIN_TEMPO_RATIO && a.centroid.length === b.centroid.length;
}

function alignmentBuffer(frames: number, samples: AudioFeatures[]): Uint8Array {
  const longest = Math.min(MAX_ANALYSIS_FRAMES, Math.max(...samples.map(s => s.data.length)));
  return new Uint8Array(frames * longest);
}

function phraseDistance(a: Phrase, b: Phrase, edges?: AlignmentEdges): number {
  if (!comparable(a, b)) return Infinity;
  // Expected squared distance between two independently sampled frames.
  // Require a closer alignment when the sounds have little variation.
  let contrast = a.variance + b.variance;
  for (let i = 1; i < a.centroid.length; i++) contrast += (a.centroid[i]! - b.centroid[i]!) ** 2;
  // With a provisional endpoint, a fixed fraction can cut through a
  // different syllable on each side. Score both edges on the winning
  // alignment when multiple enrollment takes corroborate the match.
  // Keep independent edge tests at known boundaries or for single takes.
  const distance = edges
    ? dtwDistance(a.frames, b.frames, undefined, undefined, edges)
    : Math.max(
        dtwDistance(a.frames, b.frames) * FULL_WEIGHT,
        dtwDistance(a.start, b.start),
        dtwDistance(a.end, b.end),
      );
  // Stationary hum can repeat extremely closely. Penalize matches
  // whose individual takes exhibit little spectral movement.
  const movement = Math.min(a.variance, b.variance);
  const shape = Math.max(0.01, Math.min(1, movement / 12));
  return distance / (Math.pow(Math.max(0.1, contrast / 36), 1 / 8) * Math.sqrt(shape));
}

function typicalDuration(samples: AudioFeatures[]): number {
  const durations = samples.map(sample => sample.durationSec)
    .filter(duration => Number.isFinite(duration) && duration > 0)
    .sort((a, b) => a - b);
  return durations[Math.floor(durations.length / 2)] ?? 0;
}

// A single accidental near neighbor is weak evidence. Combine the nearest
// and median enrollment distances, bounding the effect of inconsistent
// enrollment. Distances are in smoothed cepstral units.
function enrollmentScore(distances: number[], durationSec: number, calibration?: EngineCalibration | null): number {
  distances.sort((a, b) => a - b);
  const best = distances[0];
  if (best == null || !Number.isFinite(best)) return 0;
  let distance = best;
  if (calibration && distances.length >= MIN_ENROLLMENT_SAMPLES && best > 0) {
    const typical = distances[Math.floor(distances.length / 2)]!;
    const spread = Math.max(0.85, Math.min(1.4, calibration.mu / 2));
    distance = Math.pow(best, 0.6) * Math.pow(typical, 0.4) / Math.cbrt(spread);
  }
  // A short vowel alone can match a longer word with a different
  // consonant. Tighten the radius for less than 550 ms of evidence.
  const durationWeight = Math.max(0.8, Math.min(1, durationSec / 0.55));
  return uncalibratedScore(distance / (1.7 * durationWeight));
}

/** Public CMVN utility for callers comparing normalized coefficient arrays. */
export function normalizeFeatures(mfccs: number[][]): number[][] {
  const centered = applyCms(mfccs);
  const variance = centered[0]?.map(() => 0) ?? [];
  for (const frame of centered) {
    frame.forEach((v, c) => { variance[c] = (variance[c] ?? 0) + v * v; });
  }
  const std = variance.map(v => Math.max(Math.sqrt(v / centered.length), CMVN_STD_FLOOR));
  return centered.map(frame => frame.map((v, c) => v / (std[c] ?? 1)));
}

/** Cepstral mean subtraction used by the original enrollment fixtures. */
export function applyCms(mfccs: number[][]): number[][] {
  const first = mfccs[0];
  if (!first) return mfccs;
  const means = new Array<number>(first.length).fill(0);
  for (const frame of mfccs) {
    for (let index = 0; index < first.length; index += 1) means[index] = (means[index] ?? 0) + (frame[index] ?? 0);
  }
  return mfccs.map((frame) => frame.map((value, index) => value - (means[index] ?? 0) / mfccs.length));
}

/** Template matching over cached, locally computed speech features. */
export class MfccDtwEngine implements WakeWordEngine {
  private readonly phrases = new WeakMap<AudioFeatures, Phrase>();

  private phrase(features: AudioFeatures, shared?: number[][]): Phrase | null {
    if (features.kind !== "mfcc-v1" || !features.data.length || features.data.length > MAX_ANALYSIS_FRAMES
      || !Number.isFinite(features.durationSec) || features.durationSec <= 0 || features.durationSec > MAX_ANALYSIS_SECONDS) return null;
    const cached = this.phrases.get(features);
    if (cached) return cached;
    const data = features.data as number[][];
    const columns = data[0]?.length;
    if (!columns || columns < 2 || data.some(f => !Array.isArray(f) || f.length !== columns || !f.every(Number.isFinite))) return null;
    const phrase = describe(data, shared);
    if (!shared) this.phrases.set(features, phrase);
    return phrase;
  }

  extractFeatures(audio: Float32Array, sampleRate: number): AudioFeatures {
    // Trim endpoint silence uniformly here so every consumer (enrollment, test,
    // load, passive) gets identically-bounded features from one seam.
    const valid = validSampleRate(sampleRate) && audio.length <= sampleRate * MAX_ANALYSIS_SECONDS;
    const trimmed = valid && audio.some((sample) => Math.abs(sample) >= MIN_SIGNAL_PEAK)
      ? trimSilence(audio, sampleRate)
      : audio.subarray(0, 0);
    const mfccs = extractMfcc(trimmed, sampleRate);
    return {
      kind: "mfcc-v1",
      data: mfccs,
      sampleRate,
      durationSec: valid ? trimmed.length / sampleRate : 0,
    };
  }

  matchPrefix(audio: Float32Array, sampleRate: number, template: WakeWordTemplate, complete = false): number | null | undefined {
    if (!validSampleRate(sampleRate)) return null;
    const samples = template.samples.slice(0, MAX_ENROLLMENT_SAMPLES);
    const nominal = typicalDuration(samples);
    if (!nominal) return null;

    const hop = Math.round(sampleRate * FRAME_HOP_MS / 1_000);
    const frameLength = Math.round(sampleRate * FRAME_LENGTH_MS / 1_000);
    const minFrames = Math.max(1, Math.ceil((nominal * sampleRate * (1 - PREFIX_TEMPO_RANGE) - frameLength) / hop) + 1);
    let maxFrames = Math.floor((nominal * sampleRate * (1 + PREFIX_TEMPO_RANGE) - frameLength) / hop) + 1;
    const windowLength = (maxFrames - 1) * hop + frameLength;
    if (maxFrames < minFrames || windowLength > sampleRate * MAX_ANALYSIS_SECONDS) return null;
    if (!complete && audio.length < windowLength) return undefined;
    const { start } = speechBounds(audio, sampleRate);
    if (!complete && audio.length - start < windowLength) return undefined;
    const frames = extractMfcc(audio.subarray(start, start + windowLength), sampleRate);
    maxFrames = Math.min(maxFrames, frames.length);
    if (maxFrames < minFrames) return null;
    const step = Math.max(1, Math.ceil((maxFrames - minFrames) / (PREFIX_MAX_COMPARISONS - 1)));
    // Padding at a provisional end changes the last SMOOTH_RADIUS frames.
    // All earlier frames are identical across candidate lengths.
    const shared: number[][] = [];
    const candidates: { end: number; query: Phrase; distances: number[] }[] = [];
    for (let count = minFrames; count <= maxFrames; count += step) {
      const end = (count - 1) * hop + frameLength;
      const candidate: AudioFeatures = { kind: "mfcc-v1", data: frames.slice(0, count), sampleRate, durationSec: end / sampleRate };
      const query = this.phrase(candidate, shared);
      if (query) candidates.push({ end, query, distances: [] });
    }
    if (!candidates.length) return null;

    // Advance through the endpoints of one take before reusing the path
    // buffer for the next. Each take starts a fresh alignment.
    const steps = samples.length >= MIN_ENROLLMENT_SAMPLES ? alignmentBuffer(maxFrames, samples) : undefined;
    for (const sample of samples) {
      const ref = this.phrase(sample);
      const edges = steps ? {
        fraction: EDGE_FRACTION, fullWeight: FULL_WEIGHT, steps,
        prefix: { tail: SMOOTH_RADIUS },
      } : undefined;
      for (const { query, distances } of candidates) {
        distances.push(ref ? phraseDistance(query, ref, edges) : Infinity);
      }
    }

    const threshold = Math.max(template.threshold, PREFIX_MIN_SCORE);
    const calibration = template.calibration === undefined ? this.calibrate(samples) : template.calibration;
    let best: { score: number; end: number; query: Phrase } | null = null;
    for (const { end, distances, query } of candidates) {
      const score = enrollmentScore(distances, Math.min(end / sampleRate, nominal), calibration);
      if (score >= threshold && (!best || score > best.score)) best = { score, end, query };
    }
    // A completed pause already passed the whole-phrase check. Here the
    // prefix only protects quiet command audio that preceded the pause.
    if (best && !complete && !this.hasBalancedMatch(best.query, samples, calibration, steps)) return null;
    return best ? start + best.end - Math.round(sampleRate * COMMAND_BOUNDARY_MARGIN_MS / 1_000) : null;
  }

  compare(candidate: AudioFeatures, template: AudioFeatures, threshold: number): MatchResult {
    return this.compareBest(candidate, [template], threshold);
  }

  compareBest(
    candidate: AudioFeatures,
    templates: AudioFeatures[],
    threshold: number,
    calibration?: EngineCalibration | null,
    mode: "standalone" | "command" = "standalone",
  ): MatchResult {
    const query = this.phrase(candidate);
    if (!query || !templates.length) return { score: 0, isMatch: false };
    const samples = templates.slice(0, MAX_ENROLLMENT_SAMPLES);
    const duration = Math.min(candidate.durationSec, typicalDuration(samples));
    const distances = samples.map(sample => {
      const ref = this.phrase(sample);
      return ref ? phraseDistance(query, ref) : Infinity;
    });
    const enrollment = calibration === undefined ? this.calibrate(templates) : calibration;
    const score = enrollmentScore(distances, duration, enrollment);
    const isMatch = score > 0 && score >= threshold &&
      (mode === "standalone" || this.hasBalancedMatch(query, samples, enrollment));
    return { score, isMatch };
  }

  // A shared greeting can conceal a mismatched name. On a tentative hit
  // require at least one take with similar error in both halves. Allow
  // more variation for less consistent enrollments.
  private hasBalancedMatch(
    query: Phrase, samples: AudioFeatures[], calibration?: EngineCalibration | null, scratch?: Uint8Array,
  ): boolean {
    if (samples.length < MIN_ENROLLMENT_SAMPLES || !calibration) return true;
    const limit = Math.max(0.6, 0.4 * calibration.mu);
    return samples.some(sample => {
      const ref = this.phrase(sample);
      if (!ref || !comparable(query, ref)) return false;
      scratch ??= alignmentBuffer(query.frames.length, samples);
      return halfDifference(query.frames, ref.frames, scratch) <= limit;
    });
  }

  calibrate(samples: AudioFeatures[]): EngineCalibration | null {
    if (samples.length < 2) return null;

    const sections = samples.slice(0, MAX_ENROLLMENT_SAMPLES)
      .map((sample) => this.phrase(sample))
      .filter((sections) => sections !== null);
    if (sections.length < 2) return null;

    // Intra-set pairwise DTW distances: how consistent are the user's own takes
    // with each other? This defines the (μ, σ) the live score is measured against.
    const distances: number[] = [];
    for (let i = 0; i < sections.length; i++) {
      const a = sections[i];
      if (!a) continue;
      for (let j = i + 1; j < sections.length; j++) {
        const b = sections[j];
        if (!b) continue;
        const d = phraseDistance(a, b);
        if (isFinite(d)) distances.push(d);
      }
    }
    if (distances.length === 0) return null;

    const mu = distances.reduce((acc, d) => acc + d, 0) / distances.length;
    const variance = distances.reduce((acc, d) => acc + (d - mu) * (d - mu), 0) / distances.length;
    const sigma = Math.max(Math.sqrt(variance), SIGMA_FLOOR);

    return { kind: samples[0]?.kind ?? "mfcc-v1", mu, sigma };
  }
}

/**
 * Factory function — the single point of change for swapping engine implementations.
 * All consumers should call this instead of constructing MfccDtwEngine directly.
 */
export function createWakeWordEngine(): WakeWordEngine {
  return new MfccDtwEngine();
}
