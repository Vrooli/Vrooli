import { afterEach, describe, expect, it, vi } from "vitest";

import * as dtw from "./dtw";
import { MfccDtwEngine, normalizeFeatures } from "./engine";
import type { AudioFeatures } from "./types";

function features(values: number[][]): AudioFeatures {
  return { kind: "mfcc-v1", data: values, sampleRate: 16_000, durationSec: 1 };
}

const SAMPLE_RATE = 16_000;
const WORD_A = [[400, 1000, 2400], [700, 1200, 2600], [500, 1800, 2800]];
const WORD_B = [[620, 1500, 3000], [350, 900, 2200], [820, 2000, 3400]];

function rng(seed: number): () => number {
  let value = seed >>> 0;
  return () => {
    value = (value + 0x6d2b79f5) | 0;
    let mixed = Math.imul(value ^ (value >>> 15), 1 | value);
    mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
    return ((mixed ^ (mixed >>> 14)) >>> 0) / 4_294_967_296;
  };
}

function synthWord(formants: number[][], seed: number, amplitude = 1): Float32Array {
  const segmentLength = Math.floor(0.25 * SAMPLE_RATE);
  const output = new Float32Array(segmentLength * formants.length);
  const random = rng(seed);
  const jitter = 0.9 + random() * 0.2;
  let offset = 0;
  for (const segment of formants) {
    for (let sample = 0; sample < segmentLength; sample++) {
      const tone = segment.reduce((sum, frequency) => sum + Math.sin((2 * Math.PI * frequency * sample) / SAMPLE_RATE), 0) / segment.length;
      output[offset++] = tone * amplitude * jitter + (random() - 0.5) * 0.02;
    }
  }
  return output;
}

function silence(seconds: number): Float32Array { return new Float32Array(Math.floor(seconds * SAMPLE_RATE)); }

function concat(...parts: Float32Array[]): Float32Array {
  const output = new Float32Array(parts.reduce((total, part) => total + part.length, 0));
  let offset = 0;
  for (const part of parts) { output.set(part, offset); offset += part.length; }
  return output;
}

