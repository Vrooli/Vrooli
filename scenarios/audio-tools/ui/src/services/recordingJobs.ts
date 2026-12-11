import { createClient } from "@connectrpc/connect";
import { digestAudio } from "@vrooli/audio-capture-browser";
import { RecordingJobsService } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { mediaTransport, transport } from "../api/client";
import { recordingTranscriptionInput } from "./recordingInput";
import { recordingFingerprint, recordingRequestOptions, recordingSubmission } from "./recordingSubmission";

export const recordingJobs = createClient(RecordingJobsService, transport);
const inlineRecordingJobs = createClient(RecordingJobsService, mediaTransport);

export async function submitRecording(file: File, requestKey: string, checkpointed = false, signal?: AbortSignal, ownerScope?: string, diarizeSpeakers = false, denoiseEnabled = false) {
  const { audio, format: detectedFormat } = await recordingTranscriptionInput(file);
  signal?.throwIfAborted();
  const fingerprint = recordingFingerprint(new Uint8Array(await digestAudio(audio.buffer)));
  signal?.throwIfAborted();
  const baseSlot = `audio-tools.recording-inline.v1:${checkpointed}:${diarizeSpeakers}:${audio.byteLength}:${fingerprint}`;
  const slot = denoiseEnabled ? `${baseSlot}:denoise` : baseSlot;
  const submission = recordingSubmission(slot, ownerScope);
  const previous = submission.previous;
  requestKey = previous?.requestKey ?? requestKey;
  const format = previous?.format ?? detectedFormat;
  submission.save({ requestKey, format });
  const job = await inlineRecordingJobs.submitRecordingJob({
    requestKey,
    checkpointed,
    transcription: { audio, format, diarizeSpeakers, denoiseEnabled },
  }, recordingRequestOptions(signal, ownerScope));
  signal?.throwIfAborted();
  submission.complete(requestKey);
  return job;
}
