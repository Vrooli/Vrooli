import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Form } from "@vrooli/react-component-library/Form/1";
import { FormActions } from "@vrooli/react-component-library/FormActions/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
import { photoLibraryClient, type PhotoMetadataReindexRun } from "../../api/photoLibrary";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

const metadataReindexesKey = (libraryId: string) => ["photo-metadata-reindexes", libraryId];
const metadataReindexItemsKey = (libraryId: string, runId: string, state: string) => ["photo-metadata-reindex-items", libraryId, runId, state];

type BackfillPolicy = PhotoMetadataReindexRun["policy"] | "";
type ItemStateFilter = "" | "pending" | "processing" | "complete" | "failed";
type Worker = { runId: string; stopped: boolean };
function isOneOf<const Values extends readonly string[]>(values: Values, value: string): value is Values[number] {
  return values.includes(value);
}

const statusTone: Record<PhotoMetadataReindexRun["status"], StatusTone> = {
  pending: "warning",
  running: "info",
  completed: "success",
  completed_with_failures: "warning",
  cancelled: "neutral",
};

function isActiveRun(run: PhotoMetadataReindexRun): boolean {
  return run.status === "pending" || run.status === "running";
}

function isTerminalRun(run: PhotoMetadataReindexRun): boolean {
  return run.status === "completed" || run.status === "completed_with_failures" || run.status === "cancelled";
}

function isWorkerStopped(worker: Worker): boolean {
  return worker.stopped;
}

function wait(milliseconds: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, milliseconds));
}

