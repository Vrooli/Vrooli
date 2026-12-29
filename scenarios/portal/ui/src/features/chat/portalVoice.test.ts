/* eslint-disable @typescript-eslint/require-await */
import { Blob as NodeBlob } from "node:buffer";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { requireVoiceTransport } from "@vrooli/audio-capture-browser";
import { AudioFormat, ProviderTier } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TranscribeStreamEventSchema, TranscribeStreamRequestSchema, type TranscribeResponse, type TranscribeStreamEvent } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  client: {
    transcribe: vi.fn<() => Promise<Partial<TranscribeResponse>>>(),
    synthesize: vi.fn(async () => ({ audio: new Uint8Array([1, 2]), contentType: "audio/custom" })),
    getStreamConfig: vi.fn(async () => ({ enabled: true })),
  },
  createClient: vi.fn(),
  createTransport: vi.fn(() => ({ kind: "transport" })),
  bytesToFeatures: vi.fn(async () => ({ rms: 0 })),
  createAudioFilterChain: vi.fn(() => ({ process: vi.fn() })),
  createWakeWordEngine: vi.fn(() => ({ detect: vi.fn() })),
}));

mocks.createClient.mockReturnValue(mocks.client);

vi.mock("@connectrpc/connect", () => ({ createClient: mocks.createClient }));
vi.mock("@connectrpc/connect-web", () => ({ createConnectTransport: mocks.createTransport }));
vi.mock("@vrooli/audio-capture-browser", async (importOriginal) => {
  return {
    ...await importOriginal<typeof import("@vrooli/audio-capture-browser")>(),
    bytesToFeatures: mocks.bytesToFeatures,
    createAudioFilterChain: mocks.createAudioFilterChain,
    createWakeWordEngine: mocks.createWakeWordEngine,
  };
});

import { createPortalSpeechRuntime, createPortalVoiceServices } from "./portalVoice";

const localRoute = { providerTier: "local", modelId: "whisper-small", providerId: "whisper-stt" } as const;
const localReply = { ...localRoute, providerTier: ProviderTier.LOCAL, text: "Draft text" };

class FakeWebSocket {
  static readonly OPEN = 1;
  static readonly CLOSED = 3;
  static instances: FakeWebSocket[] = [];
  readonly url: string;
  readyState = 0;
  binaryType = "blob";
  bufferedAmount = 0;
  sent: Uint8Array[] = [];
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
    queueMicrotask(() => {
      if (this.readyState !== 0) return;
      this.readyState = FakeWebSocket.OPEN;
      this.onopen?.(new Event("open"));
    });
  }
  send(data: Uint8Array) { this.sent.push(data); }
  close(code = 1000, reason = "") {
    if (this.readyState === FakeWebSocket.CLOSED) return;
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.({ code, reason } as CloseEvent);
  }
  receive(event: TranscribeStreamEvent) {
    const bytes = toBinary(TranscribeStreamEventSchema, event);
    const data = bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
    this.onmessage?.({ data } as MessageEvent);
  }
}

