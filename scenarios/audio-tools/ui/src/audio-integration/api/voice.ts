// Voice (STT) API client for audio-integration.
// HOST DIFFERENCE: binds the shared browser voice surface to audio-tools RPCs.
//
// Binds to audio-tools' STTService contract and exposes a hook-shaped voice
// operation surface for consumer scenarios. The browser stream adapter reads
// baseUrl from the active AudioToolsClient registered
// via <AudioToolsProvider>.

import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { resolveWsBase } from "@vrooli/api-base";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TranscribeStreamEventSchema, TranscribeStreamRequestSchema, type TranscribeStreamEvent, type TranscribeStreamRequest } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";

import { recordingTranscriptionInput } from "../../services/recordingInput";
import { getActiveAudioToolsClient, useAudioToolsClient, type AudioToolsClient } from "../client";
import type { RetainedTranscription, RetainedTranscriptionRoute, WakeWordTemplate } from "@vrooli/audio-capture-browser";
import { openWebSocketVoiceStream, voiceProtobufEvent, type VoiceWebSocketCodec, type VoiceStreamConnection, type VoiceStreamHandlers, type VoiceStreamStart } from "@vrooli/audio-capture-browser";
import {
  decodeSpeakerVerificationConfig,
  decodeVoiceStreamConfig,
  encodeSpeakerVerificationConfigPatch,
  encodeVoiceStreamConfigPatch,
  readTranscriptionReply,
  retainedTranscriptionOptions,
  retryTranscription,
  timestampToISO,
  type SpeakerVerificationConfig,
  type VoiceStreamConfig as SharedVoiceStreamConfig,
} from "@vrooli/audio-capture-browser";

import type { SpeakerProfile, StreamConfig as StreamConfigMsg, WakeWordConfig as WakeWordConfigMsg, WakeWordTemplate as WakeWordTemplateMsg } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

const voiceWebSocketCodec: VoiceWebSocketCodec<TranscribeStreamRequest, TranscribeStreamEvent> = {
  start: (start) => {
    const params = typeof window === "undefined" ? new URLSearchParams() : new URLSearchParams(window.location.search);
    const engineId = start.dictation && start.initialPrompt ? "whisper-local" : params.get("stt_engine_id");
    const config = engineId ? { engineId } : undefined;
    return create(TranscribeStreamRequestSchema, { payload: { case: "start", value: {
      dictation: start.dictation ?? false,
      language: start.language, initialPrompt: start.initialPrompt ?? "", skipSpeakerVerification: start.skipSpeakerVerification ?? false,
      inputFormat: AudioFormat.PCM_S16LE, inputSampleRateHz: start.sampleRateHz, protocolVersion: start.protocolVersion,
      sessionId: start.sessionId, generation: start.generation, resumeToken: start.resumeToken, config,
    } } });
  },
  audio: (chunk) => create(TranscribeStreamRequestSchema, { payload: { case: "audioChunk", value: chunk } }),
  end: () => create(TranscribeStreamRequestSchema, { payload: { case: "end", value: {} } }),
  encode: (request) => toBinary(TranscribeStreamRequestSchema, request),
  decode: (event) => fromBinary(TranscribeStreamEventSchema, event),
  isReady: (response) => response.event.case === "sessionStatus" && response.event.value.state === "accepted",
  event: voiceProtobufEvent,
};

function openBrowserVoiceStream(client: AudioToolsClient, start: VoiceStreamStart, handlers: VoiceStreamHandlers): VoiceStreamConnection {
  // Resolve the configured API origin without api-base's default /ws suffix;
  // this adapter owns the complete versioned WebSocket path below.
  const base = resolveWsBase({ explicitUrl: client.baseUrl, apiSuffix: "" }).replace(/\/+$/, "");
  return openWebSocketVoiceStream(`${base}/ws/stt/transcribe-stream-v2`, voiceWebSocketCodec, start, handlers);
}

export type VoiceTranscriptionResult = RetainedTranscription;

// Mirrors audio-tools' StreamConfig (proto) end-to-end. Client-side VAD timing
// — the mic-button ring and segment-boundary emission — must derive from
// vadSilenceMs, not from any local default.
export interface VoiceStreamConfig extends SharedVoiceStreamConfig {
  engineId: string;
  /**
   * overlapMaxStallRejects bounds how many consecutive divergence-rejected
   * commit attempts the Overlap-Agree strategy tolerates before it
   * force-commits the longest stable prefix (the stall fallback). 0 disables
   * the guard; the persisted default is 3.
   */
  overlapMaxStallRejects: number;
}

export interface WakeWordConfig {
  configured: boolean;
  template: WakeWordTemplate | null;
}

export type { SpeakerVerificationConfig } from "@vrooli/audio-capture-browser";

