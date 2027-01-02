// [REQ:GCT-OT-P1-002]
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { useState } from "react";
import { createTestQueryClient } from "../../test-utils/render";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  QueuedWorktreeSelectionSchema,
  QueuedWorktreeSelectionState,
  StagedMessageJobSchema,
  StagedMessageMode,
  WorktreeSelectionSource,
  type WorktreeSuggestionQueueEntry,
  WorktreeSuggestionQueueEntrySchema,
  WorktreeSuggestionQueueSchema,
  WorktreeSuggestionQueueConflictSchema,
  WorktreeSuggestionQueueConflict_Kind,
  WorktreeSuggestionQueueState,
} from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import type { StageBatchCallbacks, StageBatcher } from "../../lib/stage-batcher";
import type { StageResponse } from "../../lib/api";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { QueuedGroupList } from "../../components/QueuedGroupList";
import { StageDuringSuggestionModal } from "../../components/StageDuringSuggestionModal";
import { FileList } from "../../components/FileList";
import type { FileListProps } from "../../components/FileListTypes";
import { inspectQueueCommitReadiness, toQueuedStageSelection } from "./stageQueue";
import { messageSessionKey } from "./messageSession";
import {
  extendQueuedSelection,
  finalizeQueuedSelection,
  getMessageJob,
  confirmWorktreeSelectionAdmission,
  listWorktreeSuggestionQueue,
  queueWorktreeSelection,
  retireWorktreeSuggestionQueueHead,
  startQueuedSelection,
  updateWorktreeSuggestionQueueEntry,
} from "./api";
import { useWorktreeSuggestionQueue, type PendingSuggestionStage } from "./useWorktreeSuggestionQueue";

vi.mock("./api", () => ({
  cancelMessageJob: vi.fn(),
  extendQueuedSelection: vi.fn(),
  finalizeQueuedSelection: vi.fn(),
  getMessageJob: vi.fn(),
  confirmWorktreeSelectionAdmission: vi.fn(),
  listWorktreeSuggestionQueue: vi.fn(),
  queueWorktreeSelection: vi.fn(),
  removeWorktreeSuggestionQueueEntry: vi.fn(),
  retireWorktreeSuggestionQueueHead: vi.fn(),
  startQueuedSelection: vi.fn(),
  updateWorktreeSuggestionQueueEntry: vi.fn(),
}));

function queueConflictError(message: string, kind: WorktreeSuggestionQueueConflict_Kind) {
  return new ConnectError(message, Code.Aborted, undefined, [{ desc: WorktreeSuggestionQueueConflictSchema, value: { kind } }]);
}

vi.mock("@tanstack/react-virtual", () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 64,
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({ index, start: index * 64, size: 64, key: index })),
    measureElement: vi.fn(), scrollToIndex: vi.fn(),
  }),
}));

vi.mock("../../hooks", () => ({ useLongPress: () => ({}) }));

const repositoryId = "repo-1";
const source = WorktreeSelectionSource.INDEX_TO_WORKTREE;

function selectionEntry(selectionId: string, paths: string[], state = WorktreeSuggestionQueueState.QUEUED) {
  return create(WorktreeSuggestionQueueEntrySchema, {
    id: selectionId,
    repositoryId,
    selectionId,
    snapshotDigest: `digest-${selectionId}`,
    paths,
    selectionSource: source,
    state,
    createdAt: "2026-12-08T00:00:00Z",
  });
}

function queue(entries: WorktreeSuggestionQueueEntry[] = [], revision = 0n, stageDispatchEntryId = "") {
  return create(WorktreeSuggestionQueueSchema, { repositoryId, revision, entries, stageDispatchEntryId });
}

function testBrowserLocks(initiallyBusy: string[] = []) {
  const tails = new Map<string, Promise<void>>();
  const active = new Set(initiallyBusy);
  const pending = new Map<string, number>();
  const releaseHolds = new Map<string, () => void>();
  for (const name of initiallyBusy) {
    let release!: () => void;
    const hold = new Promise<void>(resolve => { release = resolve; });
    tails.set(name, hold);
    releaseHolds.set(name, () => { active.delete(name); release(); });
  }
  return {
    request: <Result,>(name: string, options: { ifAvailable?: boolean }, callback: (lock?: object) => Result | Promise<Result>) => {
      if (options.ifAvailable) {
        if (active.has(name) || (pending.get(name) ?? 0) > 0) return Promise.resolve(callback(undefined));
        active.add(name);
        return Promise.resolve(callback({})).finally(() => active.delete(name));
      }
      pending.set(name, (pending.get(name) ?? 0) + 1);
      const previous = tails.get(name) ?? Promise.resolve();
      const result = previous.then(async () => {
        pending.set(name, Math.max(0, (pending.get(name) ?? 1) - 1));
        active.add(name);
        try { return await callback({}); }
        finally { active.delete(name); }
      });
      tails.set(name, result.then(() => undefined, () => undefined));
      return result;
    },
    release(name: string) { releaseHolds.get(name)?.(); },
    isActive(name: string) { return active.has(name); },
  };
}

function Harness({
  notify,
  setPendingSuggestionStage,
  stageBatcher,
  stagePaths,
  stagedPaths,
  freshStagedPaths = stagedPaths,
  pendingStage,
}: {
  notify: ReturnType<typeof vi.fn>;
  setPendingSuggestionStage: ReturnType<typeof vi.fn>;
  stageBatcher: StageBatcher<StageResponse>;
  stagePaths?: (paths: string[]) => Promise<StageResponse>;
  stagedPaths: string[];
  freshStagedPaths?: string[];
  pendingStage?: PendingSuggestionStage;
}) {
  const worktreeQueue = useWorktreeSuggestionQueue({
    repoId: repositoryId,
    notify,
    stageBatcher,
    stagePaths,
    pendingSuggestionStage: pendingStage ?? null,
    setPendingSuggestionStage,
    statusQuery: { data: { files: { staged: stagedPaths, unstaged: [], untracked: [] } } } as never,
    refreshRepoStatus: vi.fn().mockResolvedValue({ data: { files: { staged: freshStagedPaths, unstaged: [], untracked: [] } } }) as never,
  });
  return (
    <>
      <output data-testid="queue">{worktreeQueue.suggestionStageQueue.map(entry => `${entry.id}:${entry.paths.join(",")}`).join("|")}</output>
      <button onClick={() => void worktreeQueue.queueSelection(["a.go", "b.go", "a.go"], source)}>Queue first group</button>
      <button onClick={() => void worktreeQueue.queueSelection(["b.go", "c.go", "c.go"], source)}>Add to open group</button>
      <button onClick={() => void worktreeQueue.queueSelection(["owned.go"], source)}>Queue owned file</button>
      <button onClick={() => void worktreeQueue.queueSelection(["next.go"], source)}>Queue work-ahead group</button>
      <button onClick={() => void worktreeQueue.queueWorkAheadAndStartQuick(["next.go"])}>Direct Queue + Quick</button>
      <button onClick={() => worktreeQueue.requestStage(["next.go"], vi.fn())}>Request stage next group</button>
      <button onClick={() => void worktreeQueue.queueSelection(["next.go"], source, { selectionId: "active-head", paths: ["current.go"] })}>Queue work-ahead behind active commit</button>
      <button onClick={worktreeQueue.handleQueueSuggestionStage}>Queue pending staged suggestion</button>
      <button onClick={() => void worktreeQueue.handleQueueSuggestionStageAndStartQuick()}>Queue and start Quick for pending files</button>
      <button onClick={() => {
        const head = worktreeQueue.suggestionStageQueue[0];
        if (head) void worktreeQueue.startQueuedSuggestion(head, StagedMessageMode.QUICK, repositoryId, "start-head");
      }}>Start head suggestion</button>
      <button onClick={() => {
        const selection = worktreeQueue.suggestionStageQueue.find(entry => entry.id === "first");
        if (selection) void worktreeQueue.startQueuedSuggestion(selection, StagedMessageMode.QUICK, repositoryId, "start-first");
      }}>Start first tail suggestion</button>
      <button onClick={() => {
        const selection = worktreeQueue.suggestionStageQueue.find(entry => entry.id === "second");
        if (selection) void worktreeQueue.startQueuedSuggestion(selection, StagedMessageMode.DEEP, repositoryId, "start-second");
      }}>Start second tail suggestion</button>
      <button onClick={() => worktreeQueue.startAllQueuedSuggestions(StagedMessageMode.QUICK)}>Start all queued suggestions</button>
      <button onClick={worktreeQueue.stageNextQueuedSelection}>Stage next selection</button>
      <button onClick={() => worktreeQueue.stageQueueAfterCommit({ entryId: "committed", snapshotDigest: "digest-committed" })}>Resolve committed head</button>
    </>
  );
}

