import {
  audioFormatFromString,
  audioFormatToMime,
  speakerCapabilityLabel,
  timestampToISO,
} from "./protomap";
import {
  decodeSpeakerVerificationConfig,
  decodeVoiceStreamConfig,
  encodeSpeakerVerificationConfigPatch,
  encodeVoiceStreamConfigPatch,
  type SpeakerVerificationConfig,
  type VoiceStreamConfig,
  type WireSpeakerConfig,
  type WireStreamConfig,
} from "./voiceConfig";
import type { RetainedTranscriptionRoute } from "../transport";
import { directTranscript, readTranscriptionReply, retainedTranscriptionOptions, retryTranscription, type TranscriptionReply } from "./voiceTranscription";

// A persisted wake-word sample as it lives on the wire: RAW audio bytes plus
// enough metadata to rehydrate a playable Blob and re-derive MFCC features on
// load. Features themselves are never persisted (see extractFromBytes.ts).
export interface WakeWordSampleData {
  /** Raw recorded audio bytes (webm/opus/…). */
  audio: Uint8Array;
  /** MIME type for Blob rehydration + `<audio>` playback. */
  mime: string;
  /** Sample rate the audio represents. */
  sampleRateHz: number;
}

export interface WakeWordTemplateData {
  label: string;
  threshold: number;
  samples: WakeWordSampleData[];
  /** ISO timestamp, server/display metadata only (never client-authored). */
  updatedAt: string;
}

export interface WakeWordConfig {
  configured: boolean;
  template: WakeWordTemplateData | null;
}

// Input to updateWakeWordConfig: the raw recorded blobs to persist. The client
// sends audio, not features — the server stores the proto verbatim.
export interface WakeWordSampleInput {
  audio: Blob;
  sampleRateHz: number;
}

export interface WakeWordTemplateInput {
  label: string;
  threshold: number;
  samples: WakeWordSampleInput[];
}

export interface SpeakerVerificationProfile {
  id: string;
  display_name: string;
  created_at: string;
  updated_at: string;
  model_name: string;
  embedding_dim: number;
  sample_rate: number;
  enrollment_audio_seconds: number;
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
  display_name: string;
  embedding_dim: number;
  sample_rate: number;
  enrollment_audio_seconds: number;
  model_name: string;
  created_at: string;
}

export interface SpeakerVerificationEnrollResult {
  enrollment: SpeakerVerificationEnrollmentResponse;
  config: SpeakerVerificationConfig;
}

type WireTimestamp = Parameters<typeof timestampToISO>[0];
type WireWakeWordSample = Pick<WakeWordSampleData, "audio" | "sampleRateHz"> & { format: number };
type WireWakeWordTemplateInput = Pick<WakeWordTemplateData, "label" | "threshold"> & {
  samples: WireWakeWordSample[];
};
type WireWakeWordConfig = {
  configured: boolean;
  template?: WireWakeWordTemplateInput & { updatedAt?: WireTimestamp };
};
type WireSpeakerProfile = {
  id: string;
  displayName: string;
  modelName: string;
  notes: string;
  createdAt?: WireTimestamp;
  updatedAt?: WireTimestamp;
  embeddingDim: number;
  sampleRate: number;
  enrollmentAudioSeconds: number;
};
type WireSpeakerStatus = Pick<SpeakerVerificationStatusResponse,
  "resourceReady" | "profileConfigured" | "profileExists" | "profileCount"> & {
  config?: WireSpeakerConfig;
  capability: number;
  capabilityLabel: string;
  profiles: WireSpeakerProfile[];
  info?: Pick<SpeakerVerificationInfo, "backend" | "model" | "device" | "version"> & {
    sampleRate: number;
    embeddingDim: number;
  };
  checkedAt?: WireTimestamp;
};
type EnrollRequest = {
  audio: Uint8Array;
  format: number;
  profileId: string;
  displayName: string;
  notes: string;
  addToActive?: boolean;
  enable?: boolean;
};
type FieldMask = { paths: string[] };
type ConfigReply<Config> = Promise<{ config?: Config }>;
type EmptyRequest = Record<string, never>;

