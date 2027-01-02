import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { WorktreeSuggestionQueueConflict_Kind, WorktreeSuggestionQueueConflictSchema } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { QueuedWorktreeSelectionState, StagedMessageMode, WorktreeSelectionSource, WorktreeSuggestionQueueState } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { cancelMessageJob, confirmWorktreeSelectionAdmission, extendQueuedSelection, finalizeQueuedSelection as finalizeQueuedSelectionApi, getMessageJob, listWorktreeSuggestionQueue, queueWorktreeSelection as queueWorktreeSelectionApi, removeWorktreeSuggestionQueueEntry, retireWorktreeSuggestionQueueHead, startQueuedSelection as startQueuedSelectionApi, updateWorktreeSuggestionQueueEntry } from "./api";
import { stagedSuggestionHold, type StagedSuggestionHold } from "./messageSession";
import { canStartQueuedSuggestion, isStageSelectionComplete, nextQueueStageSelection, queueGroupLabel, reconcileStageQueueWithIndex, shouldAutoClearStaleSelection, stagedPathsNotOwnedByQueue, staleSelectionRecovery, SuccessfulCommitQueueGate, tryWithStageQueueDispatchLock, withStageQueueDispatchLock, toQueuedStageSelection, type QueuedCommitTarget, type QueuedStageSelection } from "./stageQueue";
import type { RepoStatus, StageResponse } from "../../lib/api";
import { useRepoStatus } from "../../lib/hooks";
import { queueAdmissionFailure } from "../../lib/experience";
import type { StageBatcher } from "../../lib/stage-batcher";
import { checkStageConfirmation, isSameQueuedSelection, removeQueueSelectionIfUnchanged } from "./stageConfirmation";

function isQueueSnapshotChangedConflict(error: unknown) {
  return queueConflictKind(error) === WorktreeSuggestionQueueConflict_Kind.QUEUE_SNAPSHOT_CHANGED;
}

function isSuggestionStartClaimConflict(error: unknown) {
  return queueConflictKind(error) === WorktreeSuggestionQueueConflict_Kind.SUGGESTION_START_IN_PROGRESS;
}

function isSavedSelectionMismatch(error: unknown) {
  return queueConflictKind(error) === WorktreeSuggestionQueueConflict_Kind.SAVED_SELECTION_MISMATCH;
}

function queueConflictKind(error: unknown) {
  if (!(error instanceof ConnectError) || error.code !== Code.Aborted) return undefined;
  return error.findDetails(WorktreeSuggestionQueueConflictSchema)[0]?.kind;
}

async function quickAdmissionStorageKey(selectionKey: string): Promise<string | undefined> {
  try {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(selectionKey));
    return "gct.quick-admission." + Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
  } catch {
    return undefined;
  }
}

function readQuickAdmission(key: string | undefined): string | undefined {
  if (!key) return undefined;
  try {
    const value = sessionStorage.getItem(key);
    return value && /^[0-9a-f-]{36}$/i.test(value) ? value : undefined;
  } catch {
    return undefined;
  }
}

function saveQuickAdmission(key: string | undefined, selectionId: string | undefined) {
  if (!key) return;
  try {
    if (selectionId) sessionStorage.setItem(key, selectionId);
    else sessionStorage.removeItem(key);
  } catch {
    // Reload recovery is best effort when session storage is unavailable.
  }
}

export interface QueueNotice { tone: "success" | "warning" | "error"; title: string; message: string }
export type PendingSuggestionStage = { repoId: string; hold: StagedSuggestionHold | null; paths: string[]; queuedConflicts: QueuedStageSelection[]; activeHeadSelectionId?: string; retireSelection?: QueuedStageSelection; allowQueueInstead?: boolean; onSuccess: (data: StageResponse) => void; afterStage?: (data: StageResponse) => void | Promise<void> } | null;
type WorkAheadHead = { selectionId: string; paths: string[]; excludeQueueOwnedPaths?: true };

