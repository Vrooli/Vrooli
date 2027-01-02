import { recordAdminEnrollment, type AdminRecordHandle, type EnrollmentClip } from "./adminEnrollmentRecorder";

export type { EnrollmentClip } from "./adminEnrollmentRecorder";
export type EnrollRecordHandle = AdminRecordHandle<EnrollmentClip>;

export const MAX_ENROLL_CLIP_MS = 6000;

export async function recordEnrollmentClip(maxMs = MAX_ENROLL_CLIP_MS, signal?: AbortSignal): Promise<EnrollRecordHandle> {
  const handle = await recordAdminEnrollment("speaker-enrollment", maxMs, signal);
  return {
    stop: () => handle.stop(),
    done: handle.done.then(({ audio, format }) => ({ audio, format })),
  };
}
