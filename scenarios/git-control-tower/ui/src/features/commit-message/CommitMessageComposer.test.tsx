import { useState } from "react";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { create, fromJson } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  CheckStagedMessageResponseSchema,
  OmissionSchema,
  StagedMessageFileSchema,
  StagedMessageCollectionSchema,
  StagedMessageContinuationSchema,
  StagedMessageCoverageSchema,
  StagedMessageScope,
  StagedMessageSnapshotSchema,
  StagedMessageJobSchema,
  StagedMessageMode,
  WorktreeSelectionSource,
  StagedMessageProviderReadinessSchema,
  StagedMessageSuggestionSchema,
  type CheckStagedMessageResponse,
  type StagedMessageJob,
} from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { CommitMessageComposer } from "./CommitMessageComposer";
import { mergeContinuationMessage, parseMessage } from "./message";
import { CommitPanel } from "../../components/CommitPanel";
import { useCommit } from "../../lib/hooks-core";
import { createCommit } from "../../lib/api";
import { CreateCommitResponseSchema } from "@vrooli/proto-types/git-control-tower/v1/repo/repo_pb";
import { cancelMessageJob, checkMessage, collectMessage, getMessageJob, getMessageProviderReadiness, retryMessage, startMessage, waitMessageJob } from "./api";
import { cancelPrecommitCandidateCheck, getPrecommitCandidateCheck, precommitChecksEnabled, startPrecommitCandidateCheck } from "./precommitCandidateApi";
import type { QueuedStageSelection } from "./stageQueue";

vi.mock("../../lib/api", async importOriginal => ({ ...await importOriginal<typeof import("../../lib/api")>(), createCommit: vi.fn() }));

vi.mock("./api", () => ({ collectMessage: vi.fn(), checkMessage: vi.fn(), startMessage: vi.fn(), retryMessage: vi.fn(), getMessageJob: vi.fn(), getMessageProviderReadiness: vi.fn(), cancelMessageJob: vi.fn(), waitMessageJob: vi.fn() }));
vi.mock("./precommitCandidateApi", () => ({ precommitChecksEnabled: vi.fn(), startPrecommitCandidateCheck: vi.fn(), getPrecommitCandidateCheck: vi.fn(), cancelPrecommitCandidateCheck: vi.fn() }));

const snapshot = { digest: "snapshot-1", repositoryId: "repo-1", baseHead: "head-1", capturedAt: "2026-10-21T12:00:00Z", files: [{ path: "api/source.go", newBlobId: "blob-1" }, { path: "ui/view.tsx", newBlobId: "blob-2" }] };
const suggestion = () => create(StagedMessageSuggestionSchema, { id: "suggestion-1", title: "fix: retain staged source", body: "Read the selected version and related updates.", coverage: { coveredPaths: ["api/source.go"], uncoveredPaths: ["ui/view.tsx"], matchedEdits: 1, totalEdits: 3, partial: true }, trailers: [{ key: "Vrooli-Proposal", value: "saved-reference" }] });
const collection = (withMessage = true) => create(StagedMessageCollectionSchema, { id: "collection-1", snapshot, status: withMessage ? "partial" : "no_suggestions", suggestions: withMessage ? [suggestion()] : [], contexts: [{ id: "context-1", title: "Matching saved work", kind: "proposal", detail: "Retained content matches api/source.go", matchedPaths: ["api/source.go"], status: "available" }] });
const job = (status = "running") => create(StagedMessageJobSchema, { id: "job-1", executionId: "owner-1", repositoryId: "repo-1", snapshotDigest: snapshot.digest, snapshot, status, applicable: true, createdAt: new Date().toISOString(), phase: "Reading staged changes", ...(status === "succeeded" ? { result: suggestion() } : {}) });

function Harness({ initial = "", version = 1, count = 2, pending = false, repo = "repo-1", continuation, staged, onUnstage, onQueueStagedExtras, queuedGroups, onShowQueue, onStartQueuedSuggestion, onStartAllQueuedSuggestions }: { initial?: string; version?: number; count?: number; pending?: boolean; repo?: string; continuation?: string; staged?: string[]; onUnstage?: (paths: string[]) => Promise<void>; onQueueStagedExtras?: (paths: string[]) => Promise<boolean>; queuedGroups?: QueuedStageSelection[]; onShowQueue?: () => void; onStartQueuedSuggestion?: (selection: QueuedStageSelection, mode: StagedMessageMode) => void; onStartAllQueuedSuggestions?: (mode: StagedMessageMode) => void }) {
  const [message, setMessage] = useState(initial);
  return <><CommitMessageComposer key={repo} value={message} onChange={setMessage} repoId={repo} stagedCount={count} statusVersion={version} updatingIndex={pending} disabled={false} amend={false} stagedPaths={staged} onUnstage={onUnstage} onQueueStagedExtras={onQueueStagedExtras} queuedGroups={queuedGroups} onShowQueue={onShowQueue} onStartQueuedSuggestion={onStartQueuedSuggestion} onStartAllQueuedSuggestions={onStartAllQueuedSuggestions} />{continuation && <button onClick={() => setMessage(current => mergeContinuationMessage(current, continuation))}>Continue from history</button>}<output data-testid="serialized-message">{message}</output></>;
}
function reviewEvidence() {
  const summary = screen.getByText("Review evidence");
  if (!summary.closest("details")?.open) fireEvent.click(summary);
}
function suggest() { fireEvent.click(screen.getByRole("button", { name: "Review saved suggestions and evidence" })); }
async function gathered() { suggest(); await screen.findByText("Partial reusable suggestion"); }

function CommitHarness({ onCommit }: { onCommit: (message: string) => void }) {
  const [message, setMessage] = useState("Operator title\n\nX-Custom: keep");
  return <CommitPanel repoId="repo-1" stagedCount={2} commitMessage={message} onCommitMessageChange={setMessage} onCommit={onCommit} isCommitting={false} />;
}

function CommitLifecycleHarness({ repo = "repo-1", showComposer = true }: { repo?: string; showComposer?: boolean }) {
  const [message, setMessage] = useState("");
  const commit = useCommit(repo);
  return <>
    {showComposer && <CommitMessageComposer key={repo} value={message} onChange={setMessage} repoId={repo} stagedCount={2} statusVersion={1} updatingIndex={false} disabled={false} amend={false} />}
    <button onClick={() => commit.mutate({ message })}>Commit selection</button>
  </>;
}

beforeEach(() => {
  localStorage.clear();
  vi.mocked(precommitChecksEnabled).mockReset().mockResolvedValue(false);
  vi.mocked(startPrecommitCandidateCheck).mockReset();
  vi.mocked(getPrecommitCandidateCheck).mockReset();
  vi.mocked(cancelPrecommitCandidateCheck).mockReset();
  vi.mocked(createCommit).mockReset().mockResolvedValue(create(CreateCommitResponseSchema, { success: true, hash: "new-commit" }));
  vi.mocked(collectMessage).mockReset().mockResolvedValue(collection());
  vi.mocked(checkMessage).mockReset().mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: true, currentSnapshotDigest: snapshot.digest }));
  vi.mocked(startMessage).mockReset().mockResolvedValue(job());
  vi.mocked(retryMessage).mockReset().mockResolvedValue(job("running"));
  vi.mocked(getMessageJob).mockReset().mockResolvedValue(job());
  vi.mocked(getMessageProviderReadiness).mockReset().mockResolvedValue(create(StagedMessageProviderReadinessSchema, { provider: "workspace-sandbox", state: "unknown", known: false, message: "Workspace Sandbox readiness could not be confirmed." }));
  vi.mocked(cancelMessageJob).mockReset().mockResolvedValue(job("cancelling"));
  vi.mocked(waitMessageJob).mockReset().mockImplementation((_repo, _id, _key, signal) => new Promise((_resolve, reject) => signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true })));
});

