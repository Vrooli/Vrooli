import { Blob as NodeBlob } from "node:buffer";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SavedRecordingUploadUnavailable, submitStagedRecording } from "./recordingUploads";

const state = vi.hoisted(() => ({
  begin: vi.fn(),
  get: vi.fn(),
  append: vi.fn(),
  seal: vi.fn(),
  submit: vi.fn(),
}));
vi.mock("@vrooli/audio-capture-browser", () => ({
  digestAudioBlob: async () => new Uint8Array(32).fill(18).buffer,
  digestAudio: async () => new Uint8Array(32).fill(42).buffer,
}));
vi.mock("../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/client")>();
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { RecordingUploadsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_uploads_pb");
  const { RecordingJobsService } = await import("@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb");
  return {
    ...actual,
    transport: createRouterTransport((router) => {
      router.service(RecordingUploadsService, {
        beginRecordingUpload: state.begin,
        getRecordingUpload: state.get,
        appendRecordingUploadChunk: state.append,
        sealRecordingUpload: state.seal,
      });
      router.service(RecordingJobsService, { submitRecordingJob: state.submit });
    }),
  };
});

const mib = 1024 * 1024;
const size = 11 * mib;
const slot = `audio-tools.recording-upload.v1:${size}:${"12".repeat(32)}`;

function fixtureFile() {
  const bytes = new Uint8Array(size);
  const file = new File([bytes], "recording.wav");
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

  it("retains only an authenticated upload handle after an unacknowledged append", async () => {
    state.begin.mockReturnValue(upload(0, 0));
    state.append.mockReturnValue(upload(0, 0));
    await expect(submitStagedRecording(fixtureFile(), "new-key", options(true))).rejects.toThrow("did not acknowledge");
    expect(sessionStorage.getItem(slot)).toBe(JSON.stringify({ requestKey: "new-key", uploadId: "owned-upload" }));
    expect(state.seal).not.toHaveBeenCalled();
    expect(state.submit).not.toHaveBeenCalled();
  });

  it("skips raw audio when recovering the consumed receipt", async () => {
    sessionStorage.setItem(slot, JSON.stringify({ uploadId: "owned-upload", requestKey: "saved-key" }));
    state.get.mockReturnValue({ ...upload(size, 3, true), consumed: true });
    state.submit.mockReturnValue({ jobId: "original-job" });
    expect(await submitStagedRecording(fixtureFile(), "unused", options())).toMatchObject({ jobId: "original-job" });
    expect(state.append).not.toHaveBeenCalled();
    expect(state.seal).not.toHaveBeenCalled();
    expect(state.submit.mock.calls[0]?.[0]).toMatchObject({ requestKey: "saved-key", sealedUploadId: "owned-upload" });
  });
});
