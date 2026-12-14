import { useState } from "react";
import { ChevronDown, ChevronRight, ListOrdered, LoaderCircle, Play, Trash2 } from "lucide-react";
import { StagedMessageMode, WorktreeSelectionSource } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { QueuedStageSuggestionStatus } from "./QueuedStageSuggestionStatus";
import { canStartQueuedSuggestion, queueGroupLabel, type QueuedStageSelection } from "../features/commit-message/stageQueue";
import type { StagedMessageSuggestion } from "../features/commit-message/api";

interface Props {
  repositoryId: string;
  selections: QueuedStageSelection[];
  stagedPaths?: readonly string[];
  worktreeChangedPaths?: readonly string[];
  recoveryPendingId?: string | null;
  /** Controlled expansion. Falls back to local state when omitted. */
  expandedId?: string | null;
  onExpandedChange?: (id: string | null) => void;
  /** Briefly highlighted after the blocker's Review action targets this group. */
  revealedId?: string | null;
  /** Queue entries whose agent start is in flight. */
  startingIds?: string[];
  onRemove?: (id: string) => void;
  onUse: (suggestion: StagedMessageSuggestion, selection: QueuedStageSelection) => void;
  onRetry?: (selection: QueuedStageSelection) => void;
  onRefresh?: (selection: QueuedStageSelection) => void;
  onStartSuggestion?: (selection: QueuedStageSelection, mode: StagedMessageMode) => void;
  onStartAllSuggestions?: (mode: StagedMessageMode) => void;
  onStageNow?: (selection: QueuedStageSelection) => void;
  onFinishUnstage?: (selection: QueuedStageSelection) => void;
  onResolveCommit?: (id: string, committed: boolean) => void;
  /** Retry the stage head after a failed stage. */
  onRetryStage?: () => void;
}

const stateLabel: Record<QueuedStageSelection["state"], string> = {
  queued: "Queued",
  awaiting_unstage: "Needs unstage",
  staged: "Staged",
  stage_failed: "Stage failed",
  stale: "Files changed",
  commit_pending: "Commit pending",
  unknown: "State unavailable",
};

const draftLabel: Record<string, string> = {
  queued: "Draft queued",
  dispatching: "Starting draft",
  running: "Drafting",
  awaiting_input: "Draft needs input",
  awaiting_provider: "Waiting for provider",
  cancelling: "Stopping draft",
  cancelled: "Draft cancelled",
  interrupted: "Draft interrupted",
  succeeded: "Draft saved",
  stale: "Draft needs review",
  failed: "Draft failed",
};

function stateClass(state: QueuedStageSelection["state"]): string {
  if (state === "staged") return "border-emerald-700/60 bg-emerald-950/30 text-emerald-200";
  if (state === "queued") return "border-cyan-800/60 bg-cyan-950/30 text-cyan-200";
  if (state === "commit_pending") return "border-sky-800/60 bg-sky-950/30 text-sky-200";
  if (state === "unknown") return "border-amber-800/60 bg-amber-950/30 text-amber-200";
  return "border-amber-800/60 bg-amber-950/30 text-amber-200";
}

/**
 * Compact queue. One row per stage group; the verbose job card only mounts when
 * the operator asks for details, so ten groups do not bury Commit and Push.
 * The row itself is the expansion control: an inert row invited repeated
 * clicks because it looked like a control.
 */