describe("staged commit message composer", () => {
  it("starts a durable Quick draft without waiting for evidence collection", async () => {
    renderWithProviders(<Harness />);

    fireEvent.click(screen.getByRole("button", { name: "Suggest commit title and description" }));

    await waitFor(() => expect(startMessage).toHaveBeenCalledOnce());
    expect(collectMessage).not.toHaveBeenCalled();
    expect(startMessage).toHaveBeenCalledWith(expect.objectContaining({
      repositoryId: "repo-1",
      collectionId: "",
      snapshotDigest: "",
      selectedContextIds: [],
      mode: StagedMessageMode.QUICK,
    }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("drafts while an identity-bound staged check runs, then preserves its receipt across remount", async () => {
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck).mockResolvedValue({ jobId: "check-1", state: "running", candidateDigest: "candidate-1", configDigest: "config-1" } as never);
    vi.mocked(getPrecommitCandidateCheck).mockResolvedValue({ jobId: "check-1", state: "passed", candidateDigest: "candidate-1", configDigest: "config-1", result: { status: "passed", summary: "All configured checks passed" } } as never);
    const first = renderWithProviders(<Harness />);
    expect(await screen.findByText("Commit checks running · message drafting can continue")).toBeVisible();
    suggest();
    await screen.findByText("Partial reusable suggestion");
    expect(screen.getByTestId("commit-message-input")).toBeEnabled();
    await screen.findByText("Checks passed for this staged candidate");
    expect(localStorage.getItem("gct.precommitCandidate.repo-1")).toBe("check-1");
    first.unmount();
    vi.mocked(startPrecommitCandidateCheck).mockResolvedValue({ jobId: "check-1", state: "passed", candidateDigest: "candidate-1", configDigest: "config-1", result: { status: "passed", summary: "All configured checks passed" } } as never);
    renderWithProviders(<Harness />);
    await screen.findByText("Checks passed for this staged candidate");
    expect(startPrecommitCandidateCheck).toHaveBeenCalledTimes(2);
    expect(startPrecommitCandidateCheck).toHaveBeenNthCalledWith(1, "repo-1", false);
    expect(startPrecommitCandidateCheck).toHaveBeenNthCalledWith(2, "repo-1", false);
    expect(getPrecommitCandidateCheck).toHaveBeenCalled();
  });

  it("retries a terminal check once with the terminal-retry flag", async () => {
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck)
      .mockResolvedValueOnce({ jobId: "check-1", state: "incomplete", candidateDigest: "candidate-1", configDigest: "config-1", result: { status: "incomplete", summary: "Previous check was unavailable" } } as never)
      .mockResolvedValueOnce({ jobId: "check-1", state: "passed", candidateDigest: "candidate-1", configDigest: "config-1", result: { status: "passed", summary: "Retry passed" } } as never);
    renderWithProviders(<Harness />);
    await screen.findByText("Check result is incomplete");
    fireEvent.click(screen.getByTestId("precommit-candidate-retry"));
    await screen.findByText("Checks passed for this staged candidate");
    expect(startPrecommitCandidateCheck).toHaveBeenCalledTimes(2);
    expect(startPrecommitCandidateCheck).toHaveBeenNthCalledWith(1, "repo-1", false);
    expect(startPrecommitCandidateCheck).toHaveBeenNthCalledWith(2, "repo-1", true);
  });

  it("keeps the draft above the failure and exposes the failing command on demand", async () => {
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck).mockResolvedValue({ jobId: "check-fail", state: "failed", candidateDigest: "candidate-1", configDigest: "config-1", result: { status: "failed", command: "pnpm test", exitCode: 1, summary: "2 tests failed", stderr: "FAIL src/a.test.ts\nAssertionError: expected 1" } } as never);
    renderWithProviders(<Harness />);
    const status = await screen.findByTestId("precommit-candidate-status");
    expect(status).toHaveTextContent("2 tests failed");
    expect(screen.getByRole("textbox", { name: "Title" }).compareDocumentPosition(status) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const output = screen.getByText("Check output");
    expect(output.closest("details")).not.toHaveAttribute("open");
    fireEvent.click(output);
    expect(output.closest("details")).toHaveAttribute("open");
    expect(status).toHaveTextContent("pnpm test");
    expect(status).toHaveTextContent("exit 1");
    expect(status).toHaveTextContent("AssertionError: expected 1");
  });

  it("requests a fresh candidate check after the staged selection changes", async () => {
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck)
      .mockResolvedValueOnce({ jobId: "check-1", state: "running", candidateDigest: "candidate-1", configDigest: "config-1" } as never)
      .mockResolvedValueOnce({ jobId: "check-2", state: "passed", candidateDigest: "candidate-2", configDigest: "config-1", result: { status: "passed", summary: "Fresh candidate passed" } } as never);
    const view = renderWithProviders(<Harness version={1} />);
    await screen.findByText("Commit checks running · message drafting can continue");
    view.rerender(<Harness version={2} />);
    await screen.findByText("Checks passed for this staged candidate");
    expect(screen.getByTestId("precommit-candidate-status")).toHaveTextContent("candidate-2");
    expect(startPrecommitCandidateCheck).toHaveBeenCalledTimes(2);
  });

  it("does not present a saved pass as current when refresh cannot confirm the staged identity", async () => {
    localStorage.setItem("gct.precommitCandidate.repo-1", "old-check");
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck).mockRejectedValue(new Error("owner unavailable"));
    vi.mocked(getPrecommitCandidateCheck).mockResolvedValue({ jobId: "old-check", state: "passed", candidateDigest: "old-candidate", configDigest: "old-config", result: { status: "passed", summary: "Old candidate passed" } } as never);
    renderWithProviders(<Harness />);
    await screen.findByText("Could not start or reattach to staged checks");
    expect(screen.getByTestId("precommit-candidate-status")).toHaveTextContent("current staged candidate could not be confirmed");
    expect(screen.getByTestId("precommit-candidate-status")).not.toHaveTextContent("Checks passed for this staged candidate");
  });

  it("cancels an active candidate check through the durable owner", async () => {
    vi.mocked(precommitChecksEnabled).mockResolvedValue(true);
    vi.mocked(startPrecommitCandidateCheck)
      .mockResolvedValueOnce({ jobId: "check-cancel", state: "running", candidateDigest: "candidate-cancel", configDigest: "config-1" } as never)
      .mockResolvedValueOnce({ jobId: "check-retry", state: "passed", candidateDigest: "candidate-cancel", configDigest: "config-1", result: { status: "passed", summary: "Retry passed" } } as never);
    vi.mocked(cancelPrecommitCandidateCheck).mockResolvedValue({ jobId: "check-cancel", state: "cancelled", candidateDigest: "candidate-cancel", configDigest: "config-1", result: { status: "cancelled", summary: "Precommit check was cancelled" } } as never);
    renderWithProviders(<Harness />);
    await screen.findByText("Commit checks running · message drafting can continue");
    fireEvent.click(screen.getByTestId("precommit-candidate-cancel"));
    await screen.findByText("Commit checks were cancelled");
    expect(cancelPrecommitCandidateCheck).toHaveBeenCalledWith("repo-1", "check-cancel");
    fireEvent.click(screen.getByTestId("precommit-candidate-retry"));
    await screen.findByText("Checks passed for this staged candidate");
    expect(startPrecommitCandidateCheck).toHaveBeenLastCalledWith("repo-1", true);
  });

  it.each(["history first", "AI first"])("keeps the AI message and history references in either order (%s)", async order => {
    const continuation = "Earlier work p2\n\nVrooli-Effort: effort:work\nVrooli-Continues: abc123";
    renderWithProviders(<Harness continuation={continuation} />);
    const continueFromHistory = () => fireEvent.click(screen.getByRole("button", { name: "Continue from history" }));
    if (order === "history first") continueFromHistory();
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    if (order === "AI first") continueFromHistory();
    continueFromHistory();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source");
    expect(screen.getByTestId("commit-message-description")).toHaveValue("Read the selected version and related updates.");
    const fields = parseMessage(screen.getByTestId("serialized-message").textContent ?? "");
    expect(fields.trailers.split("\n").sort()).toEqual([
      "Vrooli-Continues: abc123", "Vrooli-Effort: effort:work", "Vrooli-Proposal: saved-reference",
    ].sort());
    expect(startMessage).not.toHaveBeenCalled();
  });

  it.each(["navigation", "reload"])("retires an accepted agent draft after a confirmed commit and collects fresh evidence after %s", async mode => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("succeeded"));
    vi.mocked(createCommit).mockResolvedValue(create(CreateCommitResponseSchema, { success: true, hash: "new-commit" }));
    const view = renderWithProviders(<CommitLifecycleHarness />);
    await screen.findByText("Agent suggestion ready");
    suggest();
    fireEvent.click(await screen.findByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(screen.getByText("Suggestion applied · editable")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument());
    expect(localStorage.getItem("gct.messageDraft.repo-1")).toBeNull();
    view.unmount();
    renderWithProviders(<CommitLifecycleHarness />, mode === "navigation" ? { queryClient: view.queryClient } : {});
    expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument();
    await gathered();
    expect(collectMessage).toHaveBeenCalledTimes(1);
    expect(startMessage).not.toHaveBeenCalled();
  });


  it.each(["refused", "transport error", "missing hash"])("preserves the accepted draft when a commit has %s", async failure => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("succeeded"));
    if (failure === "transport error") vi.mocked(createCommit).mockRejectedValue(new Error("connection lost"));
    else vi.mocked(createCommit).mockResolvedValue(create(CreateCommitResponseSchema, failure === "refused" ? { success: false, error: "precommit failed" } : { success: true }));
    renderWithProviders(<CommitLifecycleHarness />);
    await screen.findByText("Agent suggestion ready");
    suggest();
    fireEvent.click(await screen.findByRole("button", { name: "Use partial suggestion" }));
    await screen.findByText("Suggestion applied · editable");
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(createCommit).toHaveBeenCalledTimes(1));
    await act(async () => {});
    expect(screen.getByText("Suggestion applied · editable")).toBeVisible();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source");
    expect(localStorage.getItem("gct.messageDraft.repo-1")).toContain("job-1");
  });

  it("clears a completed draft while its composer is unmounted, without clearing another repository", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    localStorage.setItem("gct.messageDraft.other-repo", JSON.stringify({ jobID: "other-job" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("succeeded"));
    const view = renderWithProviders(<CommitLifecycleHarness />);
    await screen.findByText("Agent suggestion ready");
    view.rerender(<CommitLifecycleHarness showComposer={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(localStorage.getItem("gct.messageDraft.repo-1")).toBeNull());
    expect(localStorage.getItem("gct.messageDraft.other-repo")).toContain("other-job");
    view.rerender(<CommitLifecycleHarness />);
    expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument();
  });

  it("retires the committed repository after a switch while preserving the newly viewed repository", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    localStorage.setItem("gct.messageDraft.other-repo", JSON.stringify({ jobID: "other-job" }));
    vi.mocked(getMessageJob).mockImplementation(async repo => ({ ...job("succeeded"), repositoryId: repo, id: repo === "repo-1" ? "job-1" : "other-job" }));
    let finish: (value: Awaited<ReturnType<typeof createCommit>>) => void = () => { throw new Error("commit not started"); };
    vi.mocked(createCommit).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    const view = renderWithProviders(<CommitLifecycleHarness />);
    const invalidate = vi.spyOn(view.queryClient, "invalidateQueries");
    await screen.findByText("Agent suggestion ready");
    fireEvent.click(screen.getByRole("button", { name: "Commit selection" }));
    await waitFor(() => expect(createCommit).toHaveBeenCalledTimes(1));
    view.rerender(<CommitLifecycleHarness repo="other-repo" />);
    await screen.findByText("Agent suggestion ready");
    await act(async () => finish(create(CreateCommitResponseSchema, { success: true, hash: "earlier-commit" })));
    expect(localStorage.getItem("gct.messageDraft.repo-1")).toBeNull();
    expect(localStorage.getItem("gct.messageDraft.other-repo")).toContain("other-job");
    expect(screen.getByText("Agent suggestion ready")).toBeVisible();
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["repo", "history", "repo-1"] });
    expect(invalidate).not.toHaveBeenCalledWith({ queryKey: ["repo", "history", "other-repo"] });
  });

  it("ignores a late evidence response after a successful commit retires its collection", async () => {
    let finish: (value: ReturnType<typeof collection>) => void = () => { throw new Error("collection not started"); };
    vi.mocked(collectMessage).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    renderWithProviders(<CommitLifecycleHarness />);
    suggest();
    await screen.findByText("Checking existing evidence…");
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument());
    await act(async () => finish(collection()));
    expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("keeps a newer collection when an earlier commit finishes", async () => {
    let finish: (value: Awaited<ReturnType<typeof createCommit>>) => void = () => { throw new Error("commit not started"); };
    vi.mocked(createCommit).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    renderWithProviders(<CommitLifecycleHarness />);
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(createCommit).toHaveBeenCalledTimes(1));
    await gathered();
    await act(async () => finish(create(CreateCommitResponseSchema, { success: true, hash: "earlier-commit" })));
    expect(screen.getByText("Partial reusable suggestion")).toBeVisible();
    expect(screen.getByTestId("commit-suggestion-standing")).toBeVisible();
  });

  it("ignores a late applicability check instead of adopting a committed draft", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("succeeded"));
    renderWithProviders(<CommitLifecycleHarness />);
    await screen.findByText("Agent suggestion ready");
    suggest();
    let finish: (value: CheckStagedMessageResponse) => void = () => { throw new Error("verification not started"); };
    vi.mocked(checkMessage).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    fireEvent.click(await screen.findByRole("button", { name: "Use partial suggestion" }));
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(localStorage.getItem("gct.messageDraft.repo-1")).toBeNull());
    await act(async () => finish(create(CheckStagedMessageResponseSchema, { applicable: true })));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("");
    expect(screen.queryByTestId("commit-suggestion-standing")).not.toBeInTheDocument();
  });

  it.each(["queued", "running", "unknown"])("retains %s owner handles for cancellation and reconnect after a commit", async status => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job(status));
    renderWithProviders(<CommitLifecycleHarness />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole("button", { name: "Commit selection", hidden: true }));
    await waitFor(() => expect(createCommit).toHaveBeenCalledTimes(1));
    await act(async () => {});
    expect(localStorage.getItem("gct.messageDraft.repo-1")).toContain("job-1");
    expect(screen.getByTestId("commit-suggestion-standing")).toBeVisible();
    expect(startMessage).not.toHaveBeenCalled();
    expect(cancelMessageJob).not.toHaveBeenCalled();
  });

  it.each([
    ["", "No failure explanation is available for this saved request."],
    ["Drafting stopped because the workflow token budget was exhausted.", "Drafting stopped because the workflow token budget was exhausted."],
  ])("explains a failed investigation before its preserved previous draft (cause: %s)", async (error, expectedReason) => {
    const prior = { ...suggestion(), body: "Previous draft paragraph. ".repeat(80), messageScope: StagedMessageScope.LIMITED, messageScopeExplanation: "Deployment behavior remains unresolved." };
    vi.mocked(startMessage).mockResolvedValueOnce({ ...job("succeeded"), result: prior }).mockResolvedValueOnce({ ...job("failed"), id: "failed-investigation", continuationOfJobId: "job-1", error });
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Limited draft");
    fireEvent.click(screen.getByRole("button", { name: "Investigate unresolved" }));
    await screen.findByRole("heading", { name: "Drafting failed" });
    const failure = screen.getByRole("alert");
    expect(within(failure).getByText(expectedReason)).toBeVisible();
    expect(screen.getByText("The investigation failed. This earlier draft is still available.")).toBeVisible();
    expect(screen.queryByText("This earlier draft is still available. The new draft may leave unresolved themes.")).not.toBeInTheDocument();
    const previous = screen.getByTestId("commit-message-previous-draft");
    if (error) {
      const technical = screen.getByText("Technical details");
      expect(technical.compareDocumentPosition(previous) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
    expect(screen.getByRole("button", { name: "Use previous draft" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Investigate unresolved" })).toBeEnabled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it.each(["succeeded", "queued", "running"])("keeps the 285-file selection neutral after an evidence-denied investigation (%s)", async status => {
    const paths = Array.from({ length: 285 }, (_, index) => `src/file-${index}.go`);
    const selected = create(StagedMessageCollectionSchema, { ...collection(), snapshot: create(StagedMessageSnapshotSchema, { ...snapshot, files: paths.map(path => create(StagedMessageFileSchema, { path, newBlobId: "retained-blob" })) }) });
    const partial = create(StagedMessageSuggestionSchema, { ...suggestion(), coverage: create(StagedMessageCoverageSchema, { coveredPaths: paths.slice(0, 26), uncoveredPaths: paths.slice(26), partial: true, matchedEdits: 26, totalEdits: 285 }) });
    const explanation = "Investigation made no progress: evidence access requires the owning verified workflow child. No new evidence was read; the previous draft is retained.";
    const limited = { ...partial, messageScope: StagedMessageScope.LIMITED, messageScopeExplanation: explanation };
    vi.mocked(collectMessage).mockResolvedValue(selected);
    vi.mocked(startMessage).mockResolvedValueOnce({ ...job("succeeded"), snapshot: selected.snapshot, result: partial }).mockResolvedValueOnce({ ...job(status), id: "blocked-continuation", snapshot: selected.snapshot, continuationOfJobId: "job-1", ...(status === "succeeded" ? { result: limited } : {}) });
    renderWithProviders(<Harness count={285} />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    if (status === "succeeded") {
      await screen.findByText("Limited draft");
      expect(screen.getByRole("heading", { name: "Why this draft is limited" })).toBeVisible();
      expect(screen.getByText(explanation)).toBeVisible();
      expect(screen.getByText("Detailed evidence inspected: 26 of 285 staged files.")).toBeVisible();
      expect(screen.getByRole("button", { name: "Use previous draft" })).toBeVisible();
    } else await screen.findByText(status === "queued" ? "Suggestion queued" : "Suggestion in progress");
    expect(screen.getByText("Staged selection: 285 files")).toBeVisible();
    expect(screen.queryByText("For all 285 staged files")).not.toBeInTheDocument();
    expect(screen.queryByText("Summarizes the whole staged selection.")).not.toBeInTheDocument();
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it("keeps an unrecognized future scope explicit instead of inferring whole selection", async () => {
    const unknown = fromJson(StagedMessageSuggestionSchema, { id: "future-scope", title: "fix: retain the message", messageScope: 99, coverage: { coveredPaths: ["api/source.go"], uncoveredPaths: ["ui/view.tsx"], partial: false } });
    vi.mocked(startMessage).mockResolvedValue({ ...job("succeeded"), result: unknown });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Draft scope unavailable");
    expect(screen.queryByText("Summarizes the whole staged selection.")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Investigate unresolved" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Use suggestion" })).toBeVisible();
  });

  it("shows whole-selection synthesis independently of sampled detailed inspection", async () => {
    const whole = { ...suggestion(), messageScope: StagedMessageScope.WHOLE_SELECTION, messageScopeExplanation: "The complete staged inventory and selected key changes support this summary.", unknowns: ["Deployment behavior still needs confirmation"] };
    vi.mocked(startMessage).mockResolvedValue({ ...job("succeeded"), result: whole });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Whole-selection draft");
    expect(screen.getByText("Summarizes the whole staged selection.")).toBeVisible();
    expect(screen.getByText("Detailed evidence inspected: 1 of 2 staged files.")).toBeVisible();
    expect(screen.getByText("Deployment behavior still needs confirmation")).toBeVisible();
    expect(screen.queryByTestId("commit-message-partial-coverage")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Use suggestion" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Investigate remaining" })).not.toBeInTheDocument();
    expect(startMessage).toHaveBeenCalledTimes(1);
    reviewEvidence();
    expect(screen.getByRole("list", { name: "Files without detailed inspection" })).toHaveTextContent("ui/view.tsx");
    expect(screen.queryByRole("list", { name: "Uncovered staged files" })).not.toBeInTheDocument();
  });

  it("offers further synthesis for substantive gaps even when every file has detailed evidence", async () => {
    const limited = { ...suggestion(), messageScope: StagedMessageScope.LIMITED, messageScopeExplanation: "No new evidence resolved the uncertain deployment behavior. Investigate that theme before relying on this draft.", coverage: create(StagedMessageCoverageSchema, { coveredPaths: ["api/source.go", "ui/view.tsx"], uncoveredPaths: [], partial: false, matchedEdits: 3, totalEdits: 3 }) };
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job("succeeded"), id: "limited-continuation", continuationOfJobId: "job-1", result: limited });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByText("Limited draft");
    expect(screen.getByText(limited.messageScopeExplanation)).toBeVisible();
    expect(screen.getByText("Detailed evidence inspected: 2 of 2 staged files.")).toBeVisible();
    expect(screen.getByRole("button", { name: "Use limited suggestion" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Investigate unresolved" })).toBeVisible();
    expect(screen.getByRole("heading", { name: "Previous draft kept" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Use previous draft" })).toBeVisible();
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it("lets a whole-selection continuation supersede the prior partial draft without requiring every patch", async () => {
    const whole = { ...suggestion(), id: "whole-draft", title: "fix: summarize all affected themes", messageScope: StagedMessageScope.WHOLE_SELECTION, messageScopeExplanation: "Read the full inventory and selected important changes." };
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job("succeeded"), id: "continuation-1", continuationOfJobId: "job-1", result: whole });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByText("Whole-selection draft");
    expect(screen.queryByRole("heading", { name: "Previous draft kept" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Use suggestion" })).toBeVisible();
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it("keeps the earlier draft available when further investigation still returns a partial message", async () => {
    const newer = { ...suggestion(), id: "newer-partial", title: "fix: describe additional changes" };
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job("succeeded"), id: "continuation-1", continuationOfJobId: "job-1", result: newer });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByRole("heading", { name: newer.title });
    expect(screen.getByRole("heading", { name: "Previous draft kept" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Use partial suggestion" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Investigate remaining" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Use previous draft" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it("distinguishes initial sampled detail from completed investigation receipts", async () => {
    const initial = collection();
    const file = initial.snapshot?.files[0];
    if (!file) throw new Error("Fixture needs an initial staged file");
    file.patch = "+initial detail";
    vi.mocked(collectMessage).mockResolvedValue(initial);
    vi.mocked(startMessage).mockResolvedValue({ ...job("succeeded"), snapshot: initial.snapshot, continuationOfJobId: "previous-job", evidenceFilesRead: 2, evidenceFilesTotal: 2 });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    reviewEvidence();
    expect(screen.getByText("Additional detailed files read: 2")).toBeVisible();
    expect(screen.getByText("Initial patch details: 1 file. Initial evidence limits: 0 files.")).toBeVisible();
    expect(screen.getByText(/These counts describe the initial evidence only/)).toBeVisible();
    expect(screen.queryByText(/Agent input uses bounded summaries/)).not.toBeInTheDocument();
  });

  it("offers explicit further investigation beside using an agent partial draft", async () => {
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded"));
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    const use = screen.getByRole("button", { name: "Use partial suggestion" });
    const investigate = screen.getByRole("button", { name: "Investigate remaining" });
    expect(within(screen.getByTestId("commit-message-actions")).getByRole("button", { name: "Use partial suggestion" })).toBe(use);
    expect(within(screen.getByTestId("commit-message-actions")).getByRole("button", { name: "Investigate remaining" })).toBe(investigate);
    expect(use).toHaveAccessibleName("Use partial suggestion");
    expect(investigate).toHaveAccessibleName("Investigate remaining");
    expect(startMessage).toHaveBeenCalledTimes(1);
  });

  it.each(["failed", "cancelled"])("keeps a usable previous draft if further investigation is %s", async status => {
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job(status), id: "continuation-1", error: status === "failed" ? "Investigation could not finish" : "" });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByRole("heading", { name: "Previous draft kept" });
    const previous = screen.getByRole("button", { name: "Use previous draft" });
    expect(previous).toBeEnabled();
    fireEvent.click(previous);
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(startMessage).toHaveBeenCalledTimes(2);
    const [first, second] = vi.mocked(startMessage).mock.calls.map(args => args[0]);
    expect(second?.requestKey).not.toBe(first?.requestKey);
  });

  it("keeps the previous draft visible but unapplied during uncertain continuation admission", async () => {
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockRejectedValueOnce(new ConnectError("Reply lost", Code.Unavailable));
    vi.mocked(getMessageJob).mockRejectedValue(new ConnectError("Status unavailable", Code.Unavailable));
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByRole("heading", { name: "Could not confirm launch" });
    expect(screen.getByRole("heading", { name: "Previous draft kept" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Reconnect to job" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Use previous draft" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Use partial suggestion" })).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("");
    expect(startMessage).toHaveBeenCalledTimes(2);
  });

  it("shows investigation evidence-read progress separately from previous message coverage", async () => {
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job(), id: "continuation-1", continuationOfJobId: "job-1", evidenceFilesRead: 80, evidenceFilesTotal: 285 });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByText("Additional detailed files read: 80");
    fireEvent.click(screen.getByText("Previous draft kept"));
    expect(screen.getByText("Fully describes 1 of 2 staged files.")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Use previous draft" })).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("");
  });

  it("compares human edits before using a previous draft after investigation fails", async () => {
    vi.mocked(startMessage).mockResolvedValueOnce(job("succeeded")).mockResolvedValueOnce({ ...job("failed"), id: "continuation-1", error: "Investigation could not finish" });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "My own message" } });
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Agent suggestion");
    fireEvent.click(screen.getByRole("button", { name: "Investigate remaining" }));
    await screen.findByRole("heading", { name: "Previous draft kept" });
    fireEvent.click(screen.getByRole("button", { name: "Use previous draft" }));
    await screen.findByRole("heading", { name: "Keep your edits in view" });
    expect(screen.getByText("Agent suggestion")).toBeVisible();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("My own message");
    expect(screen.getByRole("button", { name: "Use replacement" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Keep mine" }));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("My own message");
  });

  it("distinguishes absent related context from captured staged evidence", async () => {
    const captured = collection(false);
    captured.contexts = [];
    const capturedFile = captured.snapshot?.files[0];
    if (!capturedFile) throw new Error("Fixture needs a captured staged file");
    capturedFile.patch = "diff --git a/api/source.go b/api/source.go\n+read staged evidence";
    vi.mocked(collectMessage).mockResolvedValue(captured);
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByRole("heading", { name: "No reusable message found" });
    expect(screen.getByText(/An agent can draft for the whole selection using staged-diff evidence/)).toBeVisible();
    reviewEvidence();
    expect(screen.getByText(/No related work context is available/)).toBeVisible();
    expect(screen.getByText("Initial patch details: 1 · 0 sources")).toBeVisible();
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("starts deep investigation directly from the immutable collection without a quick parent", async () => {
    vi.mocked(collectMessage).mockResolvedValue(collection(false));
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByRole("heading", { name: "No reusable message found" });
    expect(startMessage).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("commit-message-start-deep"));
    await waitFor(() => expect(startMessage).toHaveBeenCalledTimes(1));
    expect(startMessage).toHaveBeenCalledWith(expect.objectContaining({
      repositoryId: "repo-1", collectionId: "collection-1", snapshotDigest: snapshot.digest,
      mode: StagedMessageMode.DEEP,
    }));
  });

  it("starts the quick draft as an explicit, mode-bound alternative", async () => {
    vi.mocked(collectMessage).mockResolvedValue(collection(false));
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByRole("heading", { name: "No reusable message found" });
    fireEvent.click(screen.getByRole("button", { name: "Start quick draft" }));
    await waitFor(() => expect(startMessage).toHaveBeenCalledTimes(1));
    expect(startMessage).toHaveBeenCalledWith(expect.objectContaining({ mode: StagedMessageMode.QUICK }));
  });

  it.each([
    ["failed_precondition: Sign in through a trusted browser session before starting a drafting agent", "Sign in through a trusted browser session"],
    ["unauthenticated: 401 Unauthorized", "Drafting could not verify your sign-in"],
  ])("surfaces actionable access recovery while launch remains unconfirmed (%s)", async (error, guidance) => {
    vi.mocked(startMessage).mockResolvedValue({ ...job(), executionId: "", error });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Suggestion in progress" });
    expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent(guidance);
    expect(screen.getByRole("button", { name: "Cancel request" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Start quick draft" })).not.toBeInTheDocument();
  });

  it("surfaces trusted-browser sign-in guidance from a durable failed job", async () => {
    vi.mocked(startMessage).mockResolvedValue({ ...job("failed"), executionId: "", error: "failed_precondition: Sign in through a trusted browser session before starting a drafting agent" });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Drafting request failed" });
    expect(screen.getByRole("alert")).toHaveTextContent("Sign in through a trusted browser session before starting a drafting agent");
    expect(screen.getByText("Sign in through a trusted browser session before starting a drafting agent.")).toBeVisible();
    expect(screen.getByTestId("commit-suggestion-standing")).toHaveTextContent("failed_precondition: Sign in through a trusted browser session");
    expect(screen.getByTestId("commit-suggestion-standing")).toHaveTextContent("Last stage: Reading staged changes");
  });

  it("defers retry for a typed Workspace Sandbox maintenance refusal and reports known no-start", async () => {
    vi.mocked(getMessageProviderReadiness).mockResolvedValue(create(StagedMessageProviderReadinessSchema, { provider: "workspace-sandbox", state: "closed", known: true, observedAt: new Date().toISOString(), message: "Workspace Sandbox is in lifecycle maintenance." }));
    vi.mocked(startMessage).mockResolvedValue({ ...job("awaiting_provider"), executionId: "workflow-1", errorCode: "provider_admission_maintenance", retryable: true, executionStartedKnown: true, executionStarted: false, tokensKnown: true, tokensUsed: 0n, chargeKnown: true, chargeMicroUsd: 0n, error: "Agent execution is paused for Workspace Sandbox maintenance; no agent work started." });
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Waiting for provider admission" });
    expect(screen.getByRole("status")).toHaveTextContent("Agent did not start.");
    expect(screen.getByRole("status")).toHaveTextContent("Agent tokens used: 0.");
    expect(screen.getByTestId("commit-suggestion-standing")).toHaveTextContent("Marginal charge: $0 USD");
    expect(screen.getByRole("status")).toHaveTextContent("Retry remains unavailable while the provider is closed or its readiness is unknown.");
    expect(screen.queryByRole("button", { name: /Retry quick draft/ })).not.toBeInTheDocument();
    expect(retryMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("offers an explicit new-job retry for a provider wait after readiness opens", async () => {
    vi.mocked(getMessageProviderReadiness).mockResolvedValue(create(StagedMessageProviderReadinessSchema, { provider: "workspace-sandbox", state: "open", known: true, observedAt: new Date().toISOString(), message: "Workspace Sandbox is ready for agent runs." }));
    vi.mocked(startMessage).mockResolvedValue({ ...job("awaiting_provider"), executionId: "workflow-1", errorCode: "provider_admission_maintenance", retryable: true, executionStartedKnown: true, executionStarted: false, tokensKnown: true, tokensUsed: 0n, chargeKnown: true, chargeMicroUsd: 0n, error: "Agent execution is paused for Workspace Sandbox maintenance; no agent work started." });
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Waiting for provider admission" });
    const retry = await screen.findByRole("button", { name: "Retry quick draft" });
    expect(screen.getByRole("status")).toHaveTextContent("Workspace Sandbox readiness is confirmed open.");
    fireEvent.click(retry);
    await waitFor(() => expect(retryMessage).toHaveBeenCalledTimes(1));
    expect(retryMessage).toHaveBeenCalledWith(expect.objectContaining({ jobId: "job-1", snapshotDigest: snapshot.digest, requestKey: expect.any(String), mode: StagedMessageMode.QUICK }));
    expect(startMessage).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("offers retry for a pre-start Sandbox failure without an execution ID", async () => {
    vi.mocked(startMessage).mockResolvedValue({
      ...job("failed"),
      executionId: "",
      errorCode: "sandbox_lifecycle_unavailable",
      retryable: true,
      executionStartedKnown: true,
      executionStarted: false,
      tokensKnown: true,
      tokensUsed: 0n,
      chargeKnown: true,
      chargeMicroUsd: 0n,
      error: "Workspace Sandbox could not access its private lifecycle control socket.",
    });
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Drafting failed" });

    expect(screen.getByRole("alert")).toHaveTextContent("The agent did not start; no agent work was performed.");
    expect(screen.getByRole("alert")).toHaveTextContent("Retry starts a new job from this saved selection; the agent did not start.");
    fireEvent.click(await screen.findByRole("button", { name: "Retry quick draft" }));

    await waitFor(() => expect(retryMessage).toHaveBeenCalledWith(expect.objectContaining({
      jobId: "job-1",
      snapshotDigest: snapshot.digest,
      requestKey: expect.any(String),
      mode: StagedMessageMode.QUICK,
    })));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("does not retry a failed launch with no handle and unknown start status", async () => {
    vi.mocked(startMessage).mockResolvedValue({
      ...job("failed"),
      executionId: "",
      errorCode: "agent_execution_failed",
      retryable: true,
      executionStartedKnown: false,
      error: "Agent start could not be confirmed.",
    });
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Drafting request failed" });

    expect(screen.getByRole("alert")).toHaveTextContent("We could not confirm whether the agent started.");
    expect(screen.queryByRole("button", { name: "Retry quick draft" })).not.toBeInTheDocument();
  });

  it("keeps the failed job attached when readiness closes between check and retry", async () => {
    vi.mocked(getMessageProviderReadiness)
      .mockResolvedValueOnce(create(StagedMessageProviderReadinessSchema, { provider: "workspace-sandbox", state: "open", known: true, observedAt: new Date().toISOString(), message: "Workspace Sandbox is ready for agent runs." }))
      .mockResolvedValue(create(StagedMessageProviderReadinessSchema, { provider: "workspace-sandbox", state: "closed", known: true, observedAt: new Date().toISOString(), message: "Workspace Sandbox is in lifecycle maintenance." }));
    vi.mocked(startMessage).mockResolvedValue({ ...job("awaiting_provider"), executionId: "workflow-1", errorCode: "provider_admission_maintenance", retryable: true, executionStartedKnown: true, executionStarted: false, tokensKnown: true, tokensUsed: 0n, chargeKnown: true, chargeMicroUsd: 0n, error: "Agent execution is paused for Workspace Sandbox maintenance; no agent work started." });
    vi.mocked(retryMessage).mockRejectedValue(new ConnectError("runner provider readiness is not confirmed: Workspace Sandbox is in lifecycle maintenance", Code.FailedPrecondition));
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Waiting for provider admission" });
    fireEvent.click(await screen.findByRole("button", { name: "Retry quick draft" }));
    await waitFor(() => expect(retryMessage).toHaveBeenCalledTimes(1));
    expect(screen.queryByText("Starting drafting agent…")).not.toBeInTheDocument();
    await screen.findByText(/Retry remains unavailable while the provider is closed/);
    expect(screen.queryByRole("button", { name: "Retry quick draft" })).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("prioritizes same-request recovery over refreshing stale evidence after an uncertain launch", async () => {
    vi.mocked(startMessage).mockRejectedValue(new ConnectError("lost reply", Code.Unavailable));
    vi.mocked(getMessageJob).mockRejectedValue(new ConnectError("not admitted yet", Code.NotFound));
    const view = renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "No job found yet" });
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Staged selection changed" }));
    view.rerender(<Harness version={2} />);
    await screen.findByTestId("commit-message-stale");
    expect(screen.getByTestId("commit-message-primary")).toHaveTextContent("Retry same request");
    expect(collectMessage).toHaveBeenCalledTimes(1);
  });

  it.each([true, false])("keeps reload recovery reachable after a job-not-found response (frozen intent: %s)", async frozen => {
    const requestKey = "pending-admission";
    const admissionRequest = { repositoryId: "repo-1", collectionId: "collection-1", snapshotDigest: snapshot.digest, selectedContextIds: ["context-1"], operatorNote: "Original intent", requestKey };
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ requestKey, ...(frozen ? { admissionRequest } : {}) }));
    vi.mocked(getMessageJob).mockRejectedValue(new ConnectError("not admitted yet", Code.NotFound));
    renderWithProviders(<Harness initial="Keep my message" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByRole("heading", { name: "No job found yet" });
    const primary = screen.getByTestId("commit-message-primary");
    expect(primary).toHaveTextContent(frozen ? "Retry same request" : "Reconnect to job");
    fireEvent.click(primary);
    if (frozen) await waitFor(() => expect(startMessage).toHaveBeenCalledWith({ ...admissionRequest, mode: StagedMessageMode.QUICK }));
    else {
      await waitFor(() => expect(getMessageJob).toHaveBeenCalledTimes(2));
      expect(startMessage).not.toHaveBeenCalled();
    }
    expect(collectMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("disables secondary agent launch while the index is changing", async () => {
    const view = renderWithProviders(<Harness />);
    await gathered();
    view.rerender(<Harness pending />);
    const launch = screen.getByRole("button", { name: "Ask agent to complete" });
    expect(launch).toBeDisabled();
    fireEvent.click(launch);
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("shows stopping immediately while the cancellation request is unresolved", async () => {
    vi.mocked(cancelMessageJob).mockImplementation(() => new Promise(() => undefined));
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Cancel agent" }));
    expect(screen.getByRole("heading", { name: "Requesting cancellation…" })).toBeVisible();
    expect(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Cancel agent" })).toBeDisabled();
  });
  it("keeps active suggestion progress compact and tucks queue and execution details away", async () => {
    const queued: QueuedStageSelection = { id: "next", paths: ["api/next.go"], queuedAt: "now", state: "staged" };
    renderWithProviders(<Harness queuedGroups={[queued]} onShowQueue={vi.fn()} />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");

    expect(screen.queryByTestId("dialog-queued-next")).not.toBeInTheDocument();
    expect(screen.queryByText("Review evidence")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Hide and keep staging" })).toBeVisible();
    const details = screen.getByText("Agent details").closest("details");
    expect(details).not.toHaveAttribute("open");
    fireEvent.click(screen.getByText("Agent details"));
    expect(await screen.findByRole("link", { name: "Open workflow execution" })).toBeVisible();
  });
  it("distinguishes a saved request from an agent launch when the owner handle is unknown", async () => {
    vi.mocked(startMessage).mockResolvedValue({ ...job(), executionId: "", error: "Owner acknowledgement unavailable" });
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Suggestion in progress" });
    expect(screen.getByText("Confirming launch")).toBeVisible();
    expect(screen.getByText("elapsed")).toBeVisible();
    expect(screen.getByRole("button", { name: "Reconnect to job" })).toBeVisible();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });
  it("recovers an uncertain launch by reconnecting to the same request without redispatch", async () => {
    vi.mocked(startMessage).mockRejectedValue(new ConnectError("Owner unavailable", Code.Unavailable));
    vi.mocked(getMessageJob).mockRejectedValue(new ConnectError("Owner unavailable", Code.Unavailable));
    renderWithProviders(<Harness initial="Keep the operator text" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Could not confirm launch" });
    expect(screen.getByTestId("commit-message-primary")).toHaveTextContent("Reconnect to job");
    expect(screen.queryByRole("button", { name: "Start quick draft" })).not.toBeInTheDocument();
    vi.mocked(getMessageJob).mockResolvedValue(job());
    fireEvent.click(screen.getByRole("button", { name: "Reconnect to job" }));
    await screen.findByText("Suggestion in progress");
    expect(startMessage).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep the operator text");
  });
  it("shows immediate launch feedback above evidence while admission is unresolved", async () => {
    vi.mocked(startMessage).mockImplementation(() => new Promise(() => undefined));
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    reviewEvidence();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    expect(screen.getByRole("heading", { name: "Starting drafting agent…" })).toBeVisible();
    expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent("Confirming your drafting request.");
    expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent("Your message stays unchanged");
    expect(screen.getByRole("button", { name: "Hide while agent starts" })).toBeEnabled();
    expect(screen.getByRole("checkbox", { name: /Matching saved work/ })).toBeDisabled();
    expect(screen.queryByText("fix: retain staged source")).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("follows a durable job by request key before the Start acknowledgement arrives", async () => {
    vi.mocked(startMessage).mockImplementation(() => new Promise(() => undefined));
    vi.mocked(getMessageJob).mockImplementation(async (_repo, _id, requestKey) => requestKey ? job("running") : job());
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");
    expect(screen.queryByRole("heading", { name: "Starting drafting agent…" })).not.toBeInTheDocument();
    expect(getMessageJob).toHaveBeenCalledWith("repo-1", "", expect.any(String));
    expect(screen.getByRole("button", { name: "Hide and keep staging" })).toBeEnabled();
    expect(startMessage).toHaveBeenCalledTimes(1);
  });

  it("keeps failed admission status unconfirmed when no execution handle was returned", async () => {
    vi.mocked(startMessage).mockResolvedValue(create(StagedMessageJobSchema, { ...job("failed"), executionId: "", error: "start message workflow: unauthenticated: 401 Unauthorized" }));
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByRole("heading", { name: "Drafting request failed" });
    expect(screen.getByRole("alert")).toHaveTextContent("We could not confirm whether the agent started");
    expect(screen.getByRole("button", { name: "Recheck staged selection" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Reconnect to job" })).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
    expect(startMessage).toHaveBeenCalledTimes(1);
  });

  it("keeps all 4096 staged identities while previewing bounded evidence and uncovered paths", async () => {
    const large = collection();
    if (!large.snapshot || !large.suggestions[0]?.coverage) throw new Error("fixture lacks snapshot coverage");
    large.snapshot.files = Array.from({ length: 4096 }, (_, index) => create(StagedMessageFileSchema, { path: `scenarios/work-${index % 4}/file-${index}.go`, newBlobId: `blob-${index}`, patch: index < 64 ? "@@ selected patch" : "", omissionReason: index < 64 ? "" : "detail budget exhausted" }));
    const omitted = large.snapshot.files.slice(64);
    large.omissions = omitted.map(file => create(OmissionSchema, { path: file.path, reason: file.omissionReason }));
    large.suggestions[0].coverage.coveredPaths = large.snapshot.files.slice(0, 64).map(file => file.path);
    large.suggestions[0].coverage.uncoveredPaths = omitted.map(file => file.path);
    large.suggestions[0].coverage.totalEdits = 4096;
    large.suggestions[0].coverage.matchedEdits = 64;
    vi.mocked(collectMessage).mockResolvedValue(large);
    renderWithProviders(<Harness count={4096} />);
    await gathered();
    const dialog = screen.getByRole("dialog", { name: "Commit message suggestions" });
    expect(dialog).toHaveTextContent("Staged selection: 4,096 files");
    expect(dialog).not.toHaveTextContent("Initial patch details: 64 files");
    reviewEvidence();
    expect(dialog).toHaveTextContent("Initial patch details: 64 files");
    expect(dialog).toHaveTextContent("Fully describes 64 of 4,096 staged files");
    expect(dialog).toHaveTextContent("Initial evidence limits: 4,032 files");
    expect(dialog).toHaveTextContent("Evidence limits do not change which files will be committed");
    expect(dialog.querySelectorAll("li").length).toBeLessThan(100);
    const paths = screen.getByRole("list", { name: "Uncovered staged files" });
    expect(within(paths).getAllByRole("listitem")).toHaveLength(20);
    fireEvent.click(screen.getByRole("button", { name: "Show 20 more uncovered staged files" }));
    expect(within(paths).getAllByRole("listitem")).toHaveLength(40);
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(checkMessage).toHaveBeenCalledWith("repo-1", snapshot.digest);
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("renders related sources deliberately in small batches and preserves checked intent when collapsed", async () => {
    const large = collection();
    const original = large.contexts[0];
    if (!original) throw new Error("fixture lacks source");
    large.contexts = Array.from({ length: 100 }, (_, index) => ({ ...original, id: `context-${index}`, title: `Related work ${index}`, matchedPaths: Array.from({ length: 4096 }, (_, file) => `src/file-${file}.go`) }));
    vi.mocked(collectMessage).mockResolvedValue(large);
    renderWithProviders(<Harness count={4096} />);
    await gathered();
    const dialog = screen.getByRole("dialog", { name: "Commit message suggestions" });
    expect(dialog.querySelectorAll("input[type=checkbox]")).toHaveLength(0);
    const summary = screen.getByText("Review evidence");
    fireEvent.click(summary);
    expect(screen.getAllByRole("checkbox")).toHaveLength(10);
    expect(dialog.querySelectorAll("li").length).toBeLessThan(250);
    fireEvent.click(screen.getByRole("checkbox", { name: /Related work 0/ }));
    fireEvent.click(summary);
    fireEvent.click(summary);
    await waitFor(() => expect(screen.getByRole("checkbox", { name: /Related work 0/ })).toBeChecked());
    fireEvent.click(screen.getByRole("button", { name: "Show 10 more related sources" }));
    expect(screen.getAllByRole("checkbox")).toHaveLength(20);
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("does not treat omitted patch details as uncovered retained-message coverage", async () => {
    const full = collection();
    if (!full.snapshot || !full.suggestions[0]?.coverage) throw new Error("fixture lacks snapshot coverage");
    full.snapshot.files = Array.from({ length: 4096 }, (_, index) => create(StagedMessageFileSchema, { path: `src/file-${index}.go`, newBlobId: `blob-${index}`, omissionReason: "detail budget exhausted" }));
    full.omissions = full.snapshot.files.map(file => create(OmissionSchema, { path: file.path, reason: file.omissionReason }));
    full.suggestions[0].coverage.partial = false;
    full.suggestions[0].coverage.coveredPaths = full.snapshot.files.map(file => file.path);
    full.suggestions[0].coverage.uncoveredPaths = [];
    full.suggestions[0].coverage.totalEdits = 4096;
    full.suggestions[0].coverage.matchedEdits = 4096;
    vi.mocked(collectMessage).mockResolvedValue(full);
    renderWithProviders(<Harness count={4096} />);
    suggest();
    await screen.findByText("Reusable suggestion", { selector: "span" });
    expect(screen.getByRole("button", { name: "Use suggestion" })).toBeEnabled();
    expect(screen.getByRole("dialog", { name: "Commit message suggestions" })).toHaveTextContent("Fully describes 4,096 of 4,096 staged files");
    expect(screen.queryByTestId("commit-message-partial-coverage")).not.toBeInTheDocument();
    reviewEvidence();
    expect(screen.getByRole("dialog", { name: "Commit message suggestions" })).toHaveTextContent("Initial evidence limits: 4,096 files");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("splits existing multiline messages and preserves unknown folded trailers while editing", () => {
    renderWithProviders(<Harness initial={"fix: old title\n\nOperator description.\n\nX-Custom: keep\n  folded value"} />);
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue("fix: old title");
    expect(screen.getByRole("textbox", { name: /Description/ })).toHaveValue("Operator description.");
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "fix: new title" } });
    expect(screen.getByTestId("serialized-message").textContent).toBe("fix: new title\n\nOperator description.\n\nX-Custom: keep\n  folded value");
    fireEvent.change(screen.getByTestId("commit-message-description"), { target: { value: "First paragraph.\n\n" } });
    expect(screen.getByTestId("commit-message-description")).toHaveValue("First paragraph.\n\n");
    expect(collectMessage).not.toHaveBeenCalled();
  });

  it("accepts a partial reusable suggestion without starting an agent and keeps unknown references", async () => {
    renderWithProviders(<Harness initial={"\n\nX-Custom: operator-value"} />);
    await gathered();
    expect(screen.getByTestId("commit-message-partial-coverage")).toHaveTextContent("Review them before using this draft");
    reviewEvidence();
    expect(screen.getByRole("list", { name: "Uncovered staged files" })).toHaveTextContent("ui/view.tsx");
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(screen.getByTestId("commit-message-trailers")).toHaveValue("X-Custom: operator-value\nVrooli-Proposal: saved-reference");
    expect(startMessage).not.toHaveBeenCalled();
    expect(checkMessage).toHaveBeenCalledWith("repo-1", snapshot.digest);
  });

  it("applying a suggestion only edits the message; the separate Commit action receives all fields", async () => {
    const commit = vi.fn();
    renderWithProviders(<CommitHarness onCommit={commit} />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(commit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("commit-button"));
    expect(commit).toHaveBeenCalledWith("fix: retain staged source\n\nRead the selected version and related updates.\n\nX-Custom: keep\nVrooli-Proposal: saved-reference", expect.objectContaining({ amend: false, conventional: false }));
  });

  it("offers explicit Start or Cancel when context exists without a reusable message", async () => {
    vi.mocked(collectMessage).mockResolvedValue(collection(false));
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByText("No reusable message found", { selector: "h3" });
    expect(screen.queryByRole("button", { name: "Use suggestion" })).not.toBeInTheDocument();
    expect(startMessage).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Hide suggestions" }));
    expect(startMessage).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    fireEvent.click(screen.getByRole("button", { name: "Start quick draft" }));
    await waitFor(() => expect(startMessage).toHaveBeenCalledTimes(1));
    await screen.findByText("Suggestion in progress");
    expect(screen.getByTestId("commit-message-input")).toHaveValue("");
  });

  it("offers a full retained message with exact coverage without invoking an agent", async () => {
    const full = collection();
    const first = full.suggestions[0];
    if (!first?.coverage) throw new Error("fixture lacks coverage");
    first.coverage.partial = false;
    first.coverage.matchedEdits = 3;
    first.coverage.uncoveredPaths = [];
    full.status = "ready";
    vi.mocked(collectMessage).mockResolvedValue(full);
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByText("Reusable suggestion", { selector: "span" });
    fireEvent.click(screen.getByRole("button", { name: "Use suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue(first.title));
    expect(startMessage).not.toHaveBeenCalled();
  });

  it.each([
    ["links the suggested continuation by default", undefined, true],
    ["accepts the suggestion without the continuation trailer", "Don't link a continuation", false],
  ])("%s", async (_name, choice, linked) => {
    const full = collection();
    const first = full.suggestions[0];
    if (!first?.coverage) throw new Error("fixture lacks coverage");
    first.coverage.partial = false;
    first.coverage.matchedEdits = 3;
    first.coverage.uncoveredPaths = [];
    full.status = "ready";
    const predecessor = "0e1f1210438aa0e1f1210438aa0e1f1210438aa";
    full.continuations = [create(StagedMessageContinuationSchema, { commit: predecessor, subject: "fix: retain staged source p1", reason: "Shares 2 of 2 staged files", sharedPaths: 2,
      trailers: [{ key: "Vrooli-Effort", value: "effort:gct-polish" }, { key: "Vrooli-Continues", value: predecessor }] })];
    vi.mocked(collectMessage).mockResolvedValue(full);
    renderWithProviders(<Harness />);
    suggest();
    await screen.findByText("Reusable suggestion", { selector: "span" });
    const options = within(screen.getByTestId("commit-message-continuation"));
    expect(options.getByRole("radio", { name: /0e1f121043 · fix: retain staged source p1/ })).toBeChecked();
    if (choice) fireEvent.click(options.getByRole("radio", { name: choice }));
    fireEvent.click(screen.getByRole("button", { name: "Use suggestion" }));
    const trailers = `Vrooli-Effort: effort:gct-polish\nVrooli-Continues: ${predecessor}`;
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue(first.title));
    const own = first.trailers.map(trailer => `${trailer.key}: ${trailer.value}`);
    expect(screen.getByTestId("commit-message-trailers")).toHaveValue([...own, ...(linked ? [trailers] : [])].join("\n"));
  });

  it("binds selected related context and the operator note only on explicit agent start", async () => {
    renderWithProviders(<Harness />);
    await gathered();
    reviewEvidence();
    fireEvent.click(screen.getByText(/Add context/));
    fireEvent.click(screen.getByRole("checkbox", { name: /Matching saved work/ }));
    fireEvent.change(screen.getByRole("textbox", { name: /Why were these changes needed/ }), { target: { value: "Avoid restoring unrelated staged files." } });
    expect(startMessage).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await waitFor(() => expect(startMessage).toHaveBeenCalledWith(expect.objectContaining({ repositoryId: "repo-1", collectionId: "collection-1", snapshotDigest: snapshot.digest, selectedContextIds: ["context-1"], operatorNote: "Avoid restoring unrelated staged files.", requestKey: expect.any(String) })));
  });

  it("preselects only verified retained intent, permits unchecking all, and infers no authorship trailers", async () => {
    const captured = collection();
    const first = captured.suggestions[0];
    const retained = captured.contexts[0];
    if (!first || !retained) throw new Error("fixture requires a retained suggestion");
    first.sourceIds = ["context-1", "speculative", "private"];
    first.trailers = [];
    retained.fullMatch = true;
    retained.status = "retained_edits_included";
    retained.body = "Explains the retained change. Co-Authored-By: not an attribution instruction.";
    captured.contexts.push({ ...retained, id: "speculative", kind: "session_event", title: "Possibly related session", fullMatch: false, status: "possibly_related" }, { ...retained, id: "private", title: "Private source", status: "private" });
    vi.mocked(collectMessage).mockResolvedValue(captured);
    renderWithProviders(<Harness />);
    await gathered();
    reviewEvidence();
    expect(screen.getByRole("checkbox", { name: /Matching saved work/ })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Possibly related session/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: /Private source/ })).not.toBeChecked();
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue(first.title));
    expect(screen.getByTestId("commit-message-trailers")).toHaveValue("");
    expect(startMessage).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    const disclosure = screen.getByText("Review evidence");
    if (!disclosure.closest("details")?.open) fireEvent.click(disclosure);
    fireEvent.click(screen.getByRole("checkbox", { name: /Matching saved work/ }));
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await waitFor(() => expect(startMessage).toHaveBeenCalledWith(expect.objectContaining({ selectedContextIds: [] })));
  });

  it("cancels deterministic collection and ignores its late result", async () => {
    let finish: ((value: ReturnType<typeof collection>) => void) | undefined;
    vi.mocked(collectMessage).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    renderWithProviders(<Harness initial="Keep my title" />);
    suggest();
    expect(screen.getByText("Gathering evidence")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act(async () => finish?.(collection()));
    expect(screen.queryByText("Partial reusable suggestion")).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my title");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("requires comparison when the operator edits while suggestions are gathering", async () => {
    let finish: ((value: ReturnType<typeof collection>) => void) | undefined;
    vi.mocked(collectMessage).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    renderWithProviders(<Harness initial="Original title" />);
    suggest();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Hide suggestions" }));
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "Operator's revised title" } });
    await act(async () => finish?.(collection()));
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await screen.findByText("Keep your edits in view");
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Operator's revised title");
    fireEvent.click(screen.getByRole("button", { name: "Keep mine" }));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Operator's revised title");
  });

  it("checks exact staged applicability after worktree refreshes and before applying", async () => {
    const view = renderWithProviders(<Harness initial="Operator title" />);
    await gathered();
    view.rerender(<Harness initial="Operator title" version={2} />);
    await waitFor(() => expect(checkMessage).toHaveBeenCalledTimes(2));
    expect(screen.queryByTestId("commit-message-stale")).not.toBeInTheDocument();
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Index blob changed", currentSnapshotDigest: "snapshot-2" }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await screen.findByTestId("commit-message-stale");
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Operator title");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("lets the operator hide a pending launch without cancelling it", async () => {
    let finishStart: ((value: StagedMessageJob) => void) | undefined;
    vi.mocked(startMessage).mockImplementationOnce(() => new Promise(resolve => { finishStart = resolve; }));
    renderWithProviders(<Harness />);
    await gathered();

    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    const hide = await screen.findByRole("button", { name: "Hide while agent starts" });
    expect(hide).toBeEnabled();
    fireEvent.click(hide);

    expect(screen.getByTestId("commit-message-suggestions")).toHaveAttribute("data-state", "closed");
    expect(startMessage).toHaveBeenCalledTimes(1);
    expect(cancelMessageJob).not.toHaveBeenCalled();

    await act(async () => finishStart?.(job()));
    await waitFor(() => expect(localStorage.getItem("gct.messageDraft.repo-1")).toContain("job-1"));
    expect(cancelMessageJob).not.toHaveBeenCalled();
  });

  it("marks same-path staging drift stale while preserving the draft and editor", async () => {
    const view = renderWithProviders(<Harness initial="Existing text" />);
    await gathered();
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Staged contents changed" }));
    view.rerender(<Harness initial="Existing text" version={2} />);
    await screen.findByTestId("commit-message-stale");
    expect(screen.getByText("fix: retain staged source")).toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Existing text");
    expect(screen.getByRole("button", { name: "Refresh evidence" })).toBeInTheDocument();
  });

  it("keeps the owner job while hidden and cancellation pending until owner confirmation", async () => {
    renderWithProviders(<Harness />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");
    expect(screen.getByTestId("commit-message-work-ahead-hint")).toHaveTextContent("keep staging while the suggestion runs");
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "Hide progress" }));
    expect(cancelMessageJob).not.toHaveBeenCalled();
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "Human text during run" } });
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Cancel agent" }));
    await waitFor(() => expect(cancelMessageJob).toHaveBeenCalledWith("repo-1", "job-1", expect.any(String)));
    await screen.findByText("Stopping agent…");
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Human text during run");
    expect(screen.getAllByRole("button", { name: "Cancel agent" }).every(button => button.hasAttribute("disabled"))).toBe(true);
  });

  it("reattaches after reload using the persisted job handle without another Start", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1", requestKey: "request-1", initialMessage: "Before reload" }));
    renderWithProviders(<Harness initial="Saved human text" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalledWith("repo-1", "job-1", "request-1"));
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalled());
    expect(startMessage).not.toHaveBeenCalled();
    expect(collectMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Saved human text");
  });

  it("recovers a lost admission acknowledgement by request key, without dispatching", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ requestKey: "pending-admission", initialMessage: "" }));
    renderWithProviders(<Harness />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalledWith("repo-1", "", "pending-admission"));
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("bounds observer reattachment when an owner returns unchanged active state immediately", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(waitMessageJob).mockResolvedValue(job());
    const view = renderWithProviders(<Harness />);
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalled());
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 120)); });
    expect(vi.mocked(waitMessageJob).mock.calls.length).toBeLessThanOrEqual(2);
    view.unmount();
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("keeps following an awaiting-input job after a transient owner error", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("awaiting_input"));
    vi.mocked(waitMessageJob).mockResolvedValueOnce({ ...job("awaiting_input"), error: "Agent Manager unavailable" }).mockResolvedValueOnce(job("awaiting_input"));
    renderWithProviders(<Harness initial="Keep human text" />);
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalledTimes(1));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 450)); });
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalledTimes(2));
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    expect(await screen.findByRole("heading", { name: "Agent is waiting for input" })).toBeVisible();
    expect(screen.queryByText(/Status is temporarily unavailable/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reconnect to job" })).not.toBeInTheDocument();
    expect(startMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep human text");
  });

  it("surfaces a persisted active-job evidence error and reconnects its status observer", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1", requestKey: "request-1", initialMessage: "Keep human text" }));
    vi.mocked(getMessageJob).mockResolvedValue({ ...job("awaiting_input"), errorCode: "evidence_unavailable", error: "Agent Manager finished the execution, but its saved result evidence could not be read. The job remains attached; reconnect to retrieve the same result." });
    renderWithProviders(<Harness initial="Keep human text" />);
    suggest();
    await waitFor(() => expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent("Agent is waiting for input"));
    expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent("Last confirmed state: agent is waiting for input.");
    fireEvent.click(screen.getByRole("button", { name: "Reconnect to job" }));
    await waitFor(() => expect(waitMessageJob).toHaveBeenCalledTimes(2));
    expect(getMessageJob).toHaveBeenCalledTimes(1);
    expect(startMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep human text");
  });

  it("unstages files added after a suggestion so it describes the selection again", async () => {
    const described = snapshot.files.map(file => file.path);
    const onUnstage = vi.fn().mockResolvedValue(undefined);
    const view = renderWithProviders(<Harness staged={described} onUnstage={onUnstage} />);
    await gathered();
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Staged selection changed" }));
    view.rerender(<Harness version={2} staged={[...described, "docs/extra.md"]} onUnstage={onUnstage} />);
    expect(await screen.findByTestId("commit-message-stale")).toHaveTextContent("Staged selection changed. Your message");
    expect(screen.getByRole("list", { name: "Files staged after this suggestion" })).toHaveTextContent("docs/extra.md");
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: true, currentSnapshotDigest: snapshot.digest }));
    fireEvent.click(screen.getByRole("button", { name: "Unstage extras" }));
    await waitFor(() => expect(onUnstage).toHaveBeenCalledWith(["docs/extra.md"]));
    view.rerender(<Harness version={3} staged={described} onUnstage={onUnstage} />);
    await waitFor(() => expect(screen.queryByTestId("commit-message-stale")).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: "Use partial suggestion" })).toBeInTheDocument();
    expect(startMessage).not.toHaveBeenCalled();
  });

  it.each([
    ["authentication_required", "Restore access, then reconnect to the same job"],
    ["policy_denied", "Resolve the policy, then reconnect to the same job"],
  ])("explains persisted %s without implying the saved execution stopped", async (errorCode, recovery) => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1", requestKey: "request-1", initialMessage: "Keep human text" }));
    vi.mocked(getMessageJob).mockResolvedValue({ ...job(), errorCode, retryable: true, error: errorCode === "authentication_required" ? "Agent Manager authentication is required to reconnect to this saved execution. Restore access, then reconnect to the same job; no replacement was started." : "Agent Manager policy denied access to this saved execution. Resolve the policy, then reconnect to the same job; no replacement was started." });
    renderWithProviders(<Harness initial="Keep human text" />);
    suggest();
    await waitFor(() => expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent(recovery));
    expect(screen.getByTestId("commit-drafting-progress")).toHaveTextContent("no replacement was started");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("explains a proven pre-start authentication refusal and offers the saved-selection retry", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1", requestKey: "request-1", initialMessage: "Keep human text" }));
    vi.mocked(getMessageJob).mockResolvedValue({
      ...job("failed"), executionId: "", errorCode: "authentication_required", retryable: true,
      error: "Agent Manager sign-in is required before a drafting job can start.",
      executionStarted: false, executionStartedKnown: true, tokensUsed: 0n, tokensKnown: true,
      chargeMicroUsd: 0n, chargeKnown: true,
    });
    renderWithProviders(<Harness initial="Keep human text" />);
    suggest();
    expect(await screen.findByRole("alert")).toHaveTextContent("Sign in, then retry this saved selection.");
    expect(screen.getByRole("alert")).toHaveTextContent("The agent did not start; no agent work was performed.");
    expect(screen.getByRole("button", { name: "Retry quick draft" })).toBeEnabled();
  });

  it("turns an unstartable queue banner into a way to view the queue", async () => {
    const onShowQueue = vi.fn();
    const group: QueuedStageSelection = { id: "g1", paths: ["api/source.go"], queuedAt: "now", state: "queued", jobId: "job-1" };
    renderWithProviders(<Harness queuedGroups={[group]} onShowQueue={onShowQueue} />);
    await gathered();
    const banner = screen.getByTestId("dialog-queued-next");
    expect(banner).toHaveTextContent("View queue");
    fireEvent.click(banner);
    expect(onShowQueue).toHaveBeenCalled();
  });

  it("starts the next startable queued group from the dialog banner", async () => {
    const onShowQueue = vi.fn();
    const startQueued = vi.fn();
    const group: QueuedStageSelection = { id: "g2", paths: ["api/source.go", "ui/view.tsx"], queuedAt: "now", state: "queued" };
    renderWithProviders(<Harness queuedGroups={[group]} onShowQueue={onShowQueue} onStartQueuedSuggestion={startQueued} />);
    await gathered();
    const banner = screen.getByTestId("dialog-queued-next");
    expect(banner).toHaveTextContent("Start next Quick");
    fireEvent.click(screen.getByRole("button", { name: "Start next Quick" }));
    expect(startQueued).toHaveBeenCalledWith(group, StagedMessageMode.QUICK);
    expect(onShowQueue).not.toHaveBeenCalled();
  });

  it("starts an already-staged immutable queue group from the dialog banner", async () => {
    const onShowQueue = vi.fn();
    const startQueued = vi.fn();
    const group: QueuedStageSelection = { id: "g3", paths: ["api/queued.go"], queuedAt: "now", state: "staged" };
    renderWithProviders(<Harness queuedGroups={[group]} onShowQueue={onShowQueue} onStartQueuedSuggestion={startQueued} />);
    await gathered();
    const banner = screen.getByTestId("dialog-queued-next");
    expect(banner).toHaveTextContent("Start next Quick");
    fireEvent.click(screen.getByRole("button", { name: "Start next Quick" }));
    expect(startQueued).toHaveBeenCalledWith(group, StagedMessageMode.QUICK);
    expect(onShowQueue).not.toHaveBeenCalled();
  });

  it("skips the active staged commit head and starts the next queued tail", async () => {
    const startQueued = vi.fn();
    const head: QueuedStageSelection = { id: "head", paths: ["api/current.go"], queuedAt: "now", state: "staged", source: WorktreeSelectionSource.HEAD_TO_INDEX };
    const tail: QueuedStageSelection = { id: "tail", paths: ["api/next.go"], queuedAt: "now", state: "staged" };
    renderWithProviders(<Harness queuedGroups={[head, tail]} onStartQueuedSuggestion={startQueued} />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Start next Quick" }));
    expect(startQueued).toHaveBeenCalledWith(tail, StagedMessageMode.QUICK);
    expect(startQueued).not.toHaveBeenCalledWith(head, expect.anything());
  });

  it("offers parallel Quick and Deep suggestion starts in the main composer", async () => {
    const startAll = vi.fn();
    const group: QueuedStageSelection = { id: "tail", paths: ["api/next.go"], queuedAt: "now", state: "staged" };
    renderWithProviders(<Harness queuedGroups={[group]} onStartQueuedSuggestion={vi.fn()} onStartAllQueuedSuggestions={startAll} />);
    await gathered();
    fireEvent.click(screen.getByTestId("dialog-start-all-quick"));
    fireEvent.click(screen.getByTestId("dialog-start-all-deep"));
    expect(startAll).toHaveBeenNthCalledWith(1, StagedMessageMode.QUICK);
    expect(startAll).toHaveBeenNthCalledWith(2, StagedMessageMode.DEEP);
  });

  it("offers to queue already staged extras as a separate suggestion", async () => {
    const described = snapshot.files.map(file => file.path);
    const onQueueStagedExtras = vi.fn().mockResolvedValue(true);
    const view = renderWithProviders(<Harness staged={described} onQueueStagedExtras={onQueueStagedExtras} />);
    await gathered();
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Staged selection changed" }));
    view.rerender(<Harness version={2} staged={[...described, "docs/extra.md"]} onQueueStagedExtras={onQueueStagedExtras} />);
    await screen.findByRole("button", { name: "Queue extras + use" });
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: true, currentSnapshotDigest: snapshot.digest }));
    fireEvent.click(screen.getByRole("button", { name: "Queue extras + use" }));
    await waitFor(() => expect(onQueueStagedExtras).toHaveBeenCalledWith(["docs/extra.md"], ["api/source.go", "ui/view.tsx"]));
    await waitFor(() => {
      expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source");
      expect(screen.getByTestId("commit-message-description")).toHaveValue("Read the selected version and related updates.");
    });
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("refreshes instead of narrowing when a described file left the index", async () => {
    const onUnstage = vi.fn().mockResolvedValue(undefined);
    const view = renderWithProviders(<Harness staged={snapshot.files.map(file => file.path)} onUnstage={onUnstage} />);
    await gathered();
    vi.mocked(checkMessage).mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, reason: "Staged selection changed" }));
    view.rerender(<Harness version={2} staged={["api/source.go", "docs/extra.md"]} onUnstage={onUnstage} />);
    await screen.findByTestId("commit-message-stale");
    expect(screen.queryByRole("button", { name: /Unstage/ })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh evidence" })).toBeInTheDocument();
  });

  it("shows completed agent output as an unapplied suggestion and preserves edits", async () => {
    let finish: ((value: StagedMessageJob) => void) | undefined;
    vi.mocked(waitMessageJob).mockImplementation((_repo, _id, _key, signal) => new Promise((resolve, reject) => { finish = resolve; signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true }); }));
    renderWithProviders(<Harness initial="Original" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");
    await waitFor(() => expect(finish).toBeTypeOf("function"));
    fireEvent.click(screen.getByRole("button", { name: "Hide progress" }));
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "Edited while running" } });
    await act(async () => finish?.(job("succeeded")));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Edited while running");
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    expect(screen.getByText("Agent suggestion")).toBeInTheDocument();
    expect(screen.getByTestId("commit-message-partial-coverage")).toHaveTextContent("Some changes are not described by this result");
    expect(screen.queryByRole("button", { name: "Ask agent to complete" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Recheck staged selection" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await screen.findByText("Keep your edits in view");
    fireEvent.click(screen.getByRole("button", { name: "Use replacement" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(startMessage).toHaveBeenCalledTimes(1);
  });

  it("retains human edits made while a final applicability check is in flight", async () => {
    let finish: ((value: CheckStagedMessageResponse) => void) | undefined;
    renderWithProviders(<Harness initial="Original" />);
    await gathered();
    await waitFor(() => expect(checkMessage).toHaveBeenCalled());
    vi.mocked(checkMessage).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Hide suggestions" }));
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "Last second human edit" } });
    await act(async () => finish?.(create(CheckStagedMessageResponseSchema, { applicable: true })));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Last second human edit");
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByText("Keep your edits in view");
  });

  it("cannot apply a late suggestion check to another repository's editor", async () => {
    let finish: ((value: CheckStagedMessageResponse) => void) | undefined;
    const view = renderWithProviders(<Harness initial="Original repository text" />);
    await gathered();
    await waitFor(() => expect(checkMessage).toHaveBeenCalled());
    vi.mocked(checkMessage).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    view.rerender(<Harness initial="Original repository text" repo="repo-2" />);
    fireEvent.change(screen.getByTestId("commit-message-input"), { target: { value: "New repository message" } });
    await act(async () => finish?.(create(CheckStagedMessageResponseSchema, { applicable: true })));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("New repository message");
    expect(screen.getByTestId("serialized-message")).toHaveTextContent("New repository message");
  });

  it("rejects an older applicable reply after a complete staging cycle reports a newer index", async () => {
    let finish: ((value: CheckStagedMessageResponse) => void) | undefined;
    const view = renderWithProviders(<Harness initial="Keep this operator message" />);
    await gathered();
    await waitFor(() => expect(checkMessage).toHaveBeenCalled());
    vi.mocked(checkMessage)
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
      .mockResolvedValue(create(CheckStagedMessageResponseSchema, { applicable: false, currentSnapshotDigest: "new-index", reason: "New staged content" }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    view.rerender(<Harness initial="Keep this operator message" version={2} pending />);
    view.rerender(<Harness initial="Keep this operator message" version={3} />);
    await screen.findByTestId("commit-message-stale");
    await act(async () => finish?.(create(CheckStagedMessageResponseSchema, { applicable: true, currentSnapshotDigest: snapshot.digest })));
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep this operator message");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("rechecks a newer worktree-only status refresh and still accepts the unchanged staged subject", async () => {
    let finish: ((value: CheckStagedMessageResponse) => void) | undefined;
    const view = renderWithProviders(<Harness initial="Operator message" />);
    await gathered();
    await waitFor(() => expect(checkMessage).toHaveBeenCalled());
    vi.mocked(checkMessage).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    view.rerender(<Harness initial="Operator message" version={2} />);
    await waitFor(() => expect(checkMessage).toHaveBeenCalledTimes(3));
    await act(async () => finish?.(create(CheckStagedMessageResponseSchema, { applicable: true, currentSnapshotDigest: snapshot.digest })));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(checkMessage).toHaveBeenCalledTimes(4);
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("ignores a late successful wait response after confirmed cancellation", async () => {
    let finish: ((value: StagedMessageJob) => void) | undefined;
    vi.mocked(waitMessageJob).mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    vi.mocked(cancelMessageJob).mockResolvedValue(job("cancelled"));
    renderWithProviders(<Harness initial="Keep the operator message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Ask agent to complete" }));
    await screen.findByText("Suggestion in progress");
    await waitFor(() => expect(finish).toBeTypeOf("function"));
    fireEvent.click(within(screen.getByRole("dialog", { name: "Commit message suggestions" })).getByRole("button", { name: "Cancel agent" }));
    await screen.findByText("Cancelled", { selector: "h3" });
    await act(async () => finish?.(job("succeeded")));
    expect(screen.queryByText("Agent suggestion")).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep the operator message");
  });

  it("shows failures with retry evidence collection and never restarts an agent automatically", async () => {
    vi.mocked(collectMessage).mockRejectedValue(new Error("Context provider unavailable"));
    renderWithProviders(<Harness initial="Keep text" />);
    suggest();
    await screen.findByRole("alert");
    expect(screen.getByRole("button", { name: "Recheck staged selection" })).toBeInTheDocument();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep text");
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("retries a failed deep draft as a new job over the same saved selection", async () => {
    const failed = { ...job("failed"), retryable: true, error: "Invalid structured message result: whole-selection synthesis requires the complete immutable inventory" };
    vi.mocked(startMessage).mockResolvedValueOnce(failed);
    vi.mocked(retryMessage).mockResolvedValueOnce({ ...job("running"), id: "retried-job" });
    vi.mocked(getMessageJob).mockImplementation(async (_repo, id) => id === "retried-job" ? { ...job("running"), id: "retried-job" } : failed);
    renderWithProviders(<Harness initial="Keep my message" />);
    await gathered();
    fireEvent.click(screen.getByRole("button", { name: "Start deep investigation" }));
    await screen.findByRole("heading", { name: "Drafting failed" });
    expect(screen.getByRole("button", { name: "Retry deep investigation" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Retry deep investigation" }));
    await screen.findByText("Suggestion in progress");
    expect(retryMessage).toHaveBeenCalledWith(expect.objectContaining({ jobId: "job-1", snapshotDigest: snapshot.digest, mode: StagedMessageMode.DEEP, requestKey: expect.any(String) }));
    expect(checkMessage).toHaveBeenCalled();
    expect(screen.getByTestId("commit-message-input")).toHaveValue("Keep my message");
  });

  it("retries a saved deep draft after reload even when browser admission details are gone", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({
      jobID: "job-1", requestKey: "original-key", initialMessage: "Keep me",
    }));
    const failed = { ...job("failed"), retryable: true, evidenceFilesTotal: 133, error: "Incomplete inventory" };
    vi.mocked(getMessageJob).mockResolvedValue(failed);
    renderWithProviders(<Harness initial="Keep me" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByRole("heading", { name: "Drafting failed" });
    fireEvent.click(screen.getByRole("button", { name: "Retry deep investigation" }));
    await screen.findByText("Suggestion in progress");
    expect(retryMessage).toHaveBeenCalledWith(expect.objectContaining({ jobId: "job-1", snapshotDigest: snapshot.digest, mode: StagedMessageMode.DEEP }));
  });

  it("exposes failed and unknown owner states without inventing a suggestion", async () => {
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: "job-1" }));
    vi.mocked(getMessageJob).mockResolvedValue(job("unsupported-owner-status"));
    renderWithProviders(<Harness initial="Keep me" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByText("Execution status unavailable", { selector: "h3" });
    expect(screen.queryByRole("button", { name: "Use suggestion" })).not.toBeInTheDocument();
    expect(startMessage).not.toHaveBeenCalled();
  });

  it("does not retry a non-retryable failure with the same saved input", async () => {
    const failed = { ...job("failed"), errorCode: "budget_exhausted", error: "The workflow token budget was exhausted.", retryable: false };
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: failed.id, requestKey: "request-1", initialMessage: "Keep me" }));
    vi.mocked(getMessageJob).mockResolvedValue(failed);
    renderWithProviders(<Harness initial="Keep me" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByRole("heading", { name: "Drafting failed" });
    expect(screen.getByText("The saved mode and input cannot be repeated. Change the mode or selected evidence before starting a different job.")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Retry (quick draft|deep investigation)/ })).not.toBeInTheDocument();
    expect(retryMessage).not.toHaveBeenCalled();
  });

  it("rechecks an unknown legacy agent start before offering retry", async () => {
    const legacy = { ...job("failed"), errorCode: "agent_execution_failed", error: "Agent run failed.", retryable: false, executionStartedKnown: false, tokensKnown: true, tokensUsed: 0n };
    const confirmedNoStart = { ...legacy, errorCode: "sandbox_lifecycle_unavailable", error: "Workspace Sandbox could not access its private lifecycle control socket. The agent did not start.", retryable: true, executionStartedKnown: true, executionStarted: false };
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: legacy.id, requestKey: "original-key", initialMessage: "Keep me" }));
    vi.mocked(getMessageJob).mockResolvedValue(legacy);
    vi.mocked(waitMessageJob).mockResolvedValue(confirmedNoStart);
    renderWithProviders(<Harness initial="Keep me" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByRole("heading", { name: "Drafting failed" });

    fireEvent.click(screen.getByRole("button", { name: "Recheck agent start" }));
    await screen.findByRole("button", { name: "Retry quick draft" });
    expect(waitMessageJob).toHaveBeenCalledWith("repo-1", legacy.id, "", expect.any(AbortSignal));
    expect(retryMessage).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Retry quick draft" }));
    await screen.findByText("Suggestion in progress");
    expect(retryMessage).toHaveBeenCalledWith(expect.objectContaining({ jobId: legacy.id, snapshotDigest: snapshot.digest, mode: StagedMessageMode.QUICK }));
  });

  it("keeps retry disabled and explains when the legacy start recheck is unavailable", async () => {
    const legacy = { ...job("failed"), errorCode: "agent_execution_failed", error: "Agent run failed.", retryable: false, executionStartedKnown: false };
    localStorage.setItem("gct.messageDraft.repo-1", JSON.stringify({ jobID: legacy.id, requestKey: "original-key", initialMessage: "Keep me" }));
    vi.mocked(getMessageJob).mockResolvedValue(legacy);
    vi.mocked(waitMessageJob).mockRejectedValue(new Error("private provider detail"));
    renderWithProviders(<Harness initial="Keep me" />);
    await waitFor(() => expect(getMessageJob).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "View" }));
    await screen.findByRole("heading", { name: "Drafting failed" });

    fireEvent.click(screen.getByRole("button", { name: "Recheck agent start" }));
    expect(await screen.findByText("Could not confirm whether the agent started. Check the connection and recheck; no replacement was started.")).toBeVisible();
    expect(screen.queryByText("private provider detail")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Recheck agent start" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /Retry (quick draft|deep investigation)/ })).not.toBeInTheDocument();
    expect(retryMessage).not.toHaveBeenCalled();
  });

  it("keeps suggestions disabled for empty staging and queued staging operations", () => {
    const view = renderWithProviders(<Harness count={0} />);
    expect(screen.getByRole("button", { name: "Suggest commit title and description" })).toBeDisabled();
    expect(screen.getByText("Stage files to enable suggestions.")).toBeInTheDocument();
    view.rerender(<Harness count={2} pending />);
    expect(screen.getByRole("button", { name: "Suggest commit title and description" })).toBeDisabled();
    expect(collectMessage).not.toHaveBeenCalled();
  });

  it("uses the same keyboard-aware responsive dialog on a mobile viewport", async () => {
    Object.defineProperty(window, "matchMedia", { configurable: true, value: vi.fn().mockImplementation((query: string) => ({ matches: query.includes("max-width"), media: query, addEventListener: vi.fn(), removeEventListener: vi.fn(), addListener: vi.fn(), removeListener: vi.fn() })) });
    renderWithProviders(<Harness />);
    await gathered();
    const dialog = screen.getByRole("dialog", { name: "Commit message suggestions" });
    expect(dialog).toBeInTheDocument();
    expect(dialog.closest("[data-rcl-responsive-dialog]")).toHaveAttribute("data-avoid-keyboard", "true");
    expect(dialog.closest("[data-rcl-responsive-dialog]")).toHaveAttribute("data-presentation", "sheet");
    fireEvent.click(screen.getByRole("button", { name: "Use partial suggestion" }));
    await waitFor(() => expect(screen.getByTestId("commit-message-input")).toHaveValue("fix: retain staged source"));
    expect(startMessage).not.toHaveBeenCalled();
  });
});
