import { Blob as BinaryBlob } from "node:buffer";
import { createHash } from "node:crypto";
import { afterEach, describe, expect, it, vi } from "vitest";
import { corpusExport, prepareClip } from "./clipStore";
import { extractPcm16FromWav } from "./audioWav";

const take = {
  sampleRateHz: 16000, audio: new Uint8Array([1, 2, 3, 4]), source: "free" as const,
  referenceText: "  corrected  ", transcript: "private first draft", tags: ["test", " ", " test "],
};

afterEach(() => vi.unstubAllGlobals());

describe("local corpus", () => {
  it.each([
    { audio: new Uint8Array() }, { audio: new Uint8Array(3) },
    { sampleRateHz: 48000 }, { referenceText: " " },
  ])("rejects invalid capture before saving %o", change => {
    expect(() => prepareClip({ ...take, ...change })).toThrow();
  });

  it("exports only the agreed fields, exact canonical audio and full WAV digest", async () => {
    vi.stubGlobal("Blob", BinaryBlob);
    const source = Uint8Array.from({ length: 65544 }, (_, i) => i % 241);
    const captured = source.subarray(4, -4);
    const clips = [prepareClip({ ...take, audio: captured }), prepareClip(take)];
    const frozen = captured.slice();
    source.fill(0);
    const data = JSON.parse(await (await corpusExport(clips)).text());
    expect(data).toEqual({ schema: "audio-tools.local-corpus/v1", cases: expect.any(Array) });
    expect(data.cases).toHaveLength(2);
    expect(clips[0]?.id).not.toEqual(clips[1]?.id);
    for (const [index, clip] of clips.entries()) {
      const row = data.cases[index];
      const wav = await clip.wav.arrayBuffer();
      expect(row).toEqual({
        case_key: clip.id, reference: "corrected", tags: ["test"],
        audio_sha256: createHash("sha256").update(new Uint8Array(wav)).digest("hex"),
        audio_wav_base64: Buffer.from(wav).toString("base64"),
      });
      const { sampleRateHz, pcm } = extractPcm16FromWav(wav);
      expect(sampleRateHz).toBe(16000);
      expect(Buffer.from(pcm).equals(Buffer.from(index === 0 ? frozen : take.audio))).toBe(true);
    }
  });
});
