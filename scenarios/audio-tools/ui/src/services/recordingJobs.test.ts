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
  it.each([
    [false, "recording.wav", "", AudioFormat.WAV],
    [true, "recording.M4A", "application/octet-stream", AudioFormat.AAC],
    [false, "unknown-recording", "audio/flac", AudioFormat.FLAC],
    [true, "recording.webm", "audio/mp4; codecs=mp4a.40.2", AudioFormat.AAC],
    [false, "legacy-recording", "", AudioFormat.WAV],
  ])("passes checkpoint mode %s and source %s over Connect", async (checkpointed, name, type, format) => {
    const bytes = Uint8Array.of(1, 4, 5);
    const file = Object.assign(new File([bytes], name, { type }), {
      arrayBuffer: async () => bytes.buffer,
    });
    const result = await submitRecording(file, "a377d54c-ce7b-4dbf-96c4-3f942c188414", checkpointed);
    expect(result).toMatchObject({ jobId: "new-job", status: RecordingJobStatus.QUEUED });
    expect(submitted).toHaveBeenCalledWith(expect.objectContaining({
      requestKey: "a377d54c-ce7b-4dbf-96c4-3f942c188414",
      checkpointed,
      localModelId: "",
      transcription: expect.objectContaining({ audio: bytes, format }),
    }));
  });

  it("uses recognized bytes before a conflicting MIME type and filename", async () => {
    const bytes = Uint8Array.of(0x66, 0x4c, 0x61, 0x43);
    const file = Object.assign(new File([bytes], "renamed.wav", { type: "audio/wav" }), {
      arrayBuffer: async () => bytes.buffer,
    });
    await submitRecording(file, "a377d54c-ce7b-4dbf-96c4-3f942c188414");
    expect(submitted).toHaveBeenLastCalledWith(expect.objectContaining({
      transcription: expect.objectContaining({ audio: bytes, format: AudioFormat.FLAC }),
    }));
  });
});
