// DOC: docs/internal/SEAMS.md#wake-word-engine-seam
//
// Endpoint silence trimming. Enrollment records the whole button-hold (leading
// + trailing silence) while the passive path captures from VAD onset; mismatched
// silence padding inflates the DTW path and the (n+m) normalization divisor,
// destabilizing scores. Trimming uniformly inside extractFeatures (every
// consumer goes through it) removes that mismatch with a single seam.

/** Frame size (ms) for the RMS energy gate. */
const TRIM_FRAME_MS = 10;
/** Keep one frame on either side of the detected speech for consonant onsets. */
const TRIM_MARGIN_MS = 10;
/** Active-frame threshold = noise floor × this multiplier. */
const TRIM_FLOOR_MULTIPLIER = 3;
/** Ignore endpoint energy below this share of a strong frame's RMS. */
const TRIM_PEAK_RATIO = 0.06;
/** Absolute minimum RMS for an "active" frame — guards near-silent clips. */
const TRIM_ABS_MIN_RMS = 1e-4;
/** Below this many frames the clip is too short to trim meaningfully. */
const TRIM_MIN_FRAMES = 3;

/**
 * Trim leading/trailing silence from a mono PCM clip using a per-clip relative
 * noise-floor gate. Returns a copy spanning the first→last active frame plus a
 * small margin. If no frame exceeds the gate (the whole clip reads as silence),
 * the input is returned unchanged so downstream feature extraction never gets an
 * empty buffer.
 */
export function trimSilence(pcm: Float32Array, sampleRate: number): Float32Array {
  const { start, end } = speechBounds(pcm, sampleRate);
  return start === 0 && end === pcm.length ? pcm : pcm.slice(start, end);
}

/** Sample coordinates of the same speech range used for feature extraction. */
export function speechBounds(pcm: Float32Array, sampleRate: number): { start: number; end: number } {
  const frameLen = Math.max(1, Math.floor((TRIM_FRAME_MS / 1000) * sampleRate));
  const numFrames = Math.floor(pcm.length / frameLen);
  if (numFrames < TRIM_MIN_FRAMES) return { start: 0, end: pcm.length };

  const rms = new Float64Array(numFrames);
  for (let f = 0; f < numFrames; f++) {
    const start = f * frameLen;
    let sum = 0;
    for (let i = 0; i < frameLen; i++) {
      const v = pcm[start + i] ?? 0;
      sum += v * v;
    }
    rms[f] = Math.sqrt(sum / frameLen);
  }

  // Relative-to-peak gating keeps quiet digital tails and quiet filtered tails
  // from contributing different amounts of silence to the same phrase.
  const sorted = Array.from(rms).sort((a, b) => a - b);
  const floor = sorted[Math.floor(sorted.length * 0.15)] ?? 0;
  const peak = sorted[Math.floor(sorted.length * 0.95)] ?? 0;
  const threshold = Math.max(floor * TRIM_FLOOR_MULTIPLIER, peak * TRIM_PEAK_RATIO, TRIM_ABS_MIN_RMS);

  let firstActive = -1;
  let lastActive = -1;
  for (let f = 0; f < numFrames; f++) {
    if ((rms[f] ?? 0) >= threshold) {
      if (firstActive < 0) firstActive = f;
      lastActive = f;
    }
  }

  // Whole clip below the gate — cannot separate speech from silence; leave as-is
  // to avoid returning empty features.
  if (firstActive < 0) return { start: 0, end: pcm.length };

  const marginFrames = Math.ceil(TRIM_MARGIN_MS / TRIM_FRAME_MS);
  const startFrame = Math.max(0, firstActive - marginFrames);
  const endFrame = Math.min(numFrames - 1, lastActive + marginFrames);

  return { start: startFrame * frameLen, end: Math.min(pcm.length, (endFrame + 1) * frameLen) };
}
