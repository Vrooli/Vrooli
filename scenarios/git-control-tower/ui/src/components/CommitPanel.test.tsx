import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { AuthorityStatusSchema } from "@vrooli/proto-types/git-control-tower/v1/human_control/human_control_pb";
import { StagedMessageJobSchema, StagedMessageSuggestionSchema } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import * as draftApi from "../features/commit-message/api";
import { CommitPanel } from "./CommitPanel";
import { renderWithProviders } from "../test-utils/renderWithProviders";

describe("CommitPanel", () => {
  it("previews every path in the exact queued commit selection", () => {
    const head = { id: "head", paths: ["src/head.ts", "src/head.test.ts"], queuedAt: "now", state: "staged" as const, snapshotDigest: "head-digest" };
    const tail = { id: "tail", paths: ["src/tail.ts"], queuedAt: "now", state: "staged" as const, snapshotDigest: "tail-digest" };
    renderWithProviders(<CommitPanel
      stagedCount={3}
      stagedPaths={[...head.paths, ...tail.paths]}
      queuedStageSelections={[head, tail]}
      commitMessage="fix: head"
      onCommitMessageChange={() => {}}
      onCommit={vi.fn()}
      isCommitting={false}
    />);

    const preview = screen.getByTestId("commit-file-preview");
    expect(preview).toHaveTextContent("Review 2 files in this commit");
    fireEvent.click(within(preview).getByText("Review 2 files in this commit"));
    const files = within(preview).getByRole("list", { name: "Files in this commit" });
    expect(files).toHaveTextContent("src/head.ts");
    expect(files).toHaveTextContent("src/head.test.ts");
    expect(files).not.toHaveTextContent("src/tail.ts");
  });

  it("requires a title when only an optional description is present", () => {
    renderWithProviders(<CommitPanel stagedCount={1} commitMessage={"\n\nDescription without a title"} onCommitMessageChange={() => {}} onCommit={vi.fn()} isCommitting={false} />);
    expect(screen.getByTestId("commit-button")).toBeDisabled();
  });
  it("shows push action when ahead even without a new commit", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={0}
        commitMessage=""
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        onPush={vi.fn()}
        canPush
        aheadCount={3}
      />
    );

    expect(screen.getByTestId("push-button")).toBeInTheDocument();
    expect(screen.getByText(/push \(3\)/i)).toBeInTheDocument();
  });

  it("reports the push phase and elapsed time while a push runs", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={0}
        commitMessage=""
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        onPush={vi.fn()}
        canPush
        aheadCount={3}
        isPushing
        pushProgressLabel="Pushing 2m 04s"
      />
    );

    expect(screen.getByTestId("push-button")).toHaveTextContent("Pushing 2m 04s");
    expect(screen.getByTestId("push-button")).toBeDisabled();
  });

  it("disables amend when upstream is not available", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: adjust"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        canAmend={false}
        amendDisabledReason="Set upstream before amending"
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "Commit options" }));
    const amendCheckbox = screen.getByTestId("amend-commit-checkbox");
    expect(amendCheckbox).toBeDisabled();
    expect(screen.getByText(/set upstream before amending/i)).toBeInTheDocument();
  });

  it("shows read-only authority and blocks commit without human authorization", () => {
    const onCommit = vi.fn();
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: protected"
        onCommitMessageChange={() => {}}
        onCommit={onCommit}
        isCommitting={false}
        authorityStatus={create(AuthorityStatusSchema, {
          authenticated: true,
          principalId: "agent",
          email: "agent@example.test",
          realm: "test",
          callerKind: "vrooli-agent",
          canMutate: false,
          reason: "agents are read-only",
          capabilities: [],
        })}
      />
    );

    expect(screen.getByTestId("authority-status")).toHaveTextContent(/read-only authority/i);
    expect(screen.getByTestId("commit-button")).toBeDisabled();
    expect(onCommit).not.toHaveBeenCalled();
  });

  it("offers a same-origin sign-in action while preserving the read-only path", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={0}
        commitMessage=""
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        onAuthoritySignedIn={vi.fn()}
        authorityStatus={create(AuthorityStatusSchema, {
          authenticated: false,
          principalId: "",
          email: "",
          realm: "default",
          callerKind: "unknown",
          canMutate: false,
          reason: "sign in through scenario-authenticator to authorize repository mutations",
          capabilities: [],
        })}
      />
    );

    fireEvent.click(screen.getByTestId("open-authenticator-sign-in"));
    expect(screen.getByTestId("authenticator-sign-in")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Continue read-only" })).toBeInTheDocument();
  });

  it("uses the Cloudflare recovery path without opening a second authenticator login", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={0}
        commitMessage=""
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        onAuthoritySignedIn={vi.fn()}
        authorityStatus={create(AuthorityStatusSchema, {
          authenticated: false,
          principalId: "",
          email: "",
          realm: "default",
          callerKind: "unknown",
          canMutate: false,
          reason: "Cloudflare Access session expired",
          authSource: "cloudflare_access",
          authState: "expired",
          recoveryUrl: "https://team.example.test/cdn-cgi/access/login",
          failureClass: "expired",
          capabilities: [],
        })}
      />
    );

    expect(screen.getByTestId("auth-recovery")).toHaveAttribute(
      "href",
      "https://team.example.test/cdn-cgi/access/login"
    );
    expect(screen.queryByTestId("open-authenticator-sign-in")).not.toBeInTheDocument();
  });

  it("keeps the authority surface quiet for a verified human", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: protected"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        authorityStatus={create(AuthorityStatusSchema, { authenticated: true, principalId: "human", email: "human@example.test", realm: "test", callerKind: "human", canMutate: true, reason: "", capabilities: [] })}
      />
    );

    expect(screen.queryByTestId("authority-status")).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-button")).toBeEnabled();
  });

  it("hides the precommit failure panel when there is no failure", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        precommitNotice={{}}
      />
    );
    expect(screen.queryByTestId("commit-precommit-failure")).not.toBeInTheDocument();
  });

  it("renders persistent failure panel with output and actions when precommit failed", () => {
    const onDismiss = vi.fn();
    const onCommitAnyway = vi.fn();
    const onDisable = vi.fn();
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        precommitNotice={{
          failedResult: {
            status: "failed",
            exit_code: 1,
            summary: "Precommit checks failed",
            stdout: "running hygiene...",
            stderr: "drift detected",
            duration_ms: 12500,
            override_allowed: true,
            timestamp: "2026-05-20T22:14:59Z",
          },
          onDismissFailure: onDismiss,
          onCommitAnyway,
          onDisable,
        }}
      />
    );

    const failure = screen.getByTestId("commit-precommit-failure");
    expect(failure).toBeInTheDocument();
    expect(failure).toHaveTextContent(/Pre-commit checks did not pass/i);
    expect(failure).toHaveTextContent(/Precommit checks failed/);
    expect(failure).toHaveTextContent(/drift detected/);
    expect(failure).toHaveTextContent(/exit 1/);
    expect(screen.getByRole("button", { name: "Retry commit" }))
      .toHaveAccessibleDescription(/Pre-commit checks did not pass/);

    fireEvent.click(screen.getByRole("button", { name: /Commit Anyway/i }));
    expect(onCommitAnyway).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: /Disable Checks/i }));
    expect(onDisable).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByLabelText(/Dismiss pre-commit failure/i));
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("hides Commit Anyway when override is not allowed", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        precommitNotice={{
          failedResult: {
            status: "failed",
            exit_code: 1,
            summary: "Precommit checks failed",
            stdout: "",
            stderr: "",
            duration_ms: 0,
            override_allowed: false,
            timestamp: "2026-05-20T22:14:59Z",
          },
          onCommitAnyway: vi.fn(),
        }}
      />
    );
    expect(screen.queryByRole("button", { name: /Commit Anyway/i })).not.toBeInTheDocument();
  });

  it("keeps an authoritative failure visible until dismissed", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={true}
        precommitNotice={{
          failedResult: {
            status: "failed",
            exit_code: 1,
            summary: "old failure",
            stdout: "",
            stderr: "",
            duration_ms: 0,
            override_allowed: true,
            timestamp: "2026-05-20T22:14:59Z",
          },
        }}
      />
    );
    expect(screen.getByTestId("commit-precommit-failure")).toBeInTheDocument();
  });

  it("shows commit checks in history mode", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={0}
        commitMessage=""
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        isHistoryMode
        historyCommit={{
          hash: "abc1234",
          subject: "fix: adjust",
          checks: [{
            kind: "precommit",
            status: "failed",
            command: "custom check",
            exit_code: 7,
            summary: "checks failed",
            stderr: "nope",
            duration_ms: 25,
            timestamp: "2026-05-09T12:00:00Z"
          }]
        }}
      />
    );

    expect(screen.getByText("Commit Checks")).toBeInTheDocument();
    expect(screen.getByText("custom check")).toBeInTheDocument();
    expect(screen.getByText("failed")).toBeInTheDocument();
    expect(screen.getByText("nope")).toBeInTheDocument();
  });

  it("passes skipHooks to onCommit when the skip-hooks checkbox is set", () => {
    const onCommit = vi.fn();
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: bypass"
        onCommitMessageChange={() => {}}
        onCommit={onCommit}
        isCommitting={false}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "Commit options" }));
    fireEvent.click(screen.getByTestId("skip-hooks-checkbox"));
    fireEvent.click(screen.getByTestId("commit-button"));

    expect(onCommit).toHaveBeenCalledWith(
      "fix: bypass",
      expect.objectContaining({ skipHooks: true }),
    );
  });

  it("offers Commit Anyway from the persistent failure notice", () => {
    const onCommitAnyway = vi.fn();
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        precommitNotice={{
          failedResult: {
            status: "failed",
            exit_code: 1,
            summary: "Precommit checks failed",
            stdout: "",
            stderr: "",
            duration_ms: 0,
            override_allowed: true,
            timestamp: "2026-05-20T22:14:59Z",
          },
          onCommitAnyway,
        }}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: /Commit Anyway/i }));
    expect(onCommitAnyway).toHaveBeenCalledTimes(1);
  });

  it("surfaces a reuse retry next to a commit error when a passed pre-commit can be reused", () => {
    const onRetryWithoutPrecommit = vi.fn();
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        commitError="fatal: Unable to create '.git/index.lock': File exists."
        onRetryWithoutPrecommit={onRetryWithoutPrecommit}
        canRetryWithoutPrecommit
      />
    );

    fireEvent.click(screen.getByTestId("retry-without-precommit"));
    expect(onRetryWithoutPrecommit).toHaveBeenCalledTimes(1);
  });

  it("hides the reuse retry when no passed pre-commit is available", () => {
    renderWithProviders(
      <CommitPanel
        stagedCount={1}
        commitMessage="fix: x"
        onCommitMessageChange={() => {}}
        onCommit={vi.fn()}
        isCommitting={false}
        commitError="some error"
        onRetryWithoutPrecommit={vi.fn()}
        canRetryWithoutPrecommit={false}
      />
    );
    expect(screen.queryByTestId("retry-without-precommit")).not.toBeInTheDocument();
  });
});


