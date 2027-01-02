import { create, fromBinary, toBinary, toJson } from "@bufbuild/protobuf";
import { afterEach, expect, it, vi } from "vitest";
import { AudioFormat, ProviderTier } from "@vrooli/proto-types/web-console/v1/audio_common/audio_common_pb";
import { TranscribeRequestSchema, TranscribeResponseSchema } from "@vrooli/proto-types/web-console/v1/audio_runtime/audio_runtime_pb";
import { getVoiceStreamConfig, transcribeAudioWithRetryDetailed } from "./voice";

vi.mock("../../lib/auth", () => ({ getAccessToken: async () => "fixture-access" }));
vi.mock("../../lib/deviceIdentity", () => ({ deviceIdentity: () => ({ id: "fixture-device" }) }));

afterEach(() => vi.unstubAllGlobals());

it("sends binary runtime audio and preserves same-origin authorization, route, and JSON settings", async () => {
  const audio = Uint8Array.from({ length: 65_536 }, (_, index) => index % 251);
  const clip = new Blob([audio], { type: "audio/wav" });
  Object.defineProperty(clip, "arrayBuffer", { value: async () => audio.buffer });
  const route = { providerTier: "local" as const, providerId: "whisper-stt", modelId: "whisper-small" };
  const reply = toBinary(TranscribeResponseSchema, create(TranscribeResponseSchema, {
    text: "local transcript", speakerPolicy: "degraded", providerTier: ProviderTier.LOCAL, providerId: route.providerId, modelId: route.modelId,
  }));
  vi.stubGlobal("desktop", { auth: { getLocalSessionToken: async () => "fixture-local-session" } });
  let transcriptions = 0;
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.signal?.aborted) throw init.signal.reason;
    // Node Request and the jsdom abort signal belong to different realms.
    const request = new Request(input, { ...init, signal: undefined });
    const target = new URL(request.url);
    expect(target.origin).toBe(window.location.origin);
    expect(request.headers.get("Authorization")).toBe("Bearer fixture-access");
    expect(request.headers.get("X-Vrooli-Device-Id")).toBe("fixture-device");
    expect(request.headers.get("X-Vrooli-Local-Session")).toBe("fixture-local-session");
    if (target.pathname === "/vrooli.web_console.v1.audio_admin.AudioAdminService/GetStreamConfig") {
      expect(request.headers.get("content-type")).toBe("application/json");
      expect(await request.json()).toEqual({});
      return new Response(JSON.stringify({ config: { vadSilenceMs: 420 } }), { headers: { "content-type": "application/json" } });
    }
    expect(target.pathname).toBe("/vrooli.web_console.v1.audio_runtime.AudioRuntimeService/Transcribe");
    expect(request.headers.get("content-type")).toBe("application/proto");
    expect(request.headers.get("X-Audio-Provider-Tier")).toBe(route.providerTier);
    expect(request.headers.get("X-Audio-Provider-ID")).toBe(route.providerId);
    expect(request.headers.get("X-Audio-Model-ID")).toBe(route.modelId);
    const raw = new Uint8Array(await request.arrayBuffer());
    const message = fromBinary(TranscribeRequestSchema, raw);
    expect(message).toMatchObject({ audio, format: AudioFormat.WAV, language: "en" });
    expect(raw.byteLength).toBeLessThan(new TextEncoder().encode(JSON.stringify(toJson(TranscribeRequestSchema, message))).byteLength);
    if (++transcriptions === 1) {
      return new Response(JSON.stringify({ code: "unavailable", message: "fixture reconnect" }), {
        status: 503, headers: { "content-type": "application/json" },
      });
    }
    return new Response(Uint8Array.from(reply).buffer, { headers: { "content-type": "application/proto" } });
  });
  vi.stubGlobal("fetch", fetch);

  expect(await transcribeAudioWithRetryDetailed(clip, 2, "en", route)).toMatchObject({ text: "local transcript", speakerPolicy: "degraded", providerIdentity: route });
  expect(transcriptions).toBe(2);
  expect(await getVoiceStreamConfig()).toMatchObject({ vadSilenceMs: 420 });
  expect(fetch).toHaveBeenCalledTimes(3);
});
