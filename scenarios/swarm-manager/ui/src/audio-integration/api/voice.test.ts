// Unit tests for the StreamConfig codec: decodeStreamConfig must surface
// the five advanced fields (streamingMode, strategyPreference, vadSilenceMs,
// overlapWindowMs, overlapCommitRuns), and updateVoiceStreamConfig must
// build a FieldMask that includes every patched advanced path.

import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";

import { create, fromBinary, toBinary } from "@bufbuild/protobuf";

import {
  AudioFormat,
  StreamingMode,
  StrategyPreference,
} from "@vrooli/proto-types/swarm-manager/v1/audio_common/audio_common_pb";
import {
  WakeWordTemplateSchema,
  type UpdateWakeWordTemplateRequest,
} from "@vrooli/proto-types/swarm-manager/v1/audio_admin/audio_admin_pb";
import {
  TranscribeStreamEventSchema,
  TranscribeStreamRequestSchema,
} from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

vi.mock("../../lib/api-client", () => ({
  API_BASE: "https://test/apps/swarm-manager/proxy",
}));

interface UpdateStreamConfigArg {
  updateMask: { paths: string[] };
  config: {
    vadSilenceMs?: number;
    strategyPreference?: StrategyPreference;
    streamingMode?: StreamingMode;
  };
}

function requireDefined<T>(value: T | undefined, message: string): T {
  if (value === undefined) throw new Error(message);
  return value;
}

// jsdom's Blob doesn't implement arrayBuffer(); blobToBytes/blobFormat only
// need .arrayBuffer() and .type, so a minimal stand-in is enough here.
function fakeBlob(bytes: Uint8Array, type: string): Blob {
  return {
    type,
    size: bytes.byteLength,
    arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
  } as unknown as Blob;
}

const updateMock = vi.fn<(req: UpdateStreamConfigArg) => Promise<{ config: Record<string, unknown> }>>();
const getMock = vi.fn();
const wwUpdateMock = vi.fn<(req: UpdateWakeWordTemplateRequest) => Promise<{ config: unknown }>>();
const wwGetMock = vi.fn<() => Promise<{ config: unknown }>>();

vi.mock("@connectrpc/connect", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@connectrpc/connect")>();
  return {
    ...actual,
    createClient: () => ({
      getStreamConfig: getMock,
      updateStreamConfig: updateMock,
      getWakeWordConfig: wwGetMock,
      updateWakeWordTemplate: wwUpdateMock,
      deleteWakeWordTemplate: vi.fn(),
      getSpeakerVerificationStatus: vi.fn(),
      getSpeakerVerificationConfig: vi.fn(),
      updateSpeakerVerificationConfig: vi.fn(),
      enrollSpeakerVerification: vi.fn(),
      deleteSpeakerVerificationProfile: vi.fn(),
      transcribe: vi.fn(),
    }),
  };
});