it("lets the user compose a message while pending file updates block only committing", () => {
 const commit=vi.fn();
 renderWithProviders(<CommitPanel stagedCount={1} commitMessage="source change" onCommitMessageChange={()=>{}} onCommit={commit} isCommitting={false} isUpdatingIndex />);
 expect(screen.getByTestId("commit-button")).toHaveTextContent("Updating files…");
 expect(screen.getByTestId("commit-button")).toBeDisabled();
 expect(screen.getByTestId("commit-message-input")).toBeEnabled();
 fireEvent.click(screen.getByTestId("commit-button"));
 expect(commit).not.toHaveBeenCalled();
});

it("names authorization preparation before a commit is submitted", () => {
 renderWithProviders(<CommitPanel stagedCount={1} commitMessage="source change" onCommitMessageChange={()=>{}} onCommit={()=>{}} isCommitting commitProgressLabel="Preparing commit…" />);
 expect(screen.getByTestId("commit-button")).toHaveTextContent("Preparing commit…");
 expect(screen.getByTestId("commit-button")).toBeDisabled();
});

it("offers explicit recovery choices when a commit outcome is unresolved", () => {
 const resolve = vi.fn();
 renderWithProviders(
   <CommitPanel
     stagedCount={0}
     commitMessage=""
     onCommitMessageChange={() => {}}
     onCommit={vi.fn()}
     isCommitting={false}
     queuedStageSelections={[
       { id: "earlier", paths: ["src/earlier.ts"], queuedAt: "now", state: "queued" },
       { id: "entry", paths: ["src/a.ts"], queuedAt: "now", state: "commit_pending", suggestionMode: "quick", requestKey: "request", jobId: "job" },
     ]}
     onResolveQueuedCommit={resolve}
   />,
 );
 fireEvent.click(screen.getByRole("button", { name: "Review commit outcome" }));
 fireEvent.click(screen.getByRole("button", { name: "I committed these files" }));
 fireEvent.click(screen.getByRole("button", { name: "The commit did not happen" }));
 expect(resolve).toHaveBeenNthCalledWith(1, "entry", true);
 expect(resolve).toHaveBeenNthCalledWith(2, "entry", false);
});

