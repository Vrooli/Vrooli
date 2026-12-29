/** Canonical capture format shared by browser dictation transports. */
export const TARGET_SAMPLE_RATE = 16_000;

/** Convert normalized Float32 samples to signed 16-bit PCM. */
export function floatTo16BitPCM(input: Float32Array, retry?: QuietPcmRetry): Int16Array {
  const out = new Int16Array(input.length);
  for (let i = 0; i < input.length; i++) {
    out[i] = floatSampleTo16Bit(input[i] ?? 0, retry);
  }
  return out;
}

function floatSampleTo16Bit(value: number, retry?: QuietPcmRetry): number {
  retry?.append(value);
  let sample = value;
  if (sample > 1) sample = 1;
  else if (sample < -1) sample = -1;
  return sample < 0 ? Math.round(sample * 0x8000) : Math.round(sample * 0x7fff);
}

const quietPeakLimit = 2048;
const maxQuietSamples = 30 * TARGET_SAMPLE_RATE;
const width = TARGET_SAMPLE_RATE / 20; // 50 ms level windows

/** A local-only review copy. The wire, journal and download keep the original. */
export interface QuietRetryPlan {
  readonly amplified: Int16Array;
  readonly automatic: boolean;
}

/** Measure peak, RMS and modulation together. Incomplete windows contribute
 * to the gain limit but never count as evidence of speech. */
function assessSignal(pcm: Int16Array) {
  const windows = pcm.length >= TARGET_SAMPLE_RATE / 2 && pcm.length <= maxQuietSamples
    ? Math.floor(pcm.length / width) : 0;
  const energy = new Float64Array(windows);
  const changes = new Float64Array(windows);
  let peak = 0, total = 0, difference = 0, curvature = 0;
  let previous = pcm[0]!, lastDelta = 0;
  for (let i = 0; i < windows; i++) {
    let sum = 0, delta = 0;
    for (let j = i * width; j < (i + 1) * width; j++) {
      const sample = pcm[j]!;
      peak = Math.max(peak, Math.abs(sample));
      if (peak > quietPeakLimit) return;
      sum += sample * sample;
      const step = sample - previous;
      delta += step * step;
      curvature += (step - lastDelta) ** 2;
      lastDelta = step;
      previous = sample;
    }
    energy[i] = sum;
    changes[i] = delta;
    total += sum;
    difference += delta;
  }
  let fullEnergy = total;
  for (let i = windows * width; i < pcm.length; i++) {
    const sample = pcm[i]!;
    peak = Math.max(peak, Math.abs(sample));
    if (peak > quietPeakLimit) return;
    fullEnergy += sample * sample;
  }
  if (!peak || (peak > 256 && fullEnergy > pcm.length * 128 ** 2)) return;
  const gain = Math.min(32, Math.floor(8192 / peak));
  const automatic = windows > 0 && hasSpeechContrast(energy, changes, total, difference, curvature);
  return { gain, automatic };
}

function hasSpeechContrast(energy: Float64Array, changes: Float64Array, total: number, difference: number, curvature: number): boolean {
  // A changing envelope alone can be mechanical rumble. At 16 kHz a
  // sinusoid below about 76 Hz has less than 3% first-difference RMS.
  // Keep the original audio available for manual retry in this range.
  if (difference <= 0.03 ** 2 * total) return false;
  if (hasLevelContrast(energy, "signal")) {
    // Footfalls can modulate the low end while a steady broadband floor
    // accounts for the higher frequencies. Require modulation there too.
    // Second differences distinguish that floor from a smooth voiced tone.
    const rumbleWithNoise = difference <= 0.15 ** 2 * total && curvature > 0.5 ** 2 * difference;
    return !rumbleWithNoise || hasLevelContrast(changes, "background");
  }

  // Steady low-frequency rumble can mask the level changes of quiet speech.
  // Only consider first differences when their RMS is small relative to the
  // original. Require stronger modulation for this second route to review.
  return difference <= 0.35 ** 2 * total && hasLevelContrast(changes, "difference");
}

