import { useEffect, useRef, useState, type FormEvent } from "react";
import { ApiError } from "../../../api/client";
import { strings } from "../../../consts/strings";
import { commandUuid } from "../../../lib/commandUuid";
import { useTranslation } from "../../../i18n";
import { formatDate, formatNumber } from "../../../i18n/format";
import { isRestoring, useDownload, useInspectBackup, useLatestRestore, useLifecycleCommand, useLifecycleTasks, usePreviewDeletion, useRefreshAll, useRestoreCommand, type ArchiveTask, type BackupPreview, type ExportFormat } from "../../data/portability";
import { addDays, isoOf } from "../../model/time";
import { useToast } from "../../state/toast";
import { Switch } from "../../ui/bits";
import type { PaneProps } from "./SettingsPage";

const copy = strings.observatory.settings.data;
const portability = strings.pages.portability;
const background = portability.nativeRestore;
const lifecycle = strings.pages.workLifecycle;
/** Backups at least this large are checked and applied as a background job. */
const BACKGROUND_RESTORE_BYTES = 4 * 1024 * 1024;

/** Server reasons for 4xx are written for people; anything else gets our wording. */
function errorText(error: unknown, fallback: string) {
  return error instanceof ApiError && error.status < 500 ? error.message.replace(/^[^:]+: /, "") : fallback;
}

export function DataPane({ open }: PaneProps) {
  const { t } = useTranslation();
  const toast = useToast();
  const download = useDownload();
  const get = (format: ExportFormat) => download.mutate({ format }, { onError: (error) => toast(errorText(error, t(portability.downloadError))) });
  return (
    <>
      <div className="set-row">
        <div className="lab">{t(copy.backup)}<small>{t(copy.backupHint)}</small></div>
        <button type="button" className="btn sm" disabled={download.isPending} onClick={() => get("workspace.json")}>{t(copy.download)}</button>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.csv)}</div>
        <button type="button" className="btn sm" disabled={download.isPending} onClick={() => get("actuals.csv")}>{t(copy.download)}</button>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.ics)}</div>
        <button type="button" className="btn sm" onClick={() => open("calendarExport")}>{t(copy.chooseDates)}</button>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.restore)}<small>{t(copy.restoreHint)}</small></div>
        <button type="button" className="btn sm" onClick={() => open("restore")}>{t(copy.restoreButton)}</button>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.archive)}</div>
        <button type="button" className="btn sm" onClick={() => open("archive")}>{t(copy.openArchive)}</button>
      </div>
    </>
  );
}

export function CalendarExportFlow() {
  const { t } = useTranslation();
  const toast = useToast();
  const download = useDownload();
  const today = isoOf(new Date());
  const [from, setFrom] = useState(today);
  const [through, setThrough] = useState(() => addDays(today, 27));
  const [includeTitles, setIncludeTitles] = useState(false);
  const [includeSessions, setIncludeSessions] = useState(false);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    download.mutate({ format: "calendar.ics", calendar: { from, through, includeTitles, includeSessions } }, { onError: (error) => toast(errorText(error, t(portability.downloadError))) });
  };
  return (
    <form onSubmit={submit}>
      <p className="muted" style={{ fontSize: 13.5 }}>{t(portability.calendarHint)}</p>
      <label className="field-row"><span>{t(portability.from)}</span>
        <input className="field" type="date" required value={from} onChange={(e) => { setFrom(e.target.value); if (e.target.value > through) setThrough(e.target.value); }} />
      </label>
      <label className="field-row"><span>{t(portability.through)}</span>
        <input className="field" type="date" required min={from} value={through} onChange={(e) => setThrough(e.target.value)} />
      </label>
      <div className="set-row"><div className="lab">{t(portability.titles)}</div><Switch on={includeTitles} label={t(portability.titles)} onChange={setIncludeTitles} /></div>
      <div className="set-row"><div className="lab">{t(portability.sessions)}</div><Switch on={includeSessions} label={t(portability.sessions)} onChange={setIncludeSessions} /></div>
      <button type="submit" className="btn primary" style={{ marginTop: 14 }} disabled={download.isPending || !from || !through || through < from}>{t(portability.downloadCalendar)}</button>
    </form>
  );
}