/** Mirrors the operator path from a guarded stage request through the queue
 * confirmation, automatic tail staging, and bulk suggestion admission. */
function OperatorFlowHarness({
  notify,
  stageBatcher,
  stagePaths,
  stagedPaths,
}: {
  notify: ReturnType<typeof vi.fn>;
  stageBatcher: StageBatcher<StageResponse>;
  stagePaths?: (paths: string[]) => Promise<StageResponse>;
  stagedPaths: string[];
}) {
  const [currentStagedPaths, setCurrentStagedPaths] = useState(stagedPaths);
  const status = { data: { files: { staged: currentStagedPaths, unstaged: ["next.go", "later.go"], untracked: [] } } };
  const operatorStageBatcher = {
    ...stageBatcher,
    enqueue: (paths: string[], callbacks?: StageBatchCallbacks<StageResponse>) => stageBatcher.enqueue(paths, {
      ...callbacks,
      onSuccess: response => {
        setCurrentStagedPaths(current => [...new Set([...current, ...response.staged])]);
        callbacks?.onSuccess?.(response);
      },
    }),
  } as StageBatcher<StageResponse>;
  const [pendingStage, setPendingStage] = useState<PendingSuggestionStage>(null);
  const worktreeQueue = useWorktreeSuggestionQueue({
    repoId: repositoryId,
    notify,
    stageBatcher: operatorStageBatcher,
    stagePaths,
    pendingSuggestionStage: pendingStage,
    setPendingSuggestionStage: setPendingStage,
    statusQuery: status as never,
    refreshRepoStatus: vi.fn().mockImplementation(async () => status) as never,
  });
  return <>
    <button type="button" onClick={() => worktreeQueue.requestStage(["next.go"], vi.fn())}>Stage next group</button>
    <button type="button" onClick={() => worktreeQueue.requestStage(["later.go"], vi.fn())}>Stage another group</button>
    <StageDuringSuggestionModal
      hold={pendingStage?.hold ?? null}
      paths={pendingStage?.paths ?? []}
      queuedConflicts={pendingStage?.queuedConflicts}
      queuedSelections={worktreeQueue.suggestionStageQueue.length}
      onConfirm={worktreeQueue.handleConfirmSuggestionStage}
      onQueue={pendingStage?.hold && pendingStage.allowQueueInstead !== false ? worktreeQueue.handleQueueSuggestionStage : undefined}
      onQueueAndStartQuick={pendingStage?.hold && pendingStage.allowQueueInstead !== false ? worktreeQueue.handleQueueSuggestionStageAndStartQuick : undefined}
      onCancel={() => setPendingStage(null)}
    />
    <QueuedGroupList
      repositoryId={repositoryId}
      selections={worktreeQueue.suggestionStageQueue}
      startingIds={worktreeQueue.startingSuggestionIds}
      onUse={() => undefined}
      onStartSuggestion={worktreeQueue.startQueuedSuggestion}
      onStartAllSuggestions={worktreeQueue.startAllQueuedSuggestions}
    />
  </>;
}

function DirectWorkAheadHarness({
  notify,
  setPendingSuggestionStage,
  stageBatcher,
  stagedPaths,
}: {
  notify: ReturnType<typeof vi.fn>;
  setPendingSuggestionStage: ReturnType<typeof vi.fn>;
  stageBatcher: StageBatcher<StageResponse>;
  stagedPaths: string[];
}) {
  const [selectedPaths, setSelectedPaths] = useState(["next.go"]);
  const worktreeQueue = useWorktreeSuggestionQueue({
    repoId: repositoryId,
    notify,
    stageBatcher,
    pendingSuggestionStage: null,
    setPendingSuggestionStage,
    statusQuery: { data: { files: { staged: stagedPaths, unstaged: ["next.go", "later.go"], untracked: [] } } } as never,
    refreshRepoStatus: vi.fn().mockResolvedValue({ data: { files: { staged: stagedPaths, unstaged: ["next.go", "later.go"], untracked: [] } } }) as never,
  });
  const files: FileListProps["files"] = {
    conflicts: [],
    staged: stagedPaths,
    unstaged: ["next.go", "later.go"],
    untracked: [],
    statuses: { "next.go": "M", "later.go": "M" },
  };
  const props: FileListProps = {
    files,
    selectedFiles: selectedPaths.map(path => ({ path, staged: false })),
    selectionKey: ({ path, staged }) => `${staged ? "1" : "0"}:${path}`,
    onSelectFile: (path, _staged, event) => {
      setSelectedPaths(current => event.ctrlKey
        ? current.includes(path) ? current.filter(item => item !== path) : [...current, path]
        : [path]);
    },
    onStageFile: vi.fn(),
    onUnstageFile: vi.fn(),
    onDiscardFile: vi.fn(),
    onIgnoreFile: vi.fn(),
    onStageAll: vi.fn(),
    onUnstageAll: vi.fn(),
    isStaging: false,
    isDiscarding: false,
    isIgnoring: false,
    confirmingDiscard: null,
    onConfirmDiscard: vi.fn(),
    confirmingIgnore: null,
    onConfirmIgnore: vi.fn(),
    onQueueWorkAhead: worktreeQueue.queueWorkAheadAndStartQuick,
    onClearSelection: () => setSelectedPaths([]),
  };
  return <>
    <button type="button" onClick={() => setSelectedPaths(["later.go"])}>Select later group</button>
    <button type="button" onClick={() => setSelectedPaths([])}>Clear selected files</button>
    <FileList {...props} />
  </>;
}

function renderHarness(
  initialQueue: ReturnType<typeof queue>,
  queueState: { current: ReturnType<typeof queue> } = { current: initialQueue },
  options: { holdStage?: boolean; holdQueueRefresh?: boolean; stagedPaths?: string[]; freshStagedPaths?: string[]; pendingStage?: PendingSuggestionStage; suggestionJobStatus?: string; operatorFlow?: boolean; directWorkAhead?: boolean; browserLocks?: ReturnType<typeof testBrowserLocks>; stagePaths?: (paths: string[]) => Promise<StageResponse> } = {},
) {
  const notify = vi.fn();
  const setPendingSuggestionStage = vi.fn();
  const enqueue = vi.fn((_paths: string[], callbacks?: { onSuccess?: (response: StageResponse) => void; onSettled?: () => void }) => {
    if (!options.holdStage) callbacks?.onSettled?.();
  });
  const stageBatcher = { scopeKey: repositoryId, enqueue, dispose: vi.fn() } as unknown as StageBatcher<StageResponse>;
  const queryClient = createTestQueryClient();
  if (options.suggestionJobStatus) {
    queryClient.setQueryData(messageSessionKey(repositoryId), {
      generation: 1, phase: "idle", jobID: "active-job", initialMessage: "", selectedContextIDs: [], note: "",
    });
    queryClient.setQueryData(["commit-message", "job", repositoryId, "active-job"], create(StagedMessageJobSchema, {
      id: "active-job", repositoryId, snapshot: { digest: "active-digest", repositoryId, files: [{ path: "current.go" }] },
      snapshotDigest: "active-digest", status: options.suggestionJobStatus,
    }));
  }

  let queueWriteAcknowledged = false;
  vi.mocked(listWorktreeSuggestionQueue).mockImplementation(async () => {
    if (options.holdQueueRefresh && queueWriteAcknowledged) return new Promise(() => {});
    return queueState.current;
  });
  vi.mocked(queueWorktreeSelection).mockImplementation(async input => {
    const selection = create(QueuedWorktreeSelectionSchema, {
      selectionId: input.selectionId,
      repositoryId,
      source: input.source,
      paths: input.paths,
      snapshotDigest: `digest-${input.selectionId}`,
      state: QueuedWorktreeSelectionState.QUEUED,
    });
    const entry = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry(input.selectionId, input.paths, input.preserveStagedCommitHead ? WorktreeSuggestionQueueState.STAGED : WorktreeSuggestionQueueState.QUEUED),
      selectionSource: input.source,
      mode: input.startSuggestionMode ?? StagedMessageMode.UNSPECIFIED,
      backgroundStageAuthorized: input.authorizeBackgroundStage === true,
    });
    const entries = input.preserveStagedCommitHead
      ? [entry, ...queueState.current.entries]
      : [...queueState.current.entries, entry];
    queueState.current = queue(entries, queueState.current.revision + 1n);
    queueWriteAcknowledged = true;
    return selection;
  });
  vi.mocked(extendQueuedSelection).mockImplementation(async input => {
    const head = queueState.current.entries.find(entry => entry.selectionId === input.selectionId);
    if (!head) throw new Error("open selection disappeared");
    const paths = [...new Set([...head.paths, ...input.paths])];
    queueState.current = queue([create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry(input.selectionId, paths), mode: input.startSuggestionMode ?? StagedMessageMode.UNSPECIFIED,
    })], queueState.current.revision + 1n);
    queueWriteAcknowledged = true;
    return { selectionId: input.selectionId, snapshotDigest: input.expectedSnapshotDigest, paths } as Awaited<ReturnType<typeof extendQueuedSelection>>;
  });
  vi.mocked(startQueuedSelection).mockImplementation(async input => {
    const current = queueState.current.entries.map(entry => entry.selectionId === input.selectionId
      ? create(WorktreeSuggestionQueueEntrySchema, {
        ...entry,
        jobId: `job-${input.selectionId}`,
        requestKey: input.requestKey,
        mode: input.mode,
        state: entry.state === WorktreeSuggestionQueueState.STAGED ? WorktreeSuggestionQueueState.STAGED : entry.state,
      })
      : entry);
    queueState.current = queue(current, queueState.current.revision + 1n);
    return {} as Awaited<ReturnType<typeof startQueuedSelection>>;
  });
  vi.mocked(updateWorktreeSuggestionQueueEntry).mockImplementation(async input => {
    const entries = queueState.current.entries.map(entry => entry.id === input.entryId
      ? create(WorktreeSuggestionQueueEntrySchema, { ...entry, state: input.state })
      : entry);
    queueState.current = queue(entries, queueState.current.revision + 1n);
    return { queue: queueState.current } as Awaited<ReturnType<typeof updateWorktreeSuggestionQueueEntry>>;
  });

  vi.stubGlobal("navigator", { locks: options.browserLocks ?? testBrowserLocks() } as unknown as Navigator);

  renderWithProviders(options.directWorkAhead
    ? <DirectWorkAheadHarness notify={notify} setPendingSuggestionStage={setPendingSuggestionStage} stageBatcher={stageBatcher} stagedPaths={options.stagedPaths ?? []} />
    : options.operatorFlow
    ? <OperatorFlowHarness notify={notify} stageBatcher={stageBatcher} stagePaths={options.stagePaths} stagedPaths={options.stagedPaths ?? []} />
    : <Harness notify={notify} setPendingSuggestionStage={setPendingSuggestionStage} stageBatcher={stageBatcher} stagePaths={options.stagePaths} stagedPaths={options.stagedPaths ?? []} freshStagedPaths={options.freshStagedPaths} pendingStage={options.pendingStage} />, { queryClient });
  return { notify, setPendingSuggestionStage, stageBatcher, queueState, queryClient };
}