function hasLevelContrast(energy: Float64Array, kind: "signal" | "difference" | "background"): boolean {
  // Digital padding and dropped frames provide no evidence of modulation.
  // Keep the original minimum support even when most windows are silent.
  energy.sort();
  const first = energy.findIndex(value => value > 0);
  const trim = Math.floor(energy.length / 10);
  const upper = energy.length - 1 - trim;
  // A background veto needs sustained noise. Sparse edges in otherwise
  // constant samples cannot establish a floor.
  if (first < 0 || first + trim >= upper) return kind === "background";
  const low = energy[first + trim]!;
  const high = energy[upper]!;
  // A moving noise floor can exceed the ordinary 4x power threshold
  // even without speech. Require 5x here (about 7 dB) for automatic review.
  if (kind === "background") return high > 5 * low;
  if (kind === "difference") return high > 4 ** 2 * Math.max(width, low);
  if (high > 2 ** 2 * Math.max(width, low)) return true;
  // Near the PCM rounding floor, require 4x RMS contrast against both
  // the observed floor and ideal uniform rounding noise (variance 1/12).
  // First differences have different noise statistics.
  return high > 4 ** 2 * Math.max(width / 12, low);
}

const frame = TARGET_SAMPLE_RATE / 50;
const boundary = TARGET_SAMPLE_RATE / 10;

// A button tap can straddle two aligned frames. Slide one 20 ms frame
// just far enough to contain the whole peak, counting from the near edge.
function tapFrame(pcm: Int16Array, trailing: boolean): number | undefined {
  const edge = trailing ? pcm.subarray(-boundary) : pcm.subarray(0, boundary);
  const first = edge.findIndex(sample => Math.abs(sample) > 256);
  if (first < 0) return;
  let last = edge.length - 1;
  while (Math.abs(edge[last]!) <= 256) last--;
  if (last - first >= frame || !edge.subarray(first, last + 1).some(sample => Math.abs(sample) > 2048)) return;
  const distance = trailing ? boundary - 1 - last : first;
  const offset = Math.floor(distance / frame) * frame;
  return trailing
    ? pcm.length - boundary + Math.min(first, boundary - offset - frame)
    : Math.max(offset, last + 1 - frame);
}

export function quietReviewSamples(pcm: Int16Array): Int16Array | undefined {
  return quietReviewPlan(pcm)?.body;
}

// Preserve the single-purpose probes used by existing diagnostics.
export function quietRetryGain(pcm: Int16Array): number {
  return assessSignal(pcm)?.gain ?? 0;
}

export function shouldAutoRetryQuiet(pcm: Int16Array): boolean {
  return assessSignal(pcm)?.automatic ?? false;
}

function quietReviewPlan(pcm: Int16Array) {
  const signal = assessSignal(pcm);
  if (signal) return { ...signal, body: pcm, cuts: [] as number[] };
  if (pcm.length < TARGET_SAMPLE_RATE / 2 + frame || pcm.length > maxQuietSamples) return;
  const cuts = [tapFrame(pcm, false), tapFrame(pcm, true)].filter((n): n is number => n !== undefined);
  if (!cuts.length) return;
  const body = withoutTaps(pcm, cuts);
  // Any additional peak rules out recovery. With both edges removed, also
  // require the retained signal to pass the quiet speech contrast check.
  const trimmed = assessSignal(body);
  if (trimmed?.gain !== 32 || (cuts.length === 2 && !trimmed.automatic)) return;
  return { ...trimmed, body, cuts };
}

function withoutTaps(pcm: Int16Array, cuts: readonly number[]): Int16Array {
  if (!cuts.length) return pcm;
  const body = new Int16Array(pcm.length - frame * cuts.length);
  let start = 0;
  for (const [index, cut] of cuts.entries()) {
    body.set(pcm.subarray(start, cut), start - index * frame);
    start = cut + frame;
  }
  body.set(pcm.subarray(start), start - cuts.length * frame);
  return body;
}

/** Prepare the review once, using only precision samples that round back to
 * the exact retained take. A digital-only source needs no parallel capture. */
