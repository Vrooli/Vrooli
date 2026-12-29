import { describe, expect, it } from "vitest";

import { calibratedScore, dtwDistance, halfDifference, uncalibratedScore } from "./dtw";
import { DEFAULT_WAKE_WORD_THRESHOLD, type EngineCalibration } from "./types";

function frame(seed: number): number[] {
  return Array.from({ length: 13 }, (_, index) => Math.sin(seed * 0.7 + index * 1.3));
}

function sequence(length: number, offset = 0): number[][] {
  return Array.from({ length }, (_, index) => frame(index + offset));
}

it("measures the aligned interior without counting the trimmed onset or tail", () => {
  const input = Array.from({ length: 10 }, (_, i) => [0, i * 10, 0]);
  const other = input.map(([_, x], i) => [1, x!, i === 0 || i === 9 ? 3 : i < 5 ? 1 : 0]);
  const steps = new Uint8Array(110);
  expect(halfDifference(input, other, steps)).toBe(1);
  expect(halfDifference(other, input, steps)).toBe(1);
  expect(halfDifference(input, [...input, input[9]!], steps)).toBe(0);
  expect(halfDifference(input, other, new Uint8Array(99))).toBe(Infinity);
});

function matrixDistance(a: number[][], b: number[][], ratio: number, startCoeff: number): number {
  const band = Math.max(10, Math.abs(a.length - b.length), Math.ceil(Math.max(a.length, b.length) * ratio));
  const costs = a.map(() => new Float64Array(b.length).fill(Infinity));
  let previousRow = 0;
  for (let i = 0; i < a.length; i++) {
    const firstFrame = a[i];
    if (!firstFrame) continue;
    for (let j = 0; j < b.length; j++) {
      const secondFrame = b[j];
      if (!secondFrame || Math.abs(i - j) > band) continue;
      const distance = Math.sqrt(firstFrame.slice(startCoeff).reduce((sum, value, index) => {
        const difference = value - (secondFrame[index + startCoeff] ?? 0);
        return sum + difference * difference;
      }, 0));
      let best = i === 0 && j === 0 ? 2 * distance : Infinity;
      if (i > 0) best = costs[previousRow][j] + distance;
      if (j > 0) best = Math.min(best, costs[i][j - 1] + distance);
      if (i > 0 && j > 0) best = Math.min(best, costs[previousRow][j - 1] + 2 * distance);
      costs[i][j] = best;
    }
    previousRow = i;
  }
  return costs[previousRow][b.length - 1] / (a.length + b.length);
}

