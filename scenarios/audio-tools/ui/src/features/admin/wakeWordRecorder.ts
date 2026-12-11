import type { WakeWordSample } from "../../services/wakeWord";
import { recordAdminEnrollment, type AdminRecordHandle } from "./adminEnrollmentRecorder";

const MAX_CLIP_MS = 3000;

export type RecordHandle = AdminRecordHandle<WakeWordSample>;

export function recordWakeWordSample(signal?: AbortSignal): Promise<RecordHandle> {
  return recordAdminEnrollment("wake-word-enrollment", MAX_CLIP_MS, signal);
}
