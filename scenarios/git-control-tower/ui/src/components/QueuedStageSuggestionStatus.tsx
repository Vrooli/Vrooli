import { useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Check, Clock3, LoaderCircle, RotateCw, Sparkles, RefreshCw, Search } from "lucide-react";
import { StagedMessageMode } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import type { StagedMessageJob, StagedMessageSuggestion } from "../features/commit-message/api";
import { workflowExecutionLink } from "../features/commit-message/workflowExecutionLink";
import { getMessageJob, getMessageProviderReadiness, waitMessageJob } from "../features/commit-message/api";
import { formatMicroUSD } from "../features/commit-message/charge";
import { canStartQueuedSuggestion, staleSelectionRecovery } from "../features/commit-message/stageQueue";
import type { QueuedStageSelection } from "../features/commit-message/stageQueue";

type DisplayState = "saved" | "staged" | "awaiting_unstage" | "queued" | "dispatching" | "running" | "awaiting_input" | "awaiting_provider" | "cancelling" | "failed" | "cancelled" | "stale" | "commit_pending" | "succeeded" | "unavailable";

interface Props {
  repositoryId: string;
  selection: QueuedStageSelection;
  /** True only while the parent has staged this queued selection. */
  isStaged: boolean;
  /** This entry anchors the suggestion currently being edited in the main composer. */
  isCurrentCommitHead?: boolean;
  /** Current index paths, used to offer a no-op recovery when files are already staged. */
  stagedPaths?: readonly string[];
  /** Paths with current index-to-worktree changes, including untracked files. */
  worktreeChangedPaths?: readonly string[];
  isQueueRecoveryBusy?: boolean;
  onRemove?: (id: string) => void;
  /** Passes the captured suggestion to the owner; this card never edits a message. */
  onUse?: (suggestion: StagedMessageSuggestion) => void;
  /** Lets the queue owner retry a failed launch without transferring state ownership. */
  onRetry?: (selection: QueuedStageSelection) => void;
  /** Lets the queue owner refresh stale captured paths; this card does not stage files. */
  onRefresh?: (selection: QueuedStageSelection) => void;
  onStartSuggestion?: (selection: QueuedStageSelection, mode: StagedMessageMode) => void;
  /** Stage this saved selection into the current index through normal conflict confirmation. */
  onStageNow?: (selection: QueuedStageSelection) => void;
  onFinishUnstage?: (selection: QueuedStageSelection) => void;
  /** Collapse the verbose card back to its compact queue row. */
}

const activeStatuses = new Set(["queued", "dispatching", "running", "awaiting_input", "cancelling"]);
const pause = (ms: number, signal: AbortSignal) => new Promise<void>(resolve => {
  if (signal.aborted) return resolve();
  const timer = window.setTimeout(done, ms);
  function done() { window.clearTimeout(timer); signal.removeEventListener("abort", done); resolve(); }
  signal.addEventListener("abort", done, { once: true });
});

function statusOf(job: StagedMessageJob): DisplayState {
  if (!job.applicable && !activeStatuses.has(job.status)) return "stale";
  if (job.status === "succeeded") return "succeeded";
  if (job.status === "stale") return "stale";
  if (job.status === "cancelled") return "cancelled";
  if (job.status === "failed") return "failed";
  if (job.status === "awaiting_provider") return "awaiting_provider";
  if (activeStatuses.has(job.status)) return job.status as DisplayState;
  return "unavailable";
}

