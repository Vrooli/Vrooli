// HOST DIFFERENCE: Audio Tools stores the original container and sample rate
// in STTAdminService. Both its admin UI and embedded listener read those bytes.
import { timestampToISO } from "@vrooli/audio-capture-browser";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import type { MessageInitShape } from "@bufbuild/protobuf";
import type { WakeWordConfigSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import type { AudioToolsClient } from "../client";

/** The service persists encoded recordings. Feature vectors live only in the listener. */
export interface WakeWordSample {
  audio: Uint8Array;
  format: AudioFormat;
  sampleRateHz: number;
}

export interface WakeWordTemplate {
  label: string;
  threshold: number;
  samples: WakeWordSample[];
}

export interface WakeWordConfig {
  configured: boolean;
  template: (WakeWordTemplate & { updatedAt: string }) | null;
}

type StoredConfig = MessageInitShape<typeof WakeWordConfigSchema>;

function decode(config?: StoredConfig): WakeWordConfig {
  const configured = config?.configured ?? false;
  const source = configured && config?.template;
  if (!source) return { configured, template: null };
  return {
    configured,
    template: {
      label: source.label ?? "",
      threshold: source.threshold ?? 0,
      updatedAt: timestampToISO(source.updatedAt),
      samples: (source.samples ?? []).map(sample => ({
        audio: sample.audio ?? new Uint8Array(),
        format: sample.format ?? AudioFormat.UNSPECIFIED,
        sampleRateHz: sample.sampleRateHz ?? 0,
      })),
    },
  };
}

export function createWakeWordApi(admin: AudioToolsClient["sttAdmin"]) {
  return {
    getWakeWordConfig: async () => decode((await admin.getWakeWordConfig({})).config),
    updateWakeWordConfig: async ({ label, threshold, samples }: WakeWordTemplate) =>
      decode((await admin.updateWakeWordTemplate({ template: { label, threshold, samples } })).config),
    deleteWakeWordConfig: async () => decode((await admin.deleteWakeWordTemplate({})).config),
  };
}