interface RelayVoiceAdmin {
  getStreamConfig(request: EmptyRequest): ConfigReply<WireStreamConfig>;
  updateStreamConfig(request: { updateMask: FieldMask; config: Partial<WireStreamConfig> }): ConfigReply<WireStreamConfig>;
  getWakeWordConfig(request: EmptyRequest): ConfigReply<WireWakeWordConfig>;
  updateWakeWordTemplate(request: { template: WireWakeWordTemplateInput }): ConfigReply<WireWakeWordConfig>;
  deleteWakeWordTemplate(request: EmptyRequest): ConfigReply<WireWakeWordConfig>;
  getSpeakerConfig(request: EmptyRequest): ConfigReply<WireSpeakerConfig>;
  updateSpeakerConfig(request: { updateMask: FieldMask; config: Partial<WireSpeakerConfig> }): ConfigReply<WireSpeakerConfig>;
  getSpeakerStatus(request: EmptyRequest): Promise<{ status?: WireSpeakerStatus }>;
  listSpeakerProfiles(request: EmptyRequest): Promise<{ profiles: WireSpeakerProfile[] }>;
  enrollSpeakerProfile(request: EnrollRequest): Promise<{
    config?: WireSpeakerConfig;
    enrollment?: Omit<WireSpeakerProfile, "id" | "notes" | "updatedAt"> & { profileId: string };
  }>;
  clearSpeakerProfileBinding(request: EmptyRequest): ConfigReply<WireSpeakerConfig>;
  unbindSpeakerProfile(request: { profileId: string }): ConfigReply<WireSpeakerConfig>;
  deleteSpeakerProfile(request: { profileId: string }): ConfigReply<WireSpeakerConfig>;
}

interface RelayVoiceRuntime {
  transcribe(request: {
    audio: Uint8Array;
    format: number;
    language: string;
    skipSpeakerVerification: boolean;
    initialPrompt: string;
  }, options?: { headers: Record<string, string> }): Promise<TranscriptionReply>;
}

interface RelayVoiceMessages {
  fieldMask(paths: string[]): FieldMask;
  wakeWordTemplate(input: WireWakeWordTemplateInput): WireWakeWordTemplateInput;
}

async function blobToBytes(b: Blob): Promise<Uint8Array> {
  return new Uint8Array(await b.arrayBuffer());
}

function blobFormat(b: Blob): string {
  const mime = (b.type || "").toLowerCase();
  if (mime.includes("webm")) return "webm";
  if (mime.includes("wav")) return "wav";
  if (mime.includes("mp3") || mime.includes("mpeg")) return "mp3";
  if (mime.includes("ogg")) return "ogg";
  if (mime.includes("flac")) return "flac";
  return mime.split(";")[0]?.split("/")[1] ?? "webm";
}

function decodeWakeWord(cfg: WireWakeWordConfig | undefined): WakeWordConfig {
  const configured = cfg?.configured ?? false;
  const tmpl = cfg?.template;
  let template: WakeWordTemplateData | null = null;
  if (configured && tmpl) {
    template = {
      label: tmpl.label,
      threshold: tmpl.threshold,
      samples: tmpl.samples.map((s) => ({
        audio: s.audio,
        mime: audioFormatToMime(s.format),
        sampleRateHz: s.sampleRateHz,
      })),
      updatedAt: timestampToISO(tmpl.updatedAt),
    };
  }
  return { configured, template };
}

function decodeSpeakerProfile(p: WireSpeakerProfile): SpeakerVerificationProfile {
  return {
    id: p.id,
    display_name: p.displayName,
    created_at: timestampToISO(p.createdAt),
    updated_at: timestampToISO(p.updatedAt),
    model_name: p.modelName,
    embedding_dim: p.embeddingDim,
    sample_rate: p.sampleRate,
    enrollment_audio_seconds: p.enrollmentAudioSeconds,
    notes: p.notes,
  };
}

export function createRelayTranscription(runtime: RelayVoiceRuntime) {
  async function transcribe(
    audioBlob: Blob,
    language: string | undefined,
    skipSpeakerVerification: boolean,
    route?: RetainedTranscriptionRoute,
  ) {
    const resp = await runtime.transcribe({
      audio: await blobToBytes(audioBlob),
      format: audioFormatFromString(blobFormat(audioBlob)),
      language: language ?? "",
      skipSpeakerVerification,
      initialPrompt: "",
    }, retainedTranscriptionOptions(route));
    return readTranscriptionReply(resp, route);
  }

  function transcribeAudioWithRetryDetailed(blob: Blob, attempts = 2, language?: string, route?: RetainedTranscriptionRoute) {
    return retryTranscription(() => transcribe(blob, language, false, route), attempts);
  }

  return {
    transcribeAudioWithRetryDetailed,
    async transcribeAudio(blob: Blob, language?: string, route?: RetainedTranscriptionRoute) {
      return directTranscript(await transcribe(blob, language, false, route));
    },
    async transcribeAudioBypassFilter(blob: Blob, language?: string) {
      return directTranscript(await transcribe(blob, language, true));
    },
    async transcribeAudioWithRetry(blob: Blob, attempts = 2, language?: string, route?: RetainedTranscriptionRoute) {
      return directTranscript(await transcribeAudioWithRetryDetailed(blob, attempts, language, route));
    },
  };
}

