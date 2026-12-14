import { describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { StagedMessageMode, WorktreeSuggestionQueueEntrySchema, WorktreeSuggestionQueueState } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { appendStageSelection, canStartQueuedSuggestion, inspectQueueCommitReadiness, isStageSelectionComplete, nextQueueStageSelection, queuedHeadIncludedInIndex, queuedSelectionAwaitingUnstage, reconcileStageQueueWithIndex, removeStageSelection, retireCommittedQueueHead, shouldAutoClearStaleSelection, stagedPathsNotOwnedByQueue, SuccessfulCommitQueueGate, toQueuedStageSelection, tryWithStageQueueDispatchLock, updateStageSelection, withStageQueueDispatchLock } from "./stageQueue";

describe("queued stage selections", () => {
  it("keeps each path in one future commit group and removes only the selected group", () => {
    const queue = appendStageSelection(appendStageSelection([], ["a.go", "b.go"], "first"), ["b.go", "c.go"], "second");
    expect(queue.map(item => item.paths)).toEqual([["a.go", "b.go"], ["c.go"]]);
    expect(removeStageSelection(queue, "first")).toEqual([queue[1]]);
  });

  it("does not treat staged paths already captured by the queue as a new commit head", () => {
    const queue = appendStageSelection([], ["first.go"], "first");
    expect(stagedPathsNotOwnedByQueue(queue, ["first.go", "unrelated.go"])).toEqual(["unrelated.go"]);
  });

  it("projects server-owned stale and commit-pending states explicitly", () => {
    const entry = create(WorktreeSuggestionQueueEntrySchema, {
      id: "entry",
      repositoryId: "repo",
      jobId: "job",
      snapshotDigest: "digest",
      paths: ["a.go"],
      mode: StagedMessageMode.DEEP,
      requestKey: "request",
      state: WorktreeSuggestionQueueState.STALE,
      failureReason: "selected file changed",
      createdAt: "now",
    });
    expect(toQueuedStageSelection(entry)).toMatchObject({ id: "entry", snapshotDigest: "digest", state: "stale", suggestionMode: "deep" });
    expect(toQueuedStageSelection({ ...entry, state: WorktreeSuggestionQueueState.COMMIT_PENDING })).toMatchObject({ state: "commit_pending" });
  });

  it.each([
    ["unspecified", WorktreeSuggestionQueueState.UNSPECIFIED],
    ["future enum", 999 as WorktreeSuggestionQueueState],
  ])("fails closed for an %s server queue state", (_label, state) => {
    const entry = create(WorktreeSuggestionQueueEntrySchema, {
      id: "unknown-entry",
      repositoryId: "repo",
      paths: ["unknown.go"],
      snapshotDigest: "digest",
      state,
      createdAt: "now",
    });
    const selection = toQueuedStageSelection(entry);
    expect(selection.state).toBe("unknown");
    expect(canStartQueuedSuggestion(selection)).toBe(false);
    expect(nextQueueStageSelection([selection])).toBeUndefined();
    expect(reconcileStageQueueWithIndex([selection], ["unknown.go"])[0]?.state).toBe("unknown");
    expect(inspectQueueCommitReadiness([selection], ["unknown.go"])).toMatchObject({ ready: false, reason: "unknown_state" });
  });

  it("represents saved selections without implying a suggestion job or mode", () => {
    const entry = create(WorktreeSuggestionQueueEntrySchema, {
      id: "selection-1",
      repositoryId: "repo",
      paths: ["a.go"],
      selectionId: "selection-1",
      snapshotDigest: "digest",
      state: WorktreeSuggestionQueueState.AWAITING_UNSTAGE,
      createdAt: "now",
    });
    expect(toQueuedStageSelection(entry)).toMatchObject({ id: "selection-1", selectionId: "selection-1", state: "awaiting_unstage" });
    expect(toQueuedStageSelection(entry)).not.toHaveProperty("suggestionMode");
    expect(toQueuedStageSelection(entry)).not.toHaveProperty("jobId");
    expect(toQueuedStageSelection(entry)).not.toHaveProperty("requestKey");
  });

  it("retains an arbitrarily long ordered projection", () => {
    const queue = Array.from({ length: 512 }, (_, index) => index).reduce<ReturnType<typeof appendStageSelection>>(
      (current, index) => appendStageSelection(current, [`scope-${index}/file.go`], `group-${index}`), [],
    );
    expect(queue).toHaveLength(512);
    expect(queue[0]?.paths).toEqual(["scope-0/file.go"]);
    expect(queue[511]?.paths).toEqual(["scope-511/file.go"]);
  });

  it("keeps a successful commit pending until its first follow-up selection arrives", () => {
    const gate = new SuccessfulCommitQueueGate();
    gate.markSuccessful("repo");
    expect(gate.canDispatch("repo", false)).toBe(false);
    expect(gate.canDispatch("repo", appendStageSelection([], ["next.go"], "next").length > 0)).toBe(true);
    gate.consume("repo");
    expect(gate.canDispatch("repo", true)).toBe(false);
  });

  it("derives staging completion only when every requested path succeeded", () => {
    const [selection] = appendStageSelection([], ["a.go", "b.go"], "group");
    if (!selection) throw new Error("fixture requires a queue item");
    expect(isStageSelectionComplete(selection, { success: true, staged: ["a.go", "b.go"] })).toBe(true);
    expect(isStageSelectionComplete(selection, { success: true, staged: ["a.go"] })).toBe(false);
    expect(isStageSelectionComplete(selection, { success: false, staged: ["a.go", "b.go"] })).toBe(false);
  });

  it("blocks a commit while a captured selection still overlaps the staged index", () => {
    const [selection] = appendStageSelection([], ["extra.go", "extra_test.go"], "selection");
    if (!selection) throw new Error("fixture requires a queue item");
    const queue = [{ ...selection, state: "awaiting_unstage" as const }];
    expect(queuedSelectionAwaitingUnstage(queue, ["current.go", "extra.go"])?.id).toBe("selection");
    expect(queuedSelectionAwaitingUnstage(queue, ["current.go"])).toBeUndefined();
  });

  it("auto-clears only stale saved selections whose files are already staged", () => {
    const [selection] = appendStageSelection([], ["a.go", "b.go"], "stale");
    if (!selection) throw new Error("fixture requires a queue item");
    const stale = { ...selection, state: "stale" as const, snapshotDigest: "digest" };
    expect(shouldAutoClearStaleSelection(stale, ["a.go", "b.go"], [])).toBe(true);
    expect(shouldAutoClearStaleSelection(stale, ["a.go"], [])).toBe(false);
    expect(shouldAutoClearStaleSelection(stale, ["a.go", "b.go"], ["b.go"])).toBe(false);
    expect(shouldAutoClearStaleSelection({ ...stale, suggestionMode: "quick" }, ["a.go", "b.go"], [])).toBe(false);
    expect(shouldAutoClearStaleSelection({ ...stale, jobId: "job" }, ["a.go", "b.go"], [])).toBe(false);
    expect(shouldAutoClearStaleSelection({ ...stale, state: "queued" }, ["a.go", "b.go"], [])).toBe(false);
  });

  it("preserves an incomplete unstage handoff during index reconciliation", () => {
    const [selection] = appendStageSelection([], ["extra.go"], "selection");
    if (!selection) throw new Error("fixture requires a queue item");
    const awaiting = { ...selection, state: "awaiting_unstage" as const };
    expect(reconcileStageQueueWithIndex([awaiting], ["extra.go"])[0]).toEqual(awaiting);
  });

  it("demotes an entry if its files are later unstaged and retires only the included head", () => {
    const [selection] = appendStageSelection([], ["a.go", "b.go"], "head");
    if (!selection) throw new Error("fixture requires a queue item");
    const staged = updateStageSelection([{ ...selection, snapshotDigest: "digest" }], selection.id, { state: "staged" });
    expect(queuedHeadIncludedInIndex(staged, ["a.go", "b.go"])).toEqual({ entryId: "head", snapshotDigest: "digest" });
    const reconciled = reconcileStageQueueWithIndex(staged, ["a.go"]);
    expect(reconciled[0]).toMatchObject({ id: "head", state: "queued" });
    expect(retireCommittedQueueHead(reconciled, "different-head")).toHaveLength(1);
    expect(retireCommittedQueueHead(staged, "head")).toHaveLength(0);
  });

  it("blocks a queued commit when unrelated paths would broaden the frozen selection", () => {
    const [selection] = appendStageSelection([], ["a.go", "b.go"], "head");
    if (!selection) throw new Error("fixture requires a queue item");
    const queued = [{ ...selection, snapshotDigest: "digest", state: "staged" as const }];
    expect(queuedHeadIncludedInIndex(queued, ["a.go", "b.go", "unrelated.go"])).toBeNull();
    expect(queuedHeadIncludedInIndex(queued, ["a.go", "b.go"])).toEqual({ entryId: "head", snapshotDigest: "digest" });
  });

  it("keeps the head as the sole commit target with two staged suggestion tails", () => {
    const [head] = appendStageSelection([], ["head.go"], "head");
    if (!head) throw new Error("fixture requires a head");
    const [_, followup] = appendStageSelection([head], ["next.go", "next_test.go"], "next");
    if (!followup) throw new Error("fixture requires a follow-up");
    const [,, secondFollowup] = appendStageSelection([head, followup], ["later.go"], "later");
    if (!secondFollowup) throw new Error("fixture requires a second follow-up");
    const queue = [
      { ...head, snapshotDigest: "head-digest", state: "commit_pending" as const },
      { ...followup, snapshotDigest: "next-digest", state: "staged" as const, suggestionMode: "quick" as const, jobId: "job-next" },
      { ...secondFollowup, snapshotDigest: "later-digest", state: "staged" as const, suggestionMode: "deep" as const, jobId: "job-later" },
    ];
    expect(queuedHeadIncludedInIndex(queue, ["head.go", "next.go", "next_test.go", "later.go"])).toEqual({ entryId: "head", snapshotDigest: "head-digest" });
    expect(queuedHeadIncludedInIndex(queue, ["head.go", "next.go"])).toBeNull();
    expect(queuedHeadIncludedInIndex(queue, ["head.go", "next.go", "manual.go"])).toBeNull();
  });

  it("stages a queued follow-up as soon as the head is staged", () => {
    const [head] = appendStageSelection([], ["head.go"], "head");
    if (!head) throw new Error("fixture requires a head");
    const [_, followup] = appendStageSelection([head], ["next.go"], "next");
    if (!followup) throw new Error("fixture requires a follow-up");
    expect(nextQueueStageSelection([head, followup])?.id).toBe("head");
    expect(nextQueueStageSelection([{ ...head, state: "staged" }, followup])?.id).toBe("next");
    expect(nextQueueStageSelection([{ ...head, state: "commit_pending" }, followup])?.id).toBe("next");
    expect(nextQueueStageSelection([{ ...head, state: "commit_pending" }, { ...followup, state: "staged" }])).toBeUndefined();
  });

  it("serializes queue staging within a tab when Web Locks are unavailable", async () => {
    vi.stubGlobal("navigator", {} as Navigator);
    try {
      let releaseFirst!: () => void;
      const first = withStageQueueDispatchLock("repo", () => new Promise<void>(resolve => { releaseFirst = resolve; }));

      expect(await tryWithStageQueueDispatchLock("repo", () => "must not run")).toBeUndefined();
      await expect(withStageQueueDispatchLock("other-repo", () => "independent")).resolves.toBe("independent");

      releaseFirst();
      await first;
      await expect(tryWithStageQueueDispatchLock("repo", () => "available again")).resolves.toBe("available again");
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