describe("wake-word DTW scoring", () => {
  it("follows unequal syllable lengths without hiding a wrong opening or ending", () => {
    const edges = { fraction: 0.4, fullWeight: 0.85, steps: new Uint8Array(64) };
    const aligned = (values: number[], other: number[]) =>
      dtwDistance(values.map(x => [0, x]), other.map(x => [0, x]), undefined, undefined,
        edges);
    const spoken = [1, 1, 1, 1, 2, 3, 3, 3];
    const shifted = [1, 1, 2, 2, 2, 3, 3, 3];
    expect(aligned(spoken, shifted)).toBe(0);
    expect(aligned(spoken, [...shifted, 3])).toBe(Infinity);
    expect(aligned(spoken, [0, ...shifted.slice(1)])).toBeCloseTo(2 / 7);
    expect(aligned(spoken, [...shifted.slice(0, -1), 4])).toBeGreaterThanOrEqual(1 / 7);
  });

  it("scores growing prefixes exactly like fresh alignments as the band narrows and widens", () => {
    const input = sequence(90);
    const reference = sequence(65, 11);
    const edges = { fraction: 0.4, fullWeight: 0.85, steps: new Uint8Array(input.length * reference.length) };
    const reused = { ...edges, steps: edges.steps.slice(), prefix: { tail: 2 } };
    for (let count = 2; count <= input.length; count++) {
      // Endpoint padding replaces the last two values on every extension.
      const query = [...input.slice(0, count - 2), frame(count * 3), frame(count * 5)];
      expect(dtwDistance(query, reference, undefined, undefined, reused))
        .toBe(dtwDistance(query, reference, undefined, undefined, edges));
    }
  });

  it("is symmetric, time-warp tolerant, and rejects empty input", () => {
    const input = sequence(24);
    const stretched = input.flatMap((item) => [item, item]);

    expect(dtwDistance(input, input)).toBeLessThan(1e-9);
    expect(dtwDistance([input[0]!], [input[0]!])).toBe(0);
    expect(dtwDistance(input, stretched)).toBeLessThan(1e-9);
    expect(dtwDistance(stretched, input)).toBeCloseTo(dtwDistance(input, stretched), 10);
    expect(dtwDistance(input, sequence(24, 100))).toBeGreaterThan(0);
    expect(dtwDistance([], input)).toBe(Infinity);
    expect(dtwDistance(input, [])).toBe(Infinity);
  });

  it("honors a tighter path band and normalizes weighted distances across lengths", () => {
    const step = (length: number, offset: number) =>
      Array.from({ length }, (_, index) => [0, index >= offset ? 1 : 0]);
    expect(dtwDistance(step(32, 20), step(32, 4), 0.1)).toBeGreaterThan(0);
    expect(dtwDistance(step(32, 20), step(32, 4), 0.6)).toBe(0);
    expect(dtwDistance(step(5, 5), step(5, 0))).toBe(1);
    expect(dtwDistance(step(10, 10), step(20, 0))).toBe(1);
  });

  it("reaches the corner for very unequal finite sequences", () => {
    const distance = dtwDistance(sequence(10), sequence(25, 100));
    expect(Number.isFinite(distance)).toBe(true);
    expect(distance).toBeGreaterThan(0);
  });

  it("matches the full weighted matrix exactly as the band moves across uneven inputs", () => {
    let state = 12345;
    const next = () => (state = (Math.imul(state, 1664525) + 1013904223) >>> 0) / 2 ** 32;
    const randomFrames = (length: number) => Array.from({ length }, () =>
      Array.from({ length: 13 }, () => 2 * next() - 1));

    for (let trial = 0; trial < 80; trial++) {
      const a = randomFrames(1 + Math.floor(next() * 80));
      const b = randomFrames(1 + Math.floor(next() * 80));
      const ratio = [0, 0.2, 0.5, 1][trial % 4];
      const startCoeff = trial % 3;
      if (trial % 5 === 0 && a.length > 15) {
        delete a[11];
        delete a[12];
      }
      if (trial % 7 === 0 && b.length > 15) delete b[11];

      expect(dtwDistance(a, b, ratio, startCoeff)).toBe(matrixDistance(a, b, ratio, startCoeff));
      expect(dtwDistance(b, a, ratio, startCoeff)).toBe(matrixDistance(b, a, ratio, startCoeff));
    }
  });

  it("keeps c0 energy offsets out of the default distance", () => {
    const input = sequence(12);
    const shifted = input.map((item) => [(item[0] ?? 0) + 10, ...item.slice(1)]);

    expect(dtwDistance(input, shifted)).toBeLessThan(1e-9);
    expect(dtwDistance(input, shifted, undefined, 0)).toBeGreaterThan(0.1);
  });

  it("rejects distant phrases with broad enrollment and keeps a useful range for tight enrollment", () => {
    const broad: EngineCalibration = { kind: "mfcc-v1", mu: 2, sigma: 0.5 };
    const tight: EngineCalibration = { kind: "mfcc-v1", mu: 0.3, sigma: 0.05 };
    expect(calibratedScore(2, broad)).toBeLessThan(DEFAULT_WAKE_WORD_THRESHOLD);
    expect(calibratedScore(1, tight)).toBeGreaterThan(DEFAULT_WAKE_WORD_THRESHOLD);
    expect(calibratedScore(Infinity, broad)).toBe(0);
  });

  it("maps absolute scores monotonically", () => {
    expect(uncalibratedScore(0)).toBeGreaterThan(0.9);

    let previous = Infinity;
    for (let distance = 0; distance <= 6; distance += 0.25) {
      const score = uncalibratedScore(distance);
      expect(score).toBeLessThanOrEqual(previous + 1e-12);
      previous = score;
    }
    expect(uncalibratedScore(10)).toBeLessThan(0.05);
    expect(uncalibratedScore(Infinity)).toBe(0);
  });
});