describe("portal voice services", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.stubGlobal("Blob", NodeBlob);
    mocks.client.transcribe.mockReset().mockResolvedValue({ text: " transcribed " });
    mocks.client.synthesize.mockReset().mockResolvedValue({ audio: new Uint8Array([1, 2]), contentType: "audio/custom" });
    mocks.client.getStreamConfig.mockReset().mockResolvedValue({ enabled: true });
    mocks.createClient.mockReset().mockReturnValue(mocks.client);
    mocks.createTransport.mockClear();
  });
  afterEach(() => vi.unstubAllGlobals());

  it("reports an unconfigured speech provider without making a request", async () => {
    const runtime = createPortalSpeechRuntime("");

    expect(runtime.enabled).toBe(false);
    await expect(runtime.capabilityCheck()).resolves.toBe(false);
    await expect(runtime.synthesize("hello")).rejects.toThrow("not configured");
    expect(mocks.client.synthesize).not.toHaveBeenCalled();
  });

  it("checks and synthesizes through a configured speech provider", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200 });
    vi.stubGlobal("fetch", fetchMock);
    const runtime = createPortalSpeechRuntime("https://audio.example/");
    const signal = new AbortController().signal;

    expect(runtime.enabled).toBe(true);
    await expect(runtime.capabilityCheck()).resolves.toBe(true);
    const blob = await runtime.synthesize("hello", signal);

    expect(fetchMock).toHaveBeenCalledWith("https://audio.example/health", { cache: "no-store" });
    expect(mocks.client.synthesize).toHaveBeenCalledWith(expect.objectContaining({ text: "hello" }), { signal });
    expect(blob.type).toBe("audio/custom");
  });

  it("returns a diagnostic when speech health is rejected or unavailable", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({ ok: false, status: 503 })
      .mockRejectedValueOnce(new Error("offline"));
    vi.stubGlobal("fetch", fetchMock);
    const runtime = createPortalSpeechRuntime("http://audio.example");

    await expect(runtime.capabilityCheck()).resolves.toBe(false);
    await expect(runtime.capabilityCheck()).resolves.toBe(false);
  });

  it("keeps voice optional and exposes retained-transcription services", async () => {
    const disabled = createPortalVoiceServices("");
    await expect(disabled.capabilityCheck()).resolves.toEqual({
      whisperHealthy: false,
      streamingAvailable: false,
      capabilityReason: "Audio Tools is not configured.",
    });

    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200 });
    vi.stubGlobal("fetch", fetchMock);
    const voice = createPortalVoiceServices("https://audio.example/");
    const blobTypes = ["audio/wav", "audio/ogg", "audio/mpeg", "audio/flac", "audio/webm"];

    await expect(voice.capabilityCheck()).resolves.toEqual({ whisperHealthy: true, streamingAvailable: false });
    localStorage.setItem("portal.voice.input.v1", "stream");
    await expect(voice.capabilityCheck()).resolves.toEqual({ whisperHealthy: true, streamingAvailable: true });
    localStorage.removeItem("portal.voice.input.v1");
    for (const type of blobTypes) {
      await voice.services.transcribeAudio(new Blob(["audio"], { type }));
    }
    await voice.services.transcribeAudioBypassFilter(new Blob(["audio"], { type: "audio/wav" }));
    await voice.services.getVoiceStreamConfig();
    await voice.services.getWakeWordConfig();
    await voice.services.bytesToFeatures(new Uint8Array([1]), {} as never);
    voice.services.createAudioFilterChain({} as never, {} as never);
    voice.services.createWakeWordEngine();

    expect(mocks.client.transcribe).toHaveBeenCalledTimes(6);
  });

  it("replays retained audio on the same local route and keeps the speaker verdict for review", async () => {
    createPortalVoiceServices("/api/v1/portal/voice");
    const transport = requireVoiceTransport();
    expect(transport.retainedRoutePolicy).toBe("exact-model");
    const audio = new Blob(["pcm"], { type: "audio/wav" });
    const route = { ...localRoute, initialPrompt: "Vrooli" };
    mocks.client.transcribe.mockResolvedValue({ ...localReply, policyDetails: { speaker_policy: "degraded" } });
    await expect(transport.transcribeRetainedWithIdentity?.(audio, "fr", route)).resolves.toEqual({
      providerIdentity: localRoute, text: "Draft text", speakerPolicy: "degraded",
    });
    await expect(transport.transcribeRetained(audio, "fr", route)).rejects.toThrow(/speaker/i);
    expect(mocks.client.transcribe).toHaveBeenCalledTimes(2);
    for (const call of mocks.client.transcribe.mock.calls) {
      expect(call).toEqual([
        { language: "fr", format: AudioFormat.WAV, audio: new Uint8Array([112, 99, 109]), skipSpeakerVerification: false, initialPrompt: "Vrooli" },
        { headers: { "X-Audio-Provider-Tier": "local", "X-Audio-Model-ID": "whisper-small", "X-Audio-Provider-ID": "whisper-stt" } },
      ]);
    }
    mocks.client.transcribe.mockResolvedValue({ ...localReply, policyDetails: { speaker_policy: "applied" } });
    await expect(transport.transcribeRetained(audio, "fr", route)).resolves.toBe("Draft text");
  });

  it.each([{ modelId: "wrong" }, { providerTier: ProviderTier.BYOK }, { providerId: "wrong" }])(
    "does not deliver or resend a retained reply with a mismatched identity %o", async mismatch => {
      createPortalVoiceServices("https://audio.example");
      mocks.client.transcribe.mockResolvedValue({ ...localReply, ...mismatch });
      await expect(requireVoiceTransport().transcribeRetained(new Blob(["pcm"]), "en", localRoute)).rejects.toThrow(/route/i);
      expect(mocks.client.transcribe).toHaveBeenCalledOnce();
    });

  it.each(["rejected", "degraded", "unexpected"])("withholds %s text on either manual retry path", async policy => {
    const { services } = createPortalVoiceServices("https://audio.example");
    mocks.client.transcribe.mockResolvedValue({ ...localReply, policyDetails: { speaker_policy: policy } });
    for (const retry of [services.transcribeAudio, services.transcribeAudioBypassFilter]) {
      await expect(retry(new Blob(["audio"]), "fr")).rejects.toThrow(/speaker/i);
      expect(mocks.client.transcribe).toHaveBeenLastCalledWith(expect.objectContaining({
        language: "fr", skipSpeakerVerification: false,
      }), undefined);
    }
    expect(mocks.client.transcribe).toHaveBeenCalledTimes(2);
  });

  function unaryRecorder() {
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [] }) } });
    vi.stubGlobal("MediaRecorder", class {
      static isTypeSupported() { return true; }
      state = "inactive";
      ondataavailable?: (event: { data: Blob }) => void;
      onstop?: () => void;
      start() { this.state = "recording"; }
      stop() {
        this.state = "inactive";
        this.ondataavailable?.({ data: new Blob(["audio"]) });
        this.onstop?.();
      }
    });
    const { services } = createPortalVoiceServices("https://audio.example");
    const provider = new services.WhisperProvider();
    provider.onResult = vi.fn();
    provider.onError = vi.fn();
    return provider;
  }

  it.each([
    ["rejected", "speaker_rejected"], ["degraded", "speaker_review_required"], ["unexpected", "speaker_review_required"],
  ])("keeps %s unary results out of the composer and command handler", async (policy, code) => {
    const provider = unaryRecorder();
    mocks.client.transcribe.mockResolvedValue({ ...localReply, policyDetails: { speaker_policy: policy } });
    await provider.start();
    provider.stop();
    await vi.waitFor(() => expect(provider.onError).toHaveBeenCalledWith(expect.objectContaining({ code })));
    expect(provider.onResult).not.toHaveBeenCalled();
    expect(mocks.client.transcribe).toHaveBeenCalledOnce();
    provider.dispose();
  });

  it("preserves repetition suppression through the unary recorder after a transient failure", async () => {
    const provider = unaryRecorder();
    mocks.client.transcribe.mockRejectedValueOnce(new Error("temporary outage")).mockResolvedValueOnce({
      text: "", filtered: true, policyDetails: { suppression_rule: "dominant_repetition" },
    });
    await provider.start();
    provider.stop();
    await vi.waitFor(() => expect(provider.onResult).toHaveBeenCalledWith(""));
    expect(mocks.client.transcribe).toHaveBeenCalledTimes(2);
    expect(provider.getLastTurnAudio()?.repetitionSuppressed).toBe(true);
    provider.dispose();
  });

  it("streams PCM through the Portal WebSocket voice ingress and maps final events", async () => {
    FakeWebSocket.instances = [];
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const received: unknown[] = [];
    createPortalVoiceServices("https://portal.example/api/v1/portal/voice");
    const registered = requireVoiceTransport();
    const ready = vi.fn();
    const closed = vi.fn();
    const connection = registered.openStream({ language: "en", sessionId: "s1", resumeToken: "r1", protocolVersion: 2, generation: 3n, inputFormat: "pcm_s16le", sampleRateHz: 16000, dictation: true, skipSpeakerVerification: true }, {
      onReady: ready,
      onEvent: (event) => received.push(event),
      onClose: closed,
    });
    const socket = FakeWebSocket.instances[0];
    if (!socket) throw new Error("missing voice socket");
    expect(socket.url).toBe("wss://portal.example/api/v1/portal/voice/transcribe-stream-v2");
    await vi.waitFor(() => expect(socket.sent).toHaveLength(1));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "sessionStatus", value: { state: "accepted", recoveryGuidance: "" } } }));
    await vi.waitFor(() => expect(ready).toHaveBeenCalledOnce());

    connection.sendAudio({ sequence: 0n, startSample: 0n, endSample: 1600n, audio: new Uint8Array([1, 2]), sha256: new Uint8Array([3]) });
    connection.end();
    await vi.waitFor(() => expect(socket.sent).toHaveLength(3));
    const requests = socket.sent.map((bytes) => fromBinary(TranscribeStreamRequestSchema, bytes));
    expect(requests.map((request) => request.payload.case)).toEqual(["start", "audioChunk", "end"]);
    expect(requests[0]?.payload.value).toMatchObject({
      language: "en", protocolVersion: 2, sessionId: "s1", resumeToken: "r1", generation: 3n, inputSampleRateHz: 16000,
      initialPrompt: expect.stringContaining("message input"), dictation: true, skipSpeakerVerification: false,
    });
    expect(requests[1]?.payload.value).toMatchObject({ sequence: 0n, startSample: 0n, endSample: 1600n, audio: new Uint8Array([1, 2]) });

    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "partial", value: { text: "hello" } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "segment", value: { text: "hello", segmentId: "stable-segment", speakerPolicy: "applied", startSample: 0n, endSample: 1600n } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "acknowledgement", value: { processedSequence: 0n } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "done", value: { finalText: "hello", processedEndSample: 1600n, providerId: "local", modelId: "tiny" } } }));
    socket.close(1000);
    await vi.waitFor(() => expect(closed).toHaveBeenCalledOnce());
    expect(received).toEqual([
      { type: "status", code: "session_accepted", text: "" },
      { type: "partial", text: "hello", segmentLocal: false },
      { type: "segment-final", text: "hello", segmentId: "stable-segment", segmentIndex: 0, endSample: 1600, speakerPolicy: "applied" },
      { type: "status", code: "processed_acknowledgement", processedSequence: 0 },
      { type: "final", text: "hello", processedEndSample: 1600, processedSequence: 0, providerId: "local", modelId: "tiny" },
    ]);
  });

  it("keeps an incomplete terminal reply out of Portal final text", async () => {
    FakeWebSocket.instances = [];
    vi.stubGlobal("WebSocket", FakeWebSocket);
    createPortalVoiceServices("https://audio.example");
    const registered = requireVoiceTransport();
    const onEvent = vi.fn();
    registered.openStream({ language: "en", sessionId: "s1", resumeToken: "r1", protocolVersion: 2, generation: 3n, inputFormat: "pcm_s16le", sampleRateHz: 16000 },
      { onReady: vi.fn(), onEvent, onClose: vi.fn() });
    const socket = FakeWebSocket.instances[0];
    if (!socket) throw new Error("missing voice socket");
    await vi.waitFor(() => expect(socket.sent).toHaveLength(1));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "sessionStatus", value: { state: "accepted" } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "done", value: {
      terminalReason: "incomplete_coverage", finalText: "Unsafe partial", providerTier: ProviderTier.LOCAL,
      providerId: localRoute.providerId, modelId: localRoute.modelId,
    } } }));
    await vi.waitFor(() => expect(onEvent).toHaveBeenCalledWith(expect.objectContaining({
      type: "error", code: "incomplete_coverage", ...localRoute,
    })));
    expect(onEvent).not.toHaveBeenCalledWith(expect.objectContaining({ type: "final" }));
    socket.close(1000);
  });

  it("keeps segment ordinals stable when a reconnect replays committed IDs", async () => {
    FakeWebSocket.instances = [];
    vi.stubGlobal("WebSocket", FakeWebSocket);
    createPortalVoiceServices("https://audio.example");
    const registered = requireVoiceTransport();
    const onEvent = vi.fn();
    const makeStart = () => ({
      language: "en", sessionId: "replay-session", resumeToken: "resume", protocolVersion: 2 as const,
      generation: 0n, inputFormat: "pcm_s16le" as const, sampleRateHz: 16_000,
    });
    const firstClose = vi.fn();
    registered.openStream(makeStart(), { onReady: vi.fn(), onEvent, onClose: firstClose });
    const first = FakeWebSocket.instances[0];
    if (!first) throw new Error("missing first socket");
    await vi.waitFor(() => expect(first.sent).toHaveLength(1));
    first.receive(create(TranscribeStreamEventSchema, { event: { case: "sessionStatus", value: { state: "accepted", recoveryGuidance: "" } } }));
    first.receive(create(TranscribeStreamEventSchema, { event: { case: "segment", value: { text: "first", segmentId: "seg-a", speakerPolicy: "", startSample: 0n, endSample: 1600n } } }));
    first.close(1006);
    await vi.waitFor(() => expect(firstClose).toHaveBeenCalledOnce());

    registered.openStream(makeStart(), { onReady: vi.fn(), onEvent, onClose: vi.fn() });
    const second = FakeWebSocket.instances[1];
    if (!second) throw new Error("missing second socket");
    await vi.waitFor(() => expect(second.sent).toHaveLength(1));
    second.receive(create(TranscribeStreamEventSchema, { event: { case: "sessionStatus", value: { state: "accepted", recoveryGuidance: "" } } }));
    second.receive(create(TranscribeStreamEventSchema, { event: { case: "segment", value: { text: "first", segmentId: "seg-a", speakerPolicy: "", startSample: 0n, endSample: 1600n } } }));
    second.receive(create(TranscribeStreamEventSchema, { event: { case: "segment", value: { text: "second", segmentId: "seg-b", speakerPolicy: "", startSample: 1600n, endSample: 3200n } } }));
    second.receive(create(TranscribeStreamEventSchema, { event: { case: "done", value: { finalText: "first second" } } }));
    await vi.waitFor(() => expect(onEvent.mock.calls.filter(([event]) => event.type === "segment-final")).toHaveLength(3));

    expect(onEvent.mock.calls.map(([event]) => event).filter((event) => event.type === "segment-final")).toEqual([
      { type: "segment-final", text: "first", segmentId: "seg-a", segmentIndex: 0, endSample: 1600, speakerPolicy: "" },
      { type: "segment-final", text: "first", segmentId: "seg-a", segmentIndex: 0, endSample: 1600, speakerPolicy: "" },
      { type: "segment-final", text: "second", segmentId: "seg-b", segmentIndex: 1, endSample: 3200, speakerPolicy: "" },
    ]);
  });
});
