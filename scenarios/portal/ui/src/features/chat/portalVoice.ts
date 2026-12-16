import { voicePreference } from "../voice/preferences";
import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import {
  STTService,
  type TranscribeResponse,
} from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { STTAdminService } from "@vrooli/proto-types/audio-tools/v1/stt/stt_admin_pb";
import { AudioFormat, ResponseFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TTSService } from "@vrooli/proto-types/audio-tools/v1/tts/tts_pb";
import {
  PcmVoiceStreamProvider,
  PassiveListener,
  bytesToFeatures,
  UnaryWhisperProvider,
  createAudioFilterChain,
  createWakeWordEngine,
  playRecordingFaultCue,
  playRecordingStartCue,
  playRecordingStopCue,
  registerVoiceTransport,
  type StreamMessage,
  type VoiceTransport,
  type VoiceWebSocketCodec,
  openWebSocketVoiceStream,
  type AudioFeatures,
  type VoiceCoreServices,
  type VoiceCapabilityProbe,
  type WakeWordEngine,
} from "@vrooli/audio-capture-browser";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { resolveApiBase } from "@vrooli/api-base";
import {
  TranscribeStreamEventSchema,
  TranscribeStreamRequestSchema,
  type TranscribeStreamRequest,
  type TranscribeStreamEvent,
} from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

import { API_BASE } from "../../api/client";

const configuredAudioToolsURL = (
  (import.meta.env.VITE_AUDIO_TOOLS_API_URL as string | undefined)
  ?? (import.meta.env.AUDIO_TOOLS_API_URL as string | undefined)
  ?? ""
).trim();

function portalVoiceBase(): string {
  return `${resolveApiBase({ appendSuffix: true }).replace(/\/$/, "")}/portal/voice`;
}

function audioFormat(blob: Blob): AudioFormat {
  const type = blob.type.toLowerCase();
  if (type.includes("wav")) return AudioFormat.WAV;
  if (type.includes("ogg")) return AudioFormat.OGG;
  if (type.includes("mp3") || type.includes("mpeg")) return AudioFormat.MP3;
  if (type.includes("flac")) return AudioFormat.FLAC;
  return AudioFormat.WEBM;
}

async function transcribe(client: ReturnType<typeof createAudioToolsClients>["stt"], blob: Blob, language = ""): Promise<TranscribeResponse> {
  return client.transcribe({
    audio: new Uint8Array(await blob.arrayBuffer()),
    format: audioFormat(blob),
    language,
    skipSpeakerVerification: false,
    initialPrompt: "",
  });
}

function createAudioToolsClients(baseURL: string) {
  const transport = createConnectTransport({ baseUrl: baseURL });
  return {
    stt: createClient(STTService, transport),
    sttAdmin: createClient(STTAdminService, transport),
  };
}

export interface PortalSpeechRuntime {
  enabled: boolean;
  synthesize(text: string, signal?: AbortSignal): Promise<Blob>;
  capabilityCheck: () => Promise<boolean>;
}

/**
 * Optional server-side speech output. The runtime keeps the endpoint
 * credential-free and lets the caller abort synthesis before an audio effect
 * is started. When Audio Tools is absent, callers can choose browser speech
 * synthesis without changing the text composer.
 */
export function createPortalSpeechRuntime(baseURL = configuredAudioToolsURL || portalVoiceBase()): PortalSpeechRuntime {
  const enabled = baseURL.length > 0;
  const client = createClient(TTSService, createConnectTransport({ baseUrl: baseURL || API_BASE }));
  return {
    enabled,
    synthesize: async (text, signal) => {
      if (!enabled) throw new Error("Audio Tools is not configured.");
      const response = await client.synthesize({ text, voice: "", voiceOverrides: [], speed: 0, responseFormat: ResponseFormat.MP3, eventId: "", version: "", chunkIndex: 0 }, { signal });
      if (response.audio.length === 0) throw new Error("Audio Tools returned no audio.");
      return new Blob([response.audio as Uint8Array<ArrayBuffer>], { type: response.contentType || "audio/mpeg" });
    },
    capabilityCheck: async () => {
      if (!enabled) return false;
      try {
        const response = await fetch(`${baseURL.replace(/\/$/, "")}/health`, { cache: "no-store" });
        return response.ok;
      } catch {
        return false;
      }
    },
  };
}

