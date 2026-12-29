import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { afterEach, expect, it, vi } from "vitest";

import type { PcmCapture } from "../src/pcmCapture";
import { getActiveMicLeases } from "../src/voice/micOwnership";
import { MfccDtwEngine } from "../src/voice/wakeword/engine";
import { PassiveListener, type WakeWordCaptureHandoff } from "../src/voice/wakeword/passiveListener";
import { DEFAULT_WAKE_WORD_THRESHOLD, type WakeWordTemplate } from "../src/voice/wakeword/types";

const phases = [0, 17, 35, 52];
const rate = 16_000;
const samplesPerMs = rate / 1000;
type Cut = number | null;
type Example = { id: string; audio: string; command: boolean; cuts: Cut[] };
type Profile = { cohort: string; id: string; enroll: string[]; examples: Example[] };
const digest = (bytes: Buffer) => createHash("sha256").update(bytes).digest("hex");

function loadPcm(dir: string, hash: string) {
  if (!/^[a-f0-9]{64}$/.test(hash)) throw Error("Invalid recording digest");
  const bytes = readFileSync(join(dir, hash + ".s16le"));
  if (!bytes.length || bytes.length % 2 || digest(bytes) !== hash) throw Error("Invalid PCM for " + hash);
  const pcm = new Float32Array(bytes.length / 2);
  for (let i = 0; i < pcm.length; i++) pcm[i] = bytes.readInt16LE(2 * i) / 32768;
  return pcm;
}

// Only the device and clock are simulated. Run real VAD, matching, lease transfer and capture.
function virtualMicrophone() {
  vi.spyOn(console, "info").mockImplementation(() => {});
  let now = 1000;
  let frame: FrameRequestCallback | undefined;
  const track = { kind: "audio", readyState: "live", muted: false, stop() {}, addEventListener() {}, removeEventListener() {} };
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [track] }) } });
  vi.spyOn(performance, "now").mockImplementation(() => now);
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { frame = cb; return 1; });
  vi.stubGlobal("cancelAnimationFrame", () => { frame = undefined; });
  return (length: number) => {
    now += length / samplesPerMs;
    const next = frame;
    frame = undefined;
    next?.(now);
  };
}

async function listen(
  engine: MfccDtwEngine, template: WakeWordTemplate, clip: Float32Array,
  phase: number, advance: ReturnType<typeof virtualMicrophone>,
) {
  const lead = (840 + phase) * samplesPerMs;
  const tick = 70 * samplesPerMs;
  const input = new Float32Array(lead + clip.length + rate);
  input.set(clip, lead);
  let latest: Float32Array = new Float32Array(128);
  let write!: (samples: Float32Array) => void;
  let claim: ReturnType<WakeWordCaptureHandoff["claim"]> | undefined;
  let capture: PcmCapture | undefined;
  const out: number[] = [];
  const listener = new PassiveListener({
    engine, template, captureCommand: true,
    audioContext: {
      sampleRate: rate, state: "running", createMediaStreamSource: () => ({ disconnect() {} }),
    } as unknown as AudioContext,
    seams: { createCapturePipeline: async (_ctx, _src, _ring, accept) => {
      write = accept!;
      const analyser = { fftSize: 128, getFloatTimeDomainData: (target: Float32Array) => target.set(latest) };
      return { analyser: analyser as unknown as AnalyserNode, nodes: [] };
    } },
    onWakeWordDetected: (_, handoff) => {
      claim = handoff?.claim();
      if (!claim) throw Error("Missing command handoff");
    },
    onError: message => { throw Error(message); },
  });
  try {
    await listener.start();
    for (let i = 0; i < input.length; i += tick) {
      const chunk = input.subarray(i, i + tick);
      write(chunk);
      if (chunk.length >= 128) latest = chunk.subarray(-128);
      advance(chunk.length);
      if (claim && !capture) capture = await claim.captureFactory(claim.lease.stream, samples => out.push(...samples));
    }
    if (!claim) return { cut: null, suffix: null };
    const start = input.length - out.length;
    if (!out.length || !out.every((sample, i) => input[start + i] === sample)) throw Error("Command audio changed");
    // A recognizer can reuse its result only for these exact, unmodified samples.
    const suffix = digest(Buffer.from(input.buffer, start * Float32Array.BYTES_PER_ELEMENT));
    return { cut: start - lead, suffix };
  } finally {
    capture?.stop();
    claim?.lease.release("manual-stop");
    listener.dispose();
    if (getActiveMicLeases().length) throw Error("Leaked microphone lease");
  }
}

