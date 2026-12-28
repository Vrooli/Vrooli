import { expect, it, vi } from "vitest";
import { concatInt16, shouldAutoRetryQuiet, quietRetryGain, QuietPcmRetry, StreamingPcm16Resampler } from "./pcm";
import { createPcmProviderFixture } from "../test/pcmProviderFixture";
import { FakeVoiceTransport } from "../test/fakeVoiceTransport";

it("preserves sub-step speech only in the retry, across rate changes and tails", () => {
  const retry = new QuietPcmRetry();
  const stream = new StreamingPcm16Resampler(retry);
  const control = new StreamingPcm16Resampler();
  const amplified = new StreamingPcm16Resampler();
  const expected: Int16Array[] = [];
  const raw: Int16Array[] = [];
  for (const rate of [48000, 44100, 16000, 44100]) {
    const x = Float32Array.of(0.25, -1.25, 2, 1.25).map(v => v / 32768);
    raw.push(stream.process(x, rate));
    expect(raw.at(-1)).toEqual(control.process(x, rate));
    expected.push(amplified.process(x.map(v => v * 32), rate));
  }
  raw.push(stream.finish());
  expected.push(amplified.finish());
  const original = concatInt16(raw);
  expect(original[0]).toBe(0);
  expect(retry.take(original)).toEqual(concatInt16(expected));
  expect(retry.take(original)).toBeUndefined();
});

it("drops invalid, loud, silent, incomplete and oversized copies", () => {
  for (const x of [Float32Array.of(NaN, .001), Float32Array.of(.1,.001), new Float32Array(8),
    new Float32Array(480001).fill(.001)]) {
    const retry = new QuietPcmRetry();
    const pcm = new StreamingPcm16Resampler(retry).process(x, 16000);
    expect(retry.take(pcm)).toBeUndefined();
  }
  const retry = new QuietPcmRetry();
  const stream = new StreamingPcm16Resampler(retry);
  stream.process(Float32Array.of(.001),16000);
  expect(retry.take(Int16Array.of(8))).toBeUndefined();
});


it.each([true, false])("leaves transport unchanged with quiet retry enabled = %s", async quietRetry => {
  const fixture = createPcmProviderFixture();
  try {
    const provider = fixture.createProvider({ quietRetry, wireBatchSamples: 800 });
    await provider.start();
    await vi.advanceTimersByTimeAsync(1);
    fixture.onFrame?.(new Float32Array(800).fill(-1.25 / 32768), 16000);
    await vi.advanceTimersByTimeAsync(101);
    provider.stop();
    const packet = FakeVoiceTransport.instances[0]!.sendAudio.mock.calls[0]![0].audio;
    expect(new Int16Array(packet.buffer, packet.byteOffset, 800)).toEqual(new Int16Array(800).fill(-1));
    expect(provider.getLastTurnAudio()?.quietRetry).toEqual(quietRetry ? new Int16Array(800).fill(-40) : undefined);
  } finally {
    fixture.dispose();
  }
});

it.each([
  [31999, true, undefined, false],
  [31999, true, undefined, true],
  [32000, true, "Vrooli.", true],
  [32000, true, "Vrooli.", false],
  [32000, false, undefined, false],
] as const)("pins quiet retry hints at %i samples with local vocabulary support %s, tap %s", async (samples, local, expected, tap) => {
  const transport = new FakeVoiceTransport();
  if (local) Object.assign(transport, { localDictationVocabulary: true });
  const fixture = createPcmProviderFixture({ transport });
  try {
    const provider = fixture.createProvider({ quietRetry: true, dictation: true, vocabulary: "Vrooli." });
    await provider.start();
    await vi.advanceTimersByTimeAsync(1);
    const audio = new Float32Array(samples + (tap ? 320 : 0)).fill(32 / 32768);
    if (tap) audio.fill(.25, 0, 240);
    fixture.onFrame?.(audio, 16000);
    provider.stop();
    expect(provider.getLastTurnAudio()?.quietRetry).toHaveLength(samples);
    expect(provider.getLastTurnAudio()?.initialPrompt).toBe(expected);
    expect(provider.exportDiagnostic()).not.toContain("Vrooli.");
  } finally {
    fixture.dispose();
  }
});

it.each([[256, 32], [257, 31], [1036, 7], [2048, 4], [2049, 0]])("bounds recovery gain for a quiet turn peaking at %i", (peak, gain) => {
  const x = new Float32Array(1024).fill(-1.25 / 32768);
  x[10] = -peak / 32768;
  const retry = new QuietPcmRetry();
  const original = new StreamingPcm16Resampler(retry).process(x, 16000);
  expect(quietRetryGain(original)).toBe(gain);
  const copy = retry.take(original);
  if (!gain) expect(copy).toBeUndefined();
  else {
    expect(copy?.[10]).toBe(-peak * gain);
    expect(copy?.[0]).toBe(Math.round(-1.25 * gain));
  }
  expect(original[10]).toBe(-peak);
  expect(quietRetryGain(new Int16Array(1024).fill(257))).toBe(0);
});

it("keeps steady noise, isolated clicks and dropouts manual but permits changing speech levels", () => {
  const pcm = new Int16Array(8000).fill(80);
  expect(shouldAutoRetryQuiet(pcm)).toBe(false);
  pcm[0] = 1000;
  pcm.fill(0, 800, 1600);
  expect(shouldAutoRetryQuiet(pcm)).toBe(false);
  pcm.fill(20, 1600, 3200);
  expect(shouldAutoRetryQuiet(pcm)).toBe(true);
  expect(shouldAutoRetryQuiet(pcm.subarray(1))).toBe(false);
  expect(shouldAutoRetryQuiet(new Int16Array(480001))).toBe(false);
});

