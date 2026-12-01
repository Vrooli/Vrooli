import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { RecordingJobStatus } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { describe, expect, it, vi } from "vitest";
import { submitRecording } from "./recordingJobs";

const submitted = vi.hoisted(() => vi.fn());
vi.mock("../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/client")>();
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { RecordingJobStatus, RecordingJobsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb");
  return {
    ...actual,
    transport: createRouterTransport((router) => {
      router.service(RecordingJobsService, {
        submitRecordingJob: (request) => {
          submitted(request);
          return { jobId: "new-job", status: RecordingJobStatus.QUEUED };
        },
      });
    }),
  };
});

describe("recording jobs client", () => {
  it.each([false, true])("passes the WAV envelope, request key and checkpoint mode %s over Connect", async (checkpointed) => {
    const bytes = Uint8Array.of(1, 4, 5);
    const file = Object.assign(new File([bytes], "recording.wav"), {
      arrayBuffer: async () => bytes.buffer,
    });
    const result = await submitRecording(file, "a377d54c-ce7b-4dbf-96c4-3f942c188414", checkpointed);
    expect(result).toMatchObject({ jobId: "new-job", status: RecordingJobStatus.QUEUED });
    expect(submitted).toHaveBeenCalledWith(expect.objectContaining({
      requestKey: "a377d54c-ce7b-4dbf-96c4-3f942c188414",
      checkpointed,
      localModelId: "",
      transcription: expect.objectContaining({ audio: bytes, format: AudioFormat.WAV }),
    }));
  });
});
