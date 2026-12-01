import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { ListRecordingJobsResponseSchema, RecordingJobSchema, RecordingJobStatus } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { TranscribeResponseSchema, WordTimestampSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { makeApiError } from "../../api/client";

vi.mock("../../services/diagnostics", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../services/diagnostics")>(),
  transcribe: vi.fn(),
}));
vi.mock("../../services/recordingJobs", () => ({
  recordingJobs: {
    listRecordingJobs: vi.fn(),
    getRecordingJob: vi.fn(),
    cancelRecordingJob: vi.fn(),
    retryRecordingJob: vi.fn(),
  },
  submitRecording: vi.fn(),
}));
vi.mock("../../services/recordingUploads", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../services/recordingUploads")>(),
  submitStagedRecording: vi.fn(),
}));

import { FileTry } from "./FileTry";
import { transcribe, transcriptionResult } from "../../services/diagnostics";
import { recordingJobs, submitRecording } from "../../services/recordingJobs";
import {
  INLINE_RECORDING_MAX_BYTES, STAGED_RECORDING_MAX_BYTES,
  SavedRecordingUploadUnavailable, submitStagedRecording,
} from "../../services/recordingUploads";

const jobsCopy = strings.diagnostics.recordingJobs;

function job(status: RecordingJobStatus) {
  return create(RecordingJobSchema, {
    jobId: "job-42", localModelId: "whisper/cpu", status, submittedAt: { seconds: 1_750_000_000n },
  });
}

function history(...jobs: ReturnType<typeof job>[]) {
  return create(ListRecordingJobsResponseSchema, { jobs });
}

function largeFile(size: number) {
  const file = new File(["fixture"], "recording.wav", { type: "audio/wav" });
  Object.defineProperty(file, "size", { value: size });
  return file;
}

beforeEach(() => {
  vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history());
  vi.mocked(transcribe).mockResolvedValue({
    ok: true,
    data: {
      text: "hello world",
      durationSeconds: 1,
      wordTimestamps: [
        create(WordTimestampSchema, { word: "hello", startSeconds: 0, endSeconds: .4 }),
        create(WordTimestampSchema, { word: " world", startSeconds: .4, endSeconds: .8 }),
      ],
      trace: { providerTier: "local", providerId: "whisper", modelId: "v3", latencyMs: 7 },
    },
  });
});

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