export const portalSpeech = createPortalSpeechRuntime();

interface SegmentOrdinalState {
  byID: Map<string, number>;
  next: number;
}

function connectEventMessage(event: TranscribeStreamEvent, ordinal: SegmentOrdinalState): StreamMessage | null {
  switch (event.event.case) {
    case "partial": return { type: "partial", text: event.event.value.text };
    case "segment": {
      const segment = event.event.value;
      const segmentId = segment.segmentId || `${segment.startSample}:${segment.endSample}`;
      let segmentIndex = ordinal.byID.get(segmentId);
      if (segmentIndex === undefined) {
        segmentIndex = ordinal.next++;
        ordinal.byID.set(segmentId, segmentIndex);
      }
      return { type: "segment-final", text: segment.text, segmentId, segmentIndex, speakerPolicy: segment.speakerPolicy };
    }
    case "speakerRejection": return {
      type: "segment-rejected", score: event.event.value.score, threshold: event.event.value.threshold,
      segmentIndex: ordinal.next,
    };
    case "error": return { type: "error", code: event.event.value.code, text: event.event.value.message };
    case "vadState": return {
      type: "vad-state", voiced: event.event.value.voiced,
      silenceElapsedMs: Number(event.event.value.silenceElapsedMs),
      silenceTimeoutMs: Number(event.event.value.silenceTimeoutMs),
      tickSeq: Number(event.event.value.tickSeq), silenceTimedOut: event.event.value.silenceTimedOut,
    };
    case "acknowledgement": {
      const processedSequence = event.event.value.processedSequence;
      return {
        type: "status", code: "processed_acknowledgement",
        ...(processedSequence >= 0n && processedSequence <= BigInt(Number.MAX_SAFE_INTEGER)
          ? { processedSequence: Number(processedSequence) }
          : {}),
      };
    }
    case "sessionStatus": return {
      type: "status", code: `session_${event.event.value.state}`,
      text: event.event.value.recoveryGuidance,
    };
    case "done": return {
      type: "final", text: event.event.value.finalText,
      providerId: event.event.value.providerId, modelId: event.event.value.modelId,
    };
    case "wakeWord": return null;
    default: return null;
  }
}

function voiceSocketUrl(baseURL: string): string {
  const resolved = new URL(baseURL, typeof window === "undefined" ? "http://localhost" : window.location.href);
  if (resolved.protocol === "http:") resolved.protocol = "ws:";
  else if (resolved.protocol === "https:") resolved.protocol = "wss:";
  const path = resolved.pathname.replace(/\/+$/, "");
  const target = path.endsWith("/portal/voice")
    ? `${path}/transcribe-stream-v2`
    : `${path}/ws/stt/transcribe-stream-v2`;
  return `${resolved.origin}${target}`;
}