export interface SpeakerVerificationProfile {
  id: string;
  display_name: string;
  created_at: string;
  updated_at: string;
  model_name: string;
  embedding_dim: number;
  sample_rate: number;
  clip_count: number;
  total_voiced_seconds: number;
  notes: string;
}

export interface SpeakerVerificationInfo {
  backend: string;
  model: string;
  device: string;
  sample_rate: number;
  version: string;
  embedding_dim: number;
}

export interface SpeakerVerificationStatusResponse {
  config: SpeakerVerificationConfig;
  capability: string;
  capabilityLabel?: string;
  resourceReady: boolean;
  profileConfigured: boolean;
  profileExists: boolean;
  profileCount: number;
  profiles?: SpeakerVerificationProfile[];
  info?: SpeakerVerificationInfo;
  checkedAt: string;
}

export interface SpeakerVerificationEnrollmentResponse {
  profile_id: string;
  clip_id: string;
  label: string;
  voiced_seconds: number;
  clip_count: number;
  total_voiced_seconds: number;
  embedding_dim: number;
  sample_rate: number;
  model_name: string;
  created_at: string;
}

export interface SpeakerVerificationEnrollResult {
  enrollment: SpeakerVerificationEnrollmentResponse;
  config: SpeakerVerificationConfig;
}

function capturedAudioInput(blob: Blob) {
  return recordingTranscriptionInput(blob, blob.type ? AudioFormat.UNSPECIFIED : AudioFormat.WEBM);
}

function decodeStreamConfig(c: StreamConfigMsg | undefined): VoiceStreamConfig {
  return {
    ...decodeVoiceStreamConfig(c),
    engineId: c?.engineId ?? "",
    overlapMaxStallRejects: c?.overlapMaxStallRejects ?? 0,
  };
}

function decodeWakeWord(cfg: WakeWordConfigMsg | undefined): WakeWordConfig {
  const configured = cfg?.configured ?? false;
  const tmpl = cfg?.template;
  let template: WakeWordTemplate | null = null;
  if (configured && tmpl) {
    template = {
      label: tmpl.label,
      threshold: tmpl.threshold,
      samples: tmpl.samples.map((s) => ({
        audio: s.audio,
        format: s.format,
        sampleRateHz: s.sampleRateHz,
      })) as unknown as WakeWordTemplate["samples"],
      updatedAt: timestampToISO(tmpl.updatedAt),
    };
  }
  return { configured, template };
}

function decodeSpeakerProfile(p: SpeakerProfile): SpeakerVerificationProfile {
  return {
    id: p.id,
    display_name: p.displayName,
    created_at: timestampToISO(p.createdAt),
    updated_at: timestampToISO(p.updatedAt),
    model_name: p.modelName,
    embedding_dim: p.embeddingDim,
    sample_rate: p.sampleRate,
    clip_count: p.clipCount,
    total_voiced_seconds: p.totalVoicedSeconds,
    notes: p.notes,
  };
}