describe("browser dictation", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("opens the scenario proxy, waits for admission and preserves binary replay cursors", async () => {
    const sockets: BrowserSocket[] = [];
    class BrowserSocket {
      static OPEN = 1;
      readyState = BrowserSocket.OPEN;
      bufferedAmount = 0;
      send = vi.fn<(bytes: Uint8Array) => void>();
      close = vi.fn();
      onopen?: () => void;
      onmessage?: (message: { data: Uint8Array }) => void;
      constructor(readonly url: string) { sockets.push(this); }
    }
    vi.stubGlobal("WebSocket", BrowserSocket);
    const { openVoiceStream } = await import("./voice");
    const handlers = { onReady: vi.fn(), onEvent: vi.fn(), onClose: vi.fn() };
    const start = {
      language: "en", sessionId: "codec-test", resumeToken: "resume", protocolVersion: 2 as const,
      generation: 7n, inputFormat: "pcm_s16le" as const, sampleRateHz: 16000,
    };
    const connection = openVoiceStream(start, handlers);
    const socket = requireDefined(sockets[0], "browser WebSocket was not opened");
    expect(socket.url).toBe("wss://test/apps/swarm-manager/proxy/api/v1/voice/transcribe-stream-v2");
    socket.onopen?.();

    const frame = (target: BrowserSocket, index: number) => fromBinary(
      TranscribeStreamRequestSchema, requireDefined(target.send.mock.calls[index]?.[0], "missing outgoing frame"),
    ).payload;
    const emit = (target: BrowserSocket, event: NonNullable<Parameters<typeof create<typeof TranscribeStreamEventSchema>>[1]>) =>
      target.onmessage?.({ data: toBinary(TranscribeStreamEventSchema, create(TranscribeStreamEventSchema, event)) });
    const audio = { sequence: 4n, startSample: 160n, endSample: 320n, audio: new Uint8Array([1, 2]), sha256: new Uint8Array(32) };
    connection.sendAudio(audio);
    expect(socket.send).toHaveBeenCalledTimes(1);
    expect(frame(socket, 0)).toMatchObject({
      case: "start", value: { sessionId: "codec-test", resumeToken: "resume", generation: 7n, protocolVersion: 2, inputSampleRateHz: 16000 },
    });

    emit(socket, { event: { case: "sessionStatus", value: { state: "accepted", providerTier: 1, providerId: "sherpa", modelId: "zipformer" } } });
    expect(handlers.onReady).toHaveBeenCalledOnce();
    expect(handlers.onEvent).toHaveBeenLastCalledWith(expect.objectContaining({
      type: "status", providerTier: "local", providerId: "sherpa", modelId: "zipformer",
    }));
    connection.sendAudio(audio);
    expect(frame(socket, 1)).toMatchObject({ case: "audioChunk", value: audio });
    emit(socket, { event: { case: "partial", value: { text: "hello" } } });
    expect(handlers.onEvent).toHaveBeenLastCalledWith({ type: "partial", text: "hello", segmentLocal: false });
    const segment = { event: { case: "segment" as const, value: { text: "hello world", segmentId: "segment-1", startSample: 160n, endSample: 320n } } };
    emit(socket, segment);
    expect(handlers.onEvent).toHaveBeenLastCalledWith(expect.objectContaining({
      type: "segment-final", text: "hello world", segmentId: "segment-1", endSample: 320,
    }));
    connection.close();

    const resumed = openVoiceStream(start, handlers);
    const resumedSocket = requireDefined(sockets[1], "retry WebSocket was not opened");
    resumedSocket.onopen?.();
    expect(frame(resumedSocket, 0)).toEqual(frame(socket, 0));
    emit(resumedSocket, { event: { case: "sessionStatus", value: { state: "accepted" } } });
    resumed.end();
    expect(frame(resumedSocket, 1).case).toBe("end");
    emit(resumedSocket, { event: { case: "done", value: { terminalReason: "completed", finalText: "hello world" } } });
    expect(handlers.onEvent).toHaveBeenLastCalledWith(expect.objectContaining({ type: "final", text: "hello world" }));
    resumed.close();
  });
});

// Setup registers the real scenario voice adapter before test mocks are installed.
// Reload the adapter dependency so these codec tests use their explicit RPC/base mocks.
beforeEach(() => vi.resetModules());

