import { createClient } from "@connectrpc/connect";
import { STTAdminService } from "@vrooli/proto-types/audio-tools/v1/stt/stt_admin_pb";
import { transport } from "../api/client";
import { createWakeWordApi } from "../audio-integration/api/wakeWord";

export type { WakeWordSample, WakeWordTemplate, WakeWordConfig } from "../audio-integration/api/wakeWord";

// Admin actions stay on Audio Tools' same-origin transport.
export const {
  getWakeWordConfig,
  updateWakeWordConfig: saveWakeWordTemplate,
  deleteWakeWordConfig: deleteWakeWordTemplate,
} = createWakeWordApi(createClient(STTAdminService, transport));