function PreviewSummary({ preview, saved = false }: { preview: BackupPreview; saved?: boolean }) {
  const { t } = useTranslation();
  if (saved || preview.already_restored) {
    return <p>{t(preview.already_restored ? portability.alreadyRestored : portability.saved)}{preview.focus_needs_review > 0 ? ` ${t(portability.focusReview)}` : ""}</p>;
  }
  return (
    <>
      <p>{t(portability.contents, {
        tasks: preview.counts.work_items || 0, events: preview.counts.calendar_events || 0, commitments: preview.counts.commitments || 0,
        actuals: preview.counts.manual_actuals || 0, timezone: preview.timezone,
      })}</p>
      {preview.can_restore ? null : <p>{t(portability.occupied)}</p>}
      {preview.focus_needs_review > 0 ? <p>{t(portability.focusReview)}</p> : null}
    </>
  );
}

/**
 * Restore: pick a backup, see what it holds, then apply. Large files are
 * uploaded and checked as a background job that survives closing the drawer.
 */
export function RestoreFlow() {
  const { t } = useTranslation();
  const latest = useLatestRestore();
  const command = useRestoreCommand();
  const inspect = useInspectBackup();
  const refreshAll = useRefreshAll();
  const [file, setFile] = useState<File>();
  const [restored, setRestored] = useState(false);
  const upload = useRef<{ key: string; controller: AbortController } | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const job = latest.data ?? null;
  const large = Boolean(file && file.size >= BACKGROUND_RESTORE_BYTES);
  const expired = job?.state === "previewed" && Date.parse(job.expires_at) <= Date.now();
  const active = isRestoring(job) || (job?.state === "previewed" && !expired);
  const busy = inspect.isPending || command.isPending;
  const restoredJob = job?.state === "restored" ? job.id : undefined;
  useEffect(() => { if (restoredJob) void refreshAll(); }, [restoredJob, refreshAll]);

  const choose = (next: File | undefined) => { setFile(next); setRestored(false); inspect.reset(); command.reset(); upload.current = null; };
  const check = () => {
    if (!file || busy || active) return;
    setRestored(false);
    if (!large) { inspect.mutate({ file }); return; }
    upload.current ??= { key: commandUuid(), controller: new AbortController() };
    command.mutate({ action: "upload", file, key: upload.current.key, signal: upload.current.controller.signal }, {
      onSuccess: () => { upload.current = null; choose(undefined); if (picker.current) picker.current.value = ""; },
    });
  };
  const applyDigest = job?.state === "previewed" && !expired && job.preview?.can_restore && !job.preview.already_restored ? job.preview.digest : undefined;
  const checked = inspect.data;
  const uploading = command.isPending && command.variables.action === "upload";

  return (
    <div>
      <p className="muted" style={{ fontSize: 13.5 }}>{t(portability.restoreHint)}</p>
      {active ? null : (
        <>
          <label className="field-row"><span>{t(portability.chooseFile)}</span>
            <input ref={picker} type="file" accept=".json,application/json" disabled={busy} onChange={(e) => choose(e.target.files?.[0])} />
          </label>
          <button type="button" className="btn" style={{ marginTop: 12 }} disabled={!file || busy} onClick={check}>{t(portability.preview)}</button>
          {large && !command.isPending ? <p className="muted" style={{ fontSize: 13 }}>{t(background.largeFile)}</p> : null}
        </>
      )}
      <div role="status" style={{ marginTop: 12 }}>
        {inspect.isPending ? <p>{t(portability.checking)}</p> : null}
        {uploading ? <p>{t(background.uploading)}</p> : null}
        {inspect.data && !active ? <PreviewSummary preview={inspect.data} saved={restored} /> : null}
        {job && (active || job.state === "restored" || job.state === "failed") ? (
          <>
            <p>{t(expired ? background.expired : job.state === "restored" && job.preview?.already_restored ? portability.alreadyRestored : background.state[job.state])}</p>
            {active ? <p>{t(background.records, { records: formatNumber(job.records) })}</p> : null}
            {job.state === "previewed" && !expired && job.preview ? <PreviewSummary preview={job.preview} /> : null}
            {job.state === "failed" && job.failure ? <p>{job.failure}</p> : null}
            {job.state === "previewed" && !expired ? <p>{t(background.expires, { time: formatDate(new Date(job.expires_at), { dateStyle: "medium", timeStyle: "short" }) })}</p> : null}
          </>
        ) : null}
      </div>
      {inspect.isError ? <p role="alert">{errorText(inspect.error, t(portability.restoreError))}</p> : null}
      {command.isError ? <p role="alert">{errorText(command.error, t(background.commandError))}</p> : null}
      {latest.isError ? <p role="alert">{t(background.statusError)}</p> : null}
      <div className="row" style={{ marginTop: 12, flexWrap: "wrap" }}>
        {uploading ? <button type="button" className="btn" onClick={() => upload.current?.controller.abort()}>{t(background.cancelUpload)}</button> : null}
        {checked?.can_restore && !checked.already_restored && !restored && !active && file ? (
          <button type="button" className="btn primary" disabled={busy} onClick={() => inspect.mutate({ file, digest: checked.digest }, { onSuccess: () => setRestored(true) })}>{t(portability.apply)}</button>
        ) : null}
        {job && applyDigest ? <button type="button" className="btn primary" disabled={busy} onClick={() => command.mutate({ action: "apply", id: job.id, digest: applyDigest })}>{t(portability.apply)}</button> : null}
        {active && job ? <button type="button" className="btn" disabled={busy} onClick={() => command.mutate({ action: "cancel", id: job.id })}>{t(background.cancel)}</button> : null}
      </div>
    </div>
  );
}