export function useWorktreeSuggestionQueue({ repoId, notify, stageBatcher, stagePaths: stagePathsWriter, pendingSuggestionStage, setPendingSuggestionStage, statusQuery, refreshRepoStatus }: {
  repoId?: string;
  notify: (notice: QueueNotice) => void;
  stageBatcher: StageBatcher<StageResponse>;
  /** Direct stage writer for queue-lock owners; production callers use the mutation directly. */
  stagePaths?: (paths: string[], targetRepo: string) => Promise<StageResponse>;
  pendingSuggestionStage: PendingSuggestionStage;
  setPendingSuggestionStage: (next: PendingSuggestionStage) => void;
  statusQuery: ReturnType<typeof useRepoStatus>;
  refreshRepoStatus: (targetRepo: string) => Promise<{ data?: Pick<RepoStatus, "files"> }>;
}) {
  const queryClient = useQueryClient();
  const stageQueueRepo = repoId ?? "";
  const stagePaths = useCallback((paths: string[], targetRepo: string) => stagePathsWriter
    ? stagePathsWriter(paths, targetRepo)
    : new Promise<StageResponse>((resolve, reject) => stageBatcher.enqueue(paths, { onSuccess: resolve, onError: reject })),
  [stageBatcher, stagePathsWriter]);
  const stageQueueKey = useMemo(() => ["worktree-suggestion-queue", stageQueueRepo] as const, [stageQueueRepo]);
  const publishStageQueue = useCallback((targetRepo: string, incoming: Awaited<ReturnType<typeof listWorktreeSuggestionQueue>>) => {
    const key = ["worktree-suggestion-queue", targetRepo] as const;
    const current = queryClient.getQueryData<typeof incoming>(key);
    if (current && current.revision > incoming.revision) return current;
    if (current) {
      // Draft progress can advance independently of the queue revision.
      const latest = new Map(current.entries.map(entry => [entry.id, entry]));
      const entries = incoming.entries.map(entry => {
        const saved = latest.get(entry.id);
        if (!saved || saved.jobId !== entry.jobId) return entry;
        if (current.revision === incoming.revision && saved.suggestionObservedUnixNanos >= entry.suggestionObservedUnixNanos) return saved;
        if (saved.suggestionObservedUnixNanos <= entry.suggestionObservedUnixNanos) return entry;
        return { ...entry, suggestionStatus: saved.suggestionStatus, suggestionObservedUnixNanos: saved.suggestionObservedUnixNanos };
      });
      if (current.revision === incoming.revision && entries.length === current.entries.length &&
          entries.every((entry, index) => entry === current.entries[index])) return current;
      incoming = { ...incoming, entries };
    }
    queryClient.setQueryData(key, incoming);
    return incoming;
  }, [queryClient]);
  const stageQueueQuery = useQuery({
    queryKey: stageQueueKey,
    queryFn: async () => publishStageQueue(stageQueueRepo, await listWorktreeSuggestionQueue(stageQueueRepo)),
    enabled: Boolean(stageQueueRepo),
    refetchInterval: query => query.state.data?.entries.some(entry =>
      entry.backgroundStageAuthorized && entry.state === WorktreeSuggestionQueueState.QUEUED,
    ) ? 2_000 : query.state.data?.entries.some(entry =>
      ["queued", "dispatching", "running", "awaiting_input", "cancelling"].includes(entry.suggestionStatus) ||
      (entry.mode !== StagedMessageMode.UNSPECIFIED && !entry.jobId) ||
      entry.state === WorktreeSuggestionQueueState.AWAITING_UNSTAGE ||
      entry.state === WorktreeSuggestionQueueState.COMMIT_PENDING,
    ) ? 5_000 : 30_000,
  });
  const suggestionStageQueue = useMemo(() => stageQueueQuery.data?.entries.map(toQueuedStageSelection) ?? [], [stageQueueQuery.data?.entries]);
  const stageDispatchEntryId = stageQueueQuery.data?.stageDispatchEntryId ?? "";
  const successfulCommitsAwaitingQueue = useRef(new SuccessfulCommitQueueGate());
  const [queueRecoveryPendingId, setQueueRecoveryPendingId] = useState<string | null>(null);
  // Starts are server-side and can take seconds while Agent Manager admits the
  // run. Without a local pending state the operator clicks again because
  // nothing on screen changed.
  const [startingSuggestionIds, setStartingSuggestionIds] = useState<string[]>([]);
  const pendingCommitQueueSelectionId = useRef<QueuedCommitTarget | null>(null);
  const dispatchQueuedStageForRepo = useRef<((targetRepo: string) => void) | null>(null);
  const unconfirmedQuickSelections = useRef(new Map<string, string>());
  const unresolvedQueueConflicts = useRef(new Map<string, Set<string>>());
  const startingSuggestionIdsRef = useRef(new Set<string>());
  /** Queue entry the operator chose to keep adding to without re-confirming. */
  const autoQueueGroup = useRef<string | null>(null);
  const activeStageQueueRepo = useRef(stageQueueRepo);
  activeStageQueueRepo.current = stageQueueRepo;
  const refreshStageQueue = useCallback(async (targetRepo: string) => {
    const queue = await listWorktreeSuggestionQueue(targetRepo);
    if (activeStageQueueRepo.current === targetRepo) return publishStageQueue(targetRepo, queue);
    return queue;
  }, [publishStageQueue]);
  const mutateQueueForRepo = useCallback(async (targetRepo: string, update: (current: QueuedStageSelection[]) => QueuedStageSelection[]) => {
    let queue = await listWorktreeSuggestionQueue(targetRepo);
    for (let attempt = 0; attempt < 4; attempt++) {
      const proposed = update(queue.entries.map(toQueuedStageSelection));
      const proposedById = new Map(proposed.map(entry => [entry.id, entry]));
      try {
        let changed = false;
        for (const entry of queue.entries) {
          const next = proposedById.get(entry.id);
          if (!next) {
            const response = await removeWorktreeSuggestionQueueEntry({ repositoryId: targetRepo, entryId: entry.id, expectedRevision: queue.revision });
            if (response.queue) queue = response.queue;
            changed = true;
            continue;
          }
          const current = toQueuedStageSelection(entry);
          if (next.state === current.state && next.stageError === current.stageError) continue;
          const state = next.state === "staged" ? WorktreeSuggestionQueueState.STAGED
            : next.state === "queued" ? WorktreeSuggestionQueueState.QUEUED
              : next.state === "stale" ? WorktreeSuggestionQueueState.STALE
                : next.state === "commit_pending" ? WorktreeSuggestionQueueState.COMMIT_PENDING : WorktreeSuggestionQueueState.FAILED;
          const response = await updateWorktreeSuggestionQueueEntry({
            repositoryId: targetRepo, entryId: entry.id, expectedHeadEntryId: queue.entries[0]?.id,
            expectedRevision: queue.revision, state,
            failureReason: next.state === "stale" ? next.stageError ?? "The queued files changed after capture." : next.stageError ?? "",
          });
          if (response.queue) queue = response.queue;
          changed = true;
        }
        if (changed) queue = await listWorktreeSuggestionQueue(targetRepo);
        if (activeStageQueueRepo.current === targetRepo) queue = publishStageQueue(targetRepo, queue);
        return { persisted: true, queue: queue.entries.map(toQueuedStageSelection), previous: [] as QueuedStageSelection[] };
      } catch (error) {
        // Queue writers in another tab may append while a stage dispatch holds
        // the index lock. Rebase only a known compare-and-swap conflict so the
        // successful stage can still be recorded and the dispatcher can drain
        // the newly appended tail. Transport ambiguity is never replayed.
        if (!isQueueSnapshotChangedConflict(error) || attempt === 3) {
          queue = await listWorktreeSuggestionQueue(targetRepo).catch(() => queue);
          if (activeStageQueueRepo.current === targetRepo) queue = publishStageQueue(targetRepo, queue);
          return { persisted: false, queue: queue.entries.map(toQueuedStageSelection), previous: queue.entries.map(toQueuedStageSelection), error: error instanceof Error ? error.message : String(error) };
        }
        await new Promise(resolve => setTimeout(resolve, 30 * (attempt + 1)));
        queue = await listWorktreeSuggestionQueue(targetRepo);
      }
    }
    return { persisted: false, queue: queue.entries.map(toQueuedStageSelection), previous: queue.entries.map(toQueuedStageSelection), error: "Queue changed repeatedly while saving the selection state." };
  }, [publishStageQueue]);
  const completeQueuedStageSelectionFor = useCallback(async (id: string, targetRepo: string, expected?: QueuedStageSelection) => {
    const initial = await listWorktreeSuggestionQueue(targetRepo);
    const selection = initial.entries.map(toQueuedStageSelection).find(item => item.id === id);
    if (!selection) return true;
    if (expected && !isSameQueuedSelection(selection, expected)) return false;
    if (selection.requestKey && (selection.jobId || selection.suggestionMode)) {
      try { await cancelMessageJob(targetRepo, selection.jobId ?? "", selection.requestKey); }
      catch (error) { notify({ tone: "warning", title: "Queue entry removed; suggestion may continue", message: error instanceof Error ? error.message : "The suggestion owner did not confirm cancellation." }); }
    }
    let lastQueue: Awaited<ReturnType<typeof listWorktreeSuggestionQueue>> | undefined;
    const removed = await removeQueueSelectionIfUnchanged(expected ?? selection, async () => {
      lastQueue = await listWorktreeSuggestionQueue(targetRepo);
      return { revision: lastQueue.revision, entries: lastQueue.entries.map(toQueuedStageSelection) };
    }, async revision => {
      const response = await removeWorktreeSuggestionQueueEntry({ repositoryId: targetRepo, entryId: id, expectedRevision: revision });
      lastQueue = response.queue ?? lastQueue;
      if (response.queue && activeStageQueueRepo.current === targetRepo) publishStageQueue(targetRepo, response.queue);
    });
    if (removed) {
      if (autoQueueGroup.current === id) autoQueueGroup.current = null
      const blocked = unresolvedQueueConflicts.current.get(targetRepo);
      blocked?.delete(id);
      if (blocked?.size === 0) {
        unresolvedQueueConflicts.current.delete(targetRepo);
        if (successfulCommitsAwaitingQueue.current.canDispatch(targetRepo, Boolean(lastQueue?.entries.length))) dispatchQueuedStageForRepo.current?.(targetRepo);
      }
      return true;
    }
    notify({ tone: "warning", title: "Queued selection changed", message: "The queue entry changed before removal. It remains saved for review." });
    return false;
  }, [notify, publishStageQueue]);
  const completeQueuedStageSelection = useCallback((id: string) => {
    void completeQueuedStageSelectionFor(id, stageQueueRepo).then(persisted => {
      if (!persisted) notify({ tone: "warning", title: "Queue change was not saved", message: "The server could not confirm the queue change. The saved queue remains visible." });
    }).catch(error => notify({ tone: "error", title: "Could not update queued selection", message: error instanceof Error ? error.message : String(error) }));
  }, [completeQueuedStageSelectionFor, notify, stageQueueRepo]);
  // A stale saved selection whose files are all staged with no newer edits has
  // exactly one honest outcome: keep the staged files and clear the entry. Doing
  // it automatically avoids a commit blocker whose only action is that same
  // choice. Selections with a suggestion job are left alone because removing
  // them would cancel agent work the operator can still inspect.
  const autoClearedStaleSelections = useRef(new Set<string>());
  useEffect(() => {
    const status = statusQuery.data;
    const staged = status?.files.staged;
    if (!status || !staged) return;
    const changed = [...(status.files.unstaged ?? []), ...(status.files.untracked ?? [])];
    for (const selection of suggestionStageQueue) {
      if (autoClearedStaleSelections.current.has(selection.id)) continue;
      if (!shouldAutoClearStaleSelection(selection, staged, changed)) continue;
      autoClearedStaleSelections.current.add(selection.id);
      void completeQueuedStageSelectionFor(selection.id, stageQueueRepo, selection)
        .then(removed => {
          if (!removed) {
            // The entry changed underneath us. Leave it in the set so a poll
            // cannot retry the same notification every 30 seconds; the blocker
            // and the stale row remain the explicit path.
            return;
          }
          notify({
            tone: "success",
            title: "Stale queue group cleared",
            message: `${selection.paths.length} file${selection.paths.length === 1 ? " is" : "s are"} already staged, so ${selection.paths.length === 1 ? "it stays" : "they stay"} in this commit. Re-queue ${selection.paths.length === 1 ? "it" : "them"} if you want a separate follow-up.`,
          });
        })
        .catch(error => {
          autoClearedStaleSelections.current.delete(selection.id);
          notify({ tone: "warning", title: "Could not clear stale queue group", message: error instanceof Error ? error.message : String(error) });
        });
    }
  }, [completeQueuedStageSelectionFor, notify, stageQueueRepo, statusQuery.data, suggestionStageQueue]);
  const retireConfirmedQueuedSuggestions = useCallback(async (response: StageResponse, targetRepo: string, confirmed: QueuedStageSelection[]) => {
    if (!response.success || confirmed.length === 0) return;
    const stagedPaths = response.staged;
    if (stagedPaths.length === 0) return;
    const staged = new Set(stagedPaths);
    const removed: string[] = [];
    const unresolved: string[] = [];
    const queue = await listWorktreeSuggestionQueue(targetRepo);
    for (const selection of confirmed) {
      if (!selection.paths.every(path => staged.has(path))) continue;
      const current = queue.entries.map(toQueuedStageSelection).find(item => item.id === selection.id);
      // A replaced entry can reuse its queue id. Its changed digest or paths
      // make it a new user decision, so leave it for another confirmation.
      if (!current || !isSameQueuedSelection(current, selection)) continue;
      (await completeQueuedStageSelectionFor(selection.id, targetRepo, selection) ? removed : unresolved).push(selection.id);
    }
    const laterConflicts = (await listWorktreeSuggestionQueue(targetRepo)).entries.map(toQueuedStageSelection)
      .filter(selection => !removed.includes(selection.id) && selection.paths.some(path => staged.has(path)));
    if (laterConflicts.length) {
      const blocked = unresolvedQueueConflicts.current.get(targetRepo) ?? new Set<string>();
      laterConflicts.forEach(selection => { blocked.add(selection.id); unresolved.push(selection.id); });
      unresolvedQueueConflicts.current.set(targetRepo, blocked);
    }
    if (removed.length) notify({ tone: "warning", title: "Overlapping queued suggestions removed", message: `${removed.length} queued selection${removed.length === 1 ? " was" : "s were"} removed because staged files are now part of the current commit.` });
    if (unresolved.length) {
      const blocked = unresolvedQueueConflicts.current.get(targetRepo) ?? new Set<string>();
      unresolved.forEach(id => blocked.add(id));
      unresolvedQueueConflicts.current.set(targetRepo, blocked);
      notify({ tone: "error", title: "Resolve overlapping queued selections", message: `${unresolved.length} selection${unresolved.length === 1 ? " still overlaps" : "s still overlap"} the staged files. The follow-up queue is paused until ${unresolved.length === 1 ? "it is removed" : "they are removed"}.` });
    }
  }, [completeQueuedStageSelectionFor, notify]);
  const startQueuedSuggestion = useCallback(async (selection: QueuedStageSelection, mode: StagedMessageMode, targetRepo = stageQueueRepo, requestKey = `${selection.selectionId}:${mode}`) => {
    if (!selection.selectionId || startingSuggestionIdsRef.current.has(selection.id)) return;
    startingSuggestionIdsRef.current.add(selection.id);
    setStartingSuggestionIds(current => current.includes(selection.id) ? current : [...current, selection.id]);
    try {
      // Re-admit from the immutable queue selection. A job id can outlive the
      // job row (or become unreachable); retrying by that id cannot recover it.
      await startQueuedSelectionApi({ repositoryId: targetRepo, selectionId: selection.selectionId, snapshotDigest: selection.snapshotDigest ?? "", requestKey, mode });
      if (autoQueueGroup.current === selection.id) autoQueueGroup.current = null;
      await refreshStageQueue(targetRepo);
      // Queue-time dispatch should already have started the tail. Retry here
      // after reconnects or a queue race leaves a saved tail waiting.
      dispatchQueuedStageForRepo.current?.(targetRepo);
      notify({ tone: "success", title: "Queued agent started", message: `${mode === StagedMessageMode.DEEP ? "Deep investigation" : "Quick draft"} started for ${selection.paths.length} file${selection.paths.length === 1 ? "" : "s"}. Other queued groups stay independent.` });
    } catch (error) {
      const message = error instanceof Error ? error.message : "The suggestion request could not be confirmed. Reconnect to check its saved state.";
      try {
        const latest = await refreshStageQueue(targetRepo);
        const current = latest.entries.map(toQueuedStageSelection).find(entry => entry.selectionId === selection.selectionId);
        if ((current?.state === "stale" || current?.state === "stage_failed") && current.stageError) {
          notify({ tone: "warning", title: "Saved selection needs review", message: current.stageError });
          return;
        }
      } catch {
        // Keep the admission error visible; the queue query can recover later.
      }
      notify({ tone: "error", title: "Could not start queued suggestion", message });
    } finally {
      startingSuggestionIdsRef.current.delete(selection.id);
      setStartingSuggestionIds(current => current.filter(id => id !== selection.id));
    }
  }, [notify, refreshStageQueue, stageQueueRepo]);
  const startAllQueuedSuggestions = useCallback((mode: StagedMessageMode) => {
    const eligible = suggestionStageQueue.filter((selection, index) =>
      canStartQueuedSuggestion(selection)
      && !startingSuggestionIds.includes(selection.id)
      && !startingSuggestionIdsRef.current.has(selection.id)
      && !(index === 0
        && selection.source === WorktreeSelectionSource.HEAD_TO_INDEX
        && (selection.state === "staged" || selection.state === "commit_pending")),
    );
    // Each immutable selection is admitted independently. Launch all requests
    // without awaiting one provider response before submitting the next.
    for (const selection of eligible) void startQueuedSuggestion(selection, mode);
    if (eligible.length > 1) {
      notify({ tone: "success", title: "Queued suggestions starting", message: `Starting ${eligible.length} independent ${mode === StagedMessageMode.DEEP ? "deep" : "quick"} suggestions in parallel.` });
    }
  }, [notify, startQueuedSuggestion, startingSuggestionIds, suggestionStageQueue]);
  const retryQueuedSuggestion = useCallback((selection: QueuedStageSelection) => {
    const mode = selection.suggestionMode === "deep" ? StagedMessageMode.DEEP : StagedMessageMode.QUICK;
    void startQueuedSuggestion(selection, mode, stageQueueRepo, `${selection.selectionId}:retry:${crypto.randomUUID()}`);
  }, [stageQueueRepo, startQueuedSuggestion]);
  const refreshQueuedSuggestion = useCallback(async (selection: QueuedStageSelection) => {
    try {
      if (!selection.selectionId || !selection.suggestionMode) throw new Error("Choose a quick or deep suggestion before refreshing this selection.");
      await startQueuedSelectionApi({ repositoryId: stageQueueRepo, selectionId: selection.selectionId, snapshotDigest: selection.snapshotDigest ?? "", requestKey: `${selection.selectionId}:retry:${crypto.randomUUID()}`, mode: selection.suggestionMode === "deep" ? StagedMessageMode.DEEP : StagedMessageMode.QUICK });
      await refreshStageQueue(stageQueueRepo);
      if (successfulCommitsAwaitingQueue.current.canDispatch(stageQueueRepo, true)) dispatchQueuedStageForRepo.current?.(stageQueueRepo);
    } catch (error) {
      notify({ tone: "error", title: "Could not refresh queued suggestion", message: error instanceof Error ? error.message : "The queued snapshot could not be replaced. The existing entry remains saved." });
    }
  }, [notify, refreshStageQueue, stageQueueRepo]);
  const queueSelection = useCallback(async (
    paths: string[],
    source: WorktreeSelectionSource,
    activeCommitHead?: WorkAheadHead,
    stageLockBusy: "append" | "confirm" = "append",
    startSuggestionMode?: StagedMessageMode,
    operatorActionAt?: number,
  ) => {
    const targetRepo = stageQueueRepo;
    try {
      const authorizeBackgroundStage = startSuggestionMode === StagedMessageMode.QUICK && source === WorktreeSelectionSource.INDEX_TO_WORKTREE;
      const enqueueSelection = async (appendOnly: boolean) => {
        // An independently stage-authorized group always appends. The owner
        // checks overlap atomically, so only head preservation needs a read.
        const needsQueueRead = !authorizeBackgroundStage || Boolean(activeCommitHead?.paths.length);
        let entries = needsQueueRead
          ? (await listWorktreeSuggestionQueue(targetRepo)).entries.map(toQueuedStageSelection)
          : [];
        const uniquePaths = [...new Set(paths)];
        if (activeCommitHead && activeCommitHead.paths.length > 0) {
          const currentHead = entries[0];
          const hasStagedHead = currentHead?.state === "staged" || currentHead?.state === "commit_pending";
          const activePaths = activeCommitHead.excludeQueueOwnedPaths
            ? hasStagedHead ? [] : stagedPathsNotOwnedByQueue(entries, activeCommitHead.paths)
            : [...activeCommitHead.paths].sort();
          const currentPaths = currentHead ? [...currentHead.paths].sort() : [];
          const alreadyAnchored = Boolean(currentHead
            && currentHead.source === WorktreeSelectionSource.HEAD_TO_INDEX
            && hasStagedHead
            && activePaths.length === currentPaths.length
            && activePaths.every((path, index) => path === currentPaths[index]));
          if (activePaths.length > 0 && !alreadyAnchored) {
            await queueWorktreeSelectionApi({
              repositoryId: targetRepo,
              selectionId: activeCommitHead.selectionId,
              source: WorktreeSelectionSource.HEAD_TO_INDEX,
              paths: activePaths,
              preserveStagedCommitHead: true,
            });
            const before = await listWorktreeSuggestionQueue(targetRepo);
            entries = before.entries.map(toQueuedStageSelection);
            if (activeStageQueueRepo.current === targetRepo) publishStageQueue(targetRepo, before);
          }
        }
        // Queue edits share the stage lock. A group is extendable only before
        // its stage operation acquires the same lock and freezes its manifest.
        const open = appendOnly || authorizeBackgroundStage ? undefined : [...entries].reverse().find(entry =>
          entry.state === "queued"
          && !entry.backgroundStageAuthorized
          && !entry.jobId
          && (!entry.suggestionMode || startSuggestionMode === StagedMessageMode.QUICK)
          && !startingSuggestionIdsRef.current.has(entry.id)
          && entry.source === source
          && Boolean(entry.selectionId && entry.snapshotDigest));
        const otherOwned = new Set(entries.filter(entry => entry.id !== open?.id).flatMap(entry => entry.paths));
        const blocked = uniquePaths.filter(path => otherOwned.has(path));
        if (blocked.length > 0) {
          notify({ tone: "warning", title: "Files belong to another queued group", message: `${blocked.length} file${blocked.length === 1 ? " is" : "s are"} already in a different queued selection. Start or remove that group before adding ${blocked.length === 1 ? "it" : "them"}.` });
          return { value: "already-queued" as const, dispatch: false };
        }
        const headBefore = entries[0];
        const headCanDispatchTail = headBefore?.state === "commit_pending" || headBefore?.state === "staged";
        if (open?.selectionId && open.snapshotDigest) {
          const additions = uniquePaths.filter(path => !open.paths.includes(path));
          let extended: Awaited<ReturnType<typeof extendQueuedSelection>>;
          try {
            extended = await extendQueuedSelection({
              repositoryId: targetRepo,
              selectionId: open.selectionId,
              expectedSnapshotDigest: open.snapshotDigest,
              paths: additions,
              operatorActionAt,
              startSuggestionMode,
            });
          } catch (error) {
            // Another tab may have started this exact selection while its
            // context lookup was still running. The server fences that capture;
            // preserve this distinct group by appending it instead of surfacing
            // a conflict or merging it into the in-flight suggestion.
            if (!appendOnly && isSuggestionStartClaimConflict(error)) {
              return enqueueSelection(true);
            }
            throw error;
          }
          autoQueueGroup.current = open.id;
          if (activeStageQueueRepo.current === targetRepo) setPendingSuggestionStage(null);
          notify({
            tone: "success",
            title: startSuggestionMode === StagedMessageMode.QUICK ? "Quick suggestion queued" : additions.length === 0 ? "Already in this queued selection" : "Added to queued selection",
            message: startSuggestionMode === StagedMessageMode.QUICK
              ? `The immutable ${extended.paths.length}-file selection is authorized for Quick and will start from GCT, even if this browser closes.`
              : additions.length === 0
              ? `Those files are already part of the current queued group (${extended.paths.length} files).`
              : `${additions.length} file${additions.length === 1 ? "" : "s"} added to the current queued group (${extended.paths.length} total). One agent will handle the whole group.`,
          });
          // The mutation response is the durable receipt. Do not hold the
          // stage-queue lock or the operator flow open on a projection read.
          void refreshStageQueue(targetRepo).catch(() => {
            if (activeStageQueueRepo.current === targetRepo) {
              notify({ tone: "warning", title: "Selection saved; queue view reconnecting", message: "GCT accepted the immutable selection. The queue view will refresh when the connection recovers." });
            }
          });
          return { value: extended, dispatch: headCanDispatchTail || successfulCommitsAwaitingQueue.current.canDispatch(targetRepo, true) };
        }
        const selectionKey = authorizeBackgroundStage ? JSON.stringify([targetRepo, [...uniquePaths].sort()]) : undefined;
        const storageKey = selectionKey === undefined ? undefined : await quickAdmissionStorageKey(selectionKey);
        const unconfirmed = selectionKey === undefined ? undefined
          : unconfirmedQuickSelections.current.get(selectionKey) ?? readQuickAdmission(storageKey);
        const selectionId = unconfirmed ?? crypto.randomUUID();
        const rememberAdmission = (id?: string) => {
          if (selectionKey === undefined) return;
          if (id) unconfirmedQuickSelections.current.set(selectionKey, id);
          else unconfirmedQuickSelections.current.delete(selectionKey);
          saveQuickAdmission(storageKey, id);
        };
        // Write the opaque identity before the first RPC so a reload during
        // submission can still resolve the receipt for the exact selection.
        rememberAdmission(selectionId);
        const request = { repositoryId: targetRepo, selectionId, source, paths: uniquePaths, startSuggestionMode, authorizeBackgroundStage, operatorActionAt };
        let replayed = Boolean(unconfirmed);
        const selection = unconfirmed && await confirmWorktreeSelectionAdmission(targetRepo, selectionId)
          ? null
          : await queueWorktreeSelectionApi(request).catch(async error => {
            if (selectionKey === undefined || (!unconfirmed && queueAdmissionFailure(error) !== "outcome_unknown")) {
              rememberAdmission();
              throw error;
            }
            replayed = true;
            try {
              return await queueWorktreeSelectionApi(request);
            } catch {
              // The group may have moved on. Only its exact durable receipt resolves that ambiguity.
              if (await confirmWorktreeSelectionAdmission(targetRepo, selectionId)) return null;
              throw error;
            }
          });
        rememberAdmission();
        autoQueueGroup.current = authorizeBackgroundStage ? null : selection?.selectionId ?? null;
        if (activeStageQueueRepo.current === targetRepo) setPendingSuggestionStage(null);
        if (startSuggestionMode === StagedMessageMode.QUICK) {
          const { name, more } = queueGroupLabel(selection?.paths ?? uniquePaths);
          notify({
            tone: "success",
            title: replayed ? "Quick submission confirmed" : "Quick suggestion queued",
            message: replayed
              ? `${[name, more].filter(Boolean).join(" ")} · The original group was saved and authorized for Quick.`
              : `${[name, more].filter(Boolean).join(" ")} · Drafting and staging continue in the background.`,
          });
        } else if (selection) {
          const count = selection.paths.length;
          notify({
            tone: "success",
            title: "Files queued",
            message: `${count} file${count === 1 ? "" : "s"} saved as a queued group. Add more files to this group until staging begins.`,
          });
        }
        // The pre-write queue is an authoritative snapshot. The write receipt
        // proves this selection exists; the server dispatcher will re-read the
        // current head before acting, so a later concurrent insert is safe.
        const head = entries[0];
        void refreshStageQueue(targetRepo).catch(() => {
          if (activeStageQueueRepo.current === targetRepo) {
            notify({ tone: "warning", title: "Selection saved; queue view reconnecting", message: "GCT accepted the immutable selection. The queue view will refresh when the connection recovers." });
          }
        });
        return {
          value: selection ?? undefined,
          dispatch: !authorizeBackgroundStage && (Boolean(head && (head.state === "commit_pending" || head.state === "staged")) ||
            successfulCommitsAwaitingQueue.current.canDispatch(targetRepo, true)),
        };
      };
      // A queued stage can take longer than queue capture. Do not make the
      // operator wait for the index write just to save the next disjoint
      // selection. If dispatch owns the lock, append a new immutable group;
      // never extend the selection whose stage manifest is already in flight.
      const available = await tryWithStageQueueDispatchLock(targetRepo, () => enqueueSelection(false));
      if (available === undefined && stageLockBusy === "confirm") return "stage-busy";
      const outcome = available ?? await enqueueSelection(true);
      if (outcome.dispatch) dispatchQueuedStageForRepo.current?.(targetRepo);
      return outcome.value;
    } catch (error) {
      const failure = queueAdmissionFailure(error);
      if (failure === "overlap") {
        notify({ tone: "warning", title: "Files belong to another queued group", message: "Review the follow-up queue, then select files that are available." });
      } else if (startSuggestionMode === StagedMessageMode.QUICK && failure === "outcome_unknown") {
        notify({ tone: "warning", title: "Could not confirm queue save", message: "The group may have been saved. Choose Queue + Quick again for the same files to check." });
      } else {
        notify({ tone: "error", title: "Could not save queued selection", message: error instanceof Error ? error.message : String(error) });
      }
      void refreshStageQueue(targetRepo).catch(() => undefined);
      return undefined;
    }
  }, [notify, publishStageQueue, refreshStageQueue, setPendingSuggestionStage, stageQueueRepo]);
  const finalizeQueuedSelection = useCallback(async (selectionId: string, snapshotDigest: string, targetRepo = stageQueueRepo) => {
    const finalized = await finalizeQueuedSelectionApi({ repositoryId: targetRepo, selectionId, expectedSnapshotDigest: snapshotDigest });
    await refreshStageQueue(targetRepo);
    return finalized.state === QueuedWorktreeSelectionState.QUEUED;
  }, [refreshStageQueue, stageQueueRepo]);
  const markQueuedSelectionStale = useCallback(async (selection: QueuedStageSelection, reason: string) => {
    const result = await mutateQueueForRepo(stageQueueRepo, current => current.map(item =>
      item.id === selection.id && item.snapshotDigest === selection.snapshotDigest
        ? { ...item, state: "stale", stageError: reason }
        : item,
    ));
    if (!result.persisted) throw new Error(result.error ?? "The queue could not save the stale selection state.");
  }, [mutateQueueForRepo, stageQueueRepo]);
  const stageNextQueuedSelectionForRepo = useCallback((targetRepo: string) => {
    let stagedSelectionConfirmed = false;
    void withStageQueueDispatchLock(targetRepo, async () => {
      if (unresolvedQueueConflicts.current.get(targetRepo)?.size) return;
      const serverQueue = await listWorktreeSuggestionQueue(targetRepo);
      const next = nextQueueStageSelection(serverQueue.entries.map(toQueuedStageSelection));
      if (!next || next.backgroundStageAuthorized || next.state === "staged" || next.state === "stale" || next.state === "commit_pending" || next.state === "awaiting_unstage") return;
      const markFailed = async (message: string, stale: boolean) => {
        await mutateQueueForRepo(targetRepo, current => current.map(item => item.id === next.id ? { ...item, state: stale ? "stale" : "stage_failed", stageError: message } : item));
        notify({ tone: "error", title: stale ? "Queued selection is stale" : "Queued selection needs review", message });
      };
      if (next.selectionId && next.snapshotDigest) {
        try {
          await finalizeQueuedSelection(next.selectionId, next.snapshotDigest, targetRepo);
        } catch (error) {
          await markFailed(
            error instanceof Error ? error.message : "Could not verify the queued selection before staging.",
            isSavedSelectionMismatch(error),
          );
          return;
        }
      } else if (next.suggestionMode && next.requestKey) {
        try {
          const job = await getMessageJob(targetRepo, next.jobId ?? "", next.requestKey);
          if (!job.applicable) {
            await markFailed(job.applicabilityReason || "The queued files changed after their suggestion was captured. Refresh the suggestion before staging.", true);
            return;
          }
        } catch (error) {
          await markFailed(error instanceof Error ? error.message : "Could not verify the queued suggestion against current files.", false);
          return;
        }
      }
      if (successfulCommitsAwaitingQueue.current.canDispatch(targetRepo, true)) successfulCommitsAwaitingQueue.current.consume(targetRepo);
      let result: StageResponse;
      try {
        result = await stagePaths(next.paths, targetRepo);
      } catch (error) {
        await markFailed(error instanceof Error ? error.message : String(error), false);
        return;
      }
      if (isStageSelectionComplete(next, result)) {
        const update = await mutateQueueForRepo(targetRepo, current => current.map(item => item.id === next.id ? { ...item, state: "staged", stageError: undefined } : item));
        const stagedEntry = update.queue.find(item => item.id === next.id);
        const accepted = update.persisted && stagedEntry?.state === "staged";
        stagedSelectionConfirmed = accepted;
        notify({
          tone: accepted ? "success" : "warning",
          title: accepted ? "Next commit selection staged" : stagedEntry?.state === "stale" ? "Queued files changed" : "Selection staged; queue needs review",
          message: accepted
            ? `${next.paths.length} captured files are staged and ready for review.`
            : stagedEntry?.state === "stale"
              ? "The staged contents no longer match the saved selection. Keep these staged versions and clear the stale entry, or remove it before committing."
              : "Files are staged, but GCT has not confirmed that the queue selection matches the index. Review or remove the queue entry before committing.",
        });
      } else {
        const message = (result.errors ?? result.failed ?? []).join("\n") || "The queued selection was not staged completely. It remains in the queue.";
        await markFailed(message, false);
      }
    }).then(() => {
      // Release the repository mutation lock before dispatching the next group.
      // Keep draining independent selections while the operator reviews or
      // generates a suggestion for the current staged head.
      if (stagedSelectionConfirmed) dispatchQueuedStageForRepo.current?.(targetRepo);
    }).catch(error => notify({ tone: "error", title: "Could not coordinate queued staging", message: error instanceof Error ? error.message : String(error) }));
  }, [finalizeQueuedSelection, mutateQueueForRepo, notify, stagePaths]);
  dispatchQueuedStageForRepo.current = stageNextQueuedSelectionForRepo;
  const stageNextQueuedSelection = useCallback(() => {
    stageNextQueuedSelectionForRepo(stageQueueRepo);
  }, [stageNextQueuedSelectionForRepo, stageQueueRepo]);
  const recoveredStageDispatches = useRef(new Set<string>());
  useEffect(() => {
    const stagedPaths = statusQuery.data?.files.staged;
    if (!stageQueueQuery.isSuccess || !stageQueueRepo || !stagedPaths) return;
    const head = suggestionStageQueue[0];
    if (head && head.id === stageDispatchEntryId && head.state === "queued" && !head.backgroundStageAuthorized) {
      // Commit retirement and the first stage request are separate effects. A
      // durable dispatch marker closes their crash window: remount resumes only
      // the exact entry the server selected as the new head.
      const recoveryKey = `${stageQueueRepo}:post-commit:${head.id}`;
      if (recoveredStageDispatches.current.has(recoveryKey)) return;
      recoveredStageDispatches.current.add(recoveryKey);
      stageNextQueuedSelectionForRepo(stageQueueRepo);
      return;
    }
    if (!head || (head.state !== "staged" && head.state !== "commit_pending")) return;
    // A durable staged head can outlive this tab. Resume each browser-owned
    // tail once when it becomes eligible.
    // Reconcile the ordinary staged state against the current index first.
    const reconciledHead = reconcileStageQueueWithIndex([head], stagedPaths)[0];
    if (!reconciledHead || (reconciledHead.state !== "staged" && reconciledHead.state !== "commit_pending")) return;
    const next = nextQueueStageSelection(suggestionStageQueue);
    if (!next || next.state !== "queued" || next.backgroundStageAuthorized) return;
    const recoveryKey = `${stageQueueRepo}:${head.id}:${next.id}`;
    if (recoveredStageDispatches.current.has(recoveryKey)) return;
    recoveredStageDispatches.current.add(recoveryKey);
    stageNextQueuedSelectionForRepo(stageQueueRepo);
  }, [stageDispatchEntryId, stageNextQueuedSelectionForRepo, stageQueueQuery.isSuccess, stageQueueRepo, statusQuery.data?.files.staged, suggestionStageQueue]);
  const stageQueueAfterCommit = useCallback((committedSelection: QueuedCommitTarget | null) => {
    const targetRepo = stageQueueRepo;
    void withStageQueueDispatchLock(targetRepo, async () => {
      if (committedSelection) {
        let retired = false;
        for (let attempt = 0; attempt < 4 && !retired; attempt++) {
          const queue = await listWorktreeSuggestionQueue(targetRepo);
          const head = queue.entries[0];
          if (head?.id !== committedSelection.entryId || head.snapshotDigest !== committedSelection.snapshotDigest) { retired = true; break; }
          try {
            await retireWorktreeSuggestionQueueHead({ repositoryId: targetRepo, expectedHeadEntryId: committedSelection.entryId, expectedRevision: queue.revision });
            retired = true;
          } catch (error) {
            if (attempt === 3) throw error;
            await new Promise(resolve => setTimeout(resolve, 50 * (attempt + 1)));
          }
        }
        await refreshStageQueue(targetRepo);
      }
      successfulCommitsAwaitingQueue.current.markSuccessful(targetRepo);
      stageNextQueuedSelectionForRepo(targetRepo);
    }).catch(error => notify({ tone: "error", title: "Could not advance the follow-up queue", message: error instanceof Error ? error.message : String(error) }));
  }, [notify, refreshStageQueue, stageNextQueuedSelectionForRepo, stageQueueRepo]);
  const markQueuedCommitPending = useCallback(async (targetRepo: string, target: QueuedCommitTarget, stagedPaths: readonly string[], allowAlreadyPending = false) => {
    const queue = await listWorktreeSuggestionQueue(targetRepo);
    const head = queue.entries[0] ? toQueuedStageSelection(queue.entries[0]) : undefined;
    if (!head || head.id !== target.entryId || head.snapshotDigest !== target.snapshotDigest || !head.paths.every(path => stagedPaths.includes(path))) {
      throw new Error("The queued selection is no longer the staged queue head. Review the index before committing.");
    }
    if (head.state === "commit_pending") {
      if (allowAlreadyPending) return;
      throw new Error("This queued selection already has a commit in progress. Resolve that commit before retrying.");
    }
    if (head.state !== "staged" && head.state !== "queued") throw new Error("The queued selection is not ready to commit. Resolve its staging state first.");
    await updateWorktreeSuggestionQueueEntry({
      repositoryId: targetRepo, entryId: target.entryId, expectedHeadEntryId: target.entryId, expectedRevision: queue.revision,
      state: WorktreeSuggestionQueueState.COMMIT_PENDING,
    });
    await refreshStageQueue(targetRepo);
    stageNextQueuedSelectionForRepo(targetRepo);
  }, [refreshStageQueue, stageNextQueuedSelectionForRepo]);
  const restoreQueuedCommitAfterFailure = useCallback(async (targetRepo: string, target: QueuedCommitTarget) => {
    const [status, queue] = await Promise.all([refreshRepoStatus(targetRepo), listWorktreeSuggestionQueue(targetRepo)]);
    const head = queue.entries[0] ? toQueuedStageSelection(queue.entries[0]) : undefined;
    if (!head || head.id !== target.entryId || head.snapshotDigest !== target.snapshotDigest || head.state !== "commit_pending") return;
    if (!status.data) throw new Error("Repository status is unavailable. The commit reservation remains in place until the index can be checked.");
    const staged = status.data.files.staged;
    const stillStaged = head.paths.every(path => staged.includes(path));
    await updateWorktreeSuggestionQueueEntry({
      repositoryId: targetRepo, entryId: target.entryId, expectedHeadEntryId: target.entryId, expectedRevision: queue.revision,
      state: stillStaged ? WorktreeSuggestionQueueState.STAGED : WorktreeSuggestionQueueState.QUEUED,
    });
    await refreshStageQueue(targetRepo);
  }, [refreshRepoStatus, refreshStageQueue]);
  const resolveQueuedCommit = useCallback((entryId: string, committed: boolean) => {
    void listWorktreeSuggestionQueue(stageQueueRepo).then(queue => {
      const head = queue.entries[0];
      if (!head || head.id !== entryId) throw new Error("The queued entry is no longer the queue head.");
      const target = { entryId: head.id, snapshotDigest: head.snapshotDigest };
      if (committed) stageQueueAfterCommit(target);
      else return restoreQueuedCommitAfterFailure(stageQueueRepo, target);
    }).catch(error => notify({ tone: "error", title: committed ? "Could not resolve committed selection" : "Could not restore queued selection", message: error instanceof Error ? error.message : String(error) }));
  }, [notify, restoreQueuedCommitAfterFailure, stageQueueAfterCommit, stageQueueRepo]);
  useEffect(() => {
    const stagedPaths = statusQuery.data?.files.staged;
    if (!stagedPaths || suggestionStageQueue.length === 0) return;
    const reconciled = reconcileStageQueueWithIndex(suggestionStageQueue, stagedPaths);
    if (reconciled.every((item, index) => item === suggestionStageQueue[index])) return;
    let active = true;
    // A durable staged receipt can arrive ahead of the repository status
    // refresh. Check the owning repository again before proposing a change.
    void refreshRepoStatus(stageQueueRepo).then(({ data }) => {
      if (!active || !data) return;
      void mutateQueueForRepo(stageQueueRepo, (current) => reconcileStageQueueWithIndex(current, data.files.staged));
    }).catch(() => undefined);
    return () => { active = false; };
  }, [mutateQueueForRepo, refreshRepoStatus, stageQueueRepo, statusQuery.data?.files.staged, suggestionStageQueue]);
  useEffect(() => {
    const blocked = unresolvedQueueConflicts.current.get(stageQueueRepo);
    if (!blocked?.size) return;
    const remaining = new Set(suggestionStageQueue.map(selection => selection.id));
    for (const id of blocked) if (!remaining.has(id)) blocked.delete(id);
    if (blocked.size === 0) {
      unresolvedQueueConflicts.current.delete(stageQueueRepo);
      if (successfulCommitsAwaitingQueue.current.canDispatch(stageQueueRepo, suggestionStageQueue.length > 0)) dispatchQueuedStageForRepo.current?.(stageQueueRepo);
    }
  }, [stageQueueRepo, suggestionStageQueue]);
  // Every stage entry point confirms while a commit suggestion describes the
  // current staged selection, so it is not invalidated by accident.
  const requestStage = useCallback(
    (paths: string[], onSuccess: (data: StageResponse) => void) => {
      const uniquePaths = [...new Set(paths)];
      if (uniquePaths.length === 0) return;
      if (!statusQuery.data) {
        notify({ tone: "warning", title: "Cannot confirm staged selection", message: "Repository status is unavailable. Wait for it to load before staging so an active suggestion is not changed unexpectedly." });
        return;
      }
      const hold = stagedSuggestionHold(queryClient, repoId ?? "");
      const staged = new Set(uniquePaths);
      const queuedConflicts = suggestionStageQueue.filter(selection => selection.paths.some(path => staged.has(path)));
      const auto = autoQueueGroup.current
        ? suggestionStageQueue.find(selection => selection.id === autoQueueGroup.current && selection.state === "queued" && !selection.jobId && !startingSuggestionIdsRef.current.has(selection.id))
        : undefined;
      if (!auto && autoQueueGroup.current) autoQueueGroup.current = null;
      const conflictsOutsideAuto = queuedConflicts.some(selection => selection.id !== auto?.id);
      // Once the operator has agreed to queue in this situation, keep adding
      // to the same group. Asking again on every file was the reported
      // friction; the next confirmation is for a new group.
      if (hold && auto && auto.source === WorktreeSelectionSource.INDEX_TO_WORKTREE && !conflictsOutsideAuto) {
        void queueSelection(uniquePaths, WorktreeSelectionSource.INDEX_TO_WORKTREE, undefined, "confirm").then(result => {
          if (result !== "stage-busy" || activeStageQueueRepo.current !== (repoId ?? "")) return;
          setPendingSuggestionStage({
            repoId: repoId ?? "",
            hold,
            paths: uniquePaths,
            queuedConflicts,
            ...(hold.paths.length ? { activeHeadSelectionId: `active-head:${crypto.randomUUID()}` } : {}),
            onSuccess,
          });
        });
        return;
      }
      if (hold || queuedConflicts.length > 0) {
        setPendingSuggestionStage({
          repoId: repoId ?? "",
          hold: hold ?? null,
          paths: uniquePaths,
          queuedConflicts,
          ...(hold?.paths.length ? { activeHeadSelectionId: `active-head:${crypto.randomUUID()}` } : {}),
          onSuccess,
        });
      }
      else stageBatcher.enqueue(uniquePaths, { onSuccess });
    },
    [notify, queryClient, queueSelection, repoId, setPendingSuggestionStage, stageBatcher, statusQuery.data, suggestionStageQueue],
  );
  const stageQueuedSelectionNow = useCallback((selection: QueuedStageSelection) => {
    if (queueRecoveryPendingId === selection.id || (selection.backgroundStageAuthorized && selection.state === "queued")) return;
    const targetRepo = stageQueueRepo;
    setQueueRecoveryPendingId(selection.id);
    void withStageQueueDispatchLock(targetRepo, async () => {
      const freshStatus = await refreshRepoStatus(targetRepo);
      const freshStagedPaths = freshStatus.data?.files.staged;
      if (!freshStatus.data || !freshStagedPaths) {
        notify({ tone: "warning", title: "Cannot confirm staged selection", message: "Repository status is unavailable. Wait for it to load before staging." });
        return;
      }
      const latest = await listWorktreeSuggestionQueue(targetRepo);
      if (activeStageQueueRepo.current !== targetRepo) throw new Error("The repository changed before staging began.");
      const entries = latest.entries.map(toQueuedStageSelection);
      const current = entries.find(item => item.id === selection.id);
      if (!current || !isSameQueuedSelection(current, selection)) {
        notify({ tone: "warning", title: "Queued selection changed", message: "Reload the queue card and review the current selection before staging." });
        return;
      }
      if (current.backgroundStageAuthorized && current.state === "queued") return;
      const staged = new Set(freshStagedPaths);
      const alreadyStaged = selection.paths.filter(path => staged.has(path));
      const worktreeChanged = new Set([...(freshStatus.data.files.unstaged ?? []), ...(freshStatus.data.files.untracked ?? [])]);
      const recovery = staleSelectionRecovery(selection, freshStagedPaths, [...worktreeChanged]);
      if (recovery.kind === "keep-staged") {
        const removed = await completeQueuedStageSelectionFor(selection.id, targetRepo, selection);
        if (!removed) return;
        await refreshStageQueue(targetRepo);
        notify({ tone: "success", title: "Staged files kept", message: `${selection.paths.length} files remain staged for this commit. The stale queue entry was cleared.` });
        return;
      }
      if (recovery.kind === "remove-or-review") {
        notify({ tone: "warning", title: "Selection cannot be staged as a whole", message: "At least one selected path is neither staged nor changed in the worktree. Remove this stale queue entry or review the files again; GCT left the index unchanged." });
        return;
      }
      const pathsToStage = recovery.paths;
      const hold = stagedSuggestionHold(queryClient, targetRepo);
      const paths = pathsToStage;
      const selectedPaths = new Set(paths);
      const queuedConflicts = entries.filter(item => item.id !== selection.id && item.paths.some(path => selectedPaths.has(path)));
      const onSuccess = (data: StageResponse) => {
        if (data.warnings?.length) notify({ tone: "warning", title: "Some files were skipped", message: data.warnings.join("\n") });
      };
      const afterStage = async (data: StageResponse) => {
        if (!data.success) {
          notify({ tone: "error", title: "Selection remains in queue", message: (data.errors ?? data.failed ?? []).join("\n") || "GCT could not stage the remaining files. The saved selection is still in the queue." });
          return;
        }
        const afterStatus = await refreshRepoStatus(targetRepo);
        const afterStaged = new Set(afterStatus.data?.files.staged ?? []);
        const complete = isStageSelectionComplete(selection, { success: true, staged: [...alreadyStaged, ...data.staged, ...afterStaged] });
        if (!complete) {
          notify({ tone: "error", title: "Selection remains in queue", message: "Some selected files are still unstaged. Review the file list and retry; the staged files were left untouched." });
          return;
        }
        const removed = await completeQueuedStageSelectionFor(selection.id, targetRepo, selection);
        if (!removed) notify({ tone: "error", title: "Files staged; queue still needs cleanup", message: "The files are staged, but the saved selection changed before GCT could remove it. Remove or review that queue entry before committing." });
      };
      if (hold || queuedConflicts.length) {
        setPendingSuggestionStage({ repoId: targetRepo, hold: hold ?? null, paths, queuedConflicts, retireSelection: selection, allowQueueInstead: false, onSuccess, afterStage });
        return;
      }
      try {
        const data = await stagePaths(paths, targetRepo);
        onSuccess(data);
        await afterStage(data);
      } catch (error) {
        notify({ tone: "error", title: "Could not stage queued files", message: error instanceof Error ? error.message : String(error) });
      }
    }).catch(error => notify({ tone: "error", title: "Could not coordinate queued staging", message: error instanceof Error ? error.message : String(error) }))
      .finally(() => setQueueRecoveryPendingId(current => current === selection.id ? null : current));
  }, [completeQueuedStageSelectionFor, notify, queryClient, queueRecoveryPendingId, refreshRepoStatus, refreshStageQueue, setPendingSuggestionStage, stagePaths, stageQueueRepo]);
  const handleConfirmSuggestionStage = useCallback(() => {
    const pending = pendingSuggestionStage;
    if (!pending) return;
    if (checkStageConfirmation(pending.repoId, repoId ?? "", [], []) === "stale-repository" || stageBatcher.scopeKey !== (repoId ?? "default")) {
      setPendingSuggestionStage(null);
      notify({ tone: "warning", title: "Repository changed", message: "This staging confirmation belongs to a different repository. Review the selection again before staging." });
      return;
    }
    void withStageQueueDispatchLock(pending.repoId, async () => {
      const latestEntries = (await listWorktreeSuggestionQueue(pending.repoId)).entries.map(toQueuedStageSelection);
      const currentOwnedSelection = pending.retireSelection && latestEntries.find(selection => selection.id === pending.retireSelection?.id);
      const current = latestEntries.filter(selection => selection.id !== pending.retireSelection?.id && selection.paths.some(path => pending.paths.includes(path)));
      if (activeStageQueueRepo.current !== pending.repoId) {
        setPendingSuggestionStage(null);
        notify({ tone: "warning", title: "Repository changed", message: "The repository changed while checking the queue. Review the selection again before staging." });
        return;
      }
      if (pending.retireSelection && (!currentOwnedSelection || !isSameQueuedSelection(currentOwnedSelection, pending.retireSelection))) {
        setPendingSuggestionStage(null);
        notify({ tone: "warning", title: "Queued selection changed", message: "This saved selection changed while staging was being confirmed. Reload the queue card and review it again." });
        return;
      }
      if (checkStageConfirmation(pending.repoId, repoId ?? "", pending.queuedConflicts, current) !== "confirmed") {
        setPendingSuggestionStage({ ...pending, queuedConflicts: current });
        notify({ tone: "warning", title: "Queue changed; review again", message: "The overlapping queued selections changed while confirmation was open. Review the updated list before staging." });
        return;
      }
      const recoveryId = pending.retireSelection?.id;
      if (recoveryId) setQueueRecoveryPendingId(recoveryId);
      setPendingSuggestionStage(null);
      try {
        const data = await stagePaths(pending.paths, pending.repoId);
        pending.onSuccess(data);
        try {
          await retireConfirmedQueuedSuggestions(data, pending.repoId, pending.queuedConflicts);
        } catch (error) {
          notify({ tone: "error", title: "Could not update overlapping queued selections", message: error instanceof Error ? error.message : "The saved queue could not be reconciled with staged files." });
        }
        try {
          await pending.afterStage?.(data);
        } catch (error) {
          notify({ tone: "error", title: "Files staged; queue cleanup failed", message: error instanceof Error ? error.message : String(error) });
        }
      } catch (error) {
        if (recoveryId) setQueueRecoveryPendingId(id => id === recoveryId ? null : id);
        notify({ tone: "error", title: "Could not stage these files", message: error instanceof Error ? error.message : "The index was not changed. The saved queue entry remains available." });
      } finally {
        if (recoveryId) setQueueRecoveryPendingId(id => id === recoveryId ? null : id);
      }
    }).catch(error => notify({ tone: "error", title: "Could not verify queued selections", message: error instanceof Error ? error.message : String(error) }));
  }, [pendingSuggestionStage, repoId, retireConfirmedQueuedSuggestions, setPendingSuggestionStage, setQueueRecoveryPendingId, stagePaths, stageBatcher, notify]);
  const handleQueueSuggestionStage = useCallback(() => {
    if (!pendingSuggestionStage) return;
    if (pendingSuggestionStage.repoId !== stageQueueRepo) {
      setPendingSuggestionStage(null);
      notify({ tone: "warning", title: "Repository changed", message: "This selection belongs to another repository. Review the selection again before queueing it." });
      return;
    }
    const activeCommitHead = pendingSuggestionStage.hold && pendingSuggestionStage.activeHeadSelectionId
      ? { selectionId: pendingSuggestionStage.activeHeadSelectionId, paths: pendingSuggestionStage.hold.paths }
      : undefined;
    void queueSelection(pendingSuggestionStage.paths, WorktreeSelectionSource.INDEX_TO_WORKTREE, activeCommitHead);
  }, [pendingSuggestionStage, queueSelection, setPendingSuggestionStage, stageQueueRepo, notify]);
  const handleQueueSuggestionStageAndStartQuick = useCallback(async () => {
    const pending = pendingSuggestionStage;
    if (!pending) return;
    const targetRepo = pending.repoId;
    if (targetRepo !== stageQueueRepo) {
      setPendingSuggestionStage(null);
      notify({ tone: "warning", title: "Repository changed", message: "This selection belongs to another repository. Review the selection again before queueing it." });
      return;
    }
    const activeCommitHead = pending.hold && pending.activeHeadSelectionId
      ? { selectionId: pending.activeHeadSelectionId, paths: pending.hold.paths }
      : undefined;
    await queueSelection(pending.paths, WorktreeSelectionSource.INDEX_TO_WORKTREE, activeCommitHead, "append", StagedMessageMode.QUICK);
  }, [notify, pendingSuggestionStage, queueSelection, setPendingSuggestionStage, stageQueueRepo]);

  const queueWorkAheadAndStartQuick = useCallback(async (paths: string[]) => {
    if (!stageQueueRepo || paths.length === 0) return;
    const operatorActionAt = performance.now();
    const stagedPaths = statusQuery.data?.files.staged ?? [];
    const activeCommitHead = stagedPaths.length > 0
      ? { selectionId: `work-ahead-head:${crypto.randomUUID()}`, paths: stagedPaths, excludeQueueOwnedPaths: true as const }
      : undefined;
    await queueSelection(paths, WorktreeSelectionSource.INDEX_TO_WORKTREE, activeCommitHead, "append", StagedMessageMode.QUICK, operatorActionAt);
  }, [queueSelection, stageQueueRepo, statusQuery.data?.files.staged]);

  return { stageQueueRepo, stageQueueReady: stageQueueQuery.isSuccess, suggestionStageQueue, queueRecoveryPendingId, startingSuggestionIds, pendingCommitQueueSelectionId, completeQueuedStageSelection, resolveQueuedCommit, stageNextQueuedSelection, retryQueuedSuggestion, refreshQueuedSuggestion, queueSelection, queueWorkAheadAndStartQuick, finalizeQueuedSelection, markQueuedSelectionStale, startQueuedSuggestion, startAllQueuedSuggestions, requestStage, stageQueuedSelectionNow, handleConfirmSuggestionStage, handleQueueSuggestionStage, handleQueueSuggestionStageAndStartQuick, markQueuedCommitPending, restoreQueuedCommitAfterFailure, stageQueueAfterCommit };
}
