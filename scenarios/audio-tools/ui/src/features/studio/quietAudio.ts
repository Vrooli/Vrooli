import { encodeWavFromPcm16, quietRetryGain, TARGET_SAMPLE_RATE } from "@vrooli/audio-capture-browser";
export { quietReviewSamples } from "@vrooli/audio-capture-browser";

export function amplifiedCopy(pcm: Int16Array, retry?: Int16Array): Blob {
  const gain = quietRetryGain(pcm);
  if (!gain) throw new RangeError("Outside the quiet retry range");
  // Quantizing before amplification costs up to half a step times the gain.
  if (retry && retry.length === pcm.length &&
      retry.every((sample, i) => Math.abs(sample - pcm[i]! * gain) <= Math.ceil(gain / 2))) {
    return encodeWavFromPcm16(retry, TARGET_SAMPLE_RATE);
  }
  return encodeWavFromPcm16(pcm.map(sample => sample * gain), TARGET_SAMPLE_RATE);
}
