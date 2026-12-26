import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { MfccDtwEngine } from "./engine";
import { MFCC_SAMPLE_RATE } from "./extractFromBytes";
import { DEFAULT_WAKE_WORD_THRESHOLD } from "./types";

const requestedFixtureRoot = process.env.WAKE_WORD_FIXTURE_ROOT;
const fixtureRoot = requestedFixtureRoot ?? join(dirname(fileURLToPath(import.meta.url)), "__fixtures__", "wakeword");
const haveFixtures = ["enroll", "same", "different"].every((name) => existsSync(join(fixtureRoot, name)));

function decodeWav16(bytes: Buffer): { pcm: Float32Array; sampleRate: number } {
  if (bytes.toString("ascii", 0, 4) !== "RIFF" || bytes.toString("ascii", 8, 12) !== "WAVE") {
    throw new Error("Expected RIFF/WAVE audio");
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  let sampleRate = 0;
  let dataOffset = -1;
  let dataLength = 0;
  let offset = 12;
  while (offset + 8 <= view.byteLength) {
    const id = String.fromCharCode(view.getUint8(offset), view.getUint8(offset + 1), view.getUint8(offset + 2), view.getUint8(offset + 3));
    const size = view.getUint32(offset + 4, true);
    const body = offset + 8;
    if (body + size > view.byteLength) throw new Error("Truncated WAV chunk");
    if (id === "fmt ") {
      if (size < 16 || view.getUint16(body, true) !== 1 ||
          view.getUint16(body + 2, true) !== 1 || view.getUint16(body + 14, true) !== 16) {
        throw new Error("Expected mono PCM16 WAV audio");
      }
      sampleRate = view.getUint32(body + 4, true);
    }
    if (id === "data") { dataOffset = body; dataLength = size; break; }
    offset = body + size + (size % 2);
  }
  if (sampleRate !== MFCC_SAMPLE_RATE) throw new Error(`Expected WAV at ${MFCC_SAMPLE_RATE} Hz`);
  if (dataOffset < 0 || dataLength < 2 || dataLength % 2 !== 0) throw new Error("Invalid PCM16 data chunk");
  const pcm = new Float32Array(Math.floor(dataLength / 2));
  for (let i = 0; i < pcm.length; i++) pcm[i] = view.getInt16(dataOffset + i * 2, true) / 32_768;
  return { pcm, sampleRate };
}

function readDirectory(name: string) {
  return readdirSync(join(fixtureRoot, name)).filter((file) => file.endsWith(".wav")).sort().map((file) => {
    const decoded = decodeWav16(readFileSync(join(fixtureRoot, name, file)));
    return { file, ...decoded };
  });
}

describe.skipIf(!requestedFixtureRoot && !haveFixtures)("external speech-fixture wake-word separation", () => {
  it("scores same-word recordings above different-word recordings", () => {
    expect(haveFixtures, `Expected enroll, same and different directories in ${fixtureRoot}`).toBe(true);
    const engine = new MfccDtwEngine();
    const enroll = readDirectory("enroll");
    const same = readDirectory("same");
    const different = readDirectory("different");
    expect(enroll.length).toBeGreaterThanOrEqual(3);
    expect(same.length).toBeGreaterThan(0);
    expect(different.length).toBeGreaterThan(0);
    const templates = enroll.map(({ pcm, sampleRate }) => engine.extractFeatures(pcm, sampleRate));
    const calibration = engine.calibrate(templates);
    expect(calibration).not.toBeNull();
    const results = (samples: ReturnType<typeof readDirectory>) => samples.map(({ file, pcm, sampleRate }) => {
      const start = performance.now();
      const candidate = engine.extractFeatures(pcm, sampleRate);
      const result = engine.compareBest(candidate, templates, DEFAULT_WAKE_WORD_THRESHOLD, calibration);
      return { file, ...result, ms: Number((performance.now() - start).toFixed(2)) };
    });
    const startCpu = process.cpuUsage();
    const positives = results(same);
    const negatives = results(different);
    const cpu = process.cpuUsage(startCpu);
    const sameScores = positives.map(({ score }) => score).sort((a, b) => a - b);
    const differentScores = negatives.map(({ score }) => score);
    const sameMedian = sameScores[Math.floor(sameScores.length / 2)] ?? 0;
    const differentMax = Math.max(...differentScores);
    const scores = JSON.stringify({
      threshold: DEFAULT_WAKE_WORD_THRESHOLD,
      accepted: positives.filter(({ isMatch }) => isMatch).length,
      falseAccepts: negatives.filter(({ isMatch }) => isMatch).length,
      sameMedian, differentMax,
      audioSeconds: [...same, ...different].reduce((sum, clip) => sum + clip.pcm.length / clip.sampleRate, 0),
      cpuMs: (cpu.user + cpu.system) / 1_000,
      positives, negatives,
    });
    console.info("[wake-word fixture]", scores);
    expect(sameMedian, scores).toBeGreaterThanOrEqual(0.8);
    expect(differentMax, scores).toBeLessThanOrEqual(0.4);
    expect(sameMedian - differentMax, scores).toBeGreaterThanOrEqual(0.3);
  });
});
