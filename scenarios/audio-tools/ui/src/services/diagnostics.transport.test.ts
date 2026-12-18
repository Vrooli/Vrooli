import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { afterEach, expect, it, vi } from "vitest";
import { AudioFormat, ProviderTier } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TranscribeRequestSchema, TranscribeResponseSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

afterEach(() => vi.unstubAllGlobals());

it("transcribes exact file bytes with binary Connect and preserves typed refusals", async () => {
  const audio = new Uint8Array([82, 73, 70, 70, 0, 0, 0, 0, 87, 65, 86, 69]);
  const file = new File([audio], "renamed.mp3", { type: "audio/mpeg" });
  Object.defineProperty(file, "arrayBuffer", { value: () => Promise.resolve(audio.buffer) });
  const response = create(TranscribeResponseSchema, {
    text: "Keep these words.",
    providerTier: ProviderTier.LOCAL,
    providerId: "whisper-stt",
  });
  const fetchSpy = vi.fn<typeof fetch>()
    .mockResolvedValueOnce(new Response(toBinary(TranscribeResponseSchema, response), {
      headers: { "content-type": "application/proto" },
    }))
    .mockResolvedValueOnce(new Response(JSON.stringify({ code: "invalid_argument", message: "audio exceeds maximum size" }), {
      status: 400,
      headers: { "content-type": "application/json" },
    }));
  vi.stubGlobal("fetch", fetchSpy);
  const { transcribe } = await import("./diagnostics");

  const result = await transcribe(file);
  expect(fetchSpy).toHaveBeenCalledOnce();
  const [url, request] = fetchSpy.mock.calls[0] ?? [];
  expect(url).toMatch(/\.STTService\/Transcribe$/);
  expect(new Headers(request?.headers).get("content-type")).toBe("application/proto");
  if (!(request?.body instanceof Uint8Array)) throw new Error("missing binary request");
  expect(fromBinary(TranscribeRequestSchema, request.body)).toMatchObject({ audio, format: AudioFormat.WAV });
  expect(result).toMatchObject({ ok: true, data: { text: "Keep these words.", trace: { providerId: "whisper-stt", providerTier: "local" } } });

  expect(await transcribe(file)).toMatchObject({ ok: false, error: { code: "invalid_argument", status: 400 } });
});