function StateMark({ state }: { state: DisplayState }) {
  const icon = state === "running" ? <LoaderCircle className="h-4 w-4 animate-spin" aria-hidden="true" />
    : state === "succeeded" ? <Check className="h-4 w-4" aria-hidden="true" />
    : state === "staged" ? <Check className="h-4 w-4" aria-hidden="true" />
    : state === "queued" || state === "saved" ? <Clock3 className="h-4 w-4" aria-hidden="true" />
    : <AlertCircle className="h-4 w-4" aria-hidden="true" />;
  const label = ({ staged: "Current commit", unavailable: "Status unavailable", awaiting_unstage: "Unstage to finish", awaiting_input: "Awaiting input", awaiting_provider: "Waiting for provider admission", dispatching: "Dispatching", cancelling: "Cancelling", commit_pending: "Commit outcome pending" } as Partial<Record<DisplayState, string>>)[state] || state.charAt(0).toUpperCase() + state.slice(1);
  const color = state === "succeeded" ? "text-emerald-200" : state === "stale" || state === "failed" || state === "awaiting_provider" || state === "unavailable" || state === "commit_pending" ? "text-amber-200" : "text-cyan-200";
  return <span className={`inline-flex items-center gap-1.5 text-xs font-medium ${color}`} role="status" data-testid="queued-suggestion-state">{icon}{label}</span>;
}