describe("package-owned wake-word engine", () => {
  it("rejects a changed ending even when the shared greeting gives a high overall score", () => {
    const engine = new MfccDtwEngine();
    const take = (start: number, end: number) => features(Array.from({ length: 80 }, (_, i) =>
      [0, i / 3, i < 40 ? start : end]));
    const samples = [take(0, 0), take(0.05, 0), take(-0.05, 0)];
    const command = (query: AudioFeatures, refs = samples) => engine.compareBest(query, refs, 0.95, undefined, "command");
    const changed = command(take(0, 1));
    expect(changed.score).toBeGreaterThan(0.95);
    expect(changed.isMatch).toBe(false);
    expect(engine.compareBest(take(0, 1), samples, 0.95)).toEqual({ score: changed.score, isMatch: true });
    expect(command(take(1, 0)).isMatch).toBe(false);
    expect(command(take(1, 1)).isMatch).toBe(true);
    expect(command(take(0, 1), [...samples, take(0, 1)]).isMatch).toBe(true);
  });

  afterEach(() => { vi.restoreAllMocks(); });

  it("normalizes each coefficient without changing frame shape", () => {
    const normalized = normalizeFeatures([
      [1, 10, 4],
      [2, 12, 4],
      [3, 14, 4],
    ]);

    expect(normalized).toHaveLength(3);
    expect(normalized[0]).toHaveLength(3);
    for (let coefficient = 0; coefficient < 3; coefficient += 1) {
      const mean = normalized.reduce((sum, frame) => sum + (frame[coefficient] ?? 0), 0) / normalized.length;
      expect(mean).toBeCloseTo(0, 8);
    }
  });

  it("matches the closest template and refuses empty candidates", () => {
    const engine = new MfccDtwEngine();
    const candidate = features([
      [0, 1, 2],
      [1, 2, 3],
      [2, 3, 4],
    ]);
    const near = features([
      [0, 1, 2],
      [1, 2, 3],
      [2, 3, 4],
    ]);
    const far = features([
      [20, -10, 7],
      [18, -8, 9],
      [16, -6, 11],
    ]);

    expect(engine.compareBest(candidate, [far, near], 0.5).isMatch).toBe(true);
    expect(engine.compareBest(features([]), [near], 0.5)).toEqual({ score: 0, isMatch: false });
    expect(engine.compareBest(candidate, [], 0.5)).toEqual({ score: 0, isMatch: false });
  });

  it("rejects a stationary background with a similar oscillation but a different spectral shape", () => {
    const engine = new MfccDtwEngine();
    const hum = (offset: number) => features(Array.from({ length: 60 }, (_, i) =>
      [0, 3 + offset + Math.cos(i) / 10, 1.2 + Math.sin(i) / 10]));
    expect(engine.compareBest(hum(0.5), [hum(0), hum(0.1), hum(-0.1)], 0.7).isMatch).toBe(false);
  });

  it("keeps the whole phrase through an echo and rejects individual syllable substitutions", () => {
    const engine = new MfccDtwEngine();
    const enrollment = [1, 2, 3].map(seed => engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE));
    const accepts = (audio: Float32Array) =>
      engine.compareBest(engine.extractFeatures(audio, SAMPLE_RATE), enrollment, 0.7).isMatch;
    const quiet = synthWord(WORD_A, 34, 0.32);
    const echo = quiet.map((value, i) => value + 0.2 * (quiet[i - 180] ?? 0));
    expect(accepts(echo)).toBe(true);
    for (const index of [0, 1, 2]) {
      const other = WORD_A.map((syllable, i) => i === index ? WORD_B[i]! : syllable);
      expect(accepts(synthWord(other, 4))).toBe(false);
    }
  });

  it("rejects unusable frame lengths, non-finite coefficients and inconsistent dimensions", () => {
    const engine = new MfccDtwEngine();
    const good = features([[0, 2], [0, 3]]);
    const template = { samples: [good], label: "wake", threshold: 0.7, updatedAt: "" };
    for (const rate of [NaN, Infinity, 0, 20, 2 ** 40]) {
      const pcm = Float32Array.of(1, 0, 1);
      expect(engine.extractFeatures(pcm, rate).data).toEqual([]);
      expect(engine.matchPrefix(pcm, rate, template, true)).toBeNull();
    }
    for (const sample of [features([[0, NaN]]), features([[0, 2], [0]]), features([[0, 2, 1], [0, 3, 1]]),
      { ...good, durationSec: NaN }, { ...good, data: [0, 2] }]) {
      expect(engine.compare(sample, good, 0)).toEqual({ isMatch: false, score: 0 });
    }
  });

  it("calibrates from multiple non-empty enrollment samples", () => {
    const engine = new MfccDtwEngine();
    const first = features([[0, 1], [1, 2], [2, 3]]);
    const second = features([[0, 1], [1, 2], [2.1, 3.1]]);

    expect(engine.calibrate([first])).toBeNull();
    expect(engine.calibrate([first, second])).toMatchObject({ kind: "mfcc-v1" });
  });

  it("scores the same enrollment consistently in the live and test paths", () => {
    const engine = new MfccDtwEngine();
    const enrollment = [11, 12, 13].map((seed) => engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE));
    const candidate = engine.extractFeatures(synthWord(WORD_A, 14), SAMPLE_RATE);
    const calibration = engine.calibrate(enrollment);
    const result = engine.compareBest(candidate, enrollment, 0.7, calibration);
    expect(engine.compareBest(candidate, enrollment, 0.7)).toEqual(result);
    expect(engine.compareBest(candidate, enrollment, result.score + 0.001, calibration).isMatch).toBe(false);
  });

  it("produces no matchable features for silent or oversized input", () => {
    const engine = new MfccDtwEngine();
    const silent = engine.extractFeatures(silence(1), SAMPLE_RATE);
    const oversized = engine.extractFeatures(concat(synthWord(WORD_A, 1), silence(6)), SAMPLE_RATE);
    expect(silent.data).toEqual([]);
    expect(oversized.data).toEqual([]);
    expect(engine.compare(silent, silent, 0.1).isMatch).toBe(false);
  });

  it("finds the end of a wake phrase followed immediately by other audio", () => {
    const engine = new MfccDtwEngine();
    const wake = synthWord(WORD_A, 13);
    const following = synthWord(WORD_B, 14);
    const samples = [11, 12, 13].map((seed) => engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE));
    const template = { samples, label: "wake", threshold: 0.7, updatedAt: "", calibration: engine.calibrate(samples) };
    const comparisons = vi.spyOn(dtw, "dtwDistance");

    expect(engine.matchPrefix(wake, SAMPLE_RATE, template)).toBeUndefined();
    expect(comparisons).not.toHaveBeenCalled();
    const boundary = engine.matchPrefix(concat(wake, following), SAMPLE_RATE, template);
    // The independent search retained the command starting at this exact sample.
    expect(boundary).toBe(11_040);
    const lengths = new Set(comparisons.mock.calls.map(([query]) => query.length));
    expect(lengths.size).toBeGreaterThan(1);
    expect(lengths.size).toBeLessThanOrEqual(18);
    expect(comparisons.mock.calls).toHaveLength(samples.length * lengths.size);
    expect(engine.matchPrefix(concat(following, wake), SAMPLE_RATE, template)).toBeNull();
  });

  it("skips alignment for invalid audio and incompatible enrollment frames", () => {
    const engine = new MfccDtwEngine();
    const audio = concat(synthWord(WORD_A, 13), synthWord(WORD_B, 14));
    const samples = [11, 12, 13].map(seed => engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE));
    const template = { samples, label: "wake", threshold: 0.7, updatedAt: "" };
    const broken = audio.slice();
    broken[100] = NaN;
    const comparisons = vi.spyOn(dtw, "dtwDistance");
    expect(engine.matchPrefix(broken, SAMPLE_RATE, template, true)).toBeNull();
    expect(comparisons).not.toHaveBeenCalled();

    const frames = samples[0]!.data as number[][];
    const malformed = [
      features(frames.map((row, i) => i === 10 ? row.map(() => NaN) : row)),
      features(frames.map((row, i) => i === 10 ? row.slice(1) : row)),
      features(frames.map(row => row.slice(1))),
    ];
    expect(engine.matchPrefix(audio, SAMPLE_RATE, { ...template, samples: malformed })).toBeNull();
    expect(comparisons).not.toHaveBeenCalled();
  });

  it("locates a quiet command before the full prefix search window is available", () => {
    const engine = new MfccDtwEngine();
    const wake = concat(synthWord(WORD_A, 11), synthWord(WORD_B, 13));
    const sample = engine.extractFeatures(wake, SAMPLE_RATE);
    const template = { samples: [sample], label: "wake", threshold: 0.7, updatedAt: "" };
    const command = synthWord(WORD_A, 10, 0.05).slice(0, SAMPLE_RATE * 0.16);
    const captured = concat(wake, command, silence(0.08));
    expect(engine.matchPrefix(captured, SAMPLE_RATE, template)).toBeUndefined();
    const boundary = engine.matchPrefix(captured, SAMPLE_RATE, template, true);
    expect(boundary).toBeGreaterThan(wake.length - SAMPLE_RATE * 0.08);
    expect(boundary).toBeLessThanOrEqual(wake.length);
    expect(engine.matchPrefix(command, SAMPLE_RATE, template, true)).toBeNull();
  });

  it("produces zero-mean, unit-variance normalized MFCC coefficients", () => {
    const engine = new MfccDtwEngine();
    const normalized = normalizeFeatures(engine.extractFeatures(synthWord(WORD_A, 1), SAMPLE_RATE).data as number[][]);
    for (let coefficient = 0; coefficient < (normalized[0]?.length ?? 0); coefficient++) {
      const mean = normalized.reduce((sum, frame) => sum + (frame[coefficient] ?? 0), 0) / normalized.length;
      const variance = normalized.reduce((sum, frame) => sum + ((frame[coefficient] ?? 0) - mean) ** 2, 0) / normalized.length;
      expect(Math.abs(mean)).toBeLessThan(1e-6);
      if (variance > 1e-3) expect(variance).toBeGreaterThan(0.9);
    }
  });

  it("emits 13-dimensional features and handles silence", () => {
    const engine = new MfccDtwEngine();
    const result = engine.extractFeatures(synthWord(WORD_A, 2), SAMPLE_RATE);
    expect(result.kind).toBe("mfcc-v1");
    expect((result.data as number[][])[0]?.length).toBe(13);
    expect(() => engine.extractFeatures(silence(1), SAMPLE_RATE)).not.toThrow();
  });

  it("is stable across loudness changes and endpoint silence", () => {
    const engine = new MfccDtwEngine();
    const word = synthWord(WORD_A, 3);
    const loud = engine.extractFeatures(word, SAMPLE_RATE);
    const quiet = engine.extractFeatures(synthWord(WORD_A, 3, 0.4), SAMPLE_RATE);
    expect(engine.compareBest(quiet, [loud], 0.5).score).toBeGreaterThan(0.8);

    const padded = engine.extractFeatures(concat(silence(0.5), word, silence(0.5)), SAMPLE_RATE);
    expect(engine.compareBest(padded, [loud], 0.5).score).toBeGreaterThan(0.7);
    expect(engine.compareBest(engine.extractFeatures(silence(1), SAMPLE_RATE), [loud], 0.7).isMatch).toBe(false);
  });

  it("separates held-out synthetic words after enrollment calibration", () => {
    const engine = new MfccDtwEngine();
    const enrollment = [20, 21, 22, 23, 24].map((seed) => engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE));
    const calibration = engine.calibrate(enrollment);
    expect(calibration).not.toBeNull();
    const same = [30, 31, 32, 33, 34].map((seed) => engine.compareBest(engine.extractFeatures(synthWord(WORD_A, seed), SAMPLE_RATE), enrollment, 0.7, calibration).score).sort((a, b) => a - b);
    const different = [40, 41, 42, 43, 44].map((seed) => engine.compareBest(engine.extractFeatures(synthWord(WORD_B, seed), SAMPLE_RATE), enrollment, 0.7, calibration).score);
    const sameMedian = same[Math.floor(same.length / 2)] ?? 0;
    const differentMax = Math.max(...different);
    expect(sameMedian).toBeGreaterThanOrEqual(0.8);
    expect(differentMax).toBeLessThanOrEqual(0.4);
    expect(sameMedian - differentMax).toBeGreaterThanOrEqual(0.3);
  });
});
