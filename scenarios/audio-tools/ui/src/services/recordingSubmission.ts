import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { isRecordingAudioFormat } from "./recordingInput";

type PendingRecording = { requestKey: string; format: AudioFormat; uploadId?: string };
type SavedRecording = { pending?: PendingRecording; retiredLegacyKey?: string };

export const RECORDING_SCOPE_HEADER = "X-Audio-Recording-Scope";

export function recordingRequestOptions(signal?: AbortSignal, ownerScope?: string) {
  return ownerScope ? { signal, headers: { [RECORDING_SCOPE_HEADER]: ownerScope } } : { signal };
}

export function recordingFingerprint(digest: Uint8Array) {
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function readRecording(slot: string): SavedRecording {
  try {
    const raw = sessionStorage.getItem(slot);
    if (!raw) return {};
    const saved: unknown = JSON.parse(raw);
    if (!isRecord(saved)) return {};
    const { requestKey, format, uploadId, retiredLegacyKey } = saved;
    return {
      pending: typeof requestKey === "string" && requestKey.trim() ? {
        requestKey,
        // Older staged uploads used WAV for every file.
        format: isRecordingAudioFormat(format) ? format : AudioFormat.WAV,
        uploadId: typeof uploadId === "string" ? uploadId : undefined,
      } : undefined,
      retiredLegacyKey: typeof retiredLegacyKey === "string" ? retiredLegacyKey : undefined,
    };
  } catch {
    // The current mounted view can still retry with its in-memory key.
  }
  return {};
}

export function recordingSubmission(legacySlot: string, ownerScope?: string, startNew = false) {
  const slot = ownerScope ? `${legacySlot}:owner:${ownerScope}` : legacySlot;
  const saved = readRecording(slot);
  const legacy = ownerScope ? readRecording(legacySlot).pending : undefined;
  // Untagged records do not identify their owner. Let each scoped owner try
  // its own recovery without deleting another owner's legacy candidate.
  const legacyCandidate = legacy?.requestKey !== saved.retiredLegacyKey ? legacy : undefined;

  return {
    previous: startNew ? undefined : saved.pending ?? legacyCandidate,
    save(value: PendingRecording) {
      try {
        sessionStorage.setItem(slot, JSON.stringify({ ...value, retiredLegacyKey: readRecording(slot).retiredLegacyKey }));
      } catch {
        // Storage policy or quota can disable recovery after reload.
      }
    },
    complete(requestKey: string) {
      const current = readRecording(slot);
      if (current.pending?.requestKey !== requestKey) return;
      try {
        const retiredLegacyKey = legacy?.requestKey ?? current.retiredLegacyKey;
        if (retiredLegacyKey) sessionStorage.setItem(slot, JSON.stringify({ retiredLegacyKey }));
        else sessionStorage.removeItem(slot);
      } catch {
        // A stale pending key can only recover the original owner-bound job.
      }
    },
  };
}
