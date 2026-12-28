// DOC: docs/internal/SEAMS.md#wake-word-engine-seam
//
// Concrete WakeWordEngine implementation wiring MFCC extraction + DTW matching.
// This is the single point of change for swapping to a neural engine later.

import type { AudioFeatures, EngineCalibration, MatchResult, WakeWordEngine, WakeWordTemplate } from "./types";
import { FRAME_HOP_MS, FRAME_LENGTH_MS, MAX_ENROLLMENT_SAMPLES, SIGMA_FLOOR } from "./types";
import { extractMfcc } from "./mfcc";
import { calibratedScore, dtwDistance, uncalibratedScore } from "./dtw";
import { speechBounds, trimSilence } from "./trim";

/** Variance floor for CMVN — avoids divide-by-zero on a silent/constant coeff. */
const CMVN_STD_FLOOR = 1e-6;
// Enrollment and the microphone test allow up to 5 seconds. Allow container
// padding while bounding MFCC extraction and DTW on externally stored samples.
const MAX_ANALYSIS_SECONDS = 6;
const MAX_ANALYSIS_FRAMES = MAX_ANALYSIS_SECONDS * 1_000 / FRAME_HOP_MS;
const MIN_SIGNAL_PEAK = 1e-4;
// Compare overlapping portions so a shared greeting cannot dominate the score
// when the distinguishing word differs.
const PHRASE_SECTION_FRACTION = 0.6;
const PREFIX_TEMPO_RANGE = 0.18;
const PREFIX_MAX_COMPARISONS = 18;
const PREFIX_MIN_SCORE = 0.95;
// One feature frame covers this boundary. Keep it ahead of the selected
// endpoint so the first command consonant survives frame quantization.
const COMMAND_BOUNDARY_MARGIN_MS = FRAME_LENGTH_MS;

interface PhraseSections {
  start: number[][];
  end: number[][];
}

function phraseDistance(candidate: PhraseSections, template: PhraseSections): number {
  return Math.max(dtwDistance(candidate.start, template.start), dtwDistance(candidate.end, template.end));
}

/**
 * Apply Cepstral Mean and Variance Normalization (CMVN) to MFCC features.
 * Subtracts the per-coefficient mean AND divides by the per-coefficient standard
 * deviation across frames. The mean term removes channel/loudness offsets; the
 * variance term puts all 13 coefficients on a comparable scale so the DTW
 * Euclidean is no longer dominated by a few high-variance coefficients (notably
 * c0, the log-energy). This replaces the old mean-only CMS.
 */
