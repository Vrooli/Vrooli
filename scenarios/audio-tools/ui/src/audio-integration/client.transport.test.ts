import { Blob as BinaryBlob } from "node:buffer";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { encodeEnvelopes } from "@connectrpc/connect/protocol";
import { endStreamFlag } from "@connectrpc/connect/protocol-connect";
import { AudioFormat, ProviderTier, ResponseFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TranscribeRequestSchema, TranscribeResponseSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import {
  GetCacheRequestSchema,
  GetCacheResponseSchema,
  SynthesizeRequestSchema,
  SynthesizeResponseSchema,
} from "@vrooli/proto-types/audio-tools/v1/tts/tts_pb";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { createTtsApi } from "./api/tts";
import { createVoiceApi } from "./api/voice";
import { createAudioToolsClient } from "./client";

beforeEach(() => { vi.stubGlobal("Blob", BinaryBlob); });
afterEach(() => vi.unstubAllGlobals());

it("uses binary for unary media and retains JSON for config, textual, and admin operations", async () => {
  const captured = Uint8Array.of(0x1a, 0x45, 0xdf, 0xa3, 0x00, 0x80, 0xff);
  const playback = Uint8Array.of(0xff, 0xfb, 0x00, 0x01);
  const binaryHeaders = { "content-type": "application/proto" };
  const transcript = create(TranscribeResponseSchema, {
    text: "Exact words.",
    modelId: "small",
    providerId: "whisper-stt",
    providerTier: ProviderTier.LOCAL,
  });
  const synthesized = create(SynthesizeResponseSchema, { audio: playback, contentType: "audio/mpeg" });
  const cached = create(GetCacheResponseSchema, { audio: playback, contentType: "audio/mpeg" });
  const fetchSpy = vi.fn<typeof fetch>()
    .mockResolvedValueOnce(new Response(toBinary(TranscribeResponseSchema, transcript), { headers: binaryHeaders }))
    .mockResolvedValueOnce(new Response(toBinary(TranscribeResponseSchema, transcript), { headers: binaryHeaders }))
    .mockResolvedValueOnce(new Response(toBinary(SynthesizeResponseSchema, synthesized), { headers: binaryHeaders }))
    .mockResolvedValueOnce(new Response(toBinary(GetCacheResponseSchema, cached), { headers: binaryHeaders }))
    .mockImplementation(() => Promise.resolve(new Response("{}", { headers: { "content-type": "application/json" } })));
  vi.stubGlobal("fetch", fetchSpy);

  const client = createAudioToolsClient({ baseUrl: "https://audio.example" });
  const voice = createVoiceApi(client);
  const tts = createTtsApi(client);
  const clip = new Blob([captured], { type: "audio/webm;codecs=opus" });
  await expect(voice.transcribeAudioDetailed(clip, "en", {
    providerTier: "local", modelId: "small", providerId: "whisper-stt",
  })).resolves.toEqual({
    text: "Exact words.", providerIdentity: { providerTier: "local", modelId: "small", providerId: "whisper-stt" },
  });
  await expect(voice.transcribeAudioBypassFilter(clip)).resolves.toBe("Exact words.");
  const synthesis = await tts.synthesizeTTS("Hello.");
  const cacheEntry = await tts.fetchCachedTTS("event-1", "voice-1", 1);
  expect(synthesis.type).toBe("audio/mpeg");
  expect(cacheEntry?.type).toBe("audio/mpeg");
  if (!cacheEntry) throw new Error("expected cached audio");
  expect(new Uint8Array(await synthesis.arrayBuffer())).toEqual(playback);
  expect(new Uint8Array(await cacheEntry.arrayBuffer())).toEqual(playback);
  await voice.getVoiceStreamConfig();
  await client.stt.listEngines({});
  await client.tts.listVoices({});
  await client.summarize.getSummarizeConfig({});

  const [scoped, bypass, synth, cache, ...textCalls] = fetchSpy.mock.calls.map(([url, options]) => ({
    method: new URL(url instanceof Request ? url.url : url).pathname.split("/").at(-1),
    headers: new Headers(options?.headers),
    body: options?.body,
  }));
  for (const request of [scoped, bypass, synth, cache]) {
    expect(request?.headers.get("Content-Type")).toBe("application/proto");
    expect(request?.headers.get("Connect-Protocol-Version")).toBe("1");
  }
  expect(fromBinary(TranscribeRequestSchema, scoped!.body as Uint8Array)).toMatchObject({
    audio: captured, format: AudioFormat.WEBM, language: "en", skipSpeakerVerification: false,
  });
  expect(scoped!.headers.get("X-Audio-Provider-Tier")).toBe("local");
  expect(scoped!.headers.get("X-Audio-Provider-ID")).toBe("whisper-stt");
  expect(scoped!.headers.get("X-Audio-Model-ID")).toBe("small");
  expect(fromBinary(TranscribeRequestSchema, bypass!.body as Uint8Array)).toMatchObject({
    audio: captured, skipSpeakerVerification: true,
  });
  expect(fromBinary(SynthesizeRequestSchema, synth!.body as Uint8Array)).toMatchObject({ text: "Hello.", responseFormat: ResponseFormat.MP3 });
  expect(fromBinary(GetCacheRequestSchema, cache!.body as Uint8Array)).toMatchObject({ eventId: "event-1", version: "active" });
  expect(textCalls.map(({ method, headers }) => [method, headers.get("Content-Type")])).toEqual([
    ["GetStreamConfig", "application/json"],
    ["ListEngines", "application/json"],
    ["ListVoices", "application/json"],
    ["GetSummarizeConfig", "application/json"],
  ]);
});

it("keeps server-streamed synthesis on Connect JSON and delivers the final audio frame", async () => {
  const encoder = new TextEncoder();
  const body = encodeEnvelopes(
    { flags: 0, data: encoder.encode('{"audio":"AQI=","isFinal":true}') },
    { flags: endStreamFlag, data: encoder.encode("{}") },
  );
  const contentType = "application/connect+json";
  const fetchSpy = vi.fn<typeof fetch>().mockResolvedValue(new Response(body, { headers: { "content-type": contentType } }));
  vi.stubGlobal("fetch", fetchSpy);
  const client = createAudioToolsClient({ baseUrl: "https://audio.example" });

  const frames = [];
  for await (const frame of client.tts.synthesizeStream({ text: "Hello." })) frames.push(frame);
  expect(frames).toMatchObject([{ audio: Uint8Array.of(1, 2), isFinal: true }]);
  expect(new Headers(fetchSpy.mock.calls[0]?.[1]?.headers).get("Content-Type")).toBe(contentType);
});

it("cancels a superseded recording during encoding or in flight", async () => {
  const fetchSpy = vi.fn<typeof fetch>((_, options) => new Promise((_, reject) => {
    options?.signal?.addEventListener("abort", () => reject(new DOMException("Canceled", "AbortError")));
  }));
  vi.stubGlobal("fetch", fetchSpy);
  const voice = createVoiceApi(createAudioToolsClient({ baseUrl: "https://audio.example" }));
  const clip = new Blob([new ArrayBuffer(8)], { type: "audio/wav" });
  const route = { providerTier: "local" as const, modelId: "small", providerId: "whisper-stt" };
  const first = new AbortController();
  const encoding = voice.transcribeAudioDetailed(clip, "en", route, first.signal);
  first.abort();
  await Promise.resolve();
  await Promise.resolve();
  expect(fetchSpy).not.toHaveBeenCalled();
  await expect(encoding).rejects.toMatchObject({ name: "AbortError" });

  const second = new AbortController();
  const pending = voice.transcribeAudioDetailed(clip, "en", route, second.signal);
  await vi.waitFor(() => expect(fetchSpy).toHaveBeenCalledOnce());
  const signal = fetchSpy.mock.calls[0]![1]?.signal;
  expect(signal?.aborted).toBe(false);
  second.abort();
  await expect(pending).rejects.toBeDefined();
  expect(signal?.aborted).toBe(true);
  expect(fetchSpy).toHaveBeenCalledOnce();
});
