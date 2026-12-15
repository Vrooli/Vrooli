import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
import { photoLibraryClient, type PhotoThumbnailIndexRun } from "../../api/photoLibrary";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

const thumbnailRunsKey = (libraryId: string) => ["photo-thumbnail-index", libraryId];
const thumbnailCacheKey = (libraryId: string) => ["photo-thumbnail-cache-status", libraryId];
const errorMessage = (error: unknown) => error instanceof Error ? error.message : String(error);
const active = (run: PhotoThumbnailIndexRun) => run.status === "pending" || run.status === "running" || run.status === "canceling";
const formatBytes = (bytes: number) => {
  if (bytes >= 1_000_000_000) return `${(bytes / 1_000_000_000).toFixed(1)} GB`;
  if (bytes >= 1_000_000) return `${(bytes / 1_000_000).toFixed(1)} MB`;
  if (bytes >= 1_000) return `${Math.round(bytes / 1_000)} KB`;
  return `${bytes} B`;
};
const tones: Record<PhotoThumbnailIndexRun["status"], StatusTone> = {
  pending: "warning",
  running: "info",
  paused: "neutral",
  completed: "success",
  completed_with_failures: "warning",
  canceling: "warning",
  cancelled: "neutral",
  failed: "danger",
};

export function ThumbnailIndexPanel({ libraryId }: { libraryId: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [operation, setOperation] = useState("");
  const [error, setError] = useState("");
  const query = useQuery({
    queryKey: thumbnailRunsKey(libraryId),
    queryFn: () => photoLibraryClient.listThumbnailIndexRuns(libraryId),
    enabled: Boolean(libraryId),
    refetchInterval: (state) => state.state.data?.runs.some(active) ? 2_000 : false,
  });
  const cacheStatusQuery = useQuery({
    queryKey: thumbnailCacheKey(libraryId),
    queryFn: () => photoLibraryClient.getThumbnailRetentionStatus(libraryId),
    enabled: Boolean(libraryId),
    refetchInterval: 60_000,
  });
  const run = query.data?.runs[0];
  const progress = run && run.total_count > 0
    ? Math.round(((run.ready_count + run.failed_count + run.cancelled_count) / run.total_count) * 100)
    : 100;

  async function update(kind: "start" | "retry" | "pause" | "resume" | "cancel") {
    if (operation) return;
    setOperation(kind);
    setError("");
    try {
      if (kind === "start") await photoLibraryClient.startThumbnailIndex(libraryId);
      else if (run && kind === "retry") await photoLibraryClient.retryThumbnailIndex(libraryId, run.id);
      else if (run && kind === "pause") await photoLibraryClient.pauseThumbnailIndex(libraryId, run.id);
      else if (run && kind === "resume") await photoLibraryClient.resumeThumbnailIndex(libraryId, run.id);
      else if (run) await photoLibraryClient.cancelThumbnailIndex(libraryId, run.id);
      await queryClient.invalidateQueries({ queryKey: thumbnailRunsKey(libraryId) });
    } catch {
      setError(t(kind === "start" ? strings.photoLibrary.thumbnailIndexStartFailed : kind === "retry" ? strings.photoLibrary.thumbnailIndexRetryFailed : kind === "pause" ? strings.photoLibrary.thumbnailIndexPauseFailed : kind === "resume" ? strings.photoLibrary.thumbnailIndexResumeFailed : strings.photoLibrary.thumbnailIndexCancelFailed));
    } finally {
      setOperation("");
    }
  }

  return (
    <section className="flex flex-col gap-3 border-y border-app-border py-4" aria-labelledby="thumbnail-index-title">
      <div>
        <h3 id="thumbnail-index-title" className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.thumbnailIndexTitle)}</h3>
        <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexDescription)}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={() => void update("start")} disabled={Boolean(operation || run && (active(run) || run.status === "paused"))}>
          {t(strings.photoLibrary.thumbnailIndexStart)}
        </Button>
        {run && (run.status === "pending" || run.status === "running") && <Button size="sm" variant="secondary" onClick={() => void update("pause")} disabled={Boolean(operation)}>{t(strings.photoLibrary.thumbnailIndexPause)}</Button>}
        {run?.status === "paused" && <Button size="sm" variant="secondary" onClick={() => void update("resume")} disabled={Boolean(operation)}>{t(strings.photoLibrary.thumbnailIndexResume)}</Button>}
        {(Boolean(run && active(run)) || run?.status === "paused") && <Button size="sm" variant="ghost" onClick={() => void update("cancel")} disabled={Boolean(operation)}>{t(strings.photoLibrary.thumbnailIndexCancel)}</Button>}
        {run && (run.status === "completed_with_failures" || run.status === "failed") && run.failed_count > 0 && (
          <Button size="sm" variant="secondary" onClick={() => void update("retry")} disabled={Boolean(operation)}>{t(strings.photoLibrary.thumbnailIndexRetry)}</Button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-app-danger">{error}</p>}
      <div className="flex flex-col gap-1 rounded-control bg-app-surface-muted p-3" aria-labelledby="thumbnail-cache-status-title">
        <h4 id="thumbnail-cache-status-title" className="text-xs font-semibold text-app-foreground">{t(strings.photoLibrary.thumbnailCacheStatusTitle)}</h4>
        <p className="text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.thumbnailCacheStatusDescription)}</p>
        {cacheStatusQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexLoading)}</p>}
        {cacheStatusQuery.error && <p role="alert" className="text-xs text-app-danger">{errorMessage(cacheStatusQuery.error)}</p>}
        {cacheStatusQuery.data && <p className="text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.thumbnailCachePolicy, {
          budget: formatBytes(cacheStatusQuery.data.status.budget_max_bytes),
          days: Math.round(cacheStatusQuery.data.status.budget_max_age_seconds / 86_400),
        })}</p>}
        {cacheStatusQuery.data && !cacheStatusQuery.data.status.available && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailCacheNotMeasured)}</p>}
        {cacheStatusQuery.data?.status.available && (
          <>
            <p className="text-xs text-app-foreground">{t(strings.photoLibrary.thumbnailCacheUsage, {
              used: formatBytes(cacheStatusQuery.data.status.used_bytes ?? 0),
              budget: formatBytes(cacheStatusQuery.data.status.budget_max_bytes),
            })}</p>
            {cacheStatusQuery.data.status.measured_at && <time className="text-[11px] text-app-muted-foreground" dateTime={cacheStatusQuery.data.status.measured_at}>{t(strings.photoLibrary.thumbnailCacheMeasuredAt, { time: new Date(cacheStatusQuery.data.status.measured_at).toLocaleString() })}</time>}
            {(cacheStatusQuery.data.status.freed_bytes ?? 0) > 0 && <p className="text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.thumbnailCacheFreed, { bytes: formatBytes(cacheStatusQuery.data.status.freed_bytes ?? 0) })}</p>}
            <StatusBadge tone={cacheStatusQuery.data.status.has_issue ? "warning" : "success"}>
              {t(cacheStatusQuery.data.status.has_issue ? strings.photoLibrary.thumbnailCacheIssue : strings.photoLibrary.thumbnailCacheHealthy)}
            </StatusBadge>
          </>
        )}
      </div>
      {query.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexLoading)}</p>}
      {query.error && <p role="alert" className="text-xs text-app-danger">{errorMessage(query.error)}</p>}
      {!query.isLoading && !query.error && !run && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexEmpty)}</p>}
      {run && (
        <div className="flex flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone={tones[run.status]}>{run.status.replace(/_/g, " ")}</StatusBadge>
            <time className="text-xs text-app-muted-foreground" dateTime={run.updated_at}>{new Date(run.updated_at).toLocaleString()}</time>
          </div>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexCounts, {
            ready: run.ready_count, failed: run.failed_count, pending: run.pending_count, processing: run.processing_count, total: run.total_count,
          })}</p>
          <div className="h-1.5 overflow-hidden rounded-full bg-app-surface-muted" role="progressbar" aria-label={t(strings.photoLibrary.thumbnailIndexProgress)} aria-valuemin={0} aria-valuemax={100} aria-valuenow={progress}>
            <div className="h-full rounded-full bg-app-primary transition-[width]" style={{
              width: `${progress}%`,
            }} />
          </div>
        </div>
      )}
    </section>
  );
}