beforeEach(() => {
  vi.mocked(listWorktreeSuggestionQueue).mockReset();
  vi.mocked(queueWorktreeSelection).mockReset();
  vi.mocked(extendQueuedSelection).mockReset();
  vi.mocked(finalizeQueuedSelection).mockReset();
  vi.mocked(getMessageJob).mockReset();
  vi.mocked(retireWorktreeSuggestionQueueHead).mockReset();
  vi.mocked(startQueuedSelection).mockReset();
  vi.mocked(updateWorktreeSuggestionQueueEntry).mockReset();
});

afterEach(() => vi.unstubAllGlobals());

describe("worktree suggestion queue admission", () => {
  it("surfaces the durable Queue receipt and releases the flow lock while refresh is pending", async () => {
    const locks = testBrowserLocks();
    const { notify, setPendingSuggestionStage } = renderHarness(queue(), undefined, {
      holdQueueRefresh: true,
      browserLocks: locks,
      pendingStage: {
        repoId: repositoryId,
        hold: { state: "drafting", paths: ["current.go"] },
        paths: ["next.go"],
        queuedConflicts: [],
        activeHeadSelectionId: "active-head",
        onSuccess: vi.fn(),
      },
    });

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      paths: ["next.go"], startSuggestionMode: StagedMessageMode.QUICK, authorizeBackgroundStage: true,
    })));
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      tone: "success", title: "Quick suggestion queued",
      message: expect.stringContaining("next.go"),
    })));
    expect(setPendingSuggestionStage).toHaveBeenCalledWith(null);
    expect(locks.isActive(`gct.stageQueue.${repositoryId}.mutation`)).toBe(false);
  });

  it("submits an independent Quick group without a queue preflight and surfaces the owner's overlap decision", async () => {
    const { notify, queryClient } = renderHarness(queue([], 1n));
    await waitFor(() => expect(queryClient.getQueryData(["worktree-suggestion-queue", repositoryId])).toBeDefined());
    vi.mocked(listWorktreeSuggestionQueue).mockClear();
    vi.mocked(queueWorktreeSelection).mockRejectedValueOnce(new ConnectError("a path already belongs to another active queue entry", Code.AlreadyExists));

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      tone: "warning", title: "Files belong to another queued group",
    })));
    const [writeOrder] = vi.mocked(queueWorktreeSelection).mock.invocationCallOrder;
    expect(vi.mocked(listWorktreeSuggestionQueue).mock.invocationCallOrder.filter(order => order < writeOrder!)).toHaveLength(0);
    expect(queueWorktreeSelection).toHaveBeenCalledTimes(1);
  });

  it("accepts newer draft observations at the same queue revision", async () => {
    const initial = selectionEntry("follow-up", ["next.go"]);
    initial.jobId = "job";
    initial.suggestionStatus = "running";
    initial.suggestionObservedUnixNanos = 1n;
    const { queryClient, queueState } = renderHarness(queue([initial], 7n));
    const key = ["worktree-suggestion-queue", repositoryId];
    await waitFor(() => expect(queryClient.getQueryData(key)).toBeDefined());
    queueState.current = queue([{ ...initial, suggestionStatus: "succeeded", suggestionObservedUnixNanos: 2n }], 7n);
    await act(async () => queryClient.invalidateQueries({ queryKey: key }));
    expect(queryClient.getQueryData<typeof queueState.current>(key)?.entries[0]?.suggestionStatus).toBe("succeeded");
    queueState.current = queue([initial], 7n);
    await act(async () => queryClient.invalidateQueries({ queryKey: key }));
    expect(queryClient.getQueryData<typeof queueState.current>(key)?.entries[0]?.suggestionStatus).toBe("succeeded");
  });

  it("replays the same Quick admission when the response is lost", async () => {
    const { stageBatcher, notify } = renderHarness(queue());
    vi.mocked(queueWorktreeSelection).mockRejectedValueOnce(new ConnectError("reply lost", Code.Unavailable));
    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({ title: "Quick submission confirmed", message: expect.stringContaining("The original group was saved and authorized for Quick.") })));
    const attempts = vi.mocked(queueWorktreeSelection).mock.calls;
    expect(attempts).toHaveLength(2);
    expect(attempts[0]).toEqual(attempts[1]);
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(startQueuedSelection).not.toHaveBeenCalled();
  });

  it.each([
    { confirmed: true, retryCode: Code.DeadlineExceeded },
    { confirmed: false, retryCode: Code.DeadlineExceeded },
    { confirmed: false, retryCode: Code.PermissionDenied },
  ])("resolves lost Quick replies using the durable receipt ($confirmed, $retryCode)", async ({ confirmed, retryCode }) => {
    const { notify, stageBatcher } = renderHarness(queue());
    vi.mocked(queueWorktreeSelection)
      .mockRejectedValueOnce(new ConnectError("first reply lost", Code.Unavailable))
      .mockRejectedValueOnce(new ConnectError("retry failed", retryCode));
    vi.mocked(confirmWorktreeSelectionAdmission).mockResolvedValueOnce(confirmed);
    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      title: confirmed ? "Quick submission confirmed" : "Could not confirm queue save",
    })));
    const attempts = vi.mocked(queueWorktreeSelection).mock.calls;
    expect(attempts).toHaveLength(2);
    expect(attempts[0]).toEqual(attempts[1]);
    expect(confirmWorktreeSelectionAdmission).toHaveBeenCalledWith(repositoryId, attempts[0]?.[0].selectionId);
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(startQueuedSelection).not.toHaveBeenCalled();
  });

  it.each([true, false])("reuses the original Quick identity when an operator repeats an unconfirmed submission (receipt found: %s)", async (confirmed) => {
    const { notify } = renderHarness(queue());
    const unavailable = new ConnectError("reply lost", Code.Unavailable);
    vi.mocked(queueWorktreeSelection).mockRejectedValueOnce(unavailable).mockRejectedValueOnce(unavailable);
    vi.mocked(confirmWorktreeSelectionAdmission).mockResolvedValueOnce(false).mockResolvedValueOnce(confirmed);
    const submit = screen.getByRole("button", { name: "Direct Queue + Quick" });

    fireEvent.click(submit);
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({ title: "Could not confirm queue save" })));
    fireEvent.click(submit);
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      title: "Quick submission confirmed",
      message: expect.stringContaining("The original group was saved and authorized for Quick."),
    })));

    const attempts = vi.mocked(queueWorktreeSelection).mock.calls;
    expect(attempts).toHaveLength(confirmed ? 2 : 3);
    const selectionId = attempts[0]?.[0].selectionId;
    expect(attempts.map(([request]) => request.selectionId)).toEqual(attempts.map(() => selectionId));
    expect(confirmWorktreeSelectionAdmission).toHaveBeenNthCalledWith(2, repositoryId, selectionId);
  });

  it("authorizes server staging and drafting without browser dispatch", async () => {
    const stagedPaths: string[] = [];
    const { stageBatcher, queueState, queryClient } = renderHarness(queue(), undefined, { directWorkAhead: true, holdStage: true, stagedPaths });
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));

    fireEvent.click(screen.getByTestId("selection-queue-work-ahead"));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      paths: ["next.go"], startSuggestionMode: StagedMessageMode.QUICK, authorizeBackgroundStage: true,
    })));
    const accepted = queueState.current.entries[0];
    if (!accepted) throw new Error("The queue admission receipt is missing.");
    expect(accepted).toMatchObject({ backgroundStageAuthorized: true, state: WorktreeSuggestionQueueState.QUEUED });
    stagedPaths.push("next.go");
    queueState.current = queue([create(WorktreeSuggestionQueueEntrySchema, {
      ...accepted, state: WorktreeSuggestionQueueState.STAGED,
    })], queueState.current.revision + 1n);
    await act(async () => queryClient.invalidateQueries({ queryKey: ["worktree-suggestion-queue", repositoryId] }));
    expect(queryClient.getQueryData<typeof queueState.current>(["worktree-suggestion-queue", repositoryId])?.entries[0]?.state)
      .toBe(WorktreeSuggestionQueueState.STAGED);
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(finalizeQueuedSelection).not.toHaveBeenCalled();
    expect(startQueuedSelection).not.toHaveBeenCalled();
  });

  it("keeps a successful stage transition when suggestion admission finishes afterward", async () => {
    const first = selectionEntry("first", ["next.go"]);
    const queueState = { current: queue([first], 4n) };
    const stagedPaths: string[] = [];
    const { stageBatcher } = renderHarness(queueState.current, queueState, { holdStage: true, stagedPaths });
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    let finishAdmission!: () => void;
    vi.mocked(startQueuedSelection).mockImplementationOnce(async request => {
      await new Promise<void>(resolve => { finishAdmission = resolve; });
      queueState.current = queue(queueState.current.entries.map(entry => entry.selectionId === request.selectionId
        ? create(WorktreeSuggestionQueueEntrySchema, {
          ...entry,
          jobId: `job-${request.selectionId}`,
          requestKey: request.requestKey,
          mode: request.mode,
        })
        : entry), queueState.current.revision + 1n);
      return {} as Awaited<ReturnType<typeof startQueuedSelection>>;
    });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    fireEvent.click(screen.getByRole("button", { name: "Start all queued suggestions" }));
    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledTimes(1));

    const callbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!callbacks) throw new Error("staging callbacks were not captured");
    stagedPaths.push("next.go");
    callbacks.onSuccess?.({ success: true, staged: ["next.go"] } as StageResponse);
    callbacks.onSettled?.();
    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({
      entryId: "first",
      state: WorktreeSuggestionQueueState.STAGED,
    })));
    expect(queueState.current.entries[0]?.state).toBe(WorktreeSuggestionQueueState.STAGED);

    await act(async () => finishAdmission());
    await waitFor(() => expect(queueState.current.entries[0]).toMatchObject({
      state: WorktreeSuggestionQueueState.STAGED,
      jobId: "job-first",
    }));
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({
      entryId: "first",
      state: WorktreeSuggestionQueueState.STAGED,
    }));
  });

  it("uses server-settled staging without replaying it from the browser", async () => {
    const first = selectionEntry("first", ["next.go"]);
    const queueState = { current: queue([first], 4n) };
    const { stageBatcher, notify } = renderHarness(queueState.current, queueState, { holdStage: true, freshStagedPaths: ["next.go"] });
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));

    const callbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!callbacks) throw new Error("staging callbacks were not captured");
    queueState.current = queue([create(WorktreeSuggestionQueueEntrySchema, {
      ...first, state: WorktreeSuggestionQueueState.STAGED,
    })], 5n);
    callbacks.onSuccess?.({ success: true, staged: ["next.go"] } as StageResponse);
    callbacks.onSettled?.();

    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({ title: "Next commit selection staged" })));
    expect(updateWorktreeSuggestionQueueEntry).not.toHaveBeenCalled();
  });

  it("carries visible desktop multi-file selection through authorized Quick queue capture", async () => {
    const { stageBatcher, queueState } = renderHarness(queue(), undefined, {
      directWorkAhead: true,
      holdStage: true,
      stagedPaths: ["current.go"],
    });
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));

    fireEvent.click(screen.getByRole("button", { name: "Clear selected files" }));
    fireEvent.click(screen.getByRole("button", { name: "Select files" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select next.go" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select later.go" }));
    fireEvent.click(screen.getByTestId("selection-queue-work-ahead"));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      paths: ["next.go", "later.go"], startSuggestionMode: StagedMessageMode.QUICK,
    })));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source: WorktreeSelectionSource.INDEX_TO_WORKTREE,
      paths: ["next.go", "later.go"],
    }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(queueState.current.entries.some(entry => entry.paths.join(",") === "next.go,later.go")).toBe(true);
  });

  it("queues two authorized Quick groups for server staging without blocking either admission", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { queueState, stageBatcher } = renderHarness(queue(), undefined, {
      holdStage: true,
      stagedPaths: ["current.go"],
      directWorkAhead: true,
    });

    // The first admission also anchors the existing index. Wait for the
    // requested path, so an anchor alone cannot satisfy either assertion.
    fireEvent.click(screen.getByTestId("selection-queue-work-ahead"));
    await waitFor(() => expect(queueState.current.entries.map(entry => entry.paths)).toEqual([
      ["current.go"], ["next.go"],
    ]));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Select later group" }));
    fireEvent.click(screen.getByTestId("selection-queue-work-ahead"));
    await waitFor(() => expect(queueState.current.entries.map(entry => entry.paths)).toEqual([
      ["current.go"], ["next.go"], ["later.go"],
    ]));
    expect(queueWorktreeSelection).toHaveBeenCalledTimes(3);
    expect(vi.mocked(queueWorktreeSelection).mock.calls.filter(([input]) => input.source === source)
      .every(([input]) => input.startSuggestionMode === StagedMessageMode.QUICK && input.authorizeBackgroundStage)).toBe(true);
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("anchors the current commit and authorizes Quick for a selected tail through one work-ahead action", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { queueState, stageBatcher } = renderHarness(queue(), undefined, { stagedPaths: ["current.go"] });

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(2));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(1, expect.objectContaining({
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["current.go"],
      preserveStagedCommitHead: true,
    }));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({
      source,
      paths: ["next.go"],
    }));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(queueState.current.entries[0]).toMatchObject({ paths: ["current.go"], state: WorktreeSuggestionQueueState.STAGED });
    expect(queueState.current.entries[1]).toMatchObject({ paths: ["next.go"], mode: StagedMessageMode.QUICK });
  });

  it("adds work behind a staged first queue group without duplicating its paths as a second head", async () => {
    const currentHead = selectionEntry("first-group", ["first.go"], WorktreeSuggestionQueueState.STAGED);
    const { queueState } = renderHarness(queue([currentHead], 2n), undefined, { stagedPaths: ["first.go"] });
    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("first-group:first.go"));
    vi.mocked(listWorktreeSuggestionQueue).mockClear();

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(1));
    const [writeOrder] = vi.mocked(queueWorktreeSelection).mock.invocationCallOrder;
    expect(vi.mocked(listWorktreeSuggestionQueue).mock.invocationCallOrder.filter((order) => order < (writeOrder ?? 0))).toHaveLength(1);
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source,
      paths: ["next.go"],
    }));
    expect(queueWorktreeSelection).not.toHaveBeenCalledWith(expect.objectContaining({
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["first.go"],
      preserveStagedCommitHead: true,
    }));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(queueState.current.entries.map(entry => entry.paths)).toEqual([["first.go"], ["next.go"]]);
  });

  it("does not recapture a just-staged queued head before its state receipt arrives", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const first = selectionEntry("first-group", ["first.go"], WorktreeSuggestionQueueState.QUEUED);
    const lockName = `gct.stageQueue.${repositoryId}.mutation`;
    const browserLocks = testBrowserLocks([lockName]);
    const { queueState, stageBatcher } = renderHarness(queue([first], 2n), undefined, { stagedPaths: ["first.go"], browserLocks });

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(1));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source,
      paths: ["next.go"],
    }));
    expect(queueWorktreeSelection).not.toHaveBeenCalledWith(expect.objectContaining({
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["first.go"],
      preserveStagedCommitHead: true,
    }));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(queueState.current.entries.map(entry => entry.paths)).toEqual([["first.go"], ["next.go"]]);
    await act(async () => browserLocks.release(lockName));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("preserves only unrelated staged files when a queued head already owns part of the index", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const first = selectionEntry("first-group", ["first.go"], WorktreeSuggestionQueueState.QUEUED);
    const lockName = `gct.stageQueue.${repositoryId}.mutation`;
    const browserLocks = testBrowserLocks([lockName]);
    const { queueState, stageBatcher } = renderHarness(queue([first], 2n), undefined, {
      stagedPaths: ["first.go", "unrelated.go"],
      browserLocks,
    });

    fireEvent.click(screen.getByRole("button", { name: "Direct Queue + Quick" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(2));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(1, expect.objectContaining({
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["unrelated.go"],
      preserveStagedCommitHead: true,
    }));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({
      source,
      paths: ["next.go"],
    }));
    expect(queueState.current.entries.map(entry => entry.paths)).toEqual([
      ["unrelated.go"],
      ["first.go"],
      ["next.go"],
    ]);
    await act(async () => browserLocks.release(lockName));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("keeps a selection immutable while its suggestion start is awaiting admission", async () => {
    const firstTail = selectionEntry("first", ["first.go"]);
    const { queueState } = renderHarness(queue([firstTail], 4n));
    vi.mocked(startQueuedSelection).mockImplementation(() => new Promise(() => {}));

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("first:first.go"));
    fireEvent.click(screen.getByRole("button", { name: "Start first tail suggestion" }));
    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source,
      paths: ["next.go"],
    })));

    expect(extendQueuedSelection).not.toHaveBeenCalled();
    expect(queueState.current.entries.map(entry => entry.paths)).toEqual([["first.go"], ["next.go"]]);
  });

  it("keeps a Queue-only group separate while a Quick group is awaiting server staging", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher, queueState, queryClient } = renderHarness(queue(), undefined, {
      holdStage: true,
      stagedPaths: ["current.go"],
      suggestionJobStatus: "dispatching",
      operatorFlow: true,
    });

    fireEvent.click(screen.getByRole("button", { name: "Stage next group" }));
    expect(await screen.findByRole("dialog", { name: "Queue these files while the suggestion runs?" })).toBeInTheDocument();
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("stage-during-suggestion-queue-and-start-quick"));

    await waitFor(() => expect(vi.mocked(queueWorktreeSelection)).toHaveBeenCalledTimes(2));
    expect(vi.mocked(queueWorktreeSelection)).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK })));
    expect(startQueuedSelection).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Stage another group" }));
    expect(await screen.findByRole("dialog", { name: "Queue these files while the suggestion runs?" })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("stage-during-suggestion-queue"));
    await waitFor(() => expect(queueState.current.entries).toHaveLength(3));
    expect(queueWorktreeSelection).toHaveBeenCalledTimes(3);
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(queueState.current.entries[2]?.paths).toEqual(["later.go"]);

    expect(queueState.current.entries[0]).toMatchObject({ selectionSource: WorktreeSelectionSource.HEAD_TO_INDEX, state: WorktreeSuggestionQueueState.STAGED });
    expect(queueState.current.entries[1]).toMatchObject({ backgroundStageAuthorized: true, state: WorktreeSuggestionQueueState.QUEUED });
    expect(queueState.current.entries[2]).toMatchObject({ backgroundStageAuthorized: false, state: WorktreeSuggestionQueueState.QUEUED });
    expect(queryClient.getQueryData(["commit-message", "job", repositoryId, "active-job"])).toMatchObject({ status: "dispatching" });
    expect(startQueuedSelection).not.toHaveBeenCalled();
  });

  it.each([
    ["dispatching", "drafting"],
    ["awaiting_input", "drafting"],
    ["awaiting_provider", "waiting"],
    ["future_state", "unknown"],
  ])(
    "routes staging through the safety confirmation while the current suggestion is %s",
    async (suggestionJobStatus, holdState) => {
      const { stageBatcher, setPendingSuggestionStage } = renderHarness(queue(), undefined, {
        stagedPaths: ["current.go"],
        suggestionJobStatus,
      });

      fireEvent.click(screen.getByRole("button", { name: "Request stage next group" }));

      await waitFor(() => expect(setPendingSuggestionStage).toHaveBeenCalledWith(expect.objectContaining({
        hold: expect.objectContaining({ state: holdState, paths: ["current.go"] }),
        paths: ["next.go"],
      })));
      expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    },
  );

  it("serializes a confirmed stage override with queue edits across tabs", async () => {
    const browserLocks = testBrowserLocks();
    const stagePaths = vi.fn(async (paths: string[]) => {
      expect(browserLocks.isActive("gct.stageQueue.repo-1.mutation")).toBe(true);
      return { success: true, staged: paths } as StageResponse;
    });
    renderHarness(queue(), undefined, {
      operatorFlow: true,
      stagedPaths: ["current.go"],
      suggestionJobStatus: "dispatching",
      browserLocks,
      stagePaths,
    });

    fireEvent.click(screen.getByRole("button", { name: "Stage next group" }));
    fireEvent.click(await screen.findByRole("button", { name: /^More/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Stage 1" }));

    await waitFor(() => expect(stagePaths).toHaveBeenCalledWith(["next.go"], "repo-1"));
  });

  it("anchors the active staged commit before the first tail and stages the tail without broadening commit admission", async () => {
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const stagedPaths = ["current.go"];
    const browserLocks = testBrowserLocks();
    const stagePaths = vi.fn(async (paths: string[]) => {
      expect(browserLocks.isActive("gct.stageQueue.repo-1.mutation")).toBe(true);
      stagedPaths.push(...paths);
      return { success: true, staged: paths } as StageResponse;
    });
    const pendingStage: PendingSuggestionStage = {
      repoId: repositoryId,
      hold: { state: "drafting", paths: ["current.go"] },
      paths: ["next.go"],
      queuedConflicts: [],
      activeHeadSelectionId: "active-head",
      onSuccess: vi.fn(),
    };
    const { stageBatcher, queueState } = renderHarness(queue(), undefined, {
      stagedPaths,
      pendingStage,
      browserLocks,
      stagePaths,
    });

    fireEvent.click(screen.getByRole("button", { name: "Queue pending staged suggestion" }));
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(2));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(1, expect.objectContaining({
      selectionId: "active-head",
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["current.go"],
      preserveStagedCommitHead: true,
    }));
    expect(queueWorktreeSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({
      source,
      paths: ["next.go"],
    }));
    await waitFor(() => expect(stagePaths).toHaveBeenCalledWith(["next.go"], "repo-1"));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();

    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalled());
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({ entryId: queueState.current.entries[1]?.id, state: WorktreeSuggestionQueueState.STAGED }));
    await waitFor(() => expect(queueState.current.entries[1]?.state).toBe(WorktreeSuggestionQueueState.STAGED));
    const readiness = inspectQueueCommitReadiness(queueState.current.entries.map(toQueuedStageSelection), ["current.go", "next.go"]);
    expect(readiness).toMatchObject({ ready: true, target: { entryId: "active-head", snapshotDigest: "digest-active-head" } });
  });

  it("deduplicates paths and keeps later files in the same open selection", async () => {
    const { notify, setPendingSuggestionStage } = renderHarness(queue());

    fireEvent.click(screen.getByRole("button", { name: "Queue first group" }));
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(1));
    const firstAdmission = vi.mocked(queueWorktreeSelection).mock.calls[0]?.[0];
    expect(firstAdmission).toMatchObject({ repositoryId, source, paths: ["a.go", "b.go"] });
    expect(screen.getByTestId("queue")).toHaveTextContent(`${firstAdmission?.selectionId}:a.go,b.go`);

    fireEvent.click(screen.getByRole("button", { name: "Add to open group" }));
    await waitFor(() => expect(extendQueuedSelection).toHaveBeenCalledTimes(1));
    expect(extendQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: firstAdmission?.selectionId,
      expectedSnapshotDigest: `digest-${firstAdmission?.selectionId}`,
      paths: ["c.go"],
    });
    expect(queueWorktreeSelection).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("queue")).toHaveTextContent(`${firstAdmission?.selectionId}:a.go,b.go,c.go`);
    expect(notify).toHaveBeenLastCalledWith(expect.objectContaining({ tone: "success", title: "Added to queued selection" }));
    expect(setPendingSuggestionStage).toHaveBeenLastCalledWith(null);
  });

  it("preserves a new group separately when another tab has claimed the open selection", async () => {
    const open = selectionEntry("open", ["first.go"]);
    const { queueState } = renderHarness(queue([open], 4n));
    vi.mocked(extendQueuedSelection).mockRejectedValue(queueConflictError("queued selection suggestion start is in progress: worktree suggestion queue conflict", WorktreeSuggestionQueueConflict_Kind.SUGGESTION_START_IN_PROGRESS));

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      repositoryId,
      source,
      paths: ["next.go"],
    })));
    expect(extendQueuedSelection).toHaveBeenCalledTimes(1);
    expect(queueState.current.entries.map(entry => entry.paths)).toEqual([["first.go"], ["next.go"]]);
  });

  it("does not append a duplicate selection for a non-claim extension conflict", async () => {
    const open = selectionEntry("open", ["first.go"]);
    const { notify, queueState } = renderHarness(queue([open], 4n));
    vi.mocked(extendQueuedSelection).mockRejectedValue(new ConnectError("captured selection digest changed", Code.Aborted));

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));

    await waitFor(() => expect(extendQueuedSelection).toHaveBeenCalledTimes(1));
    expect(queueWorktreeSelection).not.toHaveBeenCalled();
    expect(queueState.current.entries).toHaveLength(1);
    expect(notify).toHaveBeenCalledWith(expect.objectContaining({ title: "Could not save queued selection" }));
  });

  it("refuses a path already owned by a staged group without creating another selection", async () => {
    const occupied = selectionEntry("staged-group", ["owned.go"], WorktreeSuggestionQueueState.STAGED);
    const { notify } = renderHarness(queue([occupied], 3n));

    fireEvent.click(screen.getByRole("button", { name: "Queue owned file" }));

    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      tone: "warning",
      title: "Files belong to another queued group",
    })));
    expect(queueWorktreeSelection).not.toHaveBeenCalled();
    expect(extendQueuedSelection).not.toHaveBeenCalled();
    expect(screen.getByTestId("queue")).toHaveTextContent("staged-group:owned.go");
  });

  it("stages a new independent group before suggestion admission for the staged head", async () => {
    const activeHead = create(WorktreeSuggestionQueueEntrySchema, {
      id: "active-head",
      repositoryId,
      snapshotDigest: "digest-active-head",
      paths: ["current.go"],
      state: WorktreeSuggestionQueueState.STAGED,
      selectionSource: source,
      createdAt: "2026-12-08T00:00:00Z",
    });
    vi.stubGlobal("navigator", {
      locks: { request: (_name: string, _options: unknown, run: () => unknown) => Promise.resolve(run()) },
    } as unknown as Navigator);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher } = renderHarness(queue([activeHead], 4n), undefined, { stagedPaths: ["current.go"] });

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));

    await waitFor(() => expect(finalizeQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: expect.any(String),
      expectedSnapshotDigest: expect.any(String),
    }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ paths: ["next.go"] }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    expect(screen.getByTestId("queue")).toHaveTextContent("active-head:current.go");
    expect(screen.getByTestId("queue")).toHaveTextContent(/next\.go/);
  });

  it("authorizes Quick from the active-suggestion handoff using the captured tail", async () => {
    const pendingStage: PendingSuggestionStage = {
      repoId: repositoryId,
      hold: { state: "drafting", paths: ["current.go"] },
      paths: ["next.go"],
      queuedConflicts: [],
      activeHeadSelectionId: "active-head-selection",
      onSuccess: vi.fn(),
    };
    const { queueState } = renderHarness(queue(), undefined, {
      holdStage: true,
      stagedPaths: ["current.go"],
      pendingStage,
    });

    fireEvent.click(screen.getByRole("button", { name: "Queue and start Quick for pending files" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      selectionId: "active-head-selection",
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["current.go"],
      preserveStagedCommitHead: true,
    })));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    const startedSelectionId = queueState.current.entries[1]?.selectionId;
    expect(startedSelectionId).not.toBe("active-head-selection");
    expect(queueState.current.entries[0]).toMatchObject({ id: "active-head-selection", state: WorktreeSuggestionQueueState.STAGED });
    expect(queueState.current.entries[1]).toMatchObject({
      selectionId: startedSelectionId,
      paths: ["next.go"],
      mode: StagedMessageMode.QUICK,
    });
  });

  it("authorizes Quick for the confirmed tail while another tab holds the stage lock", async () => {
    vi.mocked(getMessageJob).mockResolvedValue({ applicable: true } as Awaited<ReturnType<typeof getMessageJob>>);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const pendingStage: PendingSuggestionStage = {
      repoId: repositoryId,
      hold: { state: "drafting", paths: ["current.go"] },
      paths: ["next.go"],
      queuedConflicts: [],
      activeHeadSelectionId: "active-head-selection",
      onSuccess: vi.fn(),
    };
    const locks = testBrowserLocks();
    const requestLock = vi.spyOn(locks, "request");
    let releaseHeldLock: (() => void) | undefined;
    const heldStageLock = locks.request(`gct.stageQueue.${repositoryId}.mutation`, {}, () => new Promise<void>(resolve => {
      releaseHeldLock = resolve;
    }));
    await waitFor(() => expect(releaseHeldLock).toBeTypeOf("function"));
    const { queueState, stageBatcher } = renderHarness(queue(), undefined, {
      holdStage: true,
      stagedPaths: ["current.go"],
      pendingStage,
      browserLocks: locks,
    });

    fireEvent.click(screen.getByRole("button", { name: "Queue and start Quick for pending files" }));

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      selectionId: "active-head-selection",
      source: WorktreeSelectionSource.HEAD_TO_INDEX,
      paths: ["current.go"],
      preserveStagedCommitHead: true,
    })));
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source,
      paths: ["next.go"],
    })));
    expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({ startSuggestionMode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalled();
    const start = queueState.current.entries[1];
    expect(start?.selectionId).not.toBe("active-head-selection");
    expect(queueState.current.entries[0]).toMatchObject({ id: "active-head-selection", state: WorktreeSuggestionQueueState.STAGED });
    expect(vi.mocked(queueWorktreeSelection)).toHaveBeenCalledTimes(2);
    expect(vi.mocked(queueWorktreeSelection).mock.calls[1]?.[0].paths).toEqual(["next.go"]);
    expect(queueState.current.entries[1]).toMatchObject({
      selectionId: start?.selectionId,
      snapshotDigest: start?.snapshotDigest,
      paths: ["next.go"],
      mode: StagedMessageMode.QUICK,
    });
    expect(requestLock).toHaveBeenCalledWith(
      `gct.stageQueue.${repositoryId}.mutation`,
      expect.objectContaining({ mode: "exclusive" }),
      expect.any(Function),
    );
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    releaseHeldLock?.();
    await heldStageLock;
    expect(finalizeQueuedSelection).not.toHaveBeenCalled();
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("saves a new group immediately when an in-flight stage owns the queue lock", async () => {
    const activeHead = selectionEntry("active-head", ["current.go"], WorktreeSuggestionQueueState.QUEUED);
    const request = vi.fn((_name: string, options: { ifAvailable?: boolean }, run: () => unknown) =>
      options.ifAvailable ? Promise.resolve(undefined) : Promise.resolve(run()),
    );
    const { queueState } = renderHarness(queue([activeHead], 4n));
    vi.stubGlobal("navigator", {
      locks: { request },
    } as unknown as Navigator);
    expect(navigator.locks.request).toBe(request);

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));

    await waitFor(() => expect(request).toHaveBeenCalled());
    expect(request.mock.calls[0]?.[1]).toMatchObject({ ifAvailable: true });
    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledWith(expect.objectContaining({
      source,
      paths: ["next.go"],
    })));
    expect(extendQueuedSelection).not.toHaveBeenCalled();
    await waitFor(() => expect(queueState.current.entries).toHaveLength(2));
    expect(screen.getByTestId("queue")).toHaveTextContent("active-head:current.go");
    expect(screen.getByTestId("queue")).toHaveTextContent(/next\.go/);
  });

  it("rebases a stage-state write after a concurrent queue append and continues draining", async () => {
    const head = selectionEntry("active-head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const first = selectionEntry("first-tail", ["first.go"]);
    const second = selectionEntry("concurrent-tail", ["second.go"]);
    const queueState = { current: queue([head, first], 4n) };
    const stagedPaths = ["current.go"];
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher } = renderHarness(queueState.current, queueState, {
      holdStage: true,
      stagedPaths,
    });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledTimes(1));

    let conflicted = false;
    vi.mocked(updateWorktreeSuggestionQueueEntry).mockImplementation(async input => {
      if (!conflicted) {
        conflicted = true;
        queueState.current = queue([...queueState.current.entries, second], queueState.current.revision + 1n);
        throw queueConflictError("queue snapshot changed: worktree suggestion queue conflict", WorktreeSuggestionQueueConflict_Kind.QUEUE_SNAPSHOT_CHANGED);
      }
      const entries = queueState.current.entries.map(entry => entry.id === input.entryId
        ? create(WorktreeSuggestionQueueEntrySchema, { ...entry, state: input.state })
        : entry);
      queueState.current = queue(entries, queueState.current.revision + 1n);
      return { queue: queueState.current } as Awaited<ReturnType<typeof updateWorktreeSuggestionQueueEntry>>;
    });

    const firstCallbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!firstCallbacks) throw new Error("first staging callbacks were not captured");
    stagedPaths.push("first.go");
    firstCallbacks.onSuccess?.({ success: true, staged: ["first.go"] } as StageResponse);
    firstCallbacks.onSettled?.();

    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledTimes(2));
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledTimes(2);
    expect(stageBatcher.enqueue).toHaveBeenNthCalledWith(2, ["second.go"], expect.any(Object));
    expect(queueState.current.entries.map(entry => [entry.id, entry.state])).toEqual([
      ["active-head", WorktreeSuggestionQueueState.STAGED],
      ["first-tail", WorktreeSuggestionQueueState.STAGED],
      ["concurrent-tail", WorktreeSuggestionQueueState.QUEUED],
    ]);
  });

  it("does not replay a semantic queue conflict as a revision race", async () => {
    const first = selectionEntry("first", ["first.go"]);
    const queueState = { current: queue([first], 4n) };
    const stagedPaths: string[] = [];
    const { stageBatcher } = renderHarness(queueState.current, queueState, { holdStage: true, stagedPaths });
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    vi.mocked(updateWorktreeSuggestionQueueEntry).mockRejectedValue(new ConnectError("queue transition is not valid from the current state", Code.Aborted));

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledTimes(1));
    const callbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!callbacks) throw new Error("staging callbacks were not captured");
    stagedPaths.push("first.go");
    callbacks.onSuccess?.({ success: true, staged: ["first.go"] } as StageResponse);
    callbacks.onSettled?.();

    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledTimes(1));
    expect(queueState.current.entries[0]?.state).toBe(WorktreeSuggestionQueueState.QUEUED);
    expect(stageBatcher.enqueue).toHaveBeenCalledTimes(1);
  });

  it.each([
    {
      name: "authoritative snapshot mismatch",
      error: queueConflictError("selected content does not match saved snapshot", WorktreeSuggestionQueueConflict_Kind.SAVED_SELECTION_MISMATCH),
      expected: WorktreeSuggestionQueueState.STALE,
    },
    {
      name: "temporary owner outage",
      error: new ConnectError("staged message storage is temporarily unavailable", Code.Unavailable),
      expected: WorktreeSuggestionQueueState.FAILED,
    },
  ])("classifies finalize failure as stale only for an authoritative mismatch: $name", async ({ error, expected }) => {
    const head = selectionEntry("head", ["next.go"]);
    vi.mocked(finalizeQueuedSelection).mockRejectedValue(error);
    const { stageBatcher } = renderHarness(queue([head]), undefined, { holdStage: true });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));

    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledTimes(1));
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({
      entryId: "head",
      state: expected,
    }));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("does not infer staleness from a failed suggestion applicability read", async () => {
    const jobEntry = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry("job-entry", ["next.go"]),
      selectionId: "",
      jobId: "job-entry-job",
      requestKey: "job-entry-request",
      mode: StagedMessageMode.QUICK,
    });
    vi.mocked(getMessageJob).mockRejectedValue(new ConnectError("selection changed while the temporary owner outage was reported", Code.Unavailable));
    const { stageBatcher } = renderHarness(queue([jobEntry]), undefined, { holdStage: true });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));

    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledTimes(1));
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({
      entryId: "job-entry",
      state: WorktreeSuggestionQueueState.FAILED,
    }));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("marks a suggestion-backed selection stale when the owner confirms it is inapplicable", async () => {
    const jobEntry = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry("job-entry", ["next.go"]),
      selectionId: "",
      jobId: "job-entry-job",
      requestKey: "job-entry-request",
      mode: StagedMessageMode.QUICK,
    });
    vi.mocked(getMessageJob).mockResolvedValue({
      applicable: false,
      applicabilityReason: "The saved file versions no longer match the Git index.",
    } as Awaited<ReturnType<typeof getMessageJob>>);
    const { stageBatcher } = renderHarness(queue([jobEntry]), undefined, { holdStage: true });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));

    await waitFor(() => expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledTimes(1));
    expect(updateWorktreeSuggestionQueueEntry).toHaveBeenCalledWith(expect.objectContaining({
      entryId: "job-entry",
      state: WorktreeSuggestionQueueState.STALE,
    }));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("freezes a queued group while its stage operation holds the repository lock", async () => {
    const activeHead = selectionEntry("active-head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher } = renderHarness(queue([activeHead], 4n), undefined, { holdStage: true, stagedPaths: ["current.go"] });

    fireEvent.click(screen.getByRole("button", { name: "Queue work-ahead group" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));

    fireEvent.click(screen.getByRole("button", { name: "Add to open group" }));
    await waitFor(() => expect(listWorktreeSuggestionQueue).toHaveBeenCalled());
    expect(extendQueuedSelection).not.toHaveBeenCalled();

    const callbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!callbacks) throw new Error("staging callbacks were not captured");
    callbacks.onSuccess?.({ success: true, staged: ["next.go"] } as StageResponse);
    callbacks.onSettled?.();

    await waitFor(() => expect(queueWorktreeSelection).toHaveBeenCalledTimes(2));
    expect(extendQueuedSelection).not.toHaveBeenCalled();
    expect(queueWorktreeSelection).toHaveBeenLastCalledWith(expect.objectContaining({ paths: ["b.go", "c.go"] }));
  });

  it("dispatches a queued follow-up when its staged head suggestion starts", async () => {
    const head = selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const followup = selectionEntry("followup", ["next.go"]);
    vi.stubGlobal("navigator", {
      locks: { request: (_name: string, _options: unknown, run: () => unknown) => Promise.resolve(run()) },
    } as unknown as Navigator);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher } = renderHarness(queue([head, followup], 4n), undefined, { stagedPaths: ["current.go"] });

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("head:current.go|followup:next.go"));
    fireEvent.click(screen.getByRole("button", { name: "Start head suggestion" }));

    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledWith(expect.objectContaining({
      repositoryId,
      selectionId: "head",
      requestKey: "start-head",
    })));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    expect(finalizeQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: "followup",
      expectedSnapshotDigest: "digest-followup",
    });
  });

  it("resumes a durable queued tail after the UI remounts with its head still staged", async () => {
    const head = selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const tail = selectionEntry("tail", ["next.go"]);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher } = renderHarness(queue([head, tail], 8n), undefined, {
      stagedPaths: ["current.go"],
    });

    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    expect(finalizeQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: "tail",
      expectedSnapshotDigest: "digest-tail",
    });
    expect(startQueuedSelection).not.toHaveBeenCalled();
  });

  it("lets the server own a Quick tail without consuming recovery for the next manual tail", async () => {
    const head = selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const quick = selectionEntry("quick", ["background.go"]);
    quick.backgroundStageAuthorized = true;
    const manual = selectionEntry("manual", ["manual.go"]);
    const { stageBatcher, queryClient, queueState } = renderHarness(queue([head, quick, manual], 8n), undefined, {
      stagedPaths: ["current.go"],
    });
    const key = ["worktree-suggestion-queue", repositoryId];
    await waitFor(() => expect(queryClient.getQueryData(key)).toBeDefined());
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
    expect(finalizeQueuedSelection).not.toHaveBeenCalled();

    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    queueState.current = queue([head, manual], 9n);
    await act(async () => queryClient.invalidateQueries({ queryKey: key }));

    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["manual.go"], expect.any(Object)));
    expect(finalizeQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: "manual",
      expectedSnapshotDigest: "digest-manual",
    });
  });

  it("resumes the exact next selection after commit retirement survives a browser remount", async () => {
    const nextHead = selectionEntry("next-head", ["next.go"]);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher, queryClient } = renderHarness(queue([nextHead], 9n, nextHead.id), undefined, {
      stagedPaths: [],
    });

    await waitFor(() => expect(queryClient.getQueryData(["worktree-suggestion-queue", repositoryId])).toMatchObject({ stageDispatchEntryId: nextHead.id }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    expect(finalizeQueuedSelection).toHaveBeenCalledWith({
      repositoryId,
      selectionId: "next-head",
      expectedSnapshotDigest: "digest-next-head",
    });
  });

  it("does not resume a tail when the saved head is no longer staged in the index", async () => {
    const head = selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const tail = selectionEntry("tail", ["next.go"]);
    const queueState = { current: queue([head, tail], 8n) };
    const { stageBatcher } = renderHarness(queueState.current, queueState, {
      stagedPaths: [],
    });

    await waitFor(() => expect(queueState.current.entries[0]?.state).toBe(WorktreeSuggestionQueueState.QUEUED));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("does not auto-retry a failed queued tail after remount", async () => {
    const head = selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED);
    const failedTail = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry("tail", ["next.go"], WorktreeSuggestionQueueState.FAILED),
      failureReason: "stage failed",
    });
    const { stageBatcher } = renderHarness(queue([head, failedTail], 8n), undefined, {
      stagedPaths: ["current.go"],
    });

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("tail:next.go"));
    expect(stageBatcher.enqueue).not.toHaveBeenCalled();
  });

  it("stages multiple independent tails and starts their suggestions while the head job remains pending", async () => {
    const head = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED),
      jobId: "job-head",
      requestKey: "request-head",
      mode: StagedMessageMode.QUICK,
    });
    const first = selectionEntry("first", ["first.go"]);
    const second = selectionEntry("second", ["second.go"]);
    vi.stubGlobal("navigator", {
      locks: { request: (_name: string, _options: unknown, run: () => unknown) => Promise.resolve(run()) },
    } as unknown as Navigator);
    vi.mocked(finalizeQueuedSelection).mockResolvedValue(create(QueuedWorktreeSelectionSchema, {
      state: QueuedWorktreeSelectionState.QUEUED,
    }));
    const { stageBatcher, queueState } = renderHarness(queue([head, first, second], 4n), undefined, {
      holdStage: true,
      stagedPaths: ["current.go"],
    });

    fireEvent.click(screen.getByRole("button", { name: "Stage next selection" }));
    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledTimes(1));
    expect(stageBatcher.enqueue).toHaveBeenNthCalledWith(1, ["first.go"], expect.any(Object));

    const firstCallbacks = vi.mocked(stageBatcher.enqueue).mock.calls[0]?.[1];
    if (!firstCallbacks) throw new Error("first staging callbacks were not captured");
    firstCallbacks.onSuccess?.({ success: true, staged: ["first.go"] } as StageResponse);
    firstCallbacks.onSettled?.();

    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledTimes(2));
    expect(stageBatcher.enqueue).toHaveBeenNthCalledWith(2, ["second.go"], expect.any(Object));
    const secondCallbacks = vi.mocked(stageBatcher.enqueue).mock.calls[1]?.[1];
    if (!secondCallbacks) throw new Error("second staging callbacks were not captured");
    secondCallbacks.onSuccess?.({ success: true, staged: ["second.go"] } as StageResponse);
    secondCallbacks.onSettled?.();

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("first:first.go|second:second.go"));
    fireEvent.click(screen.getByRole("button", { name: "Start first tail suggestion" }));
    fireEvent.click(screen.getByRole("button", { name: "Start second tail suggestion" }));
    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledTimes(2));
    expect(startQueuedSelection).toHaveBeenNthCalledWith(1, expect.objectContaining({ selectionId: "first", requestKey: "start-first", mode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({ selectionId: "second", requestKey: "start-second", mode: StagedMessageMode.DEEP }));
    expect(queueState.current.entries[0]).toMatchObject({ id: "head", jobId: "job-head", state: WorktreeSuggestionQueueState.STAGED });
    expect(queueState.current.entries.slice(1).map(entry => entry.jobId)).toEqual(["job-first", "job-second"]);
  });

  it("admits every eligible tail suggestion concurrently and leaves the current commit head alone", async () => {
    const head = create(WorktreeSuggestionQueueEntrySchema, {
      ...selectionEntry("head", ["current.go"], WorktreeSuggestionQueueState.STAGED),
      selectionSource: WorktreeSelectionSource.HEAD_TO_INDEX,
    });
    const first = selectionEntry("first", ["first.go"]);
    const second = selectionEntry("second", ["second.go"]);
    vi.mocked(startQueuedSelection).mockImplementation(() => new Promise(() => {}));
    const { queueState } = renderHarness(queue([head, first, second], 4n), undefined, { stagedPaths: ["current.go"] });

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("head:current.go|first:first.go|second:second.go"));
    fireEvent.click(screen.getByRole("button", { name: "Start all queued suggestions" }));

    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledTimes(2));
    expect(startQueuedSelection).toHaveBeenNthCalledWith(1, expect.objectContaining({ selectionId: "first", mode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).toHaveBeenNthCalledWith(2, expect.objectContaining({ selectionId: "second", mode: StagedMessageMode.QUICK }));
    expect(startQueuedSelection).not.toHaveBeenCalledWith(expect.objectContaining({ selectionId: "head" }));
    expect(queueState.current.entries[0]?.id).toBe("head");
  });

  it("refreshes the saved queue and surfaces its stale reason when suggestion admission conflicts", async () => {
    const initial = selectionEntry("first", ["first.go"]);
    const { notify, queueState, queryClient } = renderHarness(queue([initial], 1n));
    const stale = create(WorktreeSuggestionQueueEntrySchema, {
      ...initial,
      state: WorktreeSuggestionQueueState.STALE,
      failureReason: "The saved file versions no longer match the Git index.",
    });
    vi.mocked(startQueuedSelection).mockImplementation(async () => {
      queueState.current = queue([stale], 2n);
      throw new ConnectError("queued selection changed", Code.Aborted);
    });

    await waitFor(() => expect(screen.getByTestId("queue")).toHaveTextContent("first:first.go"));
    expect(queryClient.getQueryData<typeof queueState.current>(["worktree-suggestion-queue", repositoryId])?.entries[0]?.selectionId).toBe("first");

    fireEvent.click(screen.getByRole("button", { name: "Start all queued suggestions" }));

    await waitFor(() => expect(startQueuedSelection).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({
      tone: "warning",
      title: "Saved selection needs review",
      message: "The saved file versions no longer match the Git index.",
    })));
    expect(listWorktreeSuggestionQueue).toHaveBeenCalledTimes(2);
    expect(queryClient.getQueryData<typeof queueState.current>(["worktree-suggestion-queue", repositoryId])?.revision).toBe(2n);
  });

  it("retries head retirement at the new revision and stages the next independent group", async () => {
    const committed = create(WorktreeSuggestionQueueEntrySchema, {
      id: "committed",
      repositoryId,
      snapshotDigest: "digest-committed",
      paths: ["committed.go"],
      state: WorktreeSuggestionQueueState.COMMIT_PENDING,
      createdAt: "2026-12-08T00:00:00Z",
    });
    const followup = create(WorktreeSuggestionQueueEntrySchema, {
      id: "followup",
      repositoryId,
      jobId: "job-followup",
      snapshotDigest: "digest-followup",
      paths: ["next.go"],
      mode: StagedMessageMode.QUICK,
      requestKey: "request-followup",
      sequence: 2n,
      state: WorktreeSuggestionQueueState.QUEUED,
      selectionSource: source,
      createdAt: "2026-12-08T00:00:01Z",
    });
    const concurrentTail = selectionEntry("concurrent-tail", ["later.go"]);
    const queueState = { current: queue([committed, followup], 7n) };
    vi.mocked(getMessageJob).mockResolvedValue({ applicable: true } as Awaited<ReturnType<typeof getMessageJob>>);
    vi.mocked(retireWorktreeSuggestionQueueHead)
      .mockImplementationOnce(async () => {
        queueState.current = queue([...queueState.current.entries, concurrentTail], 8n);
        throw new Error("queue revision changed");
      })
      .mockImplementationOnce(async () => {
        queueState.current = queue(queueState.current.entries.slice(1), queueState.current.revision + 1n);
        return {} as Awaited<ReturnType<typeof retireWorktreeSuggestionQueueHead>>;
      });
    vi.stubGlobal("navigator", {
      locks: { request: (_name: string, _options: unknown, run: () => unknown) => Promise.resolve(run()) },
    } as unknown as Navigator);
    const { stageBatcher } = renderHarness(queueState.current, queueState);

    fireEvent.click(screen.getByRole("button", { name: "Resolve committed head" }));

    await waitFor(() => expect(stageBatcher.enqueue).toHaveBeenCalledWith(["next.go"], expect.any(Object)));
    expect(retireWorktreeSuggestionQueueHead).toHaveBeenNthCalledWith(1, {
      repositoryId,
      expectedHeadEntryId: "committed",
      expectedRevision: 7n,
    });
    expect(retireWorktreeSuggestionQueueHead).toHaveBeenNthCalledWith(2, {
      repositoryId,
      expectedHeadEntryId: "committed",
      expectedRevision: 8n,
    });
    expect(queueState.current.entries.map(entry => entry.id)).toEqual(["followup", "concurrent-tail"]);
    expect(getMessageJob).toHaveBeenCalledWith(repositoryId, "job-followup", "request-followup");
  });
});