export function normalizeFeatures(mfccs: number[][]): number[][] {
  const first = mfccs[0];
  if (!first) return mfccs;
  const numCoeffs = first.length;
  const numFrames = mfccs.length;

  // Per-coefficient mean.
  const means = new Array<number>(numCoeffs).fill(0);
  for (const frame of mfccs) {
    for (let c = 0; c < numCoeffs; c++) {
      means[c] = (means[c] ?? 0) + (frame[c] ?? 0);
    }
  }
  for (let c = 0; c < numCoeffs; c++) {
    means[c] = (means[c] ?? 0) / numFrames;
  }

  // Per-coefficient standard deviation (population), floored.
  const stds = new Array<number>(numCoeffs).fill(0);
  for (const frame of mfccs) {
    for (let c = 0; c < numCoeffs; c++) {
      const d = (frame[c] ?? 0) - (means[c] ?? 0);
      stds[c] = (stds[c] ?? 0) + d * d;
    }
  }
  for (let c = 0; c < numCoeffs; c++) {
    stds[c] = Math.max(Math.sqrt((stds[c] ?? 0) / numFrames), CMVN_STD_FLOOR);
  }

  return mfccs.map(frame => frame.map((v, c) => (v - (means[c] ?? 0)) / (stds[c] ?? 1)));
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

/**
 * MFCC + DTW wake word engine.
 *
 * Extracts 13-coefficient MFCCs from (silence-trimmed) audio and compares frame
 * sequences using Dynamic Time Warping with a Sakoe-Chiba band constraint.
 * CMVN normalization is applied at comparison time; c0 (log-energy) is excluded
 * from the distance; scores are mapped relative to the enrollment set's own
 * consistency via an EngineCalibration.
 */
export class MfccDtwEngine implements WakeWordEngine {
  private readonly sectionsByFeatures = new WeakMap<AudioFeatures, PhraseSections>();

  private phraseSections(features: AudioFeatures): PhraseSections | null {
    if (features.kind !== "mfcc-v1" || features.data.length === 0 || features.data.length > MAX_ANALYSIS_FRAMES) return null;
    const previous = this.sectionsByFeatures.get(features);
    if (previous) return previous;
    const frames = normalizeFeatures(features.data as number[][]);
    const sectionSize = Math.ceil(frames.length * PHRASE_SECTION_FRACTION);
    const sections = { start: frames.slice(0, sectionSize), end: frames.slice(-sectionSize) };
    this.sectionsByFeatures.set(features, sections);
    return sections;
  }

  extractFeatures(audio: Float32Array, sampleRate: number): AudioFeatures {
    // Trim endpoint silence uniformly here so every consumer (enrollment, test,
    // load, passive) gets identically-bounded features from one seam.
    const valid = Number.isFinite(sampleRate) && sampleRate > 0 && audio.length <= sampleRate * MAX_ANALYSIS_SECONDS;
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
    const durations = template.samples.slice(0, MAX_ENROLLMENT_SAMPLES)
      .map(({ durationSec }) => durationSec)
      .filter((duration) => Number.isFinite(duration) && duration > 0)
      .sort((a, b) => a - b);
    const nominal = durations[Math.floor(durations.length / 2)];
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
    const step = Math.max(1, Math.ceil((maxFrames - minFrames) / (PREFIX_MAX_COMPARISONS - 1)));
    const threshold = Math.max(template.threshold, PREFIX_MIN_SCORE);
    let best: { score: number; end: number } | null = null;
    for (let count = minFrames; count <= maxFrames; count += step) {
      const end = (count - 1) * hop + frameLength;
      const candidate: AudioFeatures = { kind: "mfcc-v1", data: frames.slice(0, count), sampleRate, durationSec: end / sampleRate };
      const result = this.compareBest(candidate, template.samples, threshold, template.calibration);
      if (result.isMatch && (!best || result.score > best.score)) best = { score: result.score, end };
    }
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
  ): MatchResult {
    if (templates.length === 0) return { score: 0, isMatch: false };
    const candidateSections = this.phraseSections(candidate);
    if (!candidateSections) return { score: 0, isMatch: false };

    // The best match is the template with the SMALLEST distance to the
    // candidate. Both score maps are monotonically decreasing in distance, so
    // picking min-distance is equivalent to picking max-score — and lets us map
    // exactly once, after the loop.
    let bestDistance = Infinity;
    for (const template of templates.slice(0, MAX_ENROLLMENT_SAMPLES)) {
      const templateSections = this.phraseSections(template);
      if (!templateSections) continue;
      const distance = phraseDistance(candidateSections, templateSections);
      if (distance < bestDistance) bestDistance = distance;
    }
    if (!isFinite(bestDistance)) return { score: 0, isMatch: false };

    const enrollment = calibration === undefined ? this.calibrate(templates) : calibration;
    const score = enrollment
      ? calibratedScore(bestDistance, enrollment)
      : uncalibratedScore(bestDistance);
    return { score, isMatch: score >= threshold };
  }

  calibrate(samples: AudioFeatures[]): EngineCalibration | null {
    if (samples.length < 2) return null;

    const sections = samples.slice(0, MAX_ENROLLMENT_SAMPLES)
      .map((sample) => this.phraseSections(sample))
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
