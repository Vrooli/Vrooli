import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { digestAudio, digestAudioBlobInWorker } from "@vrooli/audio-capture-browser";
import { type RecordingUpload, RecordingUploadsService } from "@vrooli/proto-types/audio-tools/v1/stt/recording_uploads_pb";
import { mediaTransport } from "../api/client";
import { recordingJobs } from "./recordingJobs";
import { readRecordingAudioFormat } from "./recordingInput";
import { recordingFingerprint, recordingRequestOptions, recordingSubmission } from "./recordingSubmission";

export const INLINE_RECORDING_MAX_BYTES = 10 * 1024 * 1024;
export const STAGED_RECORDING_MAX_BYTES = 256 * 1024 * 1024;
const CHUNK_BYTES = 4 * 1024 * 1024;

const uploads = createClient(RecordingUploadsService, mediaTransport);

export class SavedRecordingUploadUnavailable extends Error {}

function cursor(upload: RecordingUpload, total: number, sha256: Uint8Array): number {
  const received = Number(upload.receivedBytes);
  if (upload.totalBytes !== BigInt(total) || received < 0 || received > total ||
      received !== Math.min(total, upload.nextSequence * CHUNK_BYTES) ||
      (upload.sealed && received !== total) ||
      upload.sha256.length !== sha256.length || !upload.sha256.every((byte, index) => byte === sha256[index])) {
    throw new Error("Recording upload metadata does not match the selected file.");
  }
  return received;
}

export async function submitStagedRecording(file: File, requestKey: string, {
  signal, onProgress, startNew, ownerScope, diarizeSpeakers, denoiseEnabled,
}: { signal: AbortSignal; onProgress: (received: number) => void; startNew: boolean; ownerScope?: string; diarizeSpeakers?: boolean; denoiseEnabled?: boolean }) {
  if (file.size > STAGED_RECORDING_MAX_BYTES) throw new RangeError("Recording exceeds staged upload limit.");
  const sha256 = new Uint8Array(await digestAudioBlobInWorker(file, signal));
  signal.throwIfAborted();
  const fingerprint = recordingFingerprint(sha256);
  const baseSlot = `audio-tools.recording-upload.v1:${file.size}:${fingerprint}:${!!diarizeSpeakers}`;
  const slot = denoiseEnabled ? `${baseSlot}:denoise` : baseSlot;
  const submission = recordingSubmission(slot, ownerScope, startNew);
  const previous = submission.previous;
  const format = previous?.format ?? await readRecordingAudioFormat(file);
  signal.throwIfAborted();
  const options = recordingRequestOptions(signal, ownerScope);
  requestKey = previous?.requestKey ?? requestKey;
  let upload: RecordingUpload;
  if (previous?.uploadId) {
    try {
      // The server confirms this upload belongs to the current account before
      // any previous job key is used or any audio bytes are sent.
      upload = await uploads.getRecordingUpload({ uploadId: previous.uploadId }, options);
      if (upload.uploadId !== previous.uploadId) throw new SavedRecordingUploadUnavailable();
    } catch (error) {
      if (ConnectError.from(error).code === Code.NotFound) throw new SavedRecordingUploadUnavailable();
      throw error;
    }
  } else {
    submission.save({ requestKey, format });
    upload = await uploads.beginRecordingUpload({ requestKey, totalBytes: BigInt(file.size), sha256 }, options);
  }
  let offset = cursor(upload, file.size, sha256);
  submission.save({ requestKey, uploadId: upload.uploadId, format });
  onProgress(offset);
  while (offset < file.size) {
    const buffer = await file.slice(offset, offset + CHUNK_BYTES).arrayBuffer();
    const request = {
      uploadId: upload.uploadId,
      sequence: upload.nextSequence,
      data: new Uint8Array(buffer),
      sha256: new Uint8Array(await digestAudio(buffer)),
    };
    let next: RecordingUpload;
    try {
      next = await uploads.appendRecordingUploadChunk(request, options);
    } catch (error) {
      signal.throwIfAborted();
      const code = ConnectError.from(error).code;
      if (![Code.Unknown, Code.Unavailable, Code.DeadlineExceeded].includes(code)) {
        throw error;
      }
      // A transport failure can follow a committed append. Read the same
      // owner-bound upload first and resend only an uncommitted chunk.
      next = await uploads.getRecordingUpload({ uploadId: upload.uploadId }, options);
      if (next.uploadId === upload.uploadId && cursor(next, file.size, sha256) === offset) {
        next = await uploads.appendRecordingUploadChunk(request, options);
      }
    }
    const nextOffset = cursor(next, file.size, sha256);
    if (next.uploadId !== upload.uploadId || nextOffset < offset + buffer.byteLength) {
      throw new Error("Recording upload did not acknowledge the chunk.");
    }
    upload = next;
    offset = nextOffset;
    onProgress(offset);
  }
  if (!upload.sealed) {
    const sealed = await uploads.sealRecordingUpload({ uploadId: upload.uploadId }, options);
    if (!sealed.sealed || sealed.uploadId !== upload.uploadId) throw new Error("Recording upload was not sealed.");
    cursor(sealed, file.size, sha256);
  }
  const job = await recordingJobs.submitRecordingJob({
    requestKey,
    checkpointed: true,
    sealedUploadId: upload.uploadId,
    transcription: { format, diarizeSpeakers: !!diarizeSpeakers, denoiseEnabled: !!denoiseEnabled },
  }, options);
  signal.throwIfAborted();
  submission.complete(requestKey);
  return job;
}
