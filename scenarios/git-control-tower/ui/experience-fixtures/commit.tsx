import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { useState } from "react";
import { create } from "@bufbuild/protobuf";
import { MutationPreviewSchema } from "@vrooli/proto-types/git-control-tower/v1/human_control/human_control_pb";
import { CommitAuthorizationDialog, InlineCommitReview, type PendingCommitAuthorization } from "../src/components/CommitAuthorizationDialog";
import { createRoot } from "react-dom/client";
import { CommitPanel } from "../src/components/CommitPanel";
import "../src/design-tokens.css";
import "../src/styles.css";

const scenario = new URLSearchParams(location.search).get("state");
const paths = Array.from({ length: 96 }, (_, index) => `workspace/changes/change-${index + 1}.ts`);
const queuedAt = new Date().toISOString();

function CommitFixture() {
  const [message, setMessage] = useState("Fix release handoff\n\nKeep the reviewed change set intact.");
  const [submission, setSubmission] = useState("");
  const [resolvedQueueEntry, setResolvedQueueEntry] = useState("");
  const [pending, setPending] = useState<PendingCommitAuthorization>();
  const [skipChecks, setSkipChecks] = useState(false);
  const [remember, setRemember] = useState(false);
  const comparison = new URLSearchParams(location.search).get("review");
  const inline = comparison === "inline";
  const startReview: Parameters<typeof CommitPanel>[0]["onCommit"] = (message, options) => {
    if (!comparison) {
      setSubmission(message);
      return;
    }
    setPending({ message, options, preview: create(MutationPreviewSchema, {
      repositoryId: "fixture-repository",
      repositoryPath: "/workspace/release-tools",
      branch: "release/handoff",
      expectedRevision: "0123456789abcdef0123456789abcdef01234567",
      fileCount: paths.length,
      stagedFiles: paths,
      subjectDigest: "sha256:commit-preview-fixture",
    }) });
  };
  const authorize = () => {
    if (!pending) return;
    setSubmission(pending.message);
    setPending(undefined);
  };
  const cancel = () => {
    setPending(undefined);
    if (inline) requestAnimationFrame(() => document.querySelector<HTMLButtonElement>('[data-testid="commit-button"]')?.focus());
  };

  return (
    <main className="gct-mobile-shell text-slate-50" aria-label="Commit panel experience fixture">
      <div className={comparison ? "gct-mobile-content mx-auto flex w-full max-w-2xl flex-col" : "gct-mobile-content mx-auto w-full max-w-[420px]"}>
          <CommitPanel
            fillHeight
            stagedCount={scenario === "empty" ? 0 : paths.length}
            stagedPaths={scenario === "empty" ? [] : paths}
            commitMessage={message}
            onCommitMessageChange={(value) => {
              setMessage(value);
              if (inline) setPending(undefined);
            }}
            onCommit={startReview}
            isCommitting={scenario === "working" || (inline && Boolean(pending))}
            isHistoryMode={scenario === "history"}
            queueCommitBlockReason={scenario === "blocked" ? "Queued files changed. Review the current files." : undefined}
            onResolveQueuedCommit={(entryId) => setResolvedQueueEntry(entryId)}
            queuedStageSelections={scenario === "queue-recovery" ? [
              { id: "fixture-earlier", paths: ["workspace/next/index.ts"], queuedAt, state: "queued" as const },
              { id: "fixture-unresolved", paths: paths.slice(0, 75), queuedAt, state: "commit_pending" as const, snapshotDigest: "head-capture" },
            ].filter(entry => entry.id !== resolvedQueueEntry) : scenario === "draft-review" ? [
              { id: "fixture-head", paths: paths.slice(0, 75), queuedAt, state: "staged", suggestionMode: "quick", suggestionStatus: "succeeded", jobId: "fixture-head-draft", snapshotDigest: "head-capture" },
              { id: "fixture-tail", paths: paths.slice(75), queuedAt, state: "staged", suggestionMode: "quick", suggestionStatus: "succeeded", jobId: "fixture-tail-draft", snapshotDigest: "tail-capture" },
            ] : [
              { id: "fixture-queue-1", paths: ["workspace/next/summary.ts", "workspace/next/index.ts"], queuedAt, state: "queued", backgroundStageAuthorized: true, suggestionMode: "quick", suggestionStatus: "succeeded", jobId: "fixture-draft" },
            ]}
            precommitNotice={scenario === "failed" ? {
              failedResult: {
                status: "failed",
                command: "pnpm test",
                exit_code: 1,
                summary: "One test failed",
                stderr: Array.from({ length: 30 }, (_, index) => `Failure detail ${index + 1}\n`).join(""),
                duration_ms: 1600,
                override_allowed: false,
                timestamp: queuedAt,
              },
            } : undefined}
            commitReviewFooter={inline && pending ? (
              <InlineCommitReview pending={pending} activeRepositoryId="fixture-repository" isAuthorizing={false}
                skipPrecommit={skipChecks} dontAskAgain={remember} showPrecommitOption
                onSkipPrecommitChange={setSkipChecks} onDontAskAgainChange={setRemember} onConfirm={authorize} onClose={cancel} />
            ) : undefined}
          />
        {pending && !inline && (
          <CommitAuthorizationDialog pending={pending} activeRepositoryId="fixture-repository" isAuthorizing={false}
            skipPrecommit={skipChecks} dontAskAgain={remember} showPrecommitOption onSkipPrecommitChange={setSkipChecks}
            onDontAskAgainChange={setRemember} onConfirm={authorize} onClose={cancel} />
        )}
      </div>
      <output hidden data-testid="fixture-commit-submission">{submission}</output>
      <output hidden data-testid="fixture-queue-resolution">{resolvedQueueEntry}</output>
    </main>
  );
}

const root = document.getElementById("root");
if (root) createRoot(root).render(
  <QueryClientProvider client={new QueryClient()}>
    <BaseStyles />
    <CommitFixture />
  </QueryClientProvider>,
);
