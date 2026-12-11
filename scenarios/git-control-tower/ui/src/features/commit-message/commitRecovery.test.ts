import { describe, expect, it, vi } from "vitest";
import { commitAttemptFeedback, recoverCommittedQueueSelection } from "./commitRecovery";

const target = { entryId: "entry-1", snapshotDigest: "sha256:selection" };

describe("recoverCommittedQueueSelection", () => {
  it("advances only when the durable attempt confirms a commit hash", async () => {
    const read = vi.fn().mockResolvedValue({ state: "committed", commitHash: "abc123" });
    const onCommitted = vi.fn();

    await expect(recoverCommittedQueueSelection(read, "intent-1", "repo-1", target, onCommitted)).resolves.toBe(true);
    expect(read).toHaveBeenCalledWith("intent-1", "repo-1");
    expect(onCommitted).toHaveBeenCalledWith("abc123", target);
  });

  it.each(["running", "unknown", "not_committed"])("keeps the queue reserved for %s attempts", async state => {
    const onCommitted = vi.fn();
    await expect(recoverCommittedQueueSelection(
      async () => ({ state, commitHash: "" }), "intent-1", "repo-1", target, onCommitted,
    )).resolves.toBe(false);
    expect(onCommitted).not.toHaveBeenCalled();
  });

  it("keeps the queue reserved when status cannot be read", async () => {
    const onCommitted = vi.fn();
    await expect(recoverCommittedQueueSelection(
      async () => { throw new Error("offline"); }, "intent-1", "repo-1", target, onCommitted,
    )).resolves.toBe(false);
    expect(onCommitted).not.toHaveBeenCalled();
  });
});

describe("commitAttemptFeedback", () => {
  it("shows only the safe category, summary, and measured Git mutation time", () => {
    expect(commitAttemptFeedback({
      state: "unknown", commitHash: "", errorCode: "commit_outcome_unknown",
      failureStage: "git_mutation", safeSummary: "Inspect history before retrying.", mutationDurationMs: 42n,
    })).toBe("commit_outcome_unknown: Inspect history before retrying. Git mutation time: 42 ms.");
  });

  it("does not invent failure details when the attempt has no diagnostic receipt", () => {
    expect(commitAttemptFeedback({ state: "running", commitHash: "" })).toBeNull();
  });
});