it("keeps queued work separate from commit submission and preserves the draft on return", () => {
  const commit = vi.fn();
  renderWithProviders(<CommitPanel
    stagedCount={1} commitMessage="Reviewed draft" onCommitMessageChange={() => {}}
    onCommit={commit} isCommitting={false}
    queuedStageSelections={[{ id: "next", paths: ["next.ts"], queuedAt: "now", state: "queued" }]}
  />);
  const compose = screen.getByDisplayValue("Reviewed draft");
  expect(compose).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Queue (1)" }));
  expect(screen.getByTestId("queued-group-row")).toBeVisible();
  expect(compose).not.toBeVisible();
  expect(screen.queryByTestId("commit-button")).toBeNull();
  const form = compose.closest("form");
  if (!form) throw new Error("commit message editor should belong to the commit form");
  fireEvent.submit(form);
  expect(commit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Back to commit" }));
  expect(compose).toBeVisible();
  expect(screen.getByTestId("queued-group-row")).not.toBeVisible();
  fireEvent.click(screen.getByTestId("commit-button"));
  expect(commit).toHaveBeenCalledWith("Reviewed draft", expect.any(Object));
});

it.each(["queue head", "operator message"])("keeps a tail draft out of the current commit and expires review when the %s changes", async (changed) => {
  const draft = create(StagedMessageSuggestionSchema, { title: "Draft for selected files" });
  const getJob = vi.spyOn(draftApi, "getMessageJob").mockImplementation(async (repositoryId, id) =>
    create(StagedMessageJobSchema, { id, repositoryId, status: "succeeded", applicable: true, result: draft }));
  try {
    const head = { id: "head", snapshotDigest: "head-digest", jobId: "head-job",
      paths: ["head.ts"], queuedAt: "2026-12-09T00:00:00Z", state: "staged", suggestionStatus: "succeeded" } as const;
    const tail = { ...head, id: "tail", snapshotDigest: "tail-digest", jobId: "tail-job", paths: ["tail.ts"] } as const;
    const onCommitMessageChange = vi.fn();
    const props = { stagedCount: 2, commitMessage: "Operator draft", onCommitMessageChange, onCommit: vi.fn(), isCommitting: false, repoId: "repo" };
    const rows = [{ ...head, paths: [...head.paths] }, { ...tail, paths: [...tail.paths] }];
    const view = renderWithProviders(<CommitPanel {...props} queuedStageSelections={rows} />);
    fireEvent.click(screen.getByRole("button", { name: "Queue (2)" }));
    const [headRow, tailRow] = screen.getAllByTestId("queued-group-row");
    if (!headRow || !tailRow) throw new Error("Expected both queued groups.");
    fireEvent.click(within(tailRow).getByTestId("queued-group-details"));
    expect(await within(tailRow).findByText("Draft for selected files")).toBeVisible();
    expect(within(tailRow).queryByRole("button", { name: "Use suggestion" })).toBeNull();
    expect(within(tailRow).getByText(/Draft saved for a later commit/)).toBeVisible();
    fireEvent.click(within(headRow).getByTestId("queued-group-details"));
    fireEvent.click(await within(headRow).findByRole("button", { name: "Use suggestion" }));
    expect(screen.getByRole("dialog", { name: "Compare current commit message with queued suggestion" })).toBeVisible();
    view.rerender(<CommitPanel {...props}
      commitMessage={changed === "operator message" ? "Updated draft" : props.commitMessage}
      queuedStageSelections={changed === "queue head" ? rows.slice(1) : rows}
    />);
    expect(screen.queryByRole("button", { name: "Replace with suggestion" })).toBeNull();
    expect(screen.getByText(/Review the queued draft again/)).toBeVisible();
    await waitFor(() => expect(screen.getByRole("button", { name: "Back to commit" })).toHaveFocus());
    view.rerender(<CommitPanel {...props} queuedStageSelections={rows} />);
    expect(screen.queryByRole("dialog", { name: /Compare current commit message/ })).toBeNull();
    expect(onCommitMessageChange).not.toHaveBeenCalled();
  } finally {
    getJob.mockRestore();
  }
});

it.each(["", "Operator draft"])("returns focus to the editor after adopting a queued draft (%j)", async (commitMessage) => {
  const draft = create(StagedMessageSuggestionSchema, { title: "Reviewed queued draft" });
  const getJob = vi.spyOn(draftApi, "getMessageJob").mockResolvedValue(
    create(StagedMessageJobSchema, { id: "job", status: "succeeded", applicable: true, result: draft }),
  );
  try {
    const onCommitMessageChange = vi.fn();
    const onCommit = vi.fn();
    renderWithProviders(<CommitPanel
      stagedCount={1} commitMessage={commitMessage} onCommitMessageChange={onCommitMessageChange}
      onCommit={onCommit} isCommitting={false} repoId="repo"
      queuedStageSelections={[{ id: "head", snapshotDigest: "digest", jobId: "job",
        paths: ["src/a.ts"], queuedAt: "2026-12-09T00:00:00Z", state: "staged", suggestionStatus: "succeeded" }]}
    />);
    fireEvent.click(screen.getByRole("button", { name: "Queue (1)" }));
    fireEvent.click(await screen.findByRole("button", { name: "Use suggestion" }));
    if (commitMessage) {
      expect(onCommitMessageChange).not.toHaveBeenCalled();
      fireEvent.click(screen.getByRole("button", { name: "Replace with suggestion" }));
    }
    expect(onCommitMessageChange).toHaveBeenCalledWith("Reviewed queued draft");
    const editor = screen.getByRole("region", { name: "Commit message editor" });
    await waitFor(() => expect(editor).toHaveFocus());
    expect(onCommit).not.toHaveBeenCalled();
  } finally {
    getJob.mockRestore();
  }
});

it("opens and focuses the exact blocked queue group", async () => {
 renderWithProviders(<CommitPanel
   stagedCount={1}
   commitMessage="source change"
   onCommitMessageChange={() => {}}
   onCommit={vi.fn()}
   isCommitting={false}
   queueCommitBlockReason="Only part of a queued selection is staged."
   queueCommitBlocker={{ reason: "partial_selection", selection: { id: "entry", paths: ["src/a.ts"], queuedAt: "now", state: "queued" } }}
   queuedStageSelections={[
     { id: "earlier", paths: ["src/earlier.ts"], queuedAt: "now", state: "queued" },
     { id: "entry", paths: ["src/a.ts"], queuedAt: "now", state: "queued" },
   ]}
 />);
 const [earlier, target] = screen.getAllByTestId("queued-group-details");
 expect(target).toHaveAttribute("aria-expanded", "false");
 fireEvent.click(screen.getByTestId("queue-blocker-review"));
 expect(target).toHaveAttribute("aria-expanded", "true");
 expect(earlier).toHaveAttribute("aria-expanded", "false");
 await waitFor(() => expect(target).toHaveFocus());
});

it("resolves a stale blocker in place without opening the group", () => {
 const resolve = vi.fn();
 const selection = { id: "entry", paths: ["src/a.ts"], queuedAt: "now", state: "stale" as const };
 renderWithProviders(<CommitPanel
   stagedCount={1}
   commitMessage="source change"
   onCommitMessageChange={() => {}}
   onCommit={vi.fn()}
   isCommitting={false}
   stagedPaths={["src/a.ts"]}
   queueCommitBlockReason="A stale queued group overlaps the staged files."
   queueCommitBlocker={{ reason: "stale", selection }}
   onStageQueuedSelectionNow={resolve}
 />);
 fireEvent.click(screen.getByTestId("queue-blocker-resolve"));
 expect(resolve).toHaveBeenCalledWith(selection);
 expect(screen.getByTestId("queue-blocker-resolve")).toHaveTextContent("Keep staged files");
});

it("removes a stale blocker the current files cannot recover", () => {
 const remove = vi.fn();
 const selection = { id: "entry", paths: ["src/a.ts"], queuedAt: "now", state: "stale" as const };
 renderWithProviders(<CommitPanel
   stagedCount={1}
   commitMessage="source change"
   onCommitMessageChange={() => {}}
   onCommit={vi.fn()}
   isCommitting={false}
   stagedPaths={[]}
   queueCommitBlockReason="A stale queued group overlaps the staged files."
   queueCommitBlocker={{ reason: "stale", selection }}
   onRemoveQueuedStageSelection={remove}
 />);
 fireEvent.click(screen.getByTestId("queue-blocker-resolve"));
 expect(remove).toHaveBeenCalledWith("entry");
 expect(screen.getByTestId("queue-blocker-resolve")).toHaveTextContent("Remove group");
});

it("uses the shared remembered skip preference", () => {
 const change = vi.fn();
 renderWithProviders(<CommitPanel stagedCount={1} commitMessage="change" onCommitMessageChange={()=>{}} onCommit={vi.fn()} isCommitting={false} skipPrecommit onSkipPrecommitChange={change} />);
 fireEvent.click(screen.getByRole("button", { name: "Commit options" }));
 const skip = screen.getByTestId("skip-hooks-checkbox");
 expect(skip).toBeChecked();
 fireEvent.click(skip);
 expect(change).toHaveBeenCalledWith(false);
});