/** Reattaches to one durable worktree suggestion and observes its owner with Wait. */
export function QueuedStageSuggestionStatus({ repositoryId, selection, isStaged, isCurrentCommitHead = false, stagedPaths, worktreeChangedPaths, isQueueRecoveryBusy = false, onRemove, onStageNow, onUse, onRetry, onRefresh, onStartSuggestion, onFinishUnstage }: Props) {
  const queryClient = useQueryClient();
  // Captured selections use a queue request key before a suggestion job exists
  // (for example, while they are awaiting unstage). That key is not a job
  // handle, so looking it up returns a misleading not-found error.
  const handle = selection.jobId ? selection.requestKey || selection.jobId
    : selection.suggestionMode ? selection.requestKey || "" : "";
  const queryKey = ["commit-message", "queued-suggestion-job", repositoryId, handle, selection.snapshotDigest, isStaged] as const;
  const jobQuery = useQuery({
    queryKey,
    enabled: Boolean(handle),
    queryFn: async ({ signal }) => {
      let observed = await getMessageJob(repositoryId, selection.jobId ?? "", selection.requestKey ?? "");
      if (signal.aborted) throw new DOMException("Aborted", "AbortError");
      queryClient.setQueryData(queryKey, observed);
      let unchanged = 0;
      let fingerprint = "";
      while (activeStatuses.has(observed.status)) {
        const began = Date.now();
        observed = await waitMessageJob(repositoryId, selection.jobId ?? "", selection.requestKey ?? "", signal);
        if (signal.aborted) throw new DOMException("Aborted", "AbortError");
        queryClient.setQueryData(queryKey, observed);
        if (!activeStatuses.has(observed.status)) break;
        const nextFingerprint = `${observed.status}\0${observed.phase}`;
        unchanged = nextFingerprint === fingerprint ? unchanged + 1 : 0;
        fingerprint = nextFingerprint;
        await pause(Math.max(0, Math.min(8000, 1000 * 2 ** Math.min(unchanged, 3)) - (Date.now() - began)), signal);
      }
      return observed;
    },
    retry: false,
    staleTime: 0,
    refetchOnMount: true,
    refetchOnWindowFocus: false,
  });
  const job = jobQuery.data as StagedMessageJob | undefined;
  const providerNotReadyFailure = jobMaintenance(selection.suggestionError) || ["provider_admission_maintenance", "provider_unavailable"].includes(job?.errorCode ?? "");
  const readinessQuery = useQuery({
    queryKey: ["commit-message", "provider-readiness"],
    queryFn: ({ signal }) => getMessageProviderReadiness(signal),
    enabled: providerNotReadyFailure,
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchInterval: providerNotReadyFailure ? 5000 : false,
  });
  const readinessPaused = providerNotReadyFailure
    && !(readinessQuery.data?.known && readinessQuery.data.state === "open");
  const error = jobQuery.error instanceof Error ? jobQuery.error.message : jobQuery.error ? "Could not reconnect to this suggestion." : undefined;

  const state: DisplayState = isCurrentCommitHead ? "staged"
    : selection.state === "unknown" ? "unavailable"
    : selection.state === "awaiting_unstage" ? "awaiting_unstage"
    : selection.state === "stale" ? "stale"
    : selection.state === "commit_pending" ? "commit_pending"
    : job ? statusOf(job)
    : error || selection.suggestionError || selection.suggestionState === "failed" ? "failed"
    : selection.suggestionState === "running" ? "running"
    : selection.suggestionState === "succeeded" ? "unavailable"
    : selection.suggestionMode ? "queued" : "saved";
  const suggestion = job?.status === "succeeded" ? job.result : undefined;
  const checkingDraft = Boolean(onUse && jobQuery.isFetching && (selection.suggestionStatus === "succeeded" || suggestion));
  const canUse = Boolean(onUse && isStaged && !jobQuery.isFetching && !error && job?.applicable && suggestion);
  const stagedPathSet = useMemo(() => new Set(stagedPaths ?? []), [stagedPaths]);
  const worktreeChangedPathSet = useMemo(() => new Set(worktreeChangedPaths ?? []), [worktreeChangedPaths]);
  const stagedCount = selection.paths.filter(path => stagedPathSet.has(path)).length;
  const worktreeChangedCount = selection.paths.filter(path => worktreeChangedPathSet.has(path)).length;
  const allSelectedPathsStaged = Boolean(stagedPaths) && selection.paths.length > 0 && stagedCount === selection.paths.length;
  const staleRecovery = stagedPaths ? staleSelectionRecovery(selection, stagedPaths, worktreeChangedPaths ?? []) : null;
  const canRecoverStale = staleRecovery?.kind !== undefined && staleRecovery.kind !== "remove-or-review";
  const [clockNow, setClockNow] = useState(() => Date.now());
  useEffect(() => {
    if (!job || !activeStatuses.has(job.status)) return;
    const timer = window.setInterval(() => setClockNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [job]);
  const elapsedEnd = job && activeStatuses.has(job.status) ? clockNow : job ? Date.parse(job.updatedAt) : undefined;
  const elapsedSeconds = job && elapsedEnd !== undefined ? Math.max(0, Math.floor((elapsedEnd - Date.parse(job.createdAt)) / 1000)) : undefined;
  return <article className="min-w-0 space-y-3 rounded-lg border border-app-border/80 bg-app-surface/60 p-3" data-testid="queued-suggestion-card">
    <header className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2"><Sparkles className="h-4 w-4 text-cyan-300" aria-hidden="true" /><h3 className="truncate text-sm font-semibold text-slate-100">{isCurrentCommitHead ? "Current staged commit" : selection.suggestionMode ? `Queued ${selection.suggestionMode === "deep" ? "deep" : "quick"} suggestion` : "Queued selection"}</h3></div>
      <div className="flex items-center gap-2">
        <StateMark state={state} />
      </div>
    </header>
    <p className="text-xs text-app-muted-foreground">{selection.paths.length} {selection.paths.length === 1 ? "file" : "files"} · queued {new Date(selection.queuedAt).toLocaleString()}</p>
    {isCurrentCommitHead && <p className="text-sm text-slate-300">The current message and suggestion stay in the main composer. Later groups can stage and run suggestions while this exact selection remains the only commit target.</p>}
    <details className="text-xs text-app-muted-foreground">
      <summary className="min-h-8 cursor-pointer py-1">Review {selection.paths.length} {selection.paths.length === 1 ? "file path" : "file paths"}</summary>
      <ul className="mt-1 max-h-36 space-y-1 overflow-y-auto rounded-md border border-app-border/70 bg-app-background/40 p-2 font-mono">{selection.paths.map(path => <li key={path} className="break-all">{path}</li>)}</ul>
    </details>
    {state === "saved" && <div className="flex flex-wrap gap-2">
      {onStageNow && !isStaged && !selection.backgroundStageAuthorized && <button type="button" onClick={() => onStageNow(selection)} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-cyan-700/70 px-3 text-xs text-cyan-100"><Check className="h-3.5 w-3.5" aria-hidden="true" />Stage into current commit</button>}
      {onStartSuggestion && canStartQueuedSuggestion(selection) && <button type="button" onClick={() => onStartSuggestion(selection, StagedMessageMode.DEEP)} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><Search className="h-3.5 w-3.5" aria-hidden="true" />Start deep investigation</button>}
    </div>}
    {state === "awaiting_unstage" && <><p className="text-sm text-amber-100">This saved selection is still staged with the current commit. Unstage it to finish queueing.</p>{onFinishUnstage && <button type="button" onClick={() => onFinishUnstage(selection)} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-amber-700/70 px-3 text-xs text-amber-100"><RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />Finish queueing</button>}</>}
    {state === "commit_pending" && <p className="text-sm text-amber-100">GCT is confirming whether the current commit includes this selection. Resolve the commit outcome above before continuing.</p>}
    {selection.state === "unknown" && <p className="text-sm text-amber-100">This queue entry uses a state this version of Git Control Tower does not recognize. Reconnect or remove the entry before staging or committing it.</p>}
    {selection.backgroundStageAuthorized && selection.state === "queued" && <p className="text-sm text-slate-300">Staging is queued. You can continue working while Git Control Tower prepares this group.</p>}
    {state === "queued" && <p className="text-sm text-slate-300">The selected suggestion job is waiting to start.</p>}
    {state === "dispatching" && <p className="text-sm text-slate-300">The saved job is being sent to Agent Manager.</p>}
    {state === "running" && job?.errorCode === "evidence_unavailable" ? <p className="text-sm text-slate-300">GCT is still reconciling the completed result. The saved owner identity is retained while its evidence is re-read.</p> : state === "running" && <p className="text-sm text-slate-300">The drafting job is active. This card reconnects to its saved owner and waits for an update.</p>}
    {job?.error && activeStatuses.has(job.status) && <div className="space-y-2 rounded-lg border border-amber-800/70 bg-amber-950/30 p-3" role="alert"><p className="text-sm text-amber-100">{job.error}</p><button type="button" onClick={() => { void queryClient.invalidateQueries({ queryKey }); }} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><RotateCw className="h-3.5 w-3.5" aria-hidden="true" />Reconnect to saved job</button></div>}
    {state === "awaiting_input" && <p className="text-sm text-slate-300">The agent is waiting for input before it can continue.</p>}
    {state === "awaiting_provider" && <p className="text-sm text-amber-100">{job?.error || "Workspace Sandbox is temporarily closed for lifecycle maintenance."} The captured selection is preserved. Retry starts a new job only after provider readiness is known open.</p>}
    {checkingDraft && <p role="status" className="text-sm text-[var(--color-muted-foreground)]">Checking the draft against the staged files…</p>}
    {suggestion && job?.applicable && !onUse && !isStaged && <p className="text-sm text-slate-300">Draft saved. It can be used when this group is staged and becomes the current commit.</p>}
    {suggestion && job?.applicable && !onUse && isStaged && !isCurrentCommitHead && <p className="text-sm text-slate-300">Draft saved for a later commit. Review it again when this group becomes the current commit.</p>}
    {state === "stale" && <div className="space-y-2">
      {staleRecovery?.kind === "remove-or-review"
        ? <p className="text-sm text-amber-100">At least one selected path is neither staged nor changed in the worktree. GCT cannot stage the full selection. Remove this stale entry to unblock the current commit; the index will stay unchanged.</p>
        : !stagedPaths
          ? <p className="text-sm text-amber-100">Checking staged files and current edits before offering a safe recovery.</p>
          : allSelectedPathsStaged
        ? worktreeChangedCount > 0
          ? <p className="text-sm text-amber-100">All {selection.paths.length} paths are staged, but {worktreeChangedCount} have newer worktree edits. Stage those latest versions before committing.</p>
          : <p className="text-sm text-amber-100">All {selection.paths.length} selected files are already staged. Keep them in this commit and clear the stale queue entry.</p>
        : stagedCount > 0 && worktreeChangedCount > 0
          ? <p className="text-sm text-amber-100">{stagedCount} of {selection.paths.length} selected files are staged; {worktreeChangedCount} have current worktree edits. Stage the current versions to use this selection in the commit.</p>
          : stagedCount > 0
            ? <p className="text-sm text-amber-100">Only {stagedCount} of {selection.paths.length} paths are staged, and the remaining paths have no current worktree edits. Remove this stale entry or review the files again.</p>
          : worktreeChangedCount > 0 && staleRecovery?.kind === "stage-current"
            ? <p className="text-sm text-amber-100">The saved versions changed. Stage the {worktreeChangedCount} current worktree edits to use them in this commit.</p>
            : <p className="text-sm text-amber-100">This selection cannot be staged in full from the current files. Remove this stale queue entry or review the files again; the index is unchanged.</p>}
      {onStageNow && canRecoverStale && <button type="button" disabled={isQueueRecoveryBusy} onClick={() => onStageNow(selection)} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-cyan-700/70 px-3 text-sm font-medium text-cyan-100 transition-colors hover:bg-cyan-950/40 disabled:cursor-wait disabled:opacity-60">
        {isQueueRecoveryBusy ? <LoaderCircle className="h-4 w-4 animate-spin" aria-hidden="true" /> : <Check className="h-4 w-4" aria-hidden="true" />}
        {isQueueRecoveryBusy ? "Checking file versions…" : staleRecovery?.kind === "keep-staged" ? "Keep staged files and clear queue" : `Stage current versions (${staleRecovery?.kind === "stage-current" ? staleRecovery.paths.length : 0})`}
      </button>}
      {(!staleRecovery || staleRecovery.kind === "remove-or-review") && onRemove && <button type="button" disabled={isQueueRecoveryBusy} onClick={() => onRemove(selection.id)} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-slate-600 px-3 text-sm font-medium text-slate-200 transition-colors hover:bg-app-surface-muted disabled:opacity-60">Remove stale selection</button>}
    </div>}
    {state === "failed" && <p className="text-sm text-amber-100">{job?.error || selection.suggestionError || error || "The drafting job did not finish successfully."}</p>}
    {state === "cancelled" && <p className="text-sm text-slate-300">The drafting job was cancelled. The captured selection remains saved.</p>}
    {job && <p className="text-xs text-app-muted-foreground">Last stage: {job.phase || job.status}{elapsedSeconds !== undefined && Number.isFinite(elapsedSeconds) ? ` · elapsed ${elapsedSeconds}s` : ""}</p>}
    {job?.errorCode && <p className="text-xs text-app-muted-foreground">Failure category: {job.errorCode}</p>}
    {job?.executionStartedKnown ? <p className="text-xs text-app-muted-foreground">{job.executionStarted ? "Agent started" : "Agent did not start"}{job.tokensKnown ? ` · ${job.tokensUsed} tokens used` : ""}</p>
      : job?.tokensKnown ? <p className="text-xs text-app-muted-foreground">Agent start status unknown · {String(job.tokensUsed)} tokens recorded</p>
      : job && ["failed", "cancelled", "stale", "awaiting_provider"].includes(state) ? <p className="text-xs text-app-muted-foreground">Agent start and token usage are unknown.</p> : null}
    {job && ["failed", "cancelled", "stale", "awaiting_provider"].includes(state) && <p className="text-xs text-app-muted-foreground">{job.chargeKnown ? `Marginal charge: ${formatMicroUSD(job.chargeMicroUsd)} USD.` : "Marginal charge is unknown; token counts are not a charge estimate."}</p>}
    {job?.executionId && <a className="text-xs text-cyan-200 underline" href={workflowExecutionLink(job.executionId, window.location.hostname, window.location.protocol)} target="_blank" rel="noreferrer">Open workflow execution</a>}
    {(state === "failed" || state === "awaiting_provider") && readinessPaused && <p className="text-xs text-slate-300">Retry is paused until Workspace Sandbox readiness is known open. The saved selection is preserved.</p>}
    {(state === "awaiting_provider" || state === "failed") && job && job.retryable && onRefresh && <button type="button" disabled={readinessPaused} onClick={() => onRefresh(selection)} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-amber-700/70 px-3 text-xs text-amber-100 disabled:cursor-not-allowed disabled:opacity-50"><RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />Start a new job with the same selection</button>}
    {state === "failed" && job && !job.retryable && onStartSuggestion && <div className="space-y-2"><p className="text-xs text-slate-300">This attempt is marked non-retryable with the saved mode. Choose a different mode or queue a changed selection to start a new job.</p><div className="flex flex-wrap gap-2">{(!selection.suggestionMode || selection.suggestionMode !== "quick") && <button type="button" onClick={() => onStartSuggestion(selection, StagedMessageMode.QUICK)} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><Sparkles className="h-3.5 w-3.5" aria-hidden="true" />Start a new quick draft</button>}{(!selection.suggestionMode || selection.suggestionMode !== "deep") && <button type="button" onClick={() => onStartSuggestion(selection, StagedMessageMode.DEEP)} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><Search className="h-3.5 w-3.5" aria-hidden="true" />Start a new deep investigation</button>}</div></div>}
    {state === "failed" && !job && onRetry && <button type="button" disabled={readinessPaused} onClick={() => onRetry(selection)} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200 disabled:cursor-not-allowed disabled:opacity-50"><RotateCw className="h-3.5 w-3.5" aria-hidden="true" />Retry queued suggestion</button>}
    {state === "unavailable" && <div className="flex flex-wrap items-center justify-between gap-2"><p className="text-sm text-amber-100">The owner returned an unrecognized status. Reconnect to check its saved state.</p><button type="button" onClick={() => { void queryClient.invalidateQueries({ queryKey }); }} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><RotateCw className="h-3.5 w-3.5" aria-hidden="true" />Reconnect</button></div>}
    {error && state !== "failed" && <p className="text-xs text-amber-200">Reconnect issue: {error}</p>}
    {suggestion && <section className="space-y-2 rounded-lg border border-app-border bg-app-background/60 p-3" aria-label="Captured suggestion">
      <h4 className="break-words text-sm font-semibold text-slate-100">{suggestion.title}</h4>
      {suggestion.body && <p className="whitespace-pre-wrap break-words text-sm text-slate-300">{suggestion.body}</p>}
      {job?.applicabilityReason && !job.applicable && <p className="text-xs text-amber-200">{job.applicabilityReason}</p>}
    </section>}
    {canUse && suggestion && <div className="space-y-2"><p className="text-xs text-app-muted-foreground">This draft matches the current staged group.</p><button type="button" onClick={() => onUse?.(suggestion)} className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-cyan-700 bg-cyan-950/40 px-3 text-sm font-medium text-cyan-100 hover:bg-cyan-950/70"><Check className="h-4 w-4" aria-hidden="true" />Use suggestion</button></div>}
    {error && <button type="button" onClick={() => { void queryClient.invalidateQueries({ queryKey }); }} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-slate-600 px-3 text-xs text-cyan-200"><RotateCw className="h-3.5 w-3.5" aria-hidden="true" />Reconnect</button>}
  </article>;
}

function jobMaintenance(message?: string) {
  return Boolean(message?.toLowerCase().includes("workspace sandbox maintenance"));
}

