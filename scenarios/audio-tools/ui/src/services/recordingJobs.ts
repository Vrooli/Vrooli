import { createClient } from "@connectrpc/connect";
import { RecordingJobsService } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { transport } from "../api/client";
import { recordingTranscriptionInput } from "./recordingInput";

export const recordingJobs = createClient(RecordingJobsService, transport);

export async function submitRecording(file: File, requestKey: string, checkpointed = false) {
  return recordingJobs.submitRecordingJob({
    requestKey,
    checkpointed,
    transcription: await recordingTranscriptionInput(file),
  });
}