function createWebSocketVoiceTransport(baseURL: string): Pick<VoiceTransport, "openStream"> {
  const segmentOrdinals = new Map<string, SegmentOrdinalState>();
  const codec: VoiceWebSocketCodec<TranscribeStreamRequest, TranscribeStreamEvent> = {
    start: (start) => create(TranscribeStreamRequestSchema, { payload: { case: "start", value: {
      language: start.language,
      initialPrompt: start.initialPrompt || (start.language === "en" ? "Vrooli, Portal, Web Console, message input, text input, desktop." : ""),
      skipSpeakerVerification: start.skipSpeakerVerification ?? false,
      inputFormat: AudioFormat.PCM_S16LE,
      inputSampleRateHz: start.sampleRateHz,
      protocolVersion: start.protocolVersion,
      sessionId: start.sessionId,
      generation: start.generation,
      resumeToken: start.resumeToken,
    } } }),
    audio: (chunk) => create(TranscribeStreamRequestSchema, { payload: { case: "audioChunk", value: chunk } }),
    end: () => create(TranscribeStreamRequestSchema, { payload: { case: "end", value: {} } }),
    encode: (request) => toBinary(TranscribeStreamRequestSchema, request),
    decode: (bytes) => fromBinary(TranscribeStreamEventSchema, bytes),
    isReady: (response) => response.event.case === "sessionStatus" && response.event.value.state === "accepted",
    event: (event, start) => {
      const ordinalKey = `${start.sessionId}:${start.generation}`;
      const ordinal = segmentOrdinals.get(ordinalKey) ?? { byID: new Map<string, number>(), next: 0 };
      segmentOrdinals.set(ordinalKey, ordinal);
      const message = connectEventMessage(event, ordinal);
      if (event.event.case === "done") segmentOrdinals.delete(ordinalKey);
      return message;
    },
  };
  const url = voiceSocketUrl(baseURL);
  return {
    openStream(start, handlers) {
      return openWebSocketVoiceStream(url, codec, start, handlers);
    },
  };
}

export interface PortalVoiceServices {
  services: VoiceCoreServices;
  enabled: boolean;
  capabilityCheck: () => Promise<VoiceCapabilityProbe>;
}

export function createPortalVoiceServices(baseURL = configuredAudioToolsURL || portalVoiceBase()): PortalVoiceServices {
  const enabled = baseURL.length > 0;
  const clients = createAudioToolsClients((baseURL || portalVoiceBase()).replace(/\/$/, ""));
  registerVoiceTransport({
    ...createWebSocketVoiceTransport((baseURL || portalVoiceBase()).replace(/\/$/, "")),
    transcribeRetained: async (blob, language, _route) => {
      const response = await clients.stt.transcribe({
        audio: new Uint8Array(await blob.arrayBuffer()),
        format: audioFormat(blob),
        language,
        skipSpeakerVerification: false,
        initialPrompt: "",
      });
      return response.text;
    },
  });
  const services: VoiceCoreServices = {
    PcmVoiceStreamProvider,
    getVoiceStreamConfig: () => clients.sttAdmin.getStreamConfig({}),
    getWakeWordConfig: () => Promise.resolve({ configured: false, template: null }),
    transcribeAudio: async (blob) => (await transcribe(clients.stt, blob)).text,
    transcribeAudioBypassFilter: async (blob) => (await transcribe(clients.stt, blob)).text,
    createAudioFilterChain,
    playRecordingStartCue,
    playRecordingStopCue,
    playRecordingFaultCue,
    WhisperProvider: class extends UnaryWhisperProvider {
      constructor() {
        super(async (blob, _attempts, language) => (await transcribe(clients.stt, blob, language)).text.trim(),
          { settleEmptyCapture: true, discardOnDispose: true });
      }
    },
    bytesToFeatures: (bytes: Uint8Array, engine: WakeWordEngine): Promise<AudioFeatures> => bytesToFeatures(bytes, engine),
    createWakeWordEngine,
    PassiveListener,
  };
  const capabilityCheck = async (): Promise<VoiceCapabilityProbe> => {
    if (!enabled) return { whisperHealthy: false, streamingAvailable: false, capabilityReason: "Audio Tools is not configured." };
    try {
      const response = await fetch(`${baseURL.replace(/\/$/, "")}/health`, { cache: "no-store" });
      if (!response.ok) return { whisperHealthy: false, streamingAvailable: false, capabilityReason: `Audio Tools health returned HTTP ${response.status}.` };
      return { whisperHealthy: true, streamingAvailable: voicePreference() !== "batch" };
    } catch {
      return { whisperHealthy: false, streamingAvailable: false, capabilityReason: "Audio Tools is unavailable." };
    }
  };
  return { services, enabled, capabilityCheck };
}

export const portalVoice = createPortalVoiceServices();