export function QueuedGroupList({
  repositoryId,
  selections,
  stagedPaths,
  worktreeChangedPaths,
  recoveryPendingId,
  expandedId,
  onExpandedChange,
  revealedId,
  startingIds = [],
  onRemove,
  onUse,
  onRetry,
  onRefresh,
  onStartSuggestion,
  onStartAllSuggestions,
  onStageNow,
  onFinishUnstage,
  onResolveCommit,
  onRetryStage,
}: Props) {
  // Queue details are opt-in for every state, including the staged commit head.
  // The compact row stays visible while the operator focuses on staging the
  // next group; expanding one row is an explicit review action.
  const [localExpanded, setLocalExpanded] = useState<string | null>(null);
  const expanded = expandedId === undefined ? localExpanded : expandedId;
  const setExpanded = (id: string | null) => {
    setLocalExpanded(id);
    onExpandedChange?.(id);
  };
  if (selections.length === 0) return null;
  const uniqueFiles = new Set(selections.flatMap(selection => selection.paths)).size;
  const isCurrentCommitHead = (selection: QueuedStageSelection, index: number) => index === 0
    && selection.state === "staged"
    && selection.source === WorktreeSelectionSource.HEAD_TO_INDEX;
  const canStart = (selection: QueuedStageSelection, index: number) => canStartQueuedSuggestion(selection) && !isCurrentCommitHead(selection, index);
  const next = selections.find((selection, index) => canStart(selection, index) && !startingIds.includes(selection.id))
    ?? selections.find((selection, index) => canStart(selection, index));
  const hasUnstartedSuggestion = Boolean(next && !startingIds.includes(next.id));
  const startingNext = Boolean(next && startingIds.includes(next.id));

  return <section className="rounded-lg border border-slate-800 bg-app-surface/30" aria-label="Queued commit selections" data-testid="queued-stage-selections">
    <header className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-3 py-2">
      <div className="flex min-w-0 items-center gap-2">
        <ListOrdered className="h-4 w-4 shrink-0 text-cyan-300" aria-hidden="true" />
        <h3 className="text-sm font-semibold text-slate-100">Follow-up queue</h3>
        <span className="text-xs text-app-muted-foreground">{selections.length} group{selections.length === 1 ? "" : "s"} · {uniqueFiles} file{uniqueFiles === 1 ? "" : "s"}</span>
      </div>
      <div className="flex items-center gap-2">
        {next && onStartSuggestion && <button type="button" onClick={() => onStartSuggestion(next, StagedMessageMode.QUICK)} disabled={startingNext} className="inline-flex min-h-11 items-center gap-1.5 rounded-md border border-cyan-700/70 bg-cyan-950/30 px-2.5 text-xs font-medium text-cyan-100 hover:bg-cyan-950/60 disabled:cursor-wait disabled:opacity-60" data-testid="start-next-queued-group">
          {startingNext ? <LoaderCircle className="h-3.5 w-3.5 animate-spin" aria-hidden="true" /> : <Play className="h-3.5 w-3.5" aria-hidden="true" />}
          {startingNext ? "Starting…" : `Start next (${next.paths.length})`}
        </button>}
        {hasUnstartedSuggestion && onStartAllSuggestions && <>
          <button type="button" onClick={() => onStartAllSuggestions(StagedMessageMode.QUICK)} className="inline-flex min-h-11 items-center rounded-md border border-app-border px-2 text-xs text-slate-200 hover:bg-app-surface-muted" data-testid="start-all-quick">Start all Quick</button>
          <button type="button" onClick={() => onStartAllSuggestions(StagedMessageMode.DEEP)} className="inline-flex min-h-11 items-center rounded-md border border-app-border px-2 text-xs text-slate-200 hover:bg-app-surface-muted" data-testid="start-all-deep">Start all Deep</button>
        </>}
      </div>
    </header>
    <ul className="divide-y divide-slate-800/80">
      {selections.map((selection, index) => {
        const open = expanded === selection.id;
        const starting = startingIds.includes(selection.id) || Boolean(selection.suggestionMode && !selection.jobId);
        const revealed = revealedId === selection.id;
        const stageLabel = isCurrentCommitHead(selection, index) ? "Current commit"
          : selection.state === "queued" && selection.backgroundStageAuthorized ? "Staging queued"
          : stateLabel[selection.state];
        const currentHead = isCurrentCommitHead(selection, index);
        const isCommitTarget = index === 0 && selection.state === "staged" && !currentHead;
        const status = selection.suggestionStatus ?? "";
        const draft = (Object.prototype.hasOwnProperty.call(draftLabel, status) ? draftLabel[status] : undefined) ??
          (starting ? "Starting draft" : selection.jobId ? "Draft status unavailable" : undefined);
        const label = queueGroupLabel(selection.paths);
        return <li key={selection.id} className={`min-w-0 transition-colors ${revealed ? "bg-sky-950/40 ring-1 ring-inset ring-sky-500/70" : ""}`} data-testid="queued-group-row" data-revealed={revealed ? "true" : undefined}>
          <div className="flex min-w-0 items-center gap-1 px-3 py-2">
            <button
              type="button"
              onClick={() => setExpanded(open ? null : selection.id)}
              aria-expanded={open}
              data-testid="queued-group-details"
              data-queue-group-trigger=""
              title={open ? "Hide queue details" : status === "succeeded" ? "Review draft" : "Review captured selection"}
              className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded px-1 py-1.5 text-left hover:bg-app-surface-muted/50"
            >
              <span className="min-w-0 flex-1">
                <span className="flex items-baseline gap-2 text-sm font-medium text-[var(--color-foreground)]">
                  <span className="truncate" title={label.firstPath}>{label.name}</span>
                  {label.more && <span className="shrink-0 text-xs font-normal text-[var(--color-muted-foreground)]">{label.more}</span>}
                </span>
                <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-[var(--color-muted-foreground)]">
                  <span className={`rounded border px-1.5 py-0.5 text-[11px] font-medium ${stateClass(selection.state)}`}>{stageLabel}</span>
                  {draft && !currentHead && <span>{status === "succeeded" && isCommitTarget ? "Review draft" : draft}</span>}
                </span>
              </span>
              {open ? <ChevronDown className="ml-auto h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" /> : <ChevronRight className="ml-auto h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" />}
            </button>
            <div className="flex shrink-0 items-center gap-1">
              {canStart(selection, index) && onStartSuggestion && <>
                <button type="button" onClick={() => onStartSuggestion(selection, StagedMessageMode.QUICK)} disabled={starting} className="min-h-11 rounded-md px-2 text-xs text-cyan-200 hover:bg-app-surface-muted disabled:cursor-wait disabled:opacity-50" title="Start a quick draft for this group">Quick</button>
              </>}
              {index === 0 && selection.state === "stage_failed" && onRetryStage && <button type="button" onClick={onRetryStage} className="min-h-11 rounded-md px-2 text-xs text-amber-200 hover:bg-app-surface-muted">Retry stage</button>}
              {onRemove && selection.state !== "commit_pending" && !isCurrentCommitHead(selection, index) && <button type="button" onClick={() => onRemove(selection.id)} className="min-h-11 min-w-11 rounded-md px-1.5 text-slate-500 hover:bg-app-surface-muted hover:text-slate-200" aria-label={`Remove group ${index + 1}`} title={selection.state === "stale" ? "Remove this stale group from the queue" : "Remove this group from the queue"}><Trash2 className="h-3.5 w-3.5" aria-hidden="true" /></button>}
            </div>
          </div>
          {selection.stageError && !open && <p role="alert" className="mx-3 mb-2 break-words text-xs text-amber-200">{selection.stageError}</p>}
          {selection.state === "commit_pending" && onResolveCommit && <div className="mx-3 mb-2 flex flex-wrap items-center gap-3 text-xs"><span className="text-amber-100">Did the commit finish?</span><button type="button" className="text-cyan-200 underline" onClick={() => onResolveCommit(selection.id, true)}>I committed these files</button><button type="button" className="text-slate-300 underline" onClick={() => onResolveCommit(selection.id, false)}>The commit did not happen</button></div>}
          {open && <div className="px-3 pb-3"><QueuedStageSuggestionStatus repositoryId={repositoryId} selection={selection} isStaged={selection.state === "staged"} isCurrentCommitHead={isCurrentCommitHead(selection, index)} stagedPaths={stagedPaths} worktreeChangedPaths={worktreeChangedPaths} isQueueRecoveryBusy={recoveryPendingId === selection.id} onRemove={isCurrentCommitHead(selection, index) ? undefined : onRemove} onUse={isCommitTarget ? suggestion => onUse(suggestion, selection) : undefined} onRetry={onRetry} onRefresh={onRefresh} onStartSuggestion={currentHead || startingIds.includes(selection.id) ? undefined : onStartSuggestion} onStageNow={isCurrentCommitHead(selection, index) ? undefined : onStageNow} onFinishUnstage={onFinishUnstage} /></div>}
        </li>;
      })}
    </ul>
  </section>;
}