export function createVoiceApi(client: AudioToolsClient) {
  const api = {
    openVoiceStream(start: VoiceStreamStart, handlers: VoiceStreamHandlers): VoiceStreamConnection {
      return openBrowserVoiceStream(client, start, handlers);
    },

    async transcribeAudioDetailed(audioBlob: Blob, language?: string, route?: RetainedTranscriptionRoute, signal?: AbortSignal): Promise<VoiceTranscriptionResult> {
      signal?.throwIfAborted();
      const input = await capturedAudioInput(audioBlob);
      signal?.throwIfAborted();
      const options = retainedTranscriptionOptions(route);
      const resp = await client.stt.transcribe({
        ...input,
        language: language ?? "",
        skipSpeakerVerification: false,
        initialPrompt: route?.initialPrompt ?? "",
      }, signal ? { ...options, signal } : options);
      return readTranscriptionReply(resp, route);
    },

    async transcribeAudio(audioBlob: Blob, language?: string): Promise<string> {
      return (await api.transcribeAudioDetailed(audioBlob, language)).text;
    },

    async transcribeAudioBypassFilter(audioBlob: Blob, language?: string): Promise<string> {
      const resp = await client.stt.transcribe({
        ...await capturedAudioInput(audioBlob),
        language: language ?? "",
        skipSpeakerVerification: true,
        initialPrompt: "",
      });
      return resp.text;
    },

    async transcribeAudioWithRetry(audioBlob: Blob, maxAttempts = 2, language?: string, route?: RetainedTranscriptionRoute): Promise<string> {
      return (await api.transcribeAudioWithRetryDetailed(audioBlob, maxAttempts, language, route)).text;
    },

    async transcribeAudioWithRetryDetailed(audioBlob: Blob, maxAttempts = 2, language?: string, route?: RetainedTranscriptionRoute): Promise<VoiceTranscriptionResult> {
      return retryTranscription(() => api.transcribeAudioDetailed(audioBlob, language, route), maxAttempts);
    },

    async getVoiceStreamConfig(): Promise<VoiceStreamConfig> {
      const resp = await client.sttAdmin.getStreamConfig({});
      return decodeStreamConfig(resp.config);
    },

    async updateVoiceStreamConfig(patch: Partial<VoiceStreamConfig>): Promise<VoiceStreamConfig> {
      const { paths, config: sharedConfig } = encodeVoiceStreamConfigPatch(patch);
      const { overlapMaxStallRejects } = patch;
      if (overlapMaxStallRejects !== undefined) {
        paths.push("overlap_max_stall_rejects");
      }
      const config = overlapMaxStallRejects === undefined ? sharedConfig : { ...sharedConfig, overlapMaxStallRejects };
      const resp = await client.sttAdmin.updateStreamConfig({
        updateMask: create(FieldMaskSchema, { paths }),
        config,
      });
      return decodeStreamConfig(resp.config);
    },

    async getWakeWordConfig(): Promise<WakeWordConfig> {
      const resp = await client.sttAdmin.getWakeWordConfig({});
      return decodeWakeWord(resp.config);
    },

    async updateWakeWordConfig(template: WakeWordTemplate): Promise<WakeWordConfig> {
      // The embed-side WakeWordTemplate domain shape carries an array
      // of {audio, format, sampleRateHz} samples that are already
      // compatible with the proto message; the proto generator
      // accepts a plain object init.
      const resp = await client.sttAdmin.updateWakeWordTemplate({
        template: template as unknown as WakeWordTemplateMsg,
      });
      return decodeWakeWord(resp.config);
    },

    async deleteWakeWordConfig(): Promise<WakeWordConfig> {
      const resp = await client.sttAdmin.deleteWakeWordTemplate({});
      return decodeWakeWord(resp.config);
    },

    async getSpeakerVerificationConfig(): Promise<SpeakerVerificationConfig> {
      const resp = await client.sttAdmin.getSpeakerConfig({});
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async updateSpeakerVerificationConfig(
      patch: Partial<SpeakerVerificationConfig>,
    ): Promise<SpeakerVerificationConfig> {
      const { paths, config } = encodeSpeakerVerificationConfigPatch(patch);
      const resp = await client.sttAdmin.updateSpeakerConfig({
        updateMask: create(FieldMaskSchema, { paths }),
        config,
      });
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async getSpeakerVerificationStatus(): Promise<SpeakerVerificationStatusResponse> {
      const resp = await client.sttAdmin.getSpeakerStatus({});
      const st = resp.status;
      if (!st) throw new Error("speaker status response missing status field");
      return {
        config: decodeSpeakerVerificationConfig(st.config),
        capability: st.capability,
        capabilityLabel: st.capabilityLabel || undefined,
        resourceReady: st.resourceReady,
        profileConfigured: st.profileConfigured,
        profileExists: st.profileExists,
        profileCount: st.profileCount,
        profiles: st.profiles.map(decodeSpeakerProfile),
        info: st.info
          ? {
              backend: st.info.backend,
              model: st.info.model,
              device: st.info.device,
              sample_rate: st.info.sampleRate,
              version: st.info.version,
              embedding_dim: st.info.embeddingDim,
            }
          : undefined,
        checkedAt: timestampToISO(st.checkedAt),
      };
    },

    async listSpeakerVerificationProfiles(): Promise<SpeakerVerificationProfile[]> {
      const resp = await client.sttAdmin.listSpeakerProfiles({});
      return resp.profiles.map(decodeSpeakerProfile);
    },

    async enrollSpeakerVerificationProfile(args: {
      audioBlob: Blob;
      profileId?: string;
      displayName?: string;
      notes?: string;
      label?: string;
      addToActive?: boolean;
      enable?: boolean;
    }): Promise<SpeakerVerificationEnrollResult> {
      const req: Record<string, unknown> = {
        ...await capturedAudioInput(args.audioBlob),
        profileId: args.profileId ?? "",
        displayName: args.displayName ?? "",
        notes: args.notes ?? "",
        label: args.label ?? "",
      };
      if (args.addToActive !== undefined) req.addToActive = args.addToActive;
      if (args.enable !== undefined) req.enable = args.enable;
      const resp = await client.sttAdmin.enrollSpeakerProfile(
        req,
      );
      const en = resp.enrollment;
      return {
        enrollment: {
          profile_id: en?.profileId ?? "",
          clip_id: en?.clipId ?? "",
          label: en?.label ?? "",
          voiced_seconds: en?.voicedSeconds ?? 0,
          clip_count: en?.clipCount ?? 0,
          total_voiced_seconds: en?.totalVoicedSeconds ?? 0,
          embedding_dim: en?.embeddingDim ?? 0,
          sample_rate: en?.sampleRate ?? 0,
          model_name: en?.modelName ?? "",
          created_at: timestampToISO(en?.createdAt),
        },
        config: decodeSpeakerVerificationConfig(resp.config),
      };
    },

    async clearSpeakerVerificationProfile(): Promise<SpeakerVerificationConfig> {
      const resp = await client.sttAdmin.clearSpeakerProfileBinding({});
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async removeSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> {
      const resp = await client.sttAdmin.unbindSpeakerProfile({ profileId });
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async deleteSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> {
      const resp = await client.sttAdmin.deleteSpeakerProfile({ profileId });
      return decodeSpeakerVerificationConfig(resp.config);
    },
  };
  return api;
}

/** Convenience hook: pulls the active client from context and binds Voice ops. */
export function useVoiceApi() {
  return createVoiceApi(useAudioToolsClient());
}

// Module-level singleton bound to whichever AudioToolsClient is currently
// registered via <AudioToolsProvider>. Cached per client identity so that
// switching clients (e.g. in tests) rebinds the api surface.
let _lazyClient: AudioToolsClient | null = null;
let _lazyApi: ReturnType<typeof createVoiceApi> | null = null;
function lazy() {
  const client = getActiveAudioToolsClient();
  if (_lazyApi === null || _lazyClient !== client) {
    _lazyClient = client;
    _lazyApi = createVoiceApi(client);
  }
  return _lazyApi;
}

export function openVoiceStream(start: VoiceStreamStart, handlers: VoiceStreamHandlers): VoiceStreamConnection { return lazy().openVoiceStream(start, handlers); }
export function transcribeAudio(audioBlob: Blob, language?: string): Promise<string> { return lazy().transcribeAudio(audioBlob, language); }
export function transcribeAudioDetailed(audioBlob: Blob, language?: string, route?: RetainedTranscriptionRoute, signal?: AbortSignal) {
  return lazy().transcribeAudioDetailed(audioBlob, language, route, signal);
}
export function transcribeAudioBypassFilter(audioBlob: Blob, language?: string): Promise<string> { return lazy().transcribeAudioBypassFilter(audioBlob, language); }
export function transcribeAudioWithRetry(audioBlob: Blob, maxAttempts = 2, language?: string, route?: RetainedTranscriptionRoute): Promise<string> { return lazy().transcribeAudioWithRetry(audioBlob, maxAttempts, language, route); }
export function transcribeAudioWithRetryDetailed(audioBlob: Blob, maxAttempts = 2, language?: string, route?: RetainedTranscriptionRoute): Promise<VoiceTranscriptionResult> { return lazy().transcribeAudioWithRetryDetailed(audioBlob, maxAttempts, language, route); }
export function getVoiceStreamConfig(): Promise<VoiceStreamConfig> { return lazy().getVoiceStreamConfig(); }
export function updateVoiceStreamConfig(patch: Partial<VoiceStreamConfig>): Promise<VoiceStreamConfig> { return lazy().updateVoiceStreamConfig(patch); }
export function getWakeWordConfig(): Promise<WakeWordConfig> { return lazy().getWakeWordConfig(); }
export function updateWakeWordConfig(template: WakeWordTemplate): Promise<WakeWordConfig> { return lazy().updateWakeWordConfig(template); }
export function deleteWakeWordConfig(): Promise<WakeWordConfig> { return lazy().deleteWakeWordConfig(); }
export function getSpeakerVerificationConfig(): Promise<SpeakerVerificationConfig> { return lazy().getSpeakerVerificationConfig(); }
export function updateSpeakerVerificationConfig(patch: Partial<SpeakerVerificationConfig>): Promise<SpeakerVerificationConfig> { return lazy().updateSpeakerVerificationConfig(patch); }
export function getSpeakerVerificationStatus(): Promise<SpeakerVerificationStatusResponse> { return lazy().getSpeakerVerificationStatus(); }
export function listSpeakerVerificationProfiles(): Promise<SpeakerVerificationProfile[]> { return lazy().listSpeakerVerificationProfiles(); }
export function enrollSpeakerVerificationProfile(args: {
  audioBlob: Blob;
  profileId?: string;
  displayName?: string;
  notes?: string;
  addToActive?: boolean;
  enable?: boolean;
}): Promise<SpeakerVerificationEnrollResult> { return lazy().enrollSpeakerVerificationProfile(args); }
export function clearSpeakerVerificationProfile(): Promise<SpeakerVerificationConfig> { return lazy().clearSpeakerVerificationProfile(); }
export function removeSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> { return lazy().removeSpeakerVerificationProfile(profileId); }
export function deleteSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> { return lazy().deleteSpeakerVerificationProfile(profileId); }