describe("getVoiceStreamConfig", () => {
  beforeEach(() => {
    getMock.mockReset();
    updateMock.mockReset();
  });
  afterEach(() => {
    vi.resetModules();
  });

  it("decodes the five advanced fields", async () => {
    // Each relay has separately generated enum definitions.
    expect(StreamingMode).toMatchObject({ UNSPECIFIED: 0, AUTO: 1, OFF: 2 });
    expect(StrategyPreference).toMatchObject({ UNSPECIFIED: 0, AUTO: 1, VAD: 2, OVERLAP: 3, PASSTHROUGH: 4 });
    getMock.mockResolvedValueOnce({
      config: {
        flushIntervalMs: 250,
        minDeltaBytes: 16384,
        overlapBytes: 2048,
        persistentMode: false,
        wakeWordEnabled: false,
        wakeWordThreshold: 0,
        segmentSilenceMs: 800,
        streamingMode: StreamingMode.AUTO,
        strategyPreference: StrategyPreference.OVERLAP,
        vadSilenceMs: 1200,
        overlapWindowMs: 3000,
        overlapCommitRuns: 3,
      },
    });
    const { getVoiceStreamConfig } = await import("./voice");
    const cfg = await getVoiceStreamConfig();
    expect(cfg.streamingMode).toBe("auto");
    expect(cfg.strategyPreference).toBe("overlap");
    expect(cfg.vadSilenceMs).toBe(1200);
    expect(cfg.overlapWindowMs).toBe(3000);
    expect(cfg.overlapCommitRuns).toBe(3);
  });

  it("defaults advanced fields when the server omits them", async () => {
    getMock.mockResolvedValueOnce({ config: undefined });
    const { getVoiceStreamConfig } = await import("./voice");
    const cfg = await getVoiceStreamConfig();
    expect(cfg.streamingMode).toBe("unspecified");
    expect(cfg.strategyPreference).toBe("unspecified");
    expect(cfg.vadSilenceMs).toBe(0);
    expect(cfg.overlapWindowMs).toBe(0);
    expect(cfg.overlapCommitRuns).toBe(0);
  });
});

describe("updateVoiceStreamConfig", () => {
  beforeEach(() => {
    getMock.mockReset();
    updateMock.mockReset();
  });
  afterEach(() => {
    vi.resetModules();
  });

  it("builds a FieldMask that includes patched advanced paths", async () => {
    updateMock.mockResolvedValueOnce({
      config: {
        flushIntervalMs: 0, minDeltaBytes: 0, overlapBytes: 0,
        persistentMode: false, wakeWordEnabled: false, wakeWordThreshold: 0, segmentSilenceMs: 0,
        streamingMode: StreamingMode.AUTO,
        strategyPreference: StrategyPreference.VAD,
        vadSilenceMs: 1500,
        overlapWindowMs: 0,
        overlapCommitRuns: 0,
      },
    });
    const { updateVoiceStreamConfig } = await import("./voice");
    await updateVoiceStreamConfig({
      vadSilenceMs: 1500,
      strategyPreference: "vad",
      streamingMode: "auto",
      overlapWindowMs: 2500,
      overlapCommitRuns: 2,
    });
    expect(updateMock).toHaveBeenCalledTimes(1);
    const callArg = requireDefined(updateMock.mock.calls[0], "updateStreamConfig was not called")[0];
    const paths: string[] = callArg.updateMask.paths;
    expect(paths).toContain("vad_silence_ms");
    expect(paths).toContain("strategy_preference");
    expect(paths).toContain("streaming_mode");
    expect(paths).toContain("overlap_window_ms");
    expect(paths).toContain("overlap_commit_runs");
    expect(callArg.config.vadSilenceMs).toBe(1500);
    expect(callArg.config.strategyPreference).toBe(StrategyPreference.VAD);
    expect(callArg.config.streamingMode).toBe(StreamingMode.AUTO);
  });

  it("omits paths for fields that were not patched", async () => {
    updateMock.mockResolvedValueOnce({ config: {} });
    const { updateVoiceStreamConfig } = await import("./voice");
    await updateVoiceStreamConfig({ vadSilenceMs: 900 });
    const callArg = requireDefined(updateMock.mock.calls[0], "updateStreamConfig was not called")[0];
    const paths: string[] = callArg.updateMask.paths;
    expect(paths).toEqual(["vad_silence_ms"]);
  });
});