export function MetadataReindexPanel({ libraryId, libraryName }: { libraryId: string; libraryName: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [formStore] = useState(() => createFormStore<{ policy: BackfillPolicy }>({ initialValues: { policy: "" } }));
  const policyField = useFormStore(formStore, "policy");
  const [operation, setOperation] = useState("");
  const [error, setError] = useState("");
  const [confirmRun, setConfirmRun] = useState<PhotoMetadataReindexRun | null>(null);
  const [runUpdates, setRunUpdates] = useState<Record<string, PhotoMetadataReindexRun>>({});
  const [expandedRunId, setExpandedRunId] = useState("");
  const [itemState, setItemState] = useState<ItemStateFilter>("failed");
  const workerRef = useRef<Worker | null>(null);

  useEffect(() => () => {
    if (workerRef.current) workerRef.current.stopped = true;
  }, []);

  const runsQuery = useInfiniteQuery({
    queryKey: metadataReindexesKey(libraryId),
    queryFn: ({ pageParam }) => photoLibraryClient.listMetadataReindexes(libraryId, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(libraryId),
    refetchInterval: (query) => query.state.data?.pages.some((page) => page.runs.some(isActiveRun)) ? 10_000 : false,
  });
  const runs = useMemo(
    () => (runsQuery.data?.pages.flatMap((page) => page.runs) ?? []).map((run) => {
      const update = runUpdates[run.id];
      return update && Date.parse(update.updated_at) > Date.parse(run.updated_at) ? update : run;
    }),
    [runUpdates, runsQuery.data],
  );
  const itemsQuery = useInfiniteQuery({
    queryKey: metadataReindexItemsKey(libraryId, expandedRunId, itemState),
    queryFn: ({ pageParam }) => photoLibraryClient.listMetadataReindexItems(libraryId, expandedRunId, pageParam, itemState),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(libraryId && expandedRunId),
  });
  const items = itemsQuery.data?.pages.flatMap((page) => page.items) ?? [];
  const activeWorkerRunId = workerRef.current?.runId ?? "";

  function saveRun(run: PhotoMetadataReindexRun): void {
    setRunUpdates((current) => ({ ...current, [run.id]: run }));
  }

  async function processRun(runId: string): Promise<void> {
    if (workerRef.current) return;
    const worker: Worker = { runId, stopped: false };
    workerRef.current = worker;
    setError("");
    setOperation(`process:${runId}`);
    let cursor = "";
    let idleWait = 5_000;
    try {
      while (!worker.stopped) {
        const page = await photoLibraryClient.processMetadataReindexPage(libraryId, runId, cursor);
        saveRun(page.run);
        void queryClient.invalidateQueries({ queryKey: metadataReindexesKey(libraryId) });
        void queryClient.invalidateQueries({ queryKey: metadataReindexItemsKey(libraryId, runId, itemState) });
        if (isTerminalRun(page.run) || isWorkerStopped(worker)) break;
        if (page.next_cursor) {
          cursor = page.next_cursor;
          idleWait = 5_000;
          continue;
        }
        cursor = "";
        if (page.run.pending_count === 0 && page.run.processing_count === 0) break;
        await wait(idleWait);
        idleWait = Math.min(idleWait + 5_000, 30_000);
      }
    } catch (caught) {
      const latest = await photoLibraryClient.getMetadataReindex(libraryId, runId).catch(() => null);
      if (latest) saveRun(latest.run);
      if (!worker.stopped && latest?.run.status !== "cancelled") {
        setError(caught instanceof Error ? caught.message : t(strings.photoLibrary.metadataReindexProcessFailed));
      }
    } finally {
      if (workerRef.current === worker) workerRef.current = null;
      setOperation((current) => current === `process:${runId}` ? "" : current);
      void queryClient.invalidateQueries({ queryKey: metadataReindexesKey(libraryId) });
    }
  }

  async function startBackfill(policy: BackfillPolicy): Promise<void> {
    if (!policy || operation || workerRef.current) return;
    setOperation("create");
    setError("");
    try {
      const created = await photoLibraryClient.createMetadataReindex(libraryId, policy);
      saveRun(created.run);
      formStore.reset();
      setExpandedRunId(created.run.id);
      void queryClient.invalidateQueries({ queryKey: metadataReindexesKey(libraryId) });
      await processRun(created.run.id);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t(strings.photoLibrary.metadataReindexStartFailed));
    } finally {
      setOperation((current) => current === "create" ? "" : current);
    }
  }

  async function retryFailures(run: PhotoMetadataReindexRun): Promise<void> {
    if (operation || workerRef.current) return;
    setOperation(`retry:${run.id}`);
    setError("");
    try {
      const result = await photoLibraryClient.retryMetadataReindexFailures(libraryId, run.id);
      saveRun(result.run);
      await processRun(run.id);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t(strings.photoLibrary.metadataReindexRetryFailed));
    } finally {
      setOperation((current) => current === `retry:${run.id}` ? "" : current);
    }
  }

  async function cancelRun(run: PhotoMetadataReindexRun): Promise<void> {
    if (operation && operation !== `process:${run.id}`) return;
    setConfirmRun(run);
  }

  async function confirmCancelRun(run: PhotoMetadataReindexRun): Promise<void> {
    setConfirmRun(null);
    const worker = workerRef.current?.runId === run.id ? workerRef.current : null;
    if (worker) worker.stopped = true;
    setOperation(`cancel:${run.id}`);
    setError("");
    try {
      const result = await photoLibraryClient.cancelMetadataReindex(libraryId, run.id);
      saveRun(result.run);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t(strings.photoLibrary.metadataReindexCancelFailed));
    } finally {
      setOperation((current) => current === `cancel:${run.id}` ? "" : current);
      void queryClient.invalidateQueries({ queryKey: metadataReindexesKey(libraryId) });
    }
  }

  return (
    <section className="flex flex-col gap-3 border-y border-app-border py-4" aria-labelledby="metadata-reindex-title">
      <div>
        <h3 id="metadata-reindex-title" className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.metadataReindexTitle)}</h3>
        <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexDescription)}</p>
      </div>
      <Form store={formStore} onSubmit={(values: { policy: BackfillPolicy }) => startBackfill(values.policy)} className="flex flex-col gap-2 sm:flex-row sm:items-end">
        <label className="flex min-w-0 flex-col gap-1 text-xs text-app-muted-foreground sm:max-w-xs sm:flex-1">
          {t(strings.photoLibrary.metadataReindexPolicy)}
          <Select
            value={policyField.value}
            onValueChange={(value) => {
              if (isOneOf(["", "basic", "descriptive"], value)) policyField.setValue(value);
            }}
            aria-describedby="metadata-reindex-impact"
            disabled={Boolean(operation || workerRef.current)}
            placeholder={t(strings.photoLibrary.metadataReindexChoosePolicy)}
            options={[
              { value: "basic", label: t(strings.photoLibrary.metadataReindexBasic) },
              { value: "descriptive", label: t(strings.photoLibrary.metadataReindexDescriptive) },
            ]}
          />
        </label>
        <FormActions align="start">
          <Button type="submit" disabled={!policyField.value || Boolean(operation || workerRef.current)}>
            {t(operation === "create" ? strings.photoLibrary.metadataReindexStarting : strings.photoLibrary.metadataReindexStart)}
          </Button>
        </FormActions>
      </Form>
      <p id="metadata-reindex-impact" className="text-xs text-app-muted-foreground">
        {t(strings.photoLibrary.metadataReindexImpact, { library: libraryName })}
      </p>
      {error && <p role="alert" className="break-words text-xs text-app-danger">{error}</p>}
      <AlertDialog open={Boolean(confirmRun)} title={confirmRun ? t(strings.photoLibrary.metadataReindexConfirmCancel, { run_id: confirmRun.id }) : ""} description="Choose whether to continue." destructive confirmLabel={t(strings.photoLibrary.metadataReindexCancel)} onConfirm={() => { if (confirmRun) void confirmCancelRun(confirmRun); }} onCancel={() => setConfirmRun(null)} />

      {runsQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexLoading)}</p>}
      {runsQuery.error && <p role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.metadataReindexHistoryFailed)}</p>}
      {!runsQuery.isLoading && !runsQuery.error && runs.length === 0 && (
        <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexEmpty)}</p>
      )}
      <ul className="flex flex-col gap-2">
        {runs.map((run) => {
          const completedCount = run.complete_count + run.failed_count;
          const percent = run.total_count > 0 ? Math.round((completedCount / run.total_count) * 100) : 100;
          const processingThisRun = activeWorkerRunId === run.id;
          const detailOpen = expandedRunId === run.id;
          return (
            <li key={run.id} className="flex flex-col gap-2 border-t border-app-border pt-3">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className="text-xs font-medium text-app-foreground">{t(strings.photoLibrary.metadataReindexPolicyValue[run.policy])}</span>
                    <StatusBadge tone={statusTone[run.status]}>{t(strings.photoLibrary.metadataReindexStatus[run.status])}</StatusBadge>
                    <time className="text-xs text-app-muted-foreground" dateTime={run.updated_at}>{new Date(run.updated_at).toLocaleString()}</time>
                  </div>
                  <code className="mt-1 block break-all font-mono text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexRunId, { run_id: run.id })}</code>
                  <p className="mt-1 text-xs text-app-muted-foreground">
                    {t(strings.photoLibrary.metadataReindexCounts, {
                      total: run.total_count,
                      complete: run.complete_count,
                      failed: run.failed_count,
                      pending: run.pending_count,
                      processing: run.processing_count,
                    })}
                  </p>
                  {processingThisRun && run.processing_count > 0 && (
                    <p className="mt-1 text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexLeaseWait)}</p>
                  )}
                  <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-app-surface-muted" role="progressbar" aria-label={t(strings.photoLibrary.metadataReindexProgress)} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
                    <div className="h-full rounded-full bg-app-primary transition-[width]" style={{ width: `${percent}%` }} />
                  </div>
                  <p className="mt-1 text-[11px] text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexProvenance, {
                    timezone: run.timezone,
                    extractor: run.extractor_version,
                    parser: run.parser_version,
                  })}</p>
                </div>
                <div className="flex flex-wrap items-center gap-2 sm:justify-end">
                  {isActiveRun(run) && !processingThisRun && (
                    <Button size="sm" variant="secondary" disabled={Boolean(operation || workerRef.current)} onClick={() => void processRun(run.id)}>
                      {t(strings.photoLibrary.metadataReindexContinue)}
                    </Button>
                  )}
                  {processingThisRun && <span role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexProcessing)}</span>}
                  {run.status === "completed_with_failures" && run.failed_count > 0 && (
                    <Button size="sm" variant="secondary" disabled={Boolean(operation || workerRef.current)} onClick={() => void retryFailures(run)}>
                      {t(strings.photoLibrary.metadataReindexRetry, { count: run.failed_count })}
                    </Button>
                  )}
                  {isActiveRun(run) && (
                    <Button size="sm" variant="ghost" disabled={Boolean(operation && operation !== `process:${run.id}`)} onClick={() => void cancelRun(run)}>
                      {t(strings.photoLibrary.metadataReindexCancel)}
                    </Button>
                  )}
                  <Button size="sm" variant="ghost" aria-expanded={detailOpen} onClick={() => {
                    setExpandedRunId((current) => current === run.id ? "" : run.id);
                    setItemState(run.failed_count > 0 ? "failed" : "");
                  }}>
                    {t(detailOpen ? strings.photoLibrary.metadataReindexHideItems : strings.photoLibrary.metadataReindexShowItems)}
                  </Button>
                </div>
              </div>
              {detailOpen && (
                <div className="flex flex-col gap-2 border-l-2 border-app-border pl-3">
                  <label className="flex max-w-xs flex-col gap-1 text-xs text-app-muted-foreground">
                    {t(strings.photoLibrary.metadataReindexItemFilter)}
                    <Select
                      value={itemState}
                      onValueChange={(value) => {
                        if (isOneOf(["", "pending", "processing", "complete", "failed"], value)) setItemState(value);
                      }}
                      options={[
                        { value: "failed", label: t(strings.photoLibrary.metadataReindexFailedItems) },
                        { value: "", label: t(strings.photoLibrary.metadataReindexAllItems) },
                        { value: "pending", label: t(strings.photoLibrary.metadataReindexItemState.pending) },
                        { value: "processing", label: t(strings.photoLibrary.metadataReindexItemState.processing) },
                        { value: "complete", label: t(strings.photoLibrary.metadataReindexItemState.complete) },
                      ]}
                    />
                  </label>
                  {itemsQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexLoadingItems)}</p>}
                  {itemsQuery.error && <p role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.metadataReindexItemsFailed)}</p>}
                  {!itemsQuery.isLoading && !itemsQuery.error && items.length === 0 && (
                    <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexNoItems)}</p>
                  )}
                  <ul className="flex flex-col gap-1">
                    {items.map((item) => (
                      <li key={item.asset_id} className="flex flex-col gap-1 rounded-control border border-app-border px-2 py-1.5 text-xs sm:flex-row sm:items-baseline sm:justify-between">
                        <code className="break-all font-mono text-app-foreground">{item.asset_id}</code>
                        <span className={item.state === "failed" ? "text-app-danger" : "text-app-muted-foreground"}>
                          {t(strings.photoLibrary.metadataReindexItemState[item.state])}
                          {item.failure_code ? ` · ${t(strings.photoLibrary.metadataReindexFailureCode, { code: item.failure_code })}` : ""}
                        </span>
                      </li>
                    ))}
                  </ul>
                  {itemsQuery.hasNextPage && (
                    <Button size="sm" variant="secondary" className="self-start" disabled={itemsQuery.isFetchingNextPage} onClick={() => void itemsQuery.fetchNextPage()}>
                      {t(itemsQuery.isFetchingNextPage ? strings.photoLibrary.metadataReindexLoadingItems : strings.photoLibrary.metadataReindexLoadMore)}
                    </Button>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {runsQuery.hasNextPage && (
        <Button size="sm" variant="secondary" className="self-start" disabled={runsQuery.isFetchingNextPage} onClick={() => void runsQuery.fetchNextPage()}>
          {t(runsQuery.isFetchingNextPage ? strings.photoLibrary.metadataReindexLoading : strings.photoLibrary.metadataReindexLoadOlder)}
        </Button>
      )}
    </section>
  );
}