export function prepareQuietRetry(pcm: Int16Array, precision?: Float32Array): QuietRetryPlan | undefined {
  const plan = quietReviewPlan(pcm);
  if (!plan) return;
  const { body, gain, automatic, cuts } = plan;
  if (!precision) return { amplified: body.map(sample => sample * gain), automatic };
  if (precision.length !== pcm.length) return;
  const amplified = new Int16Array(body.length);
  let skipped = 0;
  for (let i = 0; i < pcm.length; i++) {
    if (i === cuts[skipped]) {
      i += frame - 1;
      skipped++;
      continue;
    }
    const sample = precision[i]!;
    if (!Number.isFinite(sample) || floatSampleTo16Bit(sample) !== pcm[i]) return;
    amplified[i - skipped * frame] = floatSampleTo16Bit(sample * gain);
  }
  return { amplified, automatic };
}

/** In-memory retry only. Never replace journal, archive or wire samples. */
export class QuietPcmRetry {
  private samples = new Float32Array(1024);
  private length = 0;
  private possibleRelease = -1;

  append(value: number): void {
    if (this.length < 0) return;
    // A loud sample outside the leading edge can only be a release
    // tap while it is still within the final 100 ms of the recording.
    if (this.length >= boundary && this.possibleRelease < 0 && Math.abs(value) > (quietPeakLimit + 1) / 32768) {
      this.possibleRelease = this.length;
    }
    if (!Number.isFinite(value) || this.length >= maxQuietSamples ||
        (this.possibleRelease >= 0 && this.length - this.possibleRelease >= boundary)) {
      this.clear();
      return;
    }
    if (this.length === this.samples.length) {
      const larger = new Float32Array(Math.min(maxQuietSamples, this.length * 2));
      larger.set(this.samples);
      this.samples = larger;
    }
    this.samples[this.length++] = value;
  }

  clear(): void {
    this.samples = new Float32Array(0);
    this.length = -1;
  }

  take(original: Int16Array): QuietRetryPlan | undefined {
    try {
      if (this.length !== original.length) return;
      return prepareQuietRetry(original, this.samples.subarray(0, this.length));
    } finally {
      this.clear();
    }
  }
}

/** Linear downsampling only; callers must not silently upsample capture. */
export function downsample(frame: Float32Array, fromRate: number, toRate: number): Float32Array {
  if (fromRate === toRate) return frame;
  if (toRate > fromRate) throw new Error(`Cannot upsample: ${fromRate} -> ${toRate}`);
  const ratio = fromRate / toRate;
  const output = new Float32Array(Math.ceil(frame.length / ratio));
  for (let i = 0; i < output.length; i++) {
    const source = i * ratio;
    const floor = Math.floor(source);
    const ceil = Math.min(floor + 1, frame.length - 1);
    const fraction = source - floor;
    output[i] = (frame[floor] ?? 0) * (1 - fraction) + (frame[ceil] ?? 0) * fraction;
  }
  return output;
}

/** Normalize a browser capture frame to the wire's 16 kHz mono s16le format. */
export function frameToCanonicalPcm16(frame: Float32Array, captureRate: number): Int16Array {
  return floatTo16BitPCM(captureRate === TARGET_SAMPLE_RATE ? frame : downsample(frame, captureRate, TARGET_SAMPLE_RATE));
}

/**
 * Stateful linear downsampler for browser callback frames. Audio callbacks do
 * not generally end on a resampling phase boundary; resetting `downsample()`
 * for every callback duplicates/omits samples and introduces discontinuities
 * at each boundary. The stream transport owns one instance per turn so the
 * wire remains a continuous canonical PCM sequence.
 */
export class StreamingPcm16Resampler {
  constructor(private readonly retry?: QuietPcmRetry) {}
  private captureRate = TARGET_SAMPLE_RATE;
  private lastSample?: number;
  private inputSamples = 0;
  private outputSamples = 0;

  reset(): void {
    this.captureRate = TARGET_SAMPLE_RATE;
    this.lastSample = undefined;
    this.inputSamples = 0;
    this.outputSamples = 0;
  }

  /**
   * Finish the input interval without extrapolating past its length. At most
   * one grid point still needs the final source sample held in place. Count
   * from the input interval so interpolation's floating-point phase cannot
   * add a sample when the next grid point lies exactly at the end.
   */
  finish(): Int16Array {
    const end = Math.ceil(this.inputSamples * TARGET_SAMPLE_RATE / this.captureRate);
    const lastSample = this.lastSample;
    const tail = lastSample !== undefined && this.outputSamples < end
      ? Int16Array.of(floatSampleTo16Bit(lastSample, this.retry))
      : new Int16Array(0);
    this.reset();
    return tail;
  }