function verdict(command: boolean, prior: Cut, current: Cut) {
  if (!command) return current === null ? "quiet" : "falseActivation";
  if (prior === null) return current === null ? "miss" : "gain";
  if (current === null) return "loss";
  return prior === current ? "retained" : "changedCut";
}

afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

it("separates new detections from changed handoffs, losses and false activations", () => {
  expect([verdict(true, null, 0), verdict(true, 0, 1), verdict(true, 0, null), verdict(false, null, 0)])
    .toEqual(["gain", "changedCut", "loss", "falseActivation"]);
});

const manifest = process.env.WAKE_REPLAY_PLAN;
it.skipIf(manifest === undefined && process.env.WAKE_REPLAY_OUT === undefined)("compares every command and control with the recorded handoff", async () => {
  if (!manifest) throw Error("WAKE_REPLAY_PLAN must name a manifest");
  const bytes = readFileSync(manifest);
  const load = (hash: string) => loadPcm(dirname(manifest), hash);
  const profiles: Profile[] = JSON.parse(bytes.toString());
  if (!Array.isArray(profiles) || !profiles.length) throw Error("No profiles");
  const advance = virtualMicrophone();
  const validId = (id: string) => typeof id === "string" && id.trim().length > 0;
  const engine = new MfccDtwEngine();
  const seen = new Set<string>();
  const counts: Record<string, Record<string, number>> = Object.create(null);
  const rows = [];
  const rejected = [];
  for (const { cohort, id, enroll, examples } of profiles) {
    if (!validId(cohort) || !validId(id) || !Array.isArray(enroll) || !enroll.length || !Array.isArray(examples) ||
        !examples.some(e => e.command) || !examples.some(e => !e.command)) throw Error("Incomplete profile");
    const samples = enroll.map(hash => engine.extractFeatures(load(hash), rate));
    const template = { label: id, updatedAt: "", samples, calibration: engine.calibrate(samples), threshold: DEFAULT_WAKE_WORD_THRESHOLD };
    const tally = counts[cohort] ??= {};
    for (const { id: example, audio, command, cuts } of examples) {
      const key = JSON.stringify([cohort, id, example]);
      if (!validId(example) || seen.has(key) || typeof command !== "boolean" || !Array.isArray(cuts) || cuts.length !== phases.length)
        throw Error("Invalid or duplicate example " + key);
      seen.add(key);
      const clip = load(audio);
      for (const [index, phase] of phases.entries()) {
        const prior = cuts[index];
        if (prior !== null && (!command || !Number.isSafeInteger(prior))) throw Error("Invalid reference cut " + key);
        const { cut, suffix } = await listen(engine, template, clip, phase, advance);
        const result = verdict(command, prior, cut);
        const row = { cohort, id, example, phase, prior, cut, suffix, result };
        rows.push(row);
        tally[result] = (tally[result] ?? 0) + 1;
        if (result === "loss" || result === "changedCut" || result === "falseActivation") rejected.push(row);
      }
    }
  }
  const summary = { plan: digest(bytes), attempts: rows.length, rejected: rejected.length, counts };
  console.log("[wake replay]", JSON.stringify(summary));
  if (process.env.WAKE_REPLAY_OUT) {
    writeFileSync(process.env.WAKE_REPLAY_OUT, JSON.stringify({ ...summary, rows }) + "\n", { flag: "wx", mode: 0o600 });
  }
  expect(rejected.slice(0, 5)).toEqual([]);
}, 120_000);
