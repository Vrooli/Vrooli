import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";

import { ApiError } from "../../api/client";
import {
  applyNativeRestore, discardNativeRestore, getLatestNativeRestore, inspectBackup, prepareNativeRestore,
  type BackupPreview, type RestoreJob,
} from "../../api/portability";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { nativeJobKey } from "./nativeJobKey";

const copy = strings.pages.portability;
const background = copy.nativeRestore;
const backgroundMinimumBytes = 4 * 1024 * 1024;
const queryKey = ["native-restore"];
const uploadLabels = { sending: background.uploading, checking: background.checkingStatus, stopping: background.stoppingUpload };

type RestoreCommand =
  | { action: "upload"; file: File; key: string; controller: AbortController; previousJobId?: string }
  | { action: "apply"; id: string; digest: string }
  | { action: "cancel"; id: string };

function isInProgress(job?: RestoreJob | null) {
  return job?.state === "queued" || job?.state === "validating" || job?.state === "apply_queued" || job?.state === "applying";
}

function errorText(error: unknown, fallback: string) {
  return error instanceof ApiError && error.status < 500 ? error.message.replace(/^[^:]+: /, "") : fallback;
}

function PreviewSummary({ preview, saved = false }: { preview: BackupPreview; saved?: boolean }) {
  const { t } = useTranslation();
  return <>
    {saved || preview.already_restored
      ? <p>{t(preview.already_restored ? copy.alreadyRestored : copy.saved)}</p>
      : <>
        <p>{t(copy.contents, {
          tasks: preview.counts.work_items || 0,
          events: preview.counts.calendar_events || 0,
          commitments: preview.counts.commitments || 0,
          actuals: preview.counts.manual_actuals || 0,
          timezone: preview.timezone,
        })}</p>
        {!preview.can_restore && <p>{t(copy.occupied)}</p>}
      </>}
    {preview.focus_needs_review > 0 && <p>{t(copy.focusReview)}</p>}
  </>;
}