describe("updateWakeWordConfig", () => {
  beforeEach(() => {
    wwUpdateMock.mockReset();
    wwGetMock.mockReset();
  });
  afterEach(() => {
    vi.resetModules();
  });

  it("builds a proto request from raw blobs that encodes without throwing", async () => {
    // Regression for `[internal] Invalid time value`: the old code force-cast
    // an ISO-string `updatedAt` onto the Timestamp field, and protobuf-es threw
    // while encoding. Here we build the message the production way and prove the
    // wire-encoding step (where it used to crash) succeeds, with updatedAt unset.
    wwUpdateMock.mockImplementationOnce(async (req) => ({ config: { configured: true, template: req.template } }));
    const { updateWakeWordConfig } = await import("./voice");

    const blobs = [0, 1, 2].map(() => fakeBlob(new Uint8Array([1, 2, 3, 4, 5]), "audio/webm"));
    const result = await updateWakeWordConfig({
      label: "Hey Vrooli",
      threshold: 0.65,
      samples: blobs.map((audio) => ({ audio, sampleRateHz: 16000 })),
    });

    expect(wwUpdateMock).toHaveBeenCalledTimes(1);
    const tmpl = requireDefined(
      requireDefined(wwUpdateMock.mock.calls[0], "updateWakeWordTemplate was not called")[0].template,
      "request template was undefined",
    );
    expect(tmpl.label).toBe("Hey Vrooli");
    expect(tmpl.threshold).toBeCloseTo(0.65);
    expect(tmpl.samples).toHaveLength(3);
    expect(tmpl.samples[0]?.audio.length).toBe(5);
    expect(tmpl.samples[0]?.format).toBe(AudioFormat.WEBM);
    expect(tmpl.samples[0]?.sampleRateHz).toBe(16000);
    // The crash site: encoding the message. updatedAt must be unset.
    expect(tmpl.updatedAt).toBeUndefined();
    expect(() => toBinary(WakeWordTemplateSchema, tmpl)).not.toThrow();
    // And the decoded round-trip exposes raw samples, not feature objects.
    expect(result.configured).toBe(true);
    expect(result.template?.samples[0]?.mime).toBe("audio/webm");
  });
});

describe("getWakeWordConfig", () => {
  beforeEach(() => {
    wwUpdateMock.mockReset();
    wwGetMock.mockReset();
  });
  afterEach(() => {
    vi.resetModules();
  });

  it("decodes persisted samples as RAW audio (bytes + mime), not feature objects", async () => {
    // Regression for the broken load path: it used to cast raw-audio samples to
    // feature-less AudioFeatures (no `data`/`kind`), so detection could never
    // match. Decoded samples must carry the audio bytes + a playable mime.
    wwGetMock.mockResolvedValueOnce({
      config: {
        configured: true,
        template: {
          label: "Hey Vrooli",
          threshold: 0.7,
          samples: [
            { audio: new Uint8Array([9, 8, 7]), format: AudioFormat.WEBM, sampleRateHz: 16000 },
            { audio: new Uint8Array([1, 2]), format: AudioFormat.WAV, sampleRateHz: 16000 },
          ],
          updatedAt: undefined,
        },
      },
    });
    const { getWakeWordConfig } = await import("./voice");
    const cfg = await getWakeWordConfig();

    expect(cfg.configured).toBe(true);
    expect(cfg.template?.label).toBe("Hey Vrooli");
    expect(cfg.template?.samples).toHaveLength(2);
    const first = requireDefined(cfg.template?.samples[0], "missing first sample");
    expect(Array.from(first.audio)).toEqual([9, 8, 7]);
    expect(first.mime).toBe("audio/webm");
    expect(first.sampleRateHz).toBe(16000);
    expect(cfg.template?.samples[1]?.mime).toBe("audio/wav");
    // Not cast to engine features.
    expect(first).not.toHaveProperty("data");
    expect(first).not.toHaveProperty("kind");
  });
});
