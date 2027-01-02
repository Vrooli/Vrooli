// DOC: docs/internal/SEAMS.md#wake-word-engine-seam
//
// Dynamic Time Warping (DTW) with Sakoe-Chiba band constraint.
// Compares two MFCC frame sequences and returns a normalized distance.
//
// Performance: <10ms for two 100-frame sequences (~10K cells).

import {
  DTW_BAND_RATIO,
  FEATURE_START_COEFF,
  SCORE_MIDPOINT_Z,
  SCORE_SLOPE,
  UNCALIBRATED_MIDPOINT_DISTANCE,
  type EngineCalibration,
} from "./types";

/** Limit enrollment-dependent tightening so repeated takes tolerate channel and tempo shifts. */
const MIN_CALIBRATED_MIDPOINT_DISTANCE = UNCALIBRATED_MIDPOINT_DISTANCE - 0.02;

/**
 * Euclidean distance between two equal-length vectors, over coefficients
 * [startCoeff, length). startCoeff defaults to FEATURE_START_COEFF so the c0
 * log-energy coefficient is excluded from the comparison (it tracks loudness,
 * not phonetic content); pass 0 to include all coefficients.
 */
function euclidean(a: number[], b: number[], startCoeff: number = FEATURE_START_COEFF): number {
  let sum = 0;
  for (let i = startCoeff; i < a.length; i++) {
    const d = (a[i] ?? 0) - (b[i] ?? 0);
    sum += d * d;
  }
  return Math.sqrt(sum);
}

/** One byte per possible step, reused across the entire prefix search. */
interface Trace {
  steps: Uint8Array;
  /** For growing prefixes of the same utterance against one fixed take. */
  prefix?: {
    tail: number;
    saved?: { bandWidth: number; count: number; row: Float64Array };
  };
}

export interface AlignmentEdges extends Trace {
  fraction: number;
  fullWeight: number;
}

/**
 * Compute DTW distance between two MFCC frame sequences.
 *
 * Uses the Sakoe-Chiba band constraint to limit the warping window,
 * bounding computation to O(N * W) where W = bandWidth.
 *
 * @param seq1 - First sequence of MFCC frames (number[][]).
 * @param seq2 - Second sequence of MFCC frames (number[][]).
 * Uses the textbook *symmetric* step pattern (Sakoe-Chiba P=0): a diagonal move
 * costs 2× the local distance while horizontal/vertical moves cost 1×, so the
 * total step weight along any monotonic path from (0,0) to (n-1,m-1) equals
 * (n + m). That is exactly the normalization divisor below — making the divisor
 * consistent with the step pattern (the previous unweighted pattern divided by
 * (n+m) anyway, which length-biased the result).
 *
 * @param bandRatio - Band width as fraction of the longer sequence (default: DTW_BAND_RATIO).
 * @param startCoeff - First MFCC coefficient included in the per-frame Euclidean
 *   (default FEATURE_START_COEFF, i.e. c0 excluded).
 * @param edges Optionally rescore both edges along the same time alignment.
 * @returns Normalized DTW distance (total weighted cost / (n+m)). Lower = more similar.
 */
export function dtwDistance(
  seq1: number[][],
  seq2: number[][],
  bandRatio: number = DTW_BAND_RATIO,
  startCoeff: number = FEATURE_START_COEFF,
  edges?: AlignmentEdges,
): number {
  if (edges && !(edges.fraction > 0 && edges.fraction <= 0.5)) return Infinity;
  const whole = align(seq1, seq2, bandRatio, startCoeff, edges);
  if (!edges || !Number.isFinite(whole)) return whole;
  const edge = Math.ceil((seq1.length + seq2.length) * edges.fraction);
  const [opening, closing] = endCosts(seq1, seq2, edges.steps, startCoeff, edge, 0);
  return Math.max(whole * edges.fullWeight, opening, closing);
}

/** Compare the two halves of one alignment. Trimming the outer tenth on
 * each side keeps onset and endpoint uncertainty out of the comparison. */
export function halfDifference(a: number[][], b: number[][], steps: Uint8Array): number {
  const total = a.length + b.length;
  const distance = align(a, b, DTW_BAND_RATIO, FEATURE_START_COEFF, { steps });
  if (!Number.isFinite(distance)) return Infinity;
  const [first, second] = endCosts(a, b, steps, FEATURE_START_COEFF, Math.floor(total / 2), Math.floor(total / 10));
  return Math.abs(first - second);
}

