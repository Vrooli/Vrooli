import { Blob as NodeBlob, Buffer } from "node:buffer";
import { Code, ConnectError, type ServiceImpl } from "@connectrpc/connect";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import type { RecordingJobsService } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import type { RecordingUploadsService } from "@vrooli/proto-types/audio-tools/v1/stt/recording_uploads_pb";
import { assert, beforeEach, describe, expect, it, vi } from "vitest";
import { SavedRecordingUploadUnavailable, submitStagedRecording } from "./recordingUploads";

type UploadHandlers = ServiceImpl<typeof RecordingUploadsService>;

const state = vi.hoisted(() => ({
  begin: vi.fn<UploadHandlers["beginRecordingUpload"]>(),
  get: vi.fn<UploadHandlers["getRecordingUpload"]>(),
  append: vi.fn<UploadHandlers["appendRecordingUploadChunk"]>(),
  seal: vi.fn<UploadHandlers["sealRecordingUpload"]>(),
  submit: vi.fn<ServiceImpl<typeof RecordingJobsService>["submitRecordingJob"]>(),
}));
vi.mock("@vrooli/audio-capture-browser", () => ({
  digestAudioBlobInWorker: () => Promise.resolve(new Uint8Array(32).fill(18).buffer),
  digestAudio: () => Promise.resolve(new Uint8Array(32).fill(42).buffer),
}));
vi.mock("../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/client")>();
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { RecordingUploadsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_uploads_pb");
  const { RecordingJobsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb");
  const transport = createRouterTransport((router) => {
    router.service(RecordingUploadsService, {
      beginRecordingUpload: state.begin,
      getRecordingUpload: state.get,
      appendRecordingUploadChunk: state.append,
      sealRecordingUpload: state.seal,
    });
    router.service(RecordingJobsService, { submitRecordingJob: state.submit });
  });
  return { ...actual, transport, mediaTransport: transport };
});

const mib = 1024 * 1024;
const size = 11 * mib;
const slot = `audio-tools.recording-upload.v1:${size}:${"12".repeat(32)}:false`;

function fixtureFile(name = "recording.wav") {
  const bytes = new Uint8Array(size);
  const file = new File([bytes], name);
  const buffer = new NodeBlob([bytes]);
  // jsdom lacks Blob.arrayBuffer; retain its File identity and standard slice semantics.
  Object.defineProperty(file, "slice", { value: buffer.slice.bind(buffer) });
  return file;
}

function upload(received: number, nextSequence: number, sealed = false) {
  return {
    uploadId: "owned-upload", totalBytes: BigInt(size), receivedBytes: BigInt(received),
    nextSequence, sealed, sha256: new Uint8Array(32).fill(18),
  };
}

function options(startNew = false) {
  return { signal: new AbortController().signal, onProgress: vi.fn(), startNew };
}

beforeEach(() => {
  sessionStorage.clear();
  vi.resetAllMocks();
});

