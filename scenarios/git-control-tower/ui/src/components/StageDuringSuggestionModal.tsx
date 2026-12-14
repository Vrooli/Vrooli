import { Sparkles } from "lucide-react";
import { useState } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar, type OverlayActionList } from "@vrooli/react-component-library/OverlayActionBar/1";
import type { StagedSuggestionHold } from "../features/commit-message/messageSession";
import type { QueuedStageSelection } from "../features/commit-message/stageQueue";

interface StageDuringSuggestionModalProps {
  hold: StagedSuggestionHold | null;
  paths: string[];
  queuedConflicts?: Pick<QueuedStageSelection, "id" | "paths">[];
  onConfirm: () => void;
  isQueueRecovery?: boolean;
  onQueue?: () => void;
  onQueueAndStartQuick?: () => Promise<void>;
  queuedSelections?: number;
  onCancel: () => void;
}

/** Staging changes the exact selection a commit suggestion describes. */
export function StageDuringSuggestionModal({ hold, paths, queuedConflicts = [], onConfirm, isQueueRecovery = false, onQueue, onQueueAndStartQuick, queuedSelections = 0, onCancel }: StageDuringSuggestionModalProps) {
  const [quickStartPending, setQuickStartPending] = useState(false);
  const uniquePaths = [...new Set(paths)];
  if ((!hold && queuedConflicts.length === 0) || uniquePaths.length === 0) return null;

  const drafting = hold?.state === "drafting";
  const waiting = hold?.state === "waiting";
  const unknown = hold?.state === "unknown";
  const noun = uniquePaths.length === 1 ? "file" : "files";
  const requestedPaths = new Set(uniquePaths);
  const queuedPathOverlap = queuedConflicts.some(selection => selection.paths.some(path => requestedPaths.has(path)));
  const queueAndStartQuick = async () => {
    if (!onQueueAndStartQuick || quickStartPending) return;
    setQuickStartPending(true);
    try { await onQueueAndStartQuick(); }
    finally { setQuickStartPending(false); }
  };
  const described = hold?.paths.length ? `${hold.paths.length} staged ${hold.paths.length === 1 ? "file" : "files"}` : "the current staged selection";
  const title = isQueueRecovery ? "Review current file versions" : hold && drafting && onQueue ? "Queue these files while the suggestion runs?" : hold ? drafting ? "A commit suggestion is being drafted" : waiting ? "A commit suggestion is waiting" : unknown ? "A commit suggestion status is unknown" : "A commit suggestion is ready" : "Queued suggestions use these files";
  const stageGuidance = isQueueRecovery
    ? `${hold ? `The current suggestion describes ${described}. ` : ""}Applying these worktree edits updates the staged file contents${hold ? " and may make that suggestion outdated" : ""}. GCT clears the saved queue entry after the full selection is staged.`
    : hold
      ? onQueue
        ? "These files will be saved as a separate group. The current suggestion keeps its exact staged files."
        : "Staging these files changes the file set described by the current suggestion. Review the paths before continuing."
      : "Staging these files now would change or consume an existing queued selection.";
  const quick = onQueueAndStartQuick ? {
    id: "quick",
    label: quickStartPending ? "Queueing + starting…" : "Queue + start Quick",
    onSelect: () => void queueAndStartQuick(),
    disabled: queuedPathOverlap || quickStartPending,
    primary: true as const,
    testId: "stage-during-suggestion-queue-and-start-quick",
  } : undefined;
  const queue = onQueue ? {
    id: "queue",
    label: "Queue next group",
    onSelect: onQueue,
    disabled: queuedPathOverlap,
    testId: "stage-during-suggestion-queue",
  } : undefined;
  const stage = {
    id: "stage",
    label: queuedConflicts.length ? `Stage + remove ${queuedConflicts.length}` : isQueueRecovery ? `Stage ${uniquePaths.length} current versions` : `Stage ${uniquePaths.length}`,
    onSelect: onConfirm,
    testId: "stage-during-suggestion-confirm",
  };
  const cancel = { id: "cancel", label: "Cancel", onSelect: onCancel };
  // Preserve the active suggestion by default. Each route has one primary
  // action, followed by the remaining choices in overflow order.
  const actions: OverlayActionList = quick
    ? queue ? [quick, queue, stage, cancel] : [quick, stage, cancel]
    : queue && hold
      ? [{ ...queue, primary: true }, stage, cancel]
      : queue
        ? [{ ...stage, primary: true }, queue, cancel]
        : [{ ...stage, primary: true }, cancel];
  const content = (
    <>
      <div className="flex items-center gap-3 text-amber-300 mb-4">
        <Sparkles className="h-5 w-5 flex-shrink-0" />
        <span className="font-semibold">Stage {uniquePaths.length} {noun}?</span>
      </div>
      <p className="text-sm text-app-muted-foreground mb-4">
        {isQueueRecovery ? stageGuidance : hold && !onQueue ? <>{drafting ? "The drafting agent is" : "The suggestion is"} describing {described}. {stageGuidance}</> : stageGuidance} {queuedSelections ? `Queue already has ${queuedSelections} group${queuedSelections === 1 ? "" : "s"}.` : ""}
      </p>
      {queuedConflicts.length > 0 && <div className="mb-4 rounded-lg border border-amber-800/70 bg-amber-950/30 p-3 text-xs text-amber-100">
        <p className="font-semibold">Staging now removes {queuedConflicts.length} overlapping queued {queuedConflicts.length === 1 ? "selection" : "selections"}.</p>
        <ul className="mt-2 space-y-1">{queuedConflicts.map((selection, index) => <li key={selection.id} className="break-all">{index + 1}. Existing selection: {selection.paths.join(", ")}</li>)}</ul>
      </div>}
      <details className="text-xs text-slate-300">
        <summary className="min-h-9 cursor-pointer py-2">Review {uniquePaths.length} file paths</summary>
        <ul className="max-h-40 overflow-y-auto space-y-1 rounded-lg border border-app-border/70 bg-app-background/40 p-3" aria-label="Files to stage">
          {uniquePaths.map(file => <li key={file} className="break-all font-mono">{file}</li>)}
        </ul>
      </details>
      {onQueue && queuedPathOverlap && <p role="status" className="text-xs text-amber-200">Some files are already in the queued selections above. Remove or resolve that overlap before queueing these files.</p>}
    </>
  );

  return (
    <ResponsiveDialog
      open
      onClose={onCancel}
      title={title}
      ariaLabel={title}
      closeLabel="Close"
      size="md"
      contentClassName="space-y-4 px-4 py-4"
      footer={<OverlayActionBar actions={actions} />}
    >
      {content}
    </ResponsiveDialog>
  );
}
