import { useEffect, useId, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { newSessionIdentity } from "@vrooli/audio-capture-browser";
import { RecordingJobStatus } from "@vrooli/proto-types/audio-tools/v1/stt/recording_jobs_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { transcriptionResult, type ProviderTrace } from "../../../services/diagnostics";
import { recordingJobs, submitRecording } from "../../../services/recordingJobs";
import { RECORDING_SCOPE_HEADER, recordingRequestOptions } from "../../../services/recordingSubmission";
import {
  INLINE_RECORDING_MAX_BYTES, STAGED_RECORDING_MAX_BYTES,
  SavedRecordingUploadUnavailable, submitStagedRecording,
} from "../../../services/recordingUploads";
import { TranscriptResult } from "./TranscriptResult";

const copy = strings.diagnostics.recordingJobs;
const CHECKPOINT_SAMPLE_RATE = 16_000;

function hasDetail(status: RecordingJobStatus, checkpointed: boolean) {
  return status === RecordingJobStatus.COMPLETED || checkpointed;
}

const statusCopy: Partial<Record<RecordingJobStatus, (typeof copy)[keyof typeof copy]>> = {
  [RecordingJobStatus.QUEUED]: copy.queued,
  [RecordingJobStatus.RUNNING]: copy.running,
  [RecordingJobStatus.COMPLETED]: copy.completed,
  [RecordingJobStatus.FAILED]: copy.failed,
  [RecordingJobStatus.CANCELED]: copy.canceled,
};

function isActive(status: RecordingJobStatus) {
  return status === RecordingJobStatus.QUEUED || status === RecordingJobStatus.RUNNING;
}

function signInRequired(error: unknown) {
  if (!error) return false;
  const { code } = ConnectError.from(error);
  return code === Code.Unauthenticated || code === Code.PermissionDenied;
}

function recordingOwnerChanged(error: unknown) {
  if (!error) return false;
  const failure = ConnectError.from(error);
  return failure.code === Code.PermissionDenied && failure.rawMessage === "recording owner changed";
}

const failureMessages = new Map<string, (typeof copy)[keyof typeof copy]>([
  ["recording_source_requires_seek", copy.sourceRequiresSeek],
  ["checkpoint_boundary_unavailable", copy.noCheckpointBoundary],
  ["local_backend_starting", copy.localBackendStarting],
  ["local_backend_degraded", copy.localBackendDegraded],
  ["local_backend_unavailable", copy.localBackendUnavailable],
  ["denoising_unavailable", copy.denoisingUnavailable],
  ["transcription_timeout", copy.transcriptionTimeout],
]);

export function RecordingJobs({ file, disabled, onTrace }: {
  file: File | null;
  disabled: boolean;
  onTrace: (trace: ProviderTrace) => void;
}) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const scope = useId();
  const listKey = ["recording-jobs", scope] as const;
  const [selected, setSelected] = useState("");
  const [checkpointed, setCheckpointed] = useState(false);
  const [diarizeSpeakers, setDiarizeSpeakers] = useState(false);
  const [denoiseEnabled, setDenoiseEnabled] = useState(false);
  const [uploaded, setUploaded] = useState<number | null>(null);
  const activeSubmission = useRef<AbortController | null>(null);
  useEffect(() => () => activeSubmission.current?.abort(), []);
  const needsStaging = !!file && file.size > INLINE_RECORDING_MAX_BYTES;
  const tooLarge = !!file && file.size > STAGED_RECORDING_MAX_BYTES;
  const submissionKeys = useRef(new WeakMap<File, Map<string, string>>());
  const list = useQuery({
    queryKey: listKey,
    queryFn: async ({ signal }) => {
      let ownerScope: string | undefined;
      const { jobs } = await recordingJobs.listRecordingJobs({}, {
        signal,
        onHeader(headers) {
          const value = headers.get(RECORDING_SCOPE_HEADER);
          if (value && /^[0-9a-f]{64}$/.test(value)) ownerScope = value;
        },
      });
      return { jobs, ownerScope };
    },
    gcTime: 0,
    retry: false,
    refetchInterval: (query) => query.state.data?.jobs.some((job) => isActive(job.status)) ? 2_500 : false,
  });
  const ownerScope = list.data?.ownerScope;
  const selectedJob = list.data?.jobs.find((job) => job.jobId === selected);
  const detailKey = [...listKey, ownerScope, selected, selectedJob?.status] as const;
  const detail = useQuery({
    queryKey: detailKey,
    queryFn: ({ signal }) => recordingJobs.getRecordingJob({ jobId: selected }, recordingRequestOptions(signal, ownerScope)),
    enabled: !list.isError && !!selectedJob && hasDetail(selectedJob.status, selectedJob.checkpointed),
    gcTime: 0,
    retry: false,
    refetchInterval: selectedJob && isActive(selectedJob.status) ? 2_500 : false,
  });
  const submit = useMutation({
    mutationFn: async ({ recording, checkpointed, diarizeSpeakers, denoiseEnabled, startNew, ownerScope }: { recording: File; checkpointed: boolean; diarizeSpeakers: boolean; denoiseEnabled: boolean; startNew: boolean; ownerScope?: string }) => {
      const keys = submissionKeys.current.get(recording) ?? new Map<string, string>();
      const bucket = `${ownerScope ?? ""}:${checkpointed}:${diarizeSpeakers}:${denoiseEnabled}`;
      const key = (startNew ? undefined : keys.get(bucket)) ?? newSessionIdentity();
      keys.set(bucket, key);
      submissionKeys.current.set(recording, keys);
      const controller = new AbortController();
      activeSubmission.current = controller;
      try {
        if (recording.size <= INLINE_RECORDING_MAX_BYTES) {
          return denoiseEnabled
            ? await submitRecording(recording, key, checkpointed, controller.signal, ownerScope, diarizeSpeakers, true)
            : await submitRecording(recording, key, checkpointed, controller.signal, ownerScope, diarizeSpeakers);
        }
        return await submitStagedRecording(recording, key, {
          startNew, signal: controller.signal, onProgress: setUploaded, ownerScope, diarizeSpeakers,
          ...(denoiseEnabled ? { denoiseEnabled: true } : {}),
        });
      } finally {
        if (activeSubmission.current === controller) activeSubmission.current = null;
      }
    },
    onSuccess: (job) => {
      setSelected(job.jobId);
      return queryClient.invalidateQueries({ queryKey: listKey });
    },
    onError: (error) => {
      if (recordingOwnerChanged(error)) return queryClient.invalidateQueries({ queryKey: listKey });
    },
  });
  const transition = useMutation({
    mutationFn: ({ jobId, action }: { jobId: string; action: "cancel" | "retry" }) => {
      const options = recordingRequestOptions(undefined, ownerScope);
      return action === "cancel" ? recordingJobs.cancelRecordingJob({ jobId }, options) : recordingJobs.retryRecordingJob({ jobId }, options);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: listKey }),
  });
  const savedSelection = submit.isSuccess && submit.variables.recording === file;
  const submitFile = (startNew = false) => {
    if (file) {
      setUploaded(null);
      submit.mutate({ recording: file, checkpointed: needsStaging || checkpointed, diarizeSpeakers, denoiseEnabled, startNew, ownerScope });
    }
  };
  const uploadNeedsReplacement = submit.error instanceof SavedRecordingUploadUnavailable;
  const errorCopy = recordingOwnerChanged(submit.error) ? copy.ownerChanged
    : signInRequired(submit.error) ? copy.signIn
    : uploadNeedsReplacement ? copy.uploadUnavailable : needsStaging ? copy.uploadInterrupted : copy.submitError;
  const pendingDetail = detail.data && detail.data.status !== RecordingJobStatus.COMPLETED;
  const partial = !!pendingDetail && detail.data?.checkpointed === true;
  const payload = partial
    ? (detail.data && detail.data.committedSamples > 0n ? detail.data.partialResult : undefined)
    : detail.data?.result;
  const transcript = payload && transcriptionResult(payload);
  const hasTranscriptDetail = transcript && (transcript.text || transcript.speakerExtraction);

  return (
    <section aria-labelledby={scope} className="flex flex-col gap-3 border-t border-app-border pt-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-56">
          <h3 id={scope} className="text-sm font-semibold text-app-foreground">{t(copy.title)}</h3>
          <p id={`${scope}-disclosure`} className="mt-1 text-sm text-app-muted-foreground">{t(copy.disclosure)}</p>
        </div>
        <Button variant="secondary" type="button" onClick={() => submitFile()} aria-describedby={`${scope}-disclosure`}
          disabled={!file || disabled || !list.isSuccess || submit.isPending || savedSelection || tooLarge}>
          {t(needsStaging ? copy.uploadSubmit : submit.isPending ? copy.submitting : copy.submit)}
        </Button>
      </div>
      <div className="text-sm">
        <label className="inline-flex items-center gap-2 text-app-foreground">
          <input type="checkbox" className="h-4 w-4 accent-app-primary"
            checked={needsStaging || checkpointed} disabled={disabled || submit.isPending || savedSelection || needsStaging}
            aria-describedby={`${scope}-checkpoint-help`}
            onChange={(event) => setCheckpointed(event.currentTarget.checked)} />
          {t(copy.enableCheckpoints)}
        </label>
        <p id={`${scope}-checkpoint-help`} className="mt-1 ms-6 text-app-muted-foreground">{t(copy.checkpointHelp)}</p>
      </div>
      <div className="text-sm">
        <label className="inline-flex items-center gap-2 text-app-foreground">
          <input type="checkbox" className="h-4 w-4 accent-app-primary"
            checked={diarizeSpeakers} disabled={disabled || submit.isPending || savedSelection}
            aria-describedby={`${scope}-diarization-help`}
            onChange={(event) => setDiarizeSpeakers(event.currentTarget.checked)} />
          {t(copy.addSpeakerLabels)}
        </label>
        <p id={`${scope}-diarization-help`} className="mt-1 ms-6 text-app-muted-foreground">{t(copy.diarizationHelp)}</p>
      </div>
      <div className="text-sm">
        <label className="inline-flex items-center gap-2 text-app-foreground">
          <input type="checkbox" className="h-4 w-4 accent-app-primary"
            checked={denoiseEnabled} disabled={disabled || submit.isPending || savedSelection}
            aria-describedby={`${scope}-denoise-help`}
            onChange={(event) => setDenoiseEnabled(event.currentTarget.checked)} />
          {t(copy.enableDenoise)}
        </label>
        <p id={`${scope}-denoise-help`} className="mt-1 ms-6 text-app-muted-foreground">{t(copy.denoiseHelp)}</p>
      </div>
      {tooLarge && <p role="alert" className="text-sm text-app-muted-foreground">{t(copy.uploadLimit)}</p>}
      {needsStaging && !tooLarge && (
        <p className="text-sm text-app-muted-foreground">{t(copy.uploadHelp)}</p>
      )}
      {needsStaging && submit.variables?.recording === file && submit.isPending && (
        <div className="space-y-1">
          <p role="status" className="text-sm text-app-muted-foreground">
            {t(uploaded === null ? copy.uploadPreparing : copy.uploadProgress, {
              received: ((uploaded ?? 0) / (1024 * 1024)).toFixed(2),
              total: (file.size / (1024 * 1024)).toFixed(2),
            })}
          </p>
          <progress className="w-full" aria-label={t(copy.uploadProgressLabel)} max={file.size} value={uploaded ?? undefined} />
        </div>
      )}
      {submit.isError && submit.variables?.recording === file && (
        <div role="alert" className="text-sm text-app-muted-foreground">
          {t(errorCopy)}
          {uploadNeedsReplacement && (
            <Button variant="secondary" size="sm" type="button" disabled={!list.isSuccess || disabled}
              onClick={() => submitFile(true)}>{t(copy.uploadStartNew)}</Button>
          )}
        </div>
      )}
      {submit.isSuccess && <p role="status" className="text-sm text-app-muted-foreground">{t(copy.saved)}</p>}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-medium text-app-foreground">{t(copy.history)}</h4>
        <Button variant="ghost" size="sm" type="button" disabled={list.isFetching}
          onClick={() => void queryClient.invalidateQueries({ queryKey: listKey })}>
          {t(copy.refresh)}
        </Button>
      </div>
      {list.isPending && <p role="status" className="text-sm text-app-muted-foreground">{t(copy.loading)}</p>}
      {list.isError && (
        <p role="status" className="text-sm text-app-muted-foreground">
          {t(signInRequired(list.error) ? copy.signIn : copy.listError)}
        </p>
      )}
      {list.isSuccess && list.data.jobs.length === 0 && (
        <p className="text-sm text-app-muted-foreground">{t(copy.empty)}</p>
      )}
      {list.isSuccess && list.data.jobs.length > 0 && (
        <ul className="divide-y divide-app-border rounded-control border border-app-border">
          {list.data.jobs.map((job) => {
            const canOpen = hasDetail(job.status, job.checkpointed);
            const showingResult = selected === job.jobId && canOpen;
            const openLabel = job.status === RecordingJobStatus.COMPLETED ? copy.viewResult : copy.viewCheckpoint;
            const when = job.submittedAt ? new Date(Number(job.submittedAt.seconds) * 1000) : null;
            const seekRequired = job.failureCode === "recording_source_requires_seek";
            const retry = job.status === RecordingJobStatus.FAILED && !seekRequired;
            const failureMessage = failureMessages.get(job.failureCode);
            return (
              <li key={job.jobId} className="flex flex-col gap-2 p-3">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="text-sm font-medium text-app-foreground">{t(statusCopy[job.status] ?? copy.unknown)}</p>
                    <p className="break-words text-xs text-app-muted-foreground">
                      {when && <time dateTime={when.toISOString()}>{when.toLocaleString(i18n.language)}</time>}
                      {when && job.localModelId && " · "}
                      {job.localModelId}
                    </p>
                    {job.checkpointed && (
                      <p className="text-xs text-app-muted-foreground">
                        {t(copy.committedDuration, { seconds: new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 3 }).format(Number(job.committedSamples) / CHECKPOINT_SAMPLE_RATE) })}
                      </p>
                    )}
                    {job.status === RecordingJobStatus.FAILED && job.failureCode && (
                      <p className="break-words text-xs text-app-muted-foreground">
                        {failureMessage ? t(failureMessage) : job.failureCode}
                      </p>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {canOpen && (
                      <Button variant="secondary" size="sm" type="button" aria-expanded={showingResult}
                        onClick={() => setSelected(showingResult ? "" : job.jobId)}>
                        {t(showingResult ? copy.hideResult : openLabel)}
                      </Button>
                    )}
                    {(isActive(job.status) || retry) && (
                      <Button variant="secondary" size="sm" type="button" disabled={transition.isPending}
                        onClick={() => transition.mutate({ jobId: job.jobId, action: retry ? "retry" : "cancel" })}>
                        {t(retry ? copy.retry : copy.cancel)}
                      </Button>
                    )}
                  </div>
                </div>
                {transition.isError && transition.variables?.jobId === job.jobId && (
                  <p role="alert" className="text-sm text-app-muted-foreground">
                    {t(signInRequired(transition.error) ? copy.signIn : copy.actionError)}
                  </p>
                )}
                {showingResult && detail.isPending && <p role="status" className="text-sm text-app-muted-foreground">{t(copy.loadingResult)}</p>}
                {showingResult && (detail.isError || (detail.isSuccess && !partial && !transcript)) && (
                  <Button variant="secondary" size="sm" type="button" disabled={detail.isFetching}
                    onClick={() => void detail.refetch()}>
                    {t(copy.reloadResult)}
                  </Button>
                )}
                {showingResult && detail.isSuccess && partial && !hasTranscriptDetail && (
                  <p className="text-sm text-app-muted-foreground">{t(copy.noCheckpointYet)}</p>
                )}
                {showingResult && detail.isSuccess && transcript && (hasTranscriptDetail ? (
                  <div>
                    <TranscriptResult result={partial ? {
                      ...transcript,
                      durationSeconds: Number(detail.data.committedSamples) / CHECKPOINT_SAMPLE_RATE,
                    } : transcript} baseName={`${partial ? "partial-transcript" : "transcript"}-${job.jobId}`} partial={partial} />
                    {transcript.text && transcript.speakerExtraction !== "rejected" && (
                      <Button variant="ghost" size="sm" type="button" onClick={() => onTrace(transcript.trace)}>
                        {t(copy.showTrace)}
                      </Button>
                    )}
                  </div>
                ) : !partial && <p className="text-sm text-app-muted-foreground">{t(copy.noSpeech)}</p>)}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
