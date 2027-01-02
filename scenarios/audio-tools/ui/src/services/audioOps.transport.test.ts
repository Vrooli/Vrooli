import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { afterEach, expect, it, vi } from "vitest";
import {
  TranscodeRequestSchema,
  TranscodeResponseSchema,
} from "@vrooli/proto-types/audio-tools/v1/audio/audio_pb";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";

afterEach(() => vi.unstubAllGlobals());

it("sends and receives binary media and retains structured Connect refusals", async () => {
  const input = new Uint8Array([10, 20, 30, 40]);
  const output = new Uint8Array([91, 42]);
  const file = new File([input], "sample.flac", { type: "audio/flac" });
  Object.defineProperty(file, "arrayBuffer", { value: () => Promise.resolve(input.buffer) });

  const fetchSpy = vi.fn<typeof fetch>();
  fetchSpy.mockResolvedValueOnce(new Response(
    toBinary(TranscodeResponseSchema, create(TranscodeResponseSchema, { audio: output, contentType: "audio/wav" })),
    { headers: { "content-type": "application/proto" } },
  ));
  fetchSpy.mockResolvedValueOnce(new Response(
    JSON.stringify({ code: "resource_exhausted", message: "audio transform output limit" }),
    { status: 429, headers: { "content-type": "application/json" } },
  ));
  vi.stubGlobal("fetch", fetchSpy);
  const { runAudioOp } = await import("./audioOps");

  const args = {
    id: "transcode" as const,
    method: "transcode" as const,
    values: { audio: file, input_format: "flac", output_format: "wav" },
  };
  const result = await runAudioOp(args);
  expect(fetchSpy).toHaveBeenCalledOnce();
  const [url, request] = fetchSpy.mock.calls[0] ?? [];
  expect(url).toMatch(/\.AudioProcessingService\/Transcode$/);
  expect(new Headers(request?.headers).get("content-type")).toBe("application/proto");
  expect(request?.body).toBeInstanceOf(Uint8Array);
  if (!(request?.body instanceof Uint8Array)) throw new Error("missing binary request");
  expect(fromBinary(TranscodeRequestSchema, request.body)).toMatchObject({
    audio: input, inputFormat: AudioFormat.FLAC, outputFormat: AudioFormat.WAV,
  });
  expect(result).toEqual({
    ok: true, data: { kind: "audio", bytes: output, contentType: "audio/wav", filename: "transcode.wav" },
  });

  const refused = await runAudioOp(args);
  expect(refused).toMatchObject({ ok: false, error: { code: "resource_exhausted", status: 429 } });
});
