import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, describe, expect, it, vi } from "vitest";
import { confirmWorktreeSelectionAdmission, extendQueuedSelection, queueWorktreeSelection, startMessage, StagedMessageMode, WorktreeSelectionSource } from "./api";

const advisory = vi.hoisted(() => ({
  queueWorktreeSelection: vi.fn(),
  extendQueuedSelection: vi.fn(),
  getWorktreeSelectionTimeline: vi.fn(),
  startStagedMessage: vi.fn(),
}));

vi.mock("../../lib/connect", () => ({ advisoryClient: advisory }));

const selectionId = "f088e109-e809-4e77-b899-7b5dfad033cd";
const input = { repositoryId: "private-repo", selectionId, paths: ["private/path.txt"] };

describe("queue admission observation", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("measures the durable acknowledgement and gives a retry its own opaque span", async () => {
    const signal = vi.fn();
    vi.stubGlobal("__vrooliExperience", { signal });
    let acknowledge!: (value: { selectionId: string }) => void;
    advisory.queueWorktreeSelection.mockImplementation((_input, options) => new Promise(resolve => {
      acknowledge = (value) => {
        options.onHeader(new Headers({ "server-timing": "edge;dur=9, rigel-queue;dur=145" }));
        resolve(value);
      };
    }));
    const pending = queueWorktreeSelection({ ...input, source: WorktreeSelectionSource.INDEX_TO_WORKTREE });

    expect(signal).toHaveBeenCalledTimes(1);
    const detail = signal.mock.calls[0]?.[1] as { taskId: string };
    expect(signal).toHaveBeenCalledWith("task.start", { operation: "queue-admission", selectionId, taskId: detail.taskId });
    acknowledge({ selectionId });
    await expect(pending).resolves.toEqual({ selectionId });
    expect(signal).toHaveBeenLastCalledWith("task.finish", { ...detail, status: "succeeded", backendDurationMs: 145 });

    const failure = new ConnectError("private failure detail", Code.Unavailable);
    advisory.extendQueuedSelection.mockRejectedValue(failure);
    await expect(extendQueuedSelection({ ...input, expectedSnapshotDigest: "private-digest" })).rejects.toBe(failure);
    const retry = signal.mock.calls[2]?.[1] as { taskId: string };
    expect(retry.taskId).not.toBe(detail.taskId);
    expect(signal).toHaveBeenLastCalledWith("task.finish", { ...retry, status: "failed", failure: "outcome_unknown" });
    expect(JSON.stringify(signal.mock.calls)).not.toContain("private");
  });

  it("distinguishes overlap rejection from an uncertain acknowledgement", async () => {
    const signal = vi.fn();
    vi.stubGlobal("__vrooliExperience", { signal });
    advisory.queueWorktreeSelection.mockRejectedValue(new ConnectError("private/path.txt", Code.AlreadyExists));
    await expect(queueWorktreeSelection({ ...input, source: WorktreeSelectionSource.INDEX_TO_WORKTREE })).rejects.toMatchObject({ code: Code.AlreadyExists });
    expect(signal).toHaveBeenLastCalledWith("task.finish", expect.objectContaining({ status: "failed", failure: "overlap" }));
    expect(JSON.stringify(signal.mock.calls)).not.toContain("private");
  });

  it.each(["confirmed", "different selection", "missing authorization"])("projects a receipt lookup with %s without exporting receipt fields", async (caseName) => {
    const signal = vi.fn();
    vi.stubGlobal("__vrooliExperience", { signal });
    advisory.getWorktreeSelectionTimeline.mockResolvedValueOnce({
      selectionId: caseName === "different selection" ? "private-selection" : selectionId,
      entryId: "private-entry",
      queueAcceptedAt: "2026-12-09T10:00:00Z",
      suggestionAuthorizedAt: caseName === "missing authorization" ? undefined : "2026-12-09T10:00:00Z",
    });
    const confirmed = caseName === "confirmed";
    await expect(confirmWorktreeSelectionAdmission(input.repositoryId, selectionId)).resolves.toBe(confirmed);
    expect(signal).toHaveBeenCalledTimes(2);
    expect(signal).toHaveBeenCalledWith("task.start", expect.objectContaining({ selectionId, step: "receipt_lookup" }));
    expect(signal).toHaveBeenLastCalledWith("task.finish", expect.objectContaining({
      step: "receipt_lookup", status: confirmed ? "succeeded" : "failed",
    }));
    expect(JSON.stringify(signal.mock.calls)).not.toContain("private");
  });

  it("records only the elapsed browser action time and keeps it out of the RPC", async () => {
    const signal = vi.fn();
    vi.stubGlobal("__vrooliExperience", { signal });
    advisory.queueWorktreeSelection.mockResolvedValue({ selectionId });
    await queueWorktreeSelection({
      ...input,
      source: WorktreeSelectionSource.INDEX_TO_WORKTREE,
      operatorActionAt: performance.now() - 150,
    });
    const detail = signal.mock.calls[0]?.[1];
    expect(detail.actionToRequestMs).toBeGreaterThanOrEqual(150);
    expect(detail).not.toHaveProperty("operatorActionAt");
    expect(advisory.queueWorktreeSelection.mock.lastCall?.[0]).not.toHaveProperty("operatorActionAt");
  });

  it("forwards an opaque-looking invalid selection without recording it", async () => {
    const signal = vi.fn();
    vi.stubGlobal("__vrooliExperience", { signal });
    advisory.extendQueuedSelection.mockResolvedValue({ selectionId: "private/path.txt" });
    await extendQueuedSelection({ ...input, selectionId: "private/path.txt", expectedSnapshotDigest: "private-digest" });
    expect(signal).not.toHaveBeenCalled();
  });
});

describe("staged message admission", () => {
  it("bounds the launch acknowledgement while preserving the durable request key", async () => {
    const request = {
      repositoryId: "repo",
      collectionId: "collection",
      snapshotDigest: "digest",
      selectedContextIds: [],
      requestKey: "stable-request-key",
      operatorNote: "",
      mode: StagedMessageMode.QUICK,
    };
    advisory.startStagedMessage.mockResolvedValue({ id: "job" });

    await startMessage(request);

    expect(advisory.startStagedMessage).toHaveBeenCalledWith(request, { timeoutMs: 15_000 });
  });
});
