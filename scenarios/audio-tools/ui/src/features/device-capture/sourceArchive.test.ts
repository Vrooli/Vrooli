import { expect, it, vi } from "vitest";
import { archiveSource } from "./sourceArchive";

let emit: (pcm: Float32Array, rate: number) => void;
vi.mock("@vrooli/audio-capture-browser", async importOriginal => ({
  ...await importOriginal<typeof import("@vrooli/audio-capture-browser")>(),
  getSharedAudioContext: () => ({}),
  createCanonicalPcmCapture: async (_context: unknown, _stream: unknown, send: typeof emit) => {
    emit = send;
    return { stop: vi.fn() };
  },
}));

it("archives silence before stop and flushes the original-rate tail exactly once", async () => {
  const saved: [string, Blob][] = [];
  const forward = vi.fn();
  const record = archiveSource(async (key, blob) => { saved.push([key, blob]); }, vi.fn());
  const capture = await record({} as MediaStream, forward);
  emit(new Float32Array(480000), 48000);
  expect(saved).toHaveLength(1);
  expect(saved[0]![1].size).toBe(960044);
  emit(Float32Array.of(0.5, -0.5), 48000);
  capture.stop();
  capture.stop();
  expect(saved).toHaveLength(2);
  expect(saved[1]![0]).toMatch(/-sample-0000480000.wav$/);
  const tail = new DataView(await new Promise<ArrayBuffer>(resolve => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as ArrayBuffer);
    reader.readAsArrayBuffer(saved[1]![1]);
  }));
  expect(tail.getUint32(24, true)).toBe(48000);
  expect(tail.getUint32(40, true)).toBe(4);
  expect(tail.getInt16(44, true)).toBeGreaterThan(0);
  expect(tail.getInt16(46, true)).toBeLessThan(0);
  expect(forward).toHaveBeenCalledTimes(2);
});

it("reports failed writes without interrupting live frames", async () => {
  const failed = vi.fn();
  const forward = vi.fn();
  const capture = await archiveSource(async () => { throw Error("full"); }, failed)({} as MediaStream, forward);
  emit(new Float32Array(160000), 16000);
  await Promise.resolve();
  expect(failed).toHaveBeenCalledOnce();
  expect(forward).toHaveBeenCalledOnce();
  capture.stop();
});