function align(
  seq1: number[][], seq2: number[][], bandRatio: number, startCoeff: number, trace?: Trace,
): number {
  const n = seq1.length;
  const m = seq2.length;
  if (n === 0 || m === 0) return Infinity;

  // The band must be wide enough to account for both the ratio-based width
  // AND the length difference between sequences, otherwise the path cannot
  // reach (n-1, m-1) when sequences have different lengths.
  const lengthDiff = Math.abs(n - m);
  const bandWidth = Math.max(10, lengthDiff, Math.ceil(Math.max(n, m) * bandRatio));

  const seq1Zero = seq1[0];
  const seq2Zero = seq2[0];
  if (!seq1Zero || !seq2Zero) return Infinity;

  const steps = trace?.steps;
  if (steps && steps.length < n * m) return Infinity;

  // The path to any cell depends only on earlier rows and columns inside
  // this exact band. A width change requires starting from the origin.
  const prefix = trace?.prefix;
  const resume = prefix?.saved?.bandWidth === bandWidth ? prefix.saved : undefined;
  const row = resume?.row ?? new Float64Array(m).fill(Infinity);
  if (!resume) {
    // The origin is a diagonal step. Only horizontal moves follow in row 0.
    row[0] = 2 * euclidean(seq1Zero, seq2Zero, startCoeff);
    for (let j = 1; j < m && j <= bandWidth; j++) {
      const seq2j = seq2[j];
      if (!seq2j) continue;
      row[j] = row[j - 1] + euclidean(seq1Zero, seq2j, startCoeff);
    }
  }

  for (let i = resume?.count ?? 1; i < n; i++) {
    // Stop just before the endpoint-dependent tail. The earlier steps
    // stay in the same buffer so both edges can still be traced exactly.
    if (prefix && i === n - prefix.tail) {
      prefix.saved = { bandWidth, count: i, row: row.slice() };
    }
    const seq1i = seq1[i];
    if (!seq1i) continue;
    const jMin = Math.max(0, i - bandWidth);
    const jMax = Math.min(m - 1, i + bandWidth);
    // A NaN band has no reachable cells beyond the origin.
    if (!(jMin <= jMax)) return Infinity;

    let left = Infinity;
    let diagonal = jMin === 0 ? Infinity : row[jMin - 1];

    for (let j = jMin; j <= jMax; j++) {
      const above = row[j];
      const seq2j = seq2[j];
      if (seq2j) {
        const cost = euclidean(seq1i, seq2j, startCoeff);
        left = Math.min(above + cost, left + cost, diagonal + 2 * cost);
        if (steps) steps[i * m + j] = left === diagonal + 2 * cost ? 2 : left === above + cost ? 1 : 0;
      } else {
        left = Infinity;
      }
      row[j] = left;
      diagonal = above;
    }
  }

  // Normalize by total step weight (n + m), which the symmetric pattern above
  // makes exact regardless of how many diagonal vs. straight moves the path took.
  return row[m - 1] / (n + m);
}

function endCosts(
  seq1: number[][], seq2: number[][], steps: Uint8Array, startCoeff: number, edge: number, margin: number,
): [number, number] {
  const n = seq1.length;
  const m = seq2.length;
  // Position along a symmetric path is the number of consumed frames
  // across both takes. A diagonal step can straddle an edge by one frame.
  let opening = 0;
  let closing = 0;
  let i = n - 1;
  let j = m - 1;
  while (i >= 0 && j >= 0) {
    const step = i === 0 ? (j === 0 ? 2 : 0) : j === 0 ? 1 : steps[i * m + j];
    const weight = step === 2 ? 2 : 1;
    const cost = euclidean(seq1[i]!, seq2[j]!, startCoeff);
    const position = i + j + 2;
    opening += cost * Math.max(0, Math.min(position, edge) - Math.max(position - weight, margin));
    closing += cost * Math.max(0, Math.min(position, n + m - margin) - Math.max(position - weight, n + m - edge));
    if (step !== 0) i--;
    if (step !== 1) j--;
  }
  return [opening / (edge - margin), closing / (edge - margin)];
}

/** Use enrollment consistency as a bounded adjustment to absolute acoustic similarity. */
export function calibratedScore(distance: number, calibration: EngineCalibration): number {
  const estimatedMidpoint = calibration.mu + SCORE_MIDPOINT_Z * calibration.sigma;
  if (!Number.isFinite(estimatedMidpoint)) return uncalibratedScore(distance);
  const midpoint = Math.max(MIN_CALIBRATED_MIDPOINT_DISTANCE, Math.min(UNCALIBRATED_MIDPOINT_DISTANCE, estimatedMidpoint));
  return matchScore(distance, midpoint);
}

/** Compare a single take or a set without a usable consistency estimate. */
export function uncalibratedScore(distance: number): number {
  return matchScore(distance, UNCALIBRATED_MIDPOINT_DISTANCE);
}

function matchScore(distance: number, midpoint: number): number {
  if (!Number.isFinite(distance)) return 0;
  if (distance === 0) return 1;
  return 1 / (1 + Math.exp(SCORE_SLOPE * (distance - midpoint)));
}