describe("staged recording uploads", () => {
  it.each(["{", "null", "[]", '{"requestKey":"  ","uploadId":"stale"}', '{"requestKey":42}'])(
    "ignores an invalid recovery record %s and uses the new request and format", async (raw) => {
      sessionStorage.setItem(slot, raw);
      state.begin.mockReturnValue(upload(size, 3, true));
      state.submit.mockReturnValue({ jobId: "new-job" });
      await submitStagedRecording(fixtureFile("new.flac"), "fresh-key", options());
      expect(state.get).not.toHaveBeenCalled();
      expect(state.begin.mock.calls[0]?.[0].requestKey).toBe("fresh-key");
      expect(state.submit.mock.calls[0]?.[0]).toMatchObject({
        requestKey: "fresh-key", transcription: { format: AudioFormat.FLAC },
      });
    },
  );

  it("replays a lost Begin per owner after a different owner completes the same file", async () => {
    const first = "a".repeat(64);
    const second = "b".repeat(64);
    state.begin.mockImplementationOnce(() => { throw new ConnectError("begin reply lost", Code.Unavailable); })
      .mockReturnValue(upload(size, 3, true));
    state.submit.mockReturnValue({ jobId: "job" });
    const file = fixtureFile();

    await expect(submitStagedRecording(file, "owner-a-original", { ...options(), ownerScope: first })).rejects.toThrow("begin reply lost");
    await submitStagedRecording(file, "owner-b-new", { ...options(), ownerScope: second });
    await submitStagedRecording(file, "owner-a-retry", { ...options(), ownerScope: first });
    expect(state.begin.mock.calls.map(([request, context]) => [request.requestKey, context.requestHeader.get("X-Audio-Recording-Scope")])).toEqual([
      ["owner-a-original", first], ["owner-b-new", second], ["owner-a-original", first],
    ]);
    expect(state.append).not.toHaveBeenCalled();
  });
  it("resumes from the verified cursor and submits only the sealed ID", async () => {
    sessionStorage.setItem(slot, JSON.stringify({ uploadId: "owned-upload", requestKey: "saved-key" }));
    state.get.mockReturnValue(upload(8 * mib, 2));
    state.append.mockReturnValue(upload(size, 3));
    state.seal.mockReturnValue(upload(size, 3, true));
    state.submit.mockReturnValue({ jobId: "one-job" });
    const staging = options();
    expect(await submitStagedRecording(fixtureFile(), "unused-key", staging)).toMatchObject({ jobId: "one-job" });
    expect(state.begin).not.toHaveBeenCalled();
    expect(state.append).toHaveBeenCalledOnce();
    expect(state.append.mock.calls[0]?.[0]).toMatchObject({ sequence: 2, sha256: new Uint8Array(32).fill(42) });
    expect(state.append.mock.calls[0]?.[0].data.byteLength).toBe(3 * mib);
    expect(state.submit).toHaveBeenCalledWith(expect.objectContaining({
      requestKey: "saved-key", sealedUploadId: "owned-upload", checkpointed: true,
      transcription: expect.objectContaining({ audio: new Uint8Array(0) }),
    }), expect.anything());
    expect(staging.onProgress.mock.calls).toEqual([[8 * mib], [size]]);
    expect(sessionStorage.getItem(slot)).toBeNull();
  });

  it("carries the speaker diarization opt-in through staged submission", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockReturnValue(upload(size, 3));
    state.seal.mockReturnValue(upload(size, 3, true));
    state.submit.mockReturnValue({ jobId: "speaker-job" });
    await submitStagedRecording(fixtureFile(), "speaker-key", { ...options(), diarizeSpeakers: true });
    expect(state.submit).toHaveBeenCalledWith(expect.objectContaining({
      transcription: expect.objectContaining({ diarizeSpeakers: true }),
    }), expect.anything());
  });

  it("carries the request-scoped denoise opt-in through staged submission", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockReturnValue(upload(size, 3));
    state.seal.mockReturnValue(upload(size, 3, true));
    state.submit.mockReturnValue({ jobId: "denoise-job" });
    await submitStagedRecording(fixtureFile(), "denoise-key", { ...options(), denoiseEnabled: true });
    expect(state.submit).toHaveBeenCalledWith(expect.objectContaining({
      transcription: expect.objectContaining({ denoiseEnabled: true }),
    }), expect.anything());
  });

  it("never reuses a stored key when the current account cannot resolve the upload", async () => {
    const saved = JSON.stringify({ uploadId: "owned-upload", requestKey: "saved-key" });
    sessionStorage.setItem(slot, saved);
    state.get.mockRejectedValue(new ConnectError("not found", Code.NotFound));
    await expect(submitStagedRecording(fixtureFile(), "unused", options())).rejects.toBeInstanceOf(SavedRecordingUploadUnavailable);
    expect(state.begin).not.toHaveBeenCalled();
    expect(state.append).not.toHaveBeenCalled();
    expect(state.submit).not.toHaveBeenCalled();
    expect(sessionStorage.getItem(slot)).toBe(saved);
  });

  it("recovers a committed chunk after losing its response without sending that chunk again", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockRejectedValueOnce(new ConnectError("connection lost", Code.Unknown))
      .mockReturnValueOnce(upload(8 * mib, 2))
      .mockReturnValueOnce(upload(size, 3));
    state.get.mockReturnValue(upload(4 * mib, 1));
    state.seal.mockReturnValue(upload(size, 3, true));
    state.submit.mockReturnValue({ jobId: "one-job" });
    const staging = options();

    await expect(submitStagedRecording(fixtureFile(), "one-key", staging)).resolves.toMatchObject({ jobId: "one-job" });
    expect(state.get).toHaveBeenCalledOnce();
    expect(state.append.mock.calls.map(([request]) => request.sequence)).toEqual([0, 1, 2]);
    expect(staging.onProgress.mock.calls).toEqual([[0], [4 * mib], [8 * mib], [size]]);
    expect(state.submit).toHaveBeenCalledOnce();
  });

  it("retries exactly one identical chunk when the verified cursor did not advance", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockRejectedValue(new ConnectError("unavailable", Code.Unavailable));
    state.get.mockReturnValue(upload(0, 0));

    await expect(submitStagedRecording(fixtureFile(), "one-key", options())).rejects.toThrow("unavailable");
    expect(state.get).toHaveBeenCalledOnce();
    expect(state.append).toHaveBeenCalledTimes(2);
    const [first, retry] = state.append.mock.calls.map(([request]) => request);
    assert.isDefined(first);
    assert.isDefined(retry);
    expect(retry).toMatchObject({ uploadId: first.uploadId, sequence: first.sequence, sha256: first.sha256 });
    expect(Buffer.compare(retry.data, first.data)).toBe(0);
    expect(state.submit).not.toHaveBeenCalled();
  });

  it("surfaces a terminal append refusal without making another upload request", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockRejectedValue(new ConnectError("refused", Code.PermissionDenied));
    await expect(submitStagedRecording(fixtureFile(), "one-key", options())).rejects.toThrow("refused");
    expect(state.get).not.toHaveBeenCalled();
    expect(state.append).toHaveBeenCalledOnce();
  });

  it.each([
    ["another upload", { uploadId: "different-upload" }, "did not acknowledge"],
    ["another file", { sha256: new Uint8Array(32).fill(19) }, "metadata does not match"],
    ["an inconsistent cursor", { nextSequence: 1 }, "metadata does not match"],
  ])("does not resend when the recovery read returns %s", async (_case, mismatch, error) => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockRejectedValue(new ConnectError("connection lost", Code.Unknown));
    state.get.mockReturnValue({ ...upload(0, 0), ...mismatch });

    await expect(submitStagedRecording(fixtureFile(), "one-key", options())).rejects.toThrow(error);
    expect(state.get).toHaveBeenCalledOnce();
    expect(state.append).toHaveBeenCalledOnce();
    expect(state.seal).not.toHaveBeenCalled();
    expect(state.submit).not.toHaveBeenCalled();
  });

  it("retains only an authenticated upload handle after an unacknowledged append", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockReturnValue(upload(0, 0));
    await expect(submitStagedRecording(fixtureFile(), "new-key", options(true))).rejects.toThrow("did not acknowledge");
    const saved = sessionStorage.getItem(slot);
    assert.isNotNull(saved);
    expect(JSON.parse(saved)).toEqual({
      requestKey: "new-key", uploadId: "owned-upload", format: AudioFormat.WAV,
    });
    expect(state.seal).not.toHaveBeenCalled();
    expect(state.submit).not.toHaveBeenCalled();
  });

  it("skips raw audio when recovering the consumed receipt", async () => {
    sessionStorage.setItem(slot, JSON.stringify({ uploadId: "owned-upload", requestKey: "saved-key" }));
    state.get.mockReturnValue({ ...upload(size, 3, true), consumed: true });
    state.submit.mockReturnValue({ jobId: "original-job" });
    expect(await submitStagedRecording(fixtureFile("renamed.flac"), "unused", options())).toMatchObject({ jobId: "original-job" });
    expect(state.append).not.toHaveBeenCalled();
    expect(state.seal).not.toHaveBeenCalled();
    expect(state.submit.mock.calls[0]?.[0]).toMatchObject({
      requestKey: "saved-key", sealedUploadId: "owned-upload", transcription: { format: AudioFormat.WAV },
    });
  });

  it("persists the declared format when the job response is lost and the same file is renamed", async () => {
    state.begin.mockReturnValue(upload(size, 3, true));
    state.submit.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    await expect(submitStagedRecording(fixtureFile("recording.flac"), "new-key", options())).rejects.toThrow("response lost");
    expect(state.submit.mock.calls[0]?.[0]).toMatchObject({ transcription: { format: AudioFormat.FLAC } });
    state.get.mockReturnValue({ ...upload(size, 3, true), consumed: true });
    state.submit.mockReturnValue({ jobId: "same-job" });
    expect(await submitStagedRecording(fixtureFile("renamed.wav"), "unused", options())).toMatchObject({ jobId: "same-job" });
    expect(state.submit.mock.calls[1]?.[0]).toEqual(state.submit.mock.calls[0]?.[0]);
    expect(state.append).not.toHaveBeenCalled();
  });
});
