import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { Code, ConnectError } from "@connectrpc/connect";
import { RecordingJobStatus, type SubmitRecordingJobRequest } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { submitRecording } from "./recordingJobs";

const submitted = vi.hoisted(() => vi.fn<(request: SubmitRecordingJobRequest) => void>());
const scopeHeader = vi.hoisted(() => vi.fn<(header: string | null) => void>());
vi.mock("../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/client")>();
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { RecordingJobStatus, RecordingJobsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb");
  const transport = createRouterTransport((router) => {
      router.service(RecordingJobsService, {
        submitRecordingJob: (request, context) => {
          scopeHeader(context.requestHeader.get("X-Audio-Recording-Scope"));
          submitted(request);
          return { jobId: "new-job", status: RecordingJobStatus.QUEUED };
        },
      });
    });
  return { ...actual, transport, mediaTransport: transport };
});

beforeEach(() => {
  submitted.mockReset();
  scopeHeader.mockReset();
  sessionStorage.clear();
});

function fileWithBytes(bytes: Uint8Array<ArrayBuffer>, name: string, type = "") {
  return Object.assign(new File([bytes], name, { type }), {
    arrayBuffer: () => Promise.resolve(bytes.buffer),
  });
}

describe("recording jobs client", () => {
  it.each([
    [false, "recording.wav", "", AudioFormat.WAV],
    [true, "recording.M4A", "application/octet-stream", AudioFormat.AAC],
    [false, "unknown-recording", "audio/flac", AudioFormat.FLAC],
    [true, "recording.webm", "audio/mp4; codecs=mp4a.40.2", AudioFormat.AAC],
    [false, "legacy-recording", "", AudioFormat.WAV],
  ])("passes checkpoint mode %s and source %s over Connect", async (checkpointed, name, type, format) => {
    const bytes = Uint8Array.of(1, 4, 5);
    const file = fileWithBytes(bytes, name, type);
    const result = await submitRecording(file, "a377d54c-ce7b-4dbf-96c4-3f942c188414", checkpointed);
    expect(result).toMatchObject({ jobId: "new-job", status: RecordingJobStatus.QUEUED });
    expect(submitted).toHaveBeenCalledWith(expect.objectContaining({
      requestKey: "a377d54c-ce7b-4dbf-96c4-3f942c188414",
      checkpointed,
      localModelId: "",
      transcription: expect.objectContaining({ audio: bytes, format }),
    }));
  });

  it("sends speaker diarization as an explicit opt-in", async () => {
    const file = fileWithBytes(Uint8Array.of(1, 4, 5), "recording.wav");
    await submitRecording(file, "a377d54c-7b7c-4f96-8c4f-3f942c188414", false, undefined, undefined, true);
    expect(submitted).toHaveBeenCalledWith(expect.objectContaining({
      transcription: expect.objectContaining({ diarizeSpeakers: true }),
    }));
  });

  it("uses recognized bytes before a conflicting MIME type and filename", async () => {
    const bytes = Uint8Array.of(0x66, 0x4c, 0x61, 0x43);
    const file = fileWithBytes(bytes, "renamed.wav", "audio/wav");
    await submitRecording(file, "a377d54c-ce7b-4dbf-96c4-3f942c188414");
    expect(submitted).toHaveBeenLastCalledWith(expect.objectContaining({
      transcription: expect.objectContaining({ audio: bytes, format: AudioFormat.FLAC }),
    }));
  });

  it("recovers an interrupted inline submission across file selections and original format hints", async () => {
    const firstKey = "a377d54c-ce7b-4dbf-96c4-3f942c188414";
    const nextKey = "a377d54c-ce7b-4dbf-96c4-3f942c188415";
    const bytes = Uint8Array.of(1, 4, 5, 7);
    const first = fileWithBytes(bytes, "recording.M4A", "audio/aac");
    const renamed = fileWithBytes(bytes, "renamed.wav", "audio/wav");
    submitted.mockImplementationOnce(() => { throw new ConnectError("receipt lost", Code.Unavailable); });

    await expect(submitRecording(first, firstKey)).rejects.toThrow("receipt lost");
    await submitRecording(renamed, nextKey);
    expect(submitted.mock.calls[1]?.[0]).toMatchObject({
      requestKey: firstKey,
      transcription: { audio: bytes, format: AudioFormat.AAC },
    });
    await submitRecording(renamed, nextKey);
    expect(submitted.mock.calls[2]?.[0]).toMatchObject({
      requestKey: nextKey,
      transcription: { audio: bytes, format: AudioFormat.WAV },
    });
  });

  it("keeps interrupted keys distinct for changed bytes and checkpoint mode", async () => {
    const firstKey = "a377d54c-ce7b-4dbf-96c4-3f942c188414";
    const nextKey = "a377d54c-ce7b-4dbf-96c4-3f942c188415";
    const file = fileWithBytes(Uint8Array.of(1, 2), "recording.wav");
    submitted.mockImplementationOnce(() => { throw new ConnectError("receipt lost", Code.Unavailable); });
    await expect(submitRecording(file, firstKey)).rejects.toThrow("receipt lost");
    await submitRecording(file, nextKey, true);
    await submitRecording(fileWithBytes(Uint8Array.of(1, 3), "recording.wav"), nextKey);
    expect(submitted.mock.calls.map(([request]) => request.requestKey)).toEqual([firstKey, nextKey, nextKey]);
  });

  it("keeps the original key when the browser aborts before acknowledging the reply", async () => {
    const firstKey = "a377d54c-ce7b-4dbf-96c4-3f942c188414";
    const nextKey = "a377d54c-ce7b-4dbf-96c4-3f942c188415";
    const controller = new AbortController();
    const file = fileWithBytes(Uint8Array.of(1, 2), "recording.wav");
    submitted.mockImplementationOnce(() => controller.abort());
    await expect(submitRecording(file, firstKey, false, controller.signal)).rejects.toThrow();
    expect(submitted).toHaveBeenCalledOnce();
    await submitRecording(file, nextKey);
    expect(submitted.mock.calls[1]?.[0].requestKey).toBe(firstKey);
  });

  it("keeps a committed retry separate from the same file under another recording owner", async () => {
    const file = fileWithBytes(Uint8Array.of(1, 2), "recording.wav");
    const first = "a".repeat(64);
    const second = "b".repeat(64);
    submitted.mockImplementationOnce(() => { throw new ConnectError("receipt lost", Code.Unavailable); });

    await expect(submitRecording(file, "owner-a-original", false, undefined, first)).rejects.toThrow("receipt lost");
    await submitRecording(file, "owner-b-new", false, undefined, second);
    await submitRecording(file, "owner-a-retry", false, undefined, first);
    expect(submitted.mock.calls.map(([request]) => request.requestKey)).toEqual(["owner-a-original", "owner-b-new", "owner-a-original"]);
    expect(scopeHeader.mock.calls.map(([header]) => header)).toEqual([first, second, first]);
  });

  it("retires a legacy candidate only for the successful owner", async () => {
    const file = fileWithBytes(Uint8Array.of(1, 2), "recording.wav");
    const first = "a".repeat(64);
    const second = "b".repeat(64);
    submitted.mockImplementationOnce(() => { throw new ConnectError("old receipt lost", Code.Unavailable); });

    await expect(submitRecording(file, "legacy-key")).rejects.toThrow("old receipt lost");
    await submitRecording(file, "new-b-key", false, undefined, second);
    await submitRecording(file, "subsequent-b-key", false, undefined, second);
    await submitRecording(file, "new-a-key", false, undefined, first);
    expect(submitted.mock.calls.map(([request]) => request.requestKey)).toEqual(["legacy-key", "legacy-key", "subsequent-b-key", "legacy-key"]);
  });
});