it("does not mistake digital padding or repeated capture gaps for level changes", () => {
  const pcm = new Int16Array(16000).fill(80);
  pcm.fill(0, 0, 3200);
  expect(shouldAutoRetryQuiet(pcm)).toBe(false);
  pcm.fill(0, 6400, 9600);
  expect(shouldAutoRetryQuiet(pcm)).toBe(false);
  pcm.fill(20, 9600, 12800);
  // Changes in DC offset alone are still not speech. Keep the same gaps
  // and levels, this time on a 400 Hz square wave.
  expect(shouldAutoRetryQuiet(pcm)).toBe(false);
  const voiced = pcm.map((sample, i) => i % 40 < 20 ? sample : -sample);
  expect(shouldAutoRetryQuiet(voiced)).toBe(true);
});

it("keeps modest background modulation manual while retaining quiet retry", () => {
  // Alternate 50 ms windows to exercise the RMS boundary at both gains.
  for (const level of [16, 120]) {
    const pcm = new Int16Array(16000);
    for (const delta of [-1, 0, 1]) {
      for (let i = 0; i < pcm.length; i++) {
        const amplitude = Math.floor(i / 800) % 2 ? level : 2 * level + delta;
        pcm[i] = i % 2 ? amplitude : -amplitude;
      }
      expect(quietRetryGain(pcm)).toBeGreaterThan(0);
      expect(shouldAutoRetryQuiet(pcm)).toBe(delta > 0);
    }
  }
});

it("recovers modulated upper frequencies under steady rumble without changing recorded audio", () => {
  const signal = (speech: number, carrier = 85) => Int16Array.from({ length: 16000 }, (_, i) => {
    const phase = 2 * Math.PI * i / 16000;
    return Math.round(140 * Math.sin(carrier * phase) +
      (Math.floor(i / 1600) % 2 ? speech : 0) * Math.sin(2400 * phase));
  });
  const masked = signal(48);
  const copy = masked.slice();
  expect(shouldAutoRetryQuiet(signal(0))).toBe(false);
  expect(shouldAutoRetryQuiet(signal(48, 1600))).toBe(false);
  expect(shouldAutoRetryQuiet(masked)).toBe(true);
  expect(masked).toEqual(copy);
});

it("keeps modulated sub-bass manual while allowing a voice above it", () => {
  const masked = (voice: number) => Int16Array.from({ length: 32000 }, (_, i) => {
    const phase = 2 * Math.PI * i / 16000;
    return Math.round((100 + 70 * Math.sin(3 * phase)) * Math.sin(50 * phase)
      + voice * Math.sin(800 * phase));
  });
  const hum = masked(0);
  expect(quietRetryGain(hum)).toBeGreaterThan(0);
  expect(shouldAutoRetryQuiet(hum)).toBe(false);
  expect(shouldAutoRetryQuiet(masked(25))).toBe(true);
});

it.each([{positions:[635]}, {positions:[15360]}, {positions:[635, 15360]}])("preserves sub-step precision around taps %j", ({positions}) => {
  const retry = new QuietPcmRetry();
  const x = Float32Array.from({length:16000}, (_, i) => (i % 2 ? 1 : -1) * (i < 8000 ? 3.25 : 45.25) / 32768);
  for (const start of positions) x.fill(.2, start, start + 240);
  const original = new StreamingPcm16Resampler(retry).process(x, 16000);
  const saved = original.slice();
  const copy = retry.take(original);
  expect(copy?.length).toBe(x.length - 320 * positions.length);
  expect(copy?.every(v => Math.abs(v) === 104 || Math.abs(v) === 1448)).toBe(true);
  expect(original).toEqual(saved);
  expect(retry.take(original)).toBeUndefined();
});

it("requires strong contrast for speech near the PCM rounding floor", () => {
  const signal = (step: number, high: number) => Int16Array.from({ length: 16000 }, (_, i) => {
    const amplitude = i < 8000 ? (i % step === 0 ? 1 : 0) : high;
    return i % 40 < 20 ? amplitude : -amplitude;
  });
  expect(shouldAutoRetryQuiet(signal(8, 2))).toBe(true);
  expect(shouldAutoRetryQuiet(signal(4, 2))).toBe(false);
  expect(shouldAutoRetryQuiet(signal(32, 1))).toBe(false);
});

it("keeps steady broadband noise under changing footfall pressure manual", () => {
  let seed = 73;
  const noise = Int16Array.from({ length: 32000 }, (_, i) => {
    const phase = 2 * Math.PI * i / 16000;
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    return Math.round((100 + 70 * Math.sin(3 * phase)) * Math.sin(50 * phase)
      + 8 * (seed / 2 ** 32 - 0.5));
  });
  expect(quietRetryGain(noise)).toBeGreaterThan(0);
  expect(shouldAutoRetryQuiet(noise)).toBe(false);
  expect(shouldAutoRetryQuiet(concatInt16([new Int16Array(8000), noise]))).toBe(false);
  const voice = noise.map((v, i) => v + (i % 3200 < 1600 ? 12 * Math.sin(i) : 0));
  expect(shouldAutoRetryQuiet(voice)).toBe(true);
});