export function NativeRestore() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File>();
  const [smallPreview, setSmallPreview] = useState<BackupPreview>();
  const [smallRestored, setSmallRestored] = useState(false);
  const [uploadStage, setUploadStage] = useState<"sending" | "checking" | "stopping">("sending");
  const picker = useRef<HTMLInputElement>(null);
  const uploadKey = useRef<string>();
  const largeFile = Boolean(file && file.size >= backgroundMinimumBytes);

  const latest = useQuery({
    queryKey,
    queryFn: ({ signal }) => getLatestNativeRestore(signal),
    refetchInterval: ({ state: { data } }) => {
      if (isInProgress(data)) return 2_000;
      if (data?.state === "previewed") {
        const remaining = Date.parse(data.expires_at) - Date.now();
        return remaining > 0 ? Math.max(1_000, Math.min(30_000, remaining)) : 30_000;
      }
      return false;
    },
  });
  const job = latest.isSuccess ? latest.data : null;
  const restoredJobId = job?.state === "restored" ? job.id : undefined;
  useEffect(() => {
    if (restoredJobId) void queryClient.invalidateQueries({ predicate: (query) => query.queryKey[0] !== queryKey[0] });
  }, [queryClient, restoredJobId]);

  const smallRestore = useMutation({
    mutationFn: ({ file, digest }: { file: File; digest?: string }) => inspectBackup(file, digest),
    onSuccess: (result, variables) => {
      setSmallPreview(result);
      if (variables.digest) {
        setSmallRestored(true);
        void queryClient.invalidateQueries();
      }
    },
  });
  const change = useMutation({
    mutationFn: (command: RestoreCommand) => {
      switch (command.action) {
        case "upload": return prepareNativeRestore(command.file, command.key, command.controller.signal)
          .finally(() => setUploadStage((stage) => stage === "sending" ? "checking" : stage));
        case "apply": return applyNativeRestore(command.id, command.digest);
        case "cancel": return discardNativeRestore(command.id);
      }
    },
    onSuccess: async (_, command) => {
      uploadKey.current = undefined;
      if (command.action === "upload") {
        setFile(undefined);
        if (picker.current) picker.current.value = "";
      }
      await latest.refetch();
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.status < 500) uploadKey.current = undefined;
      await latest.refetch();
    },
  });

  const expiresAt = job?.state === "previewed" ? new Date(job.expires_at) : null;
  const expired = expiresAt !== null && expiresAt.getTime() <= Date.now();
  const active = isInProgress(latest.data) || (latest.data?.state === "previewed" && Date.parse(latest.data.expires_at) > Date.now());
  const busy = smallRestore.isPending || change.isPending;
  const upload = change.variables?.action === "upload" ? change.variables : undefined;
  const stopping = upload && uploadStage === "stopping";
  const uploadStopped = stopping && change.isError && latest.isSuccess && job?.id === upload.previousJobId;
  const showJob = job && (!file || largeFile || active);
  const applyDigest = job?.state === "previewed" && !expired && job.preview?.can_restore && !job.preview.already_restored
    ? job.preview.digest : undefined;

  const runPreview = () => {
    if (!file || busy || active) return;
    setSmallPreview(undefined);
    setSmallRestored(false);
    if (largeFile) {
      if (!latest.isSuccess) return;
      uploadKey.current ??= nativeJobKey();
      setUploadStage("sending");
      change.mutate({ action: "upload", file, key: uploadKey.current, controller: new AbortController(), previousJobId: job?.id });
    } else {
      smallRestore.mutate({ file });
    }
  };

  return <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.restore)} hint={t(copy.restoreHint)}>
    <div className="settings-profile-form">
      <div hidden={active}>
        <FormField required label={t(copy.chooseFile)} control={<input ref={picker} type="file" required accept=".json,application/json" disabled={busy || active} onChange={(event) => {
          setFile(event.target.files?.[0]);
          setSmallPreview(undefined);
          setSmallRestored(false);
          smallRestore.reset();
          change.reset();
          uploadKey.current = undefined;
        }} />} />
      </div>
      {!active && <Button type="button" variant="secondary" disabled={!file || busy || (largeFile && !latest.isSuccess)} onClick={runPreview}>{t(copy.preview)}</Button>}
      {largeFile && !active && !change.isPending && <p>{t(background.largeFile)}</p>}
      {smallRestore.isPending && <p role="status">{t(copy.checking)}</p>}
      {change.isPending && upload && <>
        <p role="status">{t(uploadLabels[uploadStage])}</p>
        {uploadStage === "sending" && <Button type="button" variant="secondary" onClick={() => {
          setUploadStage("stopping");
          upload.controller.abort();
        }}>{t(background.cancelUpload)}</Button>}
      </>}
      {uploadStopped && <p role="status">{t(background.uploadStopped)}</p>}
      {latest.isError && <>
        <p role="alert">{t(background.statusError)}</p>
        <Button type="button" variant="secondary" disabled={latest.isFetching} onClick={() => { change.reset(); void latest.refetch(); }}>{t(background.retryStatus)}</Button>
      </>}
      {smallRestore.isError && <p role="alert">{errorText(smallRestore.error, t(copy.restoreError))}</p>}
      {change.isError && !stopping && !latest.isError && job?.state !== "restored" && <p role="alert">{errorText(change.error, t(background.commandError))}</p>}
      {smallPreview && !active && <div role="status"><PreviewSummary preview={smallPreview} saved={smallRestored} /></div>}
      {smallPreview?.can_restore && !smallPreview.already_restored && !smallRestored && !active && file && (
        <Button type="button" disabled={busy} onClick={() => smallRestore.mutate({ file, digest: smallPreview.digest })}>{t(copy.apply)}</Button>
      )}
      {showJob && <div role="status">
        <p>{t(expired ? background.expired : job.state === "restored" && job.preview?.already_restored ? copy.alreadyRestored : background.state[job.state])}</p>
        {active && <p>{t(background.records, { records: formatNumber(job.records) })}</p>}
        {job.state === "previewed" && !expired && job.preview && <PreviewSummary preview={job.preview} />}
        {job.state === "restored" && job.preview && job.preview.focus_needs_review > 0 && <p>{t(copy.focusReview)}</p>}
        {job.state === "failed" && job.failure && <p>{job.failure}</p>}
        {expiresAt && !expired && <p>{t(background.expires, { time: formatDate(expiresAt, { dateStyle: "medium", timeStyle: "short" }) })}</p>}
      </div>}
      {job && applyDigest && <Button type="button" disabled={busy} onClick={() => change.mutate({ action: "apply", id: job.id, digest: applyDigest })}>{t(copy.apply)}</Button>}
      {active && job && <Button type="button" variant="secondary" disabled={busy} onClick={() => change.mutate({ action: "cancel", id: job.id })}>{t(background.cancel)}</Button>}
    </div>
  </SettingsList.Row>;
}