/** Shared client behavior for hosts exposing Audio Tools through a same-origin relay. */
export function createRelayVoiceApi(admin: RelayVoiceAdmin, runtime: RelayVoiceRuntime, messages: RelayVoiceMessages) {
  return {
    ...createRelayTranscription(runtime),

    async getVoiceStreamConfig(): Promise<VoiceStreamConfig> {
      const resp = await admin.getStreamConfig({});
      return decodeVoiceStreamConfig(resp.config);
    },

    async updateVoiceStreamConfig(patch: Partial<VoiceStreamConfig>): Promise<VoiceStreamConfig> {
      const { paths, config } = encodeVoiceStreamConfigPatch(patch);
      const resp = await admin.updateStreamConfig({
        updateMask: messages.fieldMask(paths),
        config,
      });
      return decodeVoiceStreamConfig(resp.config);
    },

    async getWakeWordConfig(): Promise<WakeWordConfig> {
      const resp = await admin.getWakeWordConfig({});
      return decodeWakeWord(resp.config);
    },

    async updateWakeWordConfig(input: WakeWordTemplateInput): Promise<WakeWordConfig> {
      const samples = await Promise.all(
        input.samples.map(async (s) => ({
          audio: await blobToBytes(s.audio),
          format: audioFormatFromString(blobFormat(s.audio)),
          sampleRateHz: s.sampleRateHz,
        })),
      );
      // updated_at is intentionally omitted — it is server/display metadata, never
      // client-authored. Assigning an ISO string here was the original crash:
      // protobuf-es encodes the Timestamp field via new Date(NaN).toISOString().
      const template = messages.wakeWordTemplate({
        label: input.label,
        threshold: input.threshold,
        samples,
      });
      const resp = await admin.updateWakeWordTemplate({ template });
      return decodeWakeWord(resp.config);
    },

    async deleteWakeWordConfig(): Promise<WakeWordConfig> {
      const resp = await admin.deleteWakeWordTemplate({});
      return decodeWakeWord(resp.config);
    },

    async getSpeakerVerificationConfig(): Promise<SpeakerVerificationConfig> {
      const resp = await admin.getSpeakerConfig({});
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async updateSpeakerVerificationConfig(
      patch: Partial<SpeakerVerificationConfig>,
    ): Promise<SpeakerVerificationConfig> {
      const { paths, config } = encodeSpeakerVerificationConfigPatch(patch);
      const resp = await admin.updateSpeakerConfig({
        updateMask: messages.fieldMask(paths),
        config,
      });
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async getSpeakerVerificationStatus(): Promise<SpeakerVerificationStatusResponse> {
      const resp = await admin.getSpeakerStatus({});
      const st = resp.status;
      if (!st) throw new Error("speaker status response missing status field");
      return {
        config: decodeSpeakerVerificationConfig(st.config),
        capability: speakerCapabilityLabel(st.capability),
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
      const resp = await admin.listSpeakerProfiles({});
      return resp.profiles.map(decodeSpeakerProfile);
    },

    async enrollSpeakerVerificationProfile(args: {
      audioBlob: Blob;
      profileId?: string;
      displayName?: string;
      notes?: string;
      addToActive?: boolean;
      enable?: boolean;
    }): Promise<SpeakerVerificationEnrollResult> {
      const req: EnrollRequest = {
        audio: await blobToBytes(args.audioBlob),
        format: audioFormatFromString(blobFormat(args.audioBlob)),
        profileId: args.profileId ?? "",
        displayName: args.displayName ?? "",
        notes: args.notes ?? "",
      };
      if (args.addToActive !== undefined) req.addToActive = args.addToActive;
      if (args.enable !== undefined) req.enable = args.enable;
      const resp = await admin.enrollSpeakerProfile(req);
      const en = resp.enrollment;
      return {
        enrollment: {
          profile_id: en?.profileId ?? "",
          display_name: en?.displayName ?? "",
          embedding_dim: en?.embeddingDim ?? 0,
          sample_rate: en?.sampleRate ?? 0,
          enrollment_audio_seconds: en?.enrollmentAudioSeconds ?? 0,
          model_name: en?.modelName ?? "",
          created_at: timestampToISO(en?.createdAt),
        },
        config: decodeSpeakerVerificationConfig(resp.config),
      };
    },

    async clearSpeakerVerificationProfile(): Promise<SpeakerVerificationConfig> {
      const resp = await admin.clearSpeakerProfileBinding({});
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async removeSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> {
      const resp = await admin.unbindSpeakerProfile({ profileId });
      return decodeSpeakerVerificationConfig(resp.config);
    },

    async deleteSpeakerVerificationProfile(profileId: string): Promise<SpeakerVerificationConfig> {
      const resp = await admin.deleteSpeakerProfile({ profileId });
      return decodeSpeakerVerificationConfig(resp.config);
    },
  };
}
