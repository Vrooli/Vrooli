/* eslint-disable @typescript-eslint/require-await, @typescript-eslint/no-extraneous-class */
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { TranscribeStreamEventSchema, TranscribeStreamRequestSchema, type TranscribeStreamEvent } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  client: {
    transcribe: vi.fn(async () => ({ text: " transcribed " })),
    transcribeStream: vi.fn(),
    synthesize: vi.fn(async () => ({ audio: new Uint8Array([1, 2]), contentType: "audio/custom" })),
    getStreamConfig: vi.fn(async () => ({ enabled: true })),
  },
  createClient: vi.fn(),
  createTransport: vi.fn(() => ({ kind: "transport" })),
  registerVoiceTransport: vi.fn(),
  bytesToFeatures: vi.fn(async () => ({ rms: 0 })),
  createAudioFilterChain: vi.fn(() => ({ process: vi.fn() })),
  createWakeWordEngine: vi.fn(() => ({ detect: vi.fn() })),
}));

mocks.createClient.mockReturnValue(mocks.client);

vi.mock("@connectrpc/connect", () => ({ createClient: mocks.createClient }));
vi.mock("@connectrpc/connect-web", () => ({ createConnectTransport: mocks.createTransport }));
vi.mock("@vrooli/audio-capture-browser", async () => {
  const { openWebSocketVoiceStream } = await import("../../../../../../packages/audio-capture-browser/src/webSocketVoiceTransport");
  return {
    PcmVoiceStreamProvider: class {},
    UnaryWhisperProvider: class {},
    PassiveListener: class {},
    bytesToFeatures: mocks.bytesToFeatures,
    createAudioFilterChain: mocks.createAudioFilterChain,
    createWakeWordEngine: mocks.createWakeWordEngine,
    openWebSocketVoiceStream,
    playRecordingFaultCue: vi.fn(),
    playRecordingStartCue: vi.fn(),
    playRecordingStopCue: vi.fn(),
    registerVoiceTransport: mocks.registerVoiceTransport,
  };
});

import { createPortalSpeechRuntime, createPortalVoiceServices } from "./portalVoice";
import type { VoiceTransport } from "@vrooli/audio-capture-browser";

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
    mocks.client.transcribe.mockReset().mockResolvedValue({ text: " transcribed " });
    mocks.client.transcribeStream.mockReset();
    mocks.client.synthesize.mockReset().mockResolvedValue({ audio: new Uint8Array([1, 2]), contentType: "audio/custom" });
    mocks.client.getStreamConfig.mockReset().mockResolvedValue({ enabled: true });
    mocks.createClient.mockReset().mockReturnValue(mocks.client);
    mocks.createTransport.mockClear();
    mocks.registerVoiceTransport.mockClear();
  });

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
      await voice.services.transcribeAudio({ type, arrayBuffer: async () => new ArrayBuffer(5) } as unknown as Blob);
    }
    await voice.services.transcribeAudioBypassFilter({ type: "audio/wav", arrayBuffer: async () => new ArrayBuffer(5) } as unknown as Blob);
    await voice.services.getVoiceStreamConfig();
    await voice.services.getWakeWordConfig();
    await voice.services.bytesToFeatures(new Uint8Array([1]), {} as never);
    voice.services.createAudioFilterChain({} as never, {} as never);
    voice.services.createWakeWordEngine();

    const transportRegistration = mocks.registerVoiceTransport.mock.calls.at(-1)?.[0] as unknown as VoiceTransport;
    await expect(transportRegistration.transcribeRetained(
      { type: "audio/mp3", arrayBuffer: async () => new ArrayBuffer(5) } as unknown as Blob,
      "fr",
      { providerTier: "local", modelId: "tiny" },
    )).resolves.toBe(" transcribed ");
    expect(mocks.client.transcribe).toHaveBeenCalled();
  });

  it("streams PCM through the Portal WebSocket voice ingress and maps final events", async () => {
    FakeWebSocket.instances = [];
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const received: unknown[] = [];
    createPortalVoiceServices("https://audio.example");
    const registered = mocks.registerVoiceTransport.mock.calls.at(-1)?.[0] as unknown as VoiceTransport;
    const ready = vi.fn();
    const closed = vi.fn();
    const connection = registered.openStream({ language: "en", sessionId: "s1", resumeToken: "r1", protocolVersion: 2, generation: 3n, inputFormat: "pcm_s16le", sampleRateHz: 16000 }, {
      onReady: ready,
      onEvent: (event) => received.push(event),
      onClose: closed,
    });
    const socket = FakeWebSocket.instances[0];
    if (!socket) throw new Error("missing voice socket");
    expect(socket.url).toBe("wss://audio.example/ws/stt/transcribe-stream-v2");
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
      initialPrompt: expect.stringContaining("message input"),
    });
    expect(requests[1]?.payload.value).toMatchObject({ sequence: 0n, startSample: 0n, endSample: 1600n, audio: new Uint8Array([1, 2]) });

    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "partial", value: { text: "hello" } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "segment", value: { text: "hello", segmentId: "stable-segment", speakerPolicy: "applied", startSample: 0n, endSample: 1600n } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "acknowledgement", value: { processedSequence: 0n } } }));
    socket.receive(create(TranscribeStreamEventSchema, { event: { case: "done", value: { finalText: "hello", providerId: "local", modelId: "tiny" } } }));
    socket.close(1000);
    await vi.waitFor(() => expect(closed).toHaveBeenCalledOnce());
    expect(received).toEqual([
      { type: "status", code: "session_accepted", text: "" },
      { type: "partial", text: "hello" },
      { type: "segment-final", text: "hello", segmentId: "stable-segment", segmentIndex: 0, speakerPolicy: "applied" },
      { type: "status", code: "processed_acknowledgement", processedSequence: 0 },
      { type: "final", text: "hello", providerId: "local", modelId: "tiny" },
    ]);
  });

  it("keeps segment ordinals stable when a reconnect replays committed IDs", async () => {
    FakeWebSocket.instances = [];
    vi.stubGlobal("WebSocket", FakeWebSocket);
    createPortalVoiceServices("https://audio.example");
    const registered = mocks.registerVoiceTransport.mock.calls.at(-1)?.[0] as unknown as VoiceTransport;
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
      { type: "segment-final", text: "first", segmentId: "seg-a", segmentIndex: 0, speakerPolicy: "" },
      { type: "segment-final", text: "first", segmentId: "seg-a", segmentIndex: 0, speakerPolicy: "" },
      { type: "segment-final", text: "second", segmentId: "seg-b", segmentIndex: 1, speakerPolicy: "" },
    ]);
  });
});