  process(frame: Float32Array, captureRate: number): Int16Array {
    if (!Number.isFinite(captureRate) || captureRate <= 0 || captureRate < TARGET_SAMPLE_RATE) {
      throw new Error(`Unsupported capture sample rate: ${captureRate}`);
    }
    if (captureRate === TARGET_SAMPLE_RATE) {
      if (this.captureRate === TARGET_SAMPLE_RATE) return floatTo16BitPCM(frame, this.retry);
      const tail = this.finish();
      const canonical = floatTo16BitPCM(frame, this.retry);
      return concatInt16([tail, canonical]);
    }
    if (captureRate !== this.captureRate) {
      const tail = this.finish();
      this.captureRate = captureRate;
      const output = this.processResampledFrame(frame);
      return concatInt16([tail, output]);
    }

    return this.processResampledFrame(frame);
  }

  private processResampledFrame(frame: Float32Array): Int16Array {
    if (frame.length === 0) return new Int16Array(0);
    // Keep phase in integer ticks for integer capture rates. Every output
    // needs two source samples, so defer points at the last sample to the
    // next callback or finish(). Only one previous value can be needed.
    const ticks = this.outputSamples * this.captureRate - this.inputSamples * TARGET_SAMPLE_RATE;
    this.inputSamples += frame.length;
    const end = Math.ceil((this.inputSamples - 1) * TARGET_SAMPLE_RATE / this.captureRate);
    const output = new Int16Array(end - this.outputSamples);
    const stride = this.captureRate / TARGET_SAMPLE_RATE;
    // Integer ratios (including 48 kHz) need no interpolation.
    if (Number.isInteger(stride)) {
      let index = ticks / TARGET_SAMPLE_RATE;
      for (let i = 0; i < output.length; i++, index += stride) {
        output[i] = floatSampleTo16Bit(index < 0 ? this.lastSample! : frame[index]!, this.retry);
      }
    } else {
      let phase = ticks;
      for (let i = 0; i < output.length; i++, phase += this.captureRate) {
        const position = phase / TARGET_SAMPLE_RATE;
        const index = Math.floor(position);
        const left = index < 0 ? this.lastSample! : frame[index]!;
        const fraction = position - index;
        const value = Math.fround(left * (1 - fraction) + frame[index + 1]! * fraction);
        output[i] = floatSampleTo16Bit(value, this.retry);
      }
    }
    this.outputSamples = end;
    this.lastSample = frame[frame.length - 1];
    return output;
  }
}

export function concatInt16(chunks: Int16Array[]): Int16Array {
  let length = 0;
  for (const chunk of chunks) length += chunk.length;
  const output = new Int16Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    output.set(chunk, offset);
    offset += chunk.length;
  }
  return output;
}

function writeASCII(view: DataView, offset: number, text: string): void {
  for (let i = 0; i < text.length; i++) view.setUint8(offset + i, text.charCodeAt(i));
}

/** Build a standard mono s16le WAV container for declared unary recovery. */
export function pcm16ToWavBuffer(pcm: Int16Array, sampleRate: number): ArrayBuffer {
  const dataLength = pcm.length * 2;
  const output = new ArrayBuffer(44 + dataLength);
  const view = new DataView(output);
  writeASCII(view, 0, "RIFF");
  view.setUint32(4, 36 + dataLength, true);
  writeASCII(view, 8, "WAVE");
  writeASCII(view, 12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  writeASCII(view, 36, "data");
  view.setUint32(40, dataLength, true);
  let offset = 44;
  for (let i = 0; i < pcm.length; i++, offset += 2) view.setInt16(offset, pcm[i] ?? 0, true);
  return output;
}

export function encodeWavFromPcm16(pcm: Int16Array, sampleRate: number): Blob {
  return new Blob([pcm16ToWavBuffer(pcm, sampleRate)], { type: "audio/wav" });
}