/** Archived and active tasks: archive, bring back, or delete for good after a preview of what goes with it. */
export function ArchiveFlow() {
  const { t } = useTranslation();
  const toast = useToast();
  const [archived, setArchived] = useState(true);
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const list = useLifecycleTasks(archived, search, true);
  const preview = usePreviewDeletion();
  const change = useLifecycleCommand();
  const busy = change.isPending || preview.isPending;
  const failed = (error: unknown) => toast(errorText(error, t(lifecycle.error)));
  const pending = preview.data;

  const archive = (task: ArchiveTask) => change.mutate({ action: "archive", task }, {
    onSuccess: (done) => toast(t(lifecycle.archived), done ? { undo: () => change.mutate({ action: "undo", task: done }, { onError: failed }) } : undefined),
    onError: failed,
  });
  const restore = (task: ArchiveTask) => change.mutate({ action: "undo", task }, { onSuccess: () => toast(t(lifecycle.restored)), onError: failed });

  return (
    <div>
      <div className="set-row" style={{ borderTop: 0 }}>
        <div className="lab">{t(lifecycle.showArchived)}</div>
        <Switch on={archived} label={t(lifecycle.showArchived)} disabled={busy} onChange={(v) => { setArchived(v); preview.reset(); }} />
      </div>
      <form className="row" onSubmit={(e) => { e.preventDefault(); setSearch(draft.trim()); preview.reset(); }}>
        <input className="field" type="search" style={{ flex: 1 }} aria-label={t(lifecycle.find)} placeholder={t(lifecycle.find)} maxLength={50} value={draft} onChange={(e) => setDraft(e.target.value)} />
        <button type="submit" className="btn sm" disabled={busy}>{t(lifecycle.search)}</button>
      </form>
      {list.isPending ? <p className="muted" role="status">{t(lifecycle.loading)}</p> : null}
      {list.isError ? <p role="alert">{t(lifecycle.error)}</p> : null}
      {list.data?.length === 0 ? <p className="muted" role="status">{t(lifecycle.empty)}</p> : null}
      {list.data?.map((task) => (
        <div className="set-row" key={task.id}>
          <div className="lab">{task.title}</div>
          {archived ? (
            <>
              <button type="button" className="btn sm" disabled={busy} aria-label={t(lifecycle.restoreTask, { title: task.title })} onClick={() => restore(task)}>{t(lifecycle.restore)}</button>
              <button type="button" className="btn sm ghost" disabled={busy} aria-label={t(lifecycle.reviewDeletion, { title: task.title })} onClick={() => preview.mutate(task.id, { onError: failed })}>{t(lifecycle.remove)}</button>
            </>
          ) : (
            <button type="button" className="btn sm" disabled={busy} aria-label={t(lifecycle.archiveTask, { title: task.title })} onClick={() => archive(task)}>{t(lifecycle.archive)}</button>
          )}
        </div>
      ))}
      {pending ? (
        <div className="card" style={{ padding: "12px 14px", marginTop: 12 }} role="alertdialog" aria-label={t(lifecycle.confirm, { title: pending.task.title })}>
          <b>{t(lifecycle.confirm, { title: pending.task.title })}</b>
          <p className="muted" style={{ fontSize: 13.5 }}>{t(lifecycle.consequences, {
            allocations: pending.allocations, actuals: pending.actuals, focus: pending.focus_sessions, milestones: pending.milestone_links,
          })}</p>
          <div className="row">
            <button type="button" className="btn sm" style={{ color: "var(--danger)" }} disabled={busy}
              onClick={() => change.mutate({ action: "delete", preview: pending }, { onSuccess: () => { toast(t(lifecycle.deleted)); preview.reset(); }, onError: failed })}>
              {t(lifecycle.permanent)}
            </button>
            <button type="button" className="btn sm ghost" disabled={busy} onClick={() => preview.reset()}>{t(lifecycle.cancel)}</button>
          </div>
        </div>
      ) : null}
    </div>
  );
}