describe("FileTry", () => {
  it("disables the transcribe action until a file is selected", () => {
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(screen.getByRole("button", { name: new RegExp(strings.diagnostics.transcribeAction, "i") })).toBeDisabled();
  });

  it("on success: uploads the file, renders the transcript, and emits a trace", async () => {
    const onTrace = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={onTrace} />);
    const file = new File(["x"], "clip.wav", { type: "audio/wav" });
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), file);
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.transcribeAction, "i") }));
    await waitFor(() => expect(vi.mocked(transcribe)).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(/^hello world$/)).toBeInTheDocument();
    expect(onTrace).toHaveBeenCalledWith(expect.objectContaining({ providerId: "whisper" }));
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadCaptions })).toBeEnabled();
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), new File(["y"], "new.wav", { type: "audio/wav" }));
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadCaptions })).not.toBeInTheDocument();
  });

  it("keeps text export available when a provider returns no timings", async () => {
    vi.mocked(transcribe).mockResolvedValue({
      ok: true,
      data: { text: "hello world", durationSeconds: 1, wordTimestamps: [], trace: { providerTier: "local", providerId: "whisper", modelId: "v3", latencyMs: 7 } },
    });
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), new File(["x"], "clip.wav", { type: "audio/wav" }));
    await user.click(screen.getByRole("button", { name: strings.diagnostics.transcribeAction }));
    expect(await screen.findByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadCaptions })).not.toBeInTheDocument();
    expect(screen.getByText(strings.diagnostics.captionTimingUnavailable)).toBeInTheDocument();
  });

  it.each([
    ["original", strings.diagnostics.speakerExtractionOriginal],
    ["separated", strings.diagnostics.speakerExtractionSeparated],
    ["rejected", strings.diagnostics.speakerExtractionRejected],
  ])("shows the reported %s speaker extraction result", async (disposition, label) => {
    const rejected = disposition === "rejected";
    const response = create(TranscribeResponseSchema, {
      text: rejected ? "" : "hello world",
      filtered: rejected,
      policyDetails: { speaker_extraction_disposition: disposition },
    });
    vi.mocked(transcribe).mockResolvedValue({ ok: true, data: transcriptionResult(response) });
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), new File(["x"], "clip.wav", { type: "audio/wav" }));
    await user.click(screen.getByRole("button", { name: strings.diagnostics.transcribeAction }));
    expect(await screen.findByText(label)).toBeInTheDocument();
    const download = screen.queryByRole("button", { name: strings.diagnostics.downloadTranscript });
    if (rejected) expect(download).not.toBeInTheDocument();
    else expect(download).toBeEnabled();
  });

  it("on error: renders the ApiErrorState load-failed copy key", async () => {
    vi.mocked(transcribe).mockResolvedValue({ ok: false, error: makeApiError("internal", "transcribe-failed", 500) });
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={() => {}} />);
    const file = new File(["x"], "clip.wav", { type: "audio/wav" });
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), file);
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.transcribeAction, "i") }));
    await waitFor(() => expect(screen.getByText(strings.apiError.loadFailedTitle)).toBeInTheDocument());
  });

  it("requires sign-in for durable recordings while keeping one-shot available", async () => {
    vi.mocked(recordingJobs.listRecordingJobs).mockRejectedValue(new ConnectError("sign in", Code.Unauthenticated));
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(jobsCopy.signIn)).toBeInTheDocument();
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), new File(["x"], "clip.wav", { type: "audio/wav" }));
    expect(screen.getByRole("button", { name: jobsCopy.submit })).toBeDisabled();
    expect(screen.getByRole("button", { name: strings.diagnostics.transcribeAction })).toBeEnabled();
  });

  it("reuses a request key after ambiguous submission failure and restores the saved result after remount", async () => {
    const user = userEvent.setup();
    const mounted = renderWithProviders(<FileTry onTrace={() => {}} />);
    const file = new File(["x"], "clip.wav", { type: "audio/wav" });
    await screen.findByText(jobsCopy.empty);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), file);
    const queued = job(RecordingJobStatus.QUEUED);
    vi.mocked(submitRecording).mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    vi.mocked(submitRecording).mockImplementationOnce(async () => {
      vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(queued));
      return queued;
    });
    const submit = screen.getByRole("button", { name: jobsCopy.submit });
    await user.click(submit);
    expect(await screen.findByText(jobsCopy.submitError)).toBeInTheDocument();
    await user.click(submit);
    expect(await screen.findByText(jobsCopy.queued)).toBeInTheDocument();
    expect(submitRecording).toHaveBeenCalledTimes(2);
    const key = vi.mocked(submitRecording).mock.calls[0]?.[1];
    expect(key).toBeTruthy();
    expect(submitRecording).toHaveBeenLastCalledWith(file, key, false);
    expect(submit).toBeDisabled();

    mounted.unmount();
    const completed = job(RecordingJobStatus.COMPLETED);
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(completed));
    vi.mocked(recordingJobs.getRecordingJob).mockResolvedValue({
      ...completed,
      result: create(TranscribeResponseSchema, {
        text: "durable transcript", durationSeconds: 1,
        policyDetails: { speaker_extraction_disposition: "mixed", recording_speaker_attribution: "unavailable" },
        wordTimestamps: [
          create(WordTimestampSchema, { word: "durable", startSeconds: 0, endSeconds: .5 }),
          create(WordTimestampSchema, { word: " transcript", startSeconds: .5, endSeconds: 1 }),
        ],
      }),
    });
    const onTrace = vi.fn();
    renderWithProviders(<FileTry onTrace={onTrace} />);
    expect(await screen.findByText(jobsCopy.completed)).toBeInTheDocument();
    expect(recordingJobs.getRecordingJob).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: jobsCopy.viewResult }));
    expect(await screen.findByText("durable transcript")).toBeInTheDocument();
    expect(screen.getByText(strings.diagnostics.speakerExtractionMixed)).toBeInTheDocument();
    expect(screen.getByText(jobsCopy.speakerAttributionUnavailable)).toBeInTheDocument();
    expect(recordingJobs.getRecordingJob).toHaveBeenCalledWith({ jobId: "job-42" }, expect.anything());
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadCaptions })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: jobsCopy.showTrace }));
    expect(onTrace).toHaveBeenCalledOnce();
    await user.click(screen.getByRole("button", { name: jobsCopy.hideResult }));
    expect(screen.queryByText("durable transcript")).not.toBeInTheDocument();
  });

  it.each([false, true])("reports a rejected saved recording when partial is %s", async (partial) => {
    const user = userEvent.setup();
    const saved = {
      ...job(partial ? RecordingJobStatus.FAILED : RecordingJobStatus.COMPLETED),
      checkpointed: partial,
      committedSamples: partial ? 16_000n : 0n,
    };
    const rejected = create(TranscribeResponseSchema, {
      filtered: true, policyDetails: { speaker_extraction_disposition: "rejected" },
    });
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(saved));
    vi.mocked(recordingJobs.getRecordingJob).mockResolvedValue({
      ...saved, ...(partial ? { partialResult: rejected } : { result: rejected }),
    });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.click(await screen.findByRole("button", { name: partial ? jobsCopy.viewCheckpoint : jobsCopy.viewResult }));
    expect(await screen.findByText(strings.diagnostics.speakerExtractionRejected)).toBeInTheDocument();
    expect(screen.queryByText(jobsCopy.noSpeech)).not.toBeInTheDocument();
    expect(screen.queryByText(jobsCopy.noCheckpointYet)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: partial ? jobsCopy.downloadPartialTranscript : strings.diagnostics.downloadTranscript })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: partial ? jobsCopy.downloadPartialCaptions : strings.diagnostics.downloadCaptions })).not.toBeInTheDocument();
  });

  it("cancels a running job and retries a failed job", async () => {
    const user = userEvent.setup();
    const failed = { ...job(RecordingJobStatus.FAILED), jobId: "failed-job", failureCode: "model_unavailable" };
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(job(RecordingJobStatus.RUNNING), failed));
    vi.mocked(recordingJobs.cancelRecordingJob).mockImplementationOnce(async () => {
      const canceled = job(RecordingJobStatus.CANCELED);
      vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(canceled, failed));
      return canceled;
    });
    vi.mocked(recordingJobs.retryRecordingJob).mockImplementationOnce(async () => {
      const queued = { ...failed, status: RecordingJobStatus.QUEUED };
      vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(job(RecordingJobStatus.CANCELED), queued));
      return queued;
    });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText("model_unavailable")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: jobsCopy.cancel }));
    expect(await screen.findByText(jobsCopy.canceled)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: jobsCopy.retry }));
    expect(await screen.findByText(jobsCopy.queued)).toBeInTheDocument();
    expect(recordingJobs.cancelRecordingJob).toHaveBeenCalledWith({ jobId: "job-42" });
    expect(recordingJobs.retryRecordingJob).toHaveBeenCalledWith({ jobId: "failed-job" });
  });

  it("restores history after a failed refresh and drops the prior account's list after authorization ends", async () => {
    const user = userEvent.setup();
    vi.mocked(recordingJobs.listRecordingJobs)
      .mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable))
      .mockResolvedValueOnce(history(job(RecordingJobStatus.COMPLETED)))
      .mockRejectedValueOnce(new ConnectError("session ended", Code.Unauthenticated));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(jobsCopy.listError)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: jobsCopy.refresh }));
    expect(await screen.findByText(jobsCopy.completed)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: jobsCopy.refresh }));
    expect(await screen.findByText(jobsCopy.signIn)).toBeInTheDocument();
    expect(screen.queryByText(jobsCopy.completed)).not.toBeInTheDocument();
  });

  it("recovers a failed result read and distinguishes a completed silent recording", async () => {
    const user = userEvent.setup();
    const completed = job(RecordingJobStatus.COMPLETED);
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(completed));
    vi.mocked(recordingJobs.getRecordingJob)
      .mockRejectedValueOnce(new ConnectError("connection interrupted", Code.Unavailable))
      .mockResolvedValueOnce(completed)
      .mockResolvedValueOnce({ ...completed, result: create(TranscribeResponseSchema) });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.click(await screen.findByRole("button", { name: jobsCopy.viewResult }));
    const reload = await screen.findByRole("button", { name: jobsCopy.reloadResult });
    await user.click(reload);
    await waitFor(() => expect(screen.getByRole("button", { name: jobsCopy.reloadResult })).toBeEnabled());
    await user.click(reload);
    expect(await screen.findByText(jobsCopy.noSpeech)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadTranscript })).not.toBeInTheDocument();
  });

  it("keeps the job visible when a cancellation request fails", async () => {
    const user = userEvent.setup();
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(job(RecordingJobStatus.RUNNING)));
    vi.mocked(recordingJobs.cancelRecordingJob).mockRejectedValue(new ConnectError("temporarily unavailable", Code.Unavailable));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.click(await screen.findByRole("button", { name: jobsCopy.cancel }));
    expect(await screen.findByText(jobsCopy.actionError)).toBeInTheDocument();
    expect(screen.getByText(jobsCopy.running)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: jobsCopy.cancel })).toBeEnabled();
  });

  it("opts into checkpoints with a separate idempotency key for each mode", async () => {
    const user = userEvent.setup();
    vi.mocked(submitRecording).mockRejectedValue(new ConnectError("response unavailable", Code.Unavailable));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    const mode = screen.getByRole("checkbox", { name: jobsCopy.enableCheckpoints });
    const submit = screen.getByRole("button", { name: jobsCopy.submit });
    expect(mode).not.toBeChecked();
    await screen.findByText(jobsCopy.empty);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), new File(["wav"], "pause.wav", { type: "audio/wav" }));
    await user.click(submit);
    expect(await screen.findByText(jobsCopy.submitError)).toBeInTheDocument();
    await user.click(mode);
    expect(mode).toBeChecked();
    await user.click(submit);
    await waitFor(() => expect(submitRecording).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(mode).toBeEnabled());
    await user.click(mode);
    await user.click(submit);
    await waitFor(() => expect(submitRecording).toHaveBeenCalledTimes(3));
    const calls = vi.mocked(submitRecording).mock.calls;
    expect(calls.map((call) => call[2])).toEqual([false, true, false]);
    expect(calls[0]?.[1]).not.toBe(calls[1]?.[1]);
    expect(calls[2]?.[1]).toBe(calls[0]?.[1]);
  });

  it.each([
    RecordingJobStatus.QUEUED,
    RecordingJobStatus.RUNNING,
    RecordingJobStatus.FAILED,
    RecordingJobStatus.CANCELED,
  ])("opens the saved prefix in job state %s", async (status) => {
    const user = userEvent.setup();
    const checkpoint = { ...job(status), checkpointed: true, committedSamples: 40_000n };
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(checkpoint));
    vi.mocked(recordingJobs.getRecordingJob).mockResolvedValue({
      ...checkpoint,
      partialResult: create(TranscribeResponseSchema, {
        text: "Saved prefix.",
        policyDetails: { recording_speaker_attribution: "unavailable" },
        wordTimestamps: [
          create(WordTimestampSchema, { word: "Saved", startSeconds: 0, endSeconds: 1 }),
          create(WordTimestampSchema, { word: " prefix.", startSeconds: 1, endSeconds: 2.5 }),
        ],
      }),
    });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(jobsCopy.committedDuration)).toBeInTheDocument();
    expect(recordingJobs.getRecordingJob).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: jobsCopy.viewCheckpoint }));
    expect(await screen.findByText("Saved prefix.")).toBeInTheDocument();
    expect(screen.getByText(jobsCopy.partialResult)).toBeInTheDocument();
    expect(screen.getByText(jobsCopy.speakerAttributionUnavailable)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: jobsCopy.downloadPartialTranscript })).toBeEnabled();
    expect(screen.getByRole("button", { name: jobsCopy.downloadPartialCaptions })).toBeEnabled();
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadTranscript })).not.toBeInTheDocument();
  });

  it("explains a missing safe boundary and withholds partial captions beyond the committed audio", async () => {
    const user = userEvent.setup();
    const checkpoint = {
      ...job(RecordingJobStatus.FAILED), checkpointed: true, committedSamples: 16_000n,
      failureCode: "checkpoint_boundary_unavailable",
    };
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history(checkpoint));
    vi.mocked(recordingJobs.getRecordingJob).mockResolvedValue({
      ...checkpoint,
      partialResult: create(TranscribeResponseSchema, {
        text: "Saved.", durationSeconds: 15,
        wordTimestamps: [create(WordTimestampSchema, { word: "Saved.", startSeconds: 0, endSeconds: 2 })],
      }),
    });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(jobsCopy.noCheckpointBoundary)).toBeVisible();
    await user.click(screen.getByRole("button", { name: jobsCopy.viewCheckpoint }));
    expect(await screen.findByRole("button", { name: jobsCopy.downloadPartialTranscript })).toBeEnabled();
    expect(screen.queryByRole("button", { name: jobsCopy.downloadPartialCaptions })).not.toBeInTheDocument();
  });

  it.each([
    ["local_backend_starting", jobsCopy.localBackendStarting],
    ["local_backend_degraded", jobsCopy.localBackendDegraded],
    ["local_backend_unavailable", jobsCopy.localBackendUnavailable],
    ["transcription_timeout", jobsCopy.transcriptionTimeout],
  ])("explains a recording failure %s and keeps Retry available", async (failureCode, message) => {
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history({
      ...job(RecordingJobStatus.FAILED),
      checkpointed: true,
      failureCode,
    }));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(message)).toBeVisible();
    expect(screen.getByRole("button", { name: jobsCopy.retry })).toBeEnabled();
  });

  it("explains how to submit a recording that requires a seekable source", async () => {
    vi.mocked(recordingJobs.listRecordingJobs).mockResolvedValue(history({
      ...job(RecordingJobStatus.FAILED),
      checkpointed: true,
      failureCode: "recording_source_requires_seek",
    }));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    expect(await screen.findByText(jobsCopy.sourceRequiresSeek)).toBeVisible();
    expect(screen.queryByRole("button", { name: jobsCopy.retry })).not.toBeInTheDocument();
  });

  it("keeps a checkpointed result partial until the job actually completes", async () => {
    const user = userEvent.setup();
    const pending = { ...job(RecordingJobStatus.RUNNING), checkpointed: true, committedSamples: 0n };
    const completed = { ...pending, status: RecordingJobStatus.COMPLETED, committedSamples: 32_000n };
    vi.mocked(recordingJobs.listRecordingJobs)
      .mockResolvedValueOnce(history(pending))
      .mockResolvedValue(history(completed));
    vi.mocked(recordingJobs.getRecordingJob)
      .mockResolvedValueOnce(pending)
      .mockResolvedValue({
        ...completed, result: create(TranscribeResponseSchema, { text: "Complete saved result." }),
      });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.click(await screen.findByRole("button", { name: jobsCopy.viewCheckpoint }));
    expect(await screen.findByText(jobsCopy.noCheckpointYet)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: jobsCopy.refresh }));
    expect(await screen.findByText("Complete saved result.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(screen.queryByRole("button", { name: jobsCopy.downloadPartialTranscript })).not.toBeInTheDocument();
  });

  it("routes a large file through upload progress and the checkpointed background path", async () => {
    const user = userEvent.setup();
    const size = INLINE_RECORDING_MAX_BYTES + 1;
    let complete: (result: ReturnType<typeof job>) => void = () => {};
    vi.mocked(submitStagedRecording).mockImplementation((_file, _key, { onProgress }) => {
      onProgress(4 * 1024 * 1024);
      return new Promise((resolve) => { complete = resolve; });
    });
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await screen.findByText(jobsCopy.empty);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), largeFile(size));
    expect(screen.getByRole("button", { name: strings.diagnostics.transcribeAction })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: jobsCopy.enableCheckpoints })).toBeChecked();
    await user.click(screen.getByRole("button", { name: jobsCopy.uploadSubmit }));
    expect(await screen.findByRole("progressbar", { name: jobsCopy.uploadProgressLabel }))
      .toHaveAttribute("value", String(4 * 1024 * 1024));
    expect(submitRecording).not.toHaveBeenCalled();
    complete(job(RecordingJobStatus.QUEUED));
    expect(await screen.findByText(jobsCopy.saved)).toBeVisible();
  });

  it("allows an explicit replacement upload only after the saved account context fails", async () => {
    const user = userEvent.setup();
    vi.mocked(submitStagedRecording)
      .mockRejectedValueOnce(new SavedRecordingUploadUnavailable())
      .mockResolvedValueOnce(job(RecordingJobStatus.QUEUED));
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await screen.findByText(jobsCopy.empty);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), largeFile(INLINE_RECORDING_MAX_BYTES + 1));
    await user.click(screen.getByRole("button", { name: jobsCopy.uploadSubmit }));
    expect(await screen.findByText(jobsCopy.uploadUnavailable)).toBeVisible();
    expect(submitStagedRecording).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: jobsCopy.uploadStartNew }));
    expect(await screen.findByText(jobsCopy.saved)).toBeVisible();
    const calls = vi.mocked(submitStagedRecording).mock.calls;
    expect(calls[0]?.[2].startNew).toBe(false);
    expect(calls[1]?.[2].startNew).toBe(true);
    expect(calls[1]?.[1]).not.toBe(calls[0]?.[1]);
  });

  it("prevents files above the staged upload limit from entering either path", async () => {
    const user = userEvent.setup();
    renderWithProviders(<FileTry onTrace={() => {}} />);
    await user.upload(screen.getByLabelText(strings.diagnostics.audioFileLabel), largeFile(STAGED_RECORDING_MAX_BYTES + 1));
    expect(screen.getByText(jobsCopy.uploadLimit)).toBeVisible();
    expect(screen.getByRole("button", { name: strings.diagnostics.transcribeAction })).toBeDisabled();
    expect(screen.getByRole("button", { name: jobsCopy.uploadSubmit })).toBeDisabled();
  });
});
