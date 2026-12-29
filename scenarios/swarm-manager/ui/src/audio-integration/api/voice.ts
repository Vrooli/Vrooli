// Voice (STT) API client for audio-integration.
//
// HOST DIFFERENCE: Swarm Manager owns the same-origin Connect RPCs and WebSocket proxy.
// The shared browser package owns stream transport and recovery.

import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { resolveWsBase } from "@vrooli/api-base";
import { createClient as createConnectClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { TranscribeStreamEventSchema, TranscribeStreamRequestSchema, type TranscribeStreamEvent, type TranscribeStreamRequest } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { createRelayVoiceApi, openWebSocketVoiceStream, voiceProtobufEvent, type VoiceWebSocketCodec, type VoiceStreamConnection, type VoiceStreamHandlers, type VoiceStreamStart } from "@vrooli/audio-capture-browser";
import { API_BASE } from "../../lib/api-client";

import {
  AudioAdminService,
  WakeWordSampleSchema,
  WakeWordTemplateSchema,
} from "@vrooli/proto-types/swarm-manager/v1/audio_admin/audio_admin_pb";
import { AudioRuntimeService } from "@vrooli/proto-types/swarm-manager/v1/audio_runtime/audio_runtime_pb";

// Same-origin Connect-Web transport. Swarm-manager's AudioAdminService +
// AudioRuntimeService live at /vrooli.swarm_manager.v1.audio_*. The UI never
// resolves audio-tools on its own; the server owns the inter-scenario hop
// server-to-server via internal/audioports. API_BASE is re-exported from the
// app's single resolveApiBase SSOT (lib/api-client) for existing consumers.
export { API_BASE };
export const transport = createConnectTransport({ baseUrl: API_BASE });


const voiceWebSocketCodec: VoiceWebSocketCodec<TranscribeStreamRequest, TranscribeStreamEvent> = {
  start: (start) => create(TranscribeStreamRequestSchema, { payload: { case: "start", value: {
    language: start.language,
    initialPrompt: start.initialPrompt ?? "",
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
  decode: (event) => fromBinary(TranscribeStreamEventSchema, event),
  isReady: (response) => response.event.case === "sessionStatus" && response.event.value.state === "accepted",
  event: voiceProtobufEvent,
};

export function openVoiceStream(start: VoiceStreamStart, handlers: VoiceStreamHandlers): VoiceStreamConnection {
  const base = resolveWsBase({ explicitUrl: API_BASE, apiSuffix: "" }).replace(/\/+$/, "");
  return openWebSocketVoiceStream(`${base}/api/v1/voice/transcribe-stream-v2`, voiceWebSocketCodec, start, handlers);
}

export type {
  VoiceStreamConfig,
  WakeWordSampleData,
  WakeWordTemplateData,
  WakeWordConfig,
  WakeWordSampleInput,
  WakeWordTemplateInput,
  SpeakerVerificationConfig,
  SpeakerVerificationProfile,
  SpeakerVerificationInfo,
  SpeakerVerificationStatusResponse,
  SpeakerVerificationEnrollmentResponse,
  SpeakerVerificationEnrollResult,
} from "@vrooli/audio-capture-browser";

export const audioAdminClient = createConnectClient(AudioAdminService, transport);
export const audioRuntimeClient = createConnectClient(AudioRuntimeService, createConnectTransport({
  baseUrl: API_BASE,
  useBinaryFormat: true,
}));

export const {
  transcribeAudio,
  transcribeAudioBypassFilter,
  transcribeAudioWithRetry,
  transcribeAudioWithRetryDetailed,
  getVoiceStreamConfig,
  updateVoiceStreamConfig,
  getWakeWordConfig,
  updateWakeWordConfig,
  deleteWakeWordConfig,
  getSpeakerVerificationConfig,
  updateSpeakerVerificationConfig,
  getSpeakerVerificationStatus,
  listSpeakerVerificationProfiles,
  enrollSpeakerVerificationProfile,
  clearSpeakerVerificationProfile,
  removeSpeakerVerificationProfile,
  deleteSpeakerVerificationProfile,
} = createRelayVoiceApi(audioAdminClient, audioRuntimeClient, {
  fieldMask: (paths) => create(FieldMaskSchema, { paths }),
  wakeWordTemplate: (input) => create(WakeWordTemplateSchema, {
    ...input,
    samples: input.samples.map((sample) => create(WakeWordSampleSchema, sample)),
  }),
});
