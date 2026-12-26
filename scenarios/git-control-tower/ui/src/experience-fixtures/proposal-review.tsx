import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { create } from "@bufbuild/protobuf";
import { createRoot } from "react-dom/client";
import {
  FileChangeKind,
  FreshnessState,
  ProposalReviewAction,
  ProposalReviewBlockerCode,
  ProposalReviewBlockerSchema,
  ProposalReviewProjectionSchema,
  ProposalSchema,
  ProposalState,
} from "@vrooli/proto-types/git-control-tower/v1/proposals/proposals_pb";
import { ProposalDetail } from "../features/proposals/ProposalDetail";
import "../design-tokens.css";
import "../styles.css";

const state = new URLSearchParams(location.search).get("state") ?? "ready";
const isUnauthorized = state === "unauthorized";
const isClosed = state === "closed";
const isStale = state === "stale";
const hasPriorWork = state === "prior-work";
const review = (code?: ProposalReviewBlockerCode, detail = "", recoveryAction = ProposalReviewAction.UNSPECIFIED) => {
  const blockers = code === undefined ? [] : [create(ProposalReviewBlockerSchema, {
    code,
    detail,
    paths: hasPriorWork ? ["scenarios/bas/api/replay.go"] : [],
    recoveryAction,
  })];
  const availableActions = isUnauthorized
    ? [ProposalReviewAction.AUTHENTICATE_OPERATOR]
    : code === undefined
      ? [ProposalReviewAction.REVIEW_COMMIT_PREVIEW]
      : code === ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT
        ? [recoveryAction, ProposalReviewAction.REVIEW_COMMIT_PREVIEW]
      : [recoveryAction];
  return create(ProposalReviewProjectionSchema, {
    subjectRevision: 2,
    currentRevision: isStale ? 3 : 2,
    historical: false,
    operatorAuthorized: !isUnauthorized,
    authorityReason: isUnauthorized ? "Only a verified operator can approve a proposal." : "",
    nextAction: availableActions[0],
    availableActions,
    blockers,
  });
};

const blocker = isClosed
  ? [ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_CLOSED, "This proposal is closed. Review its history or return to the current inbox.", ProposalReviewAction.RETURN_CURRENT_REVIEW] as const
  : isStale
    ? [ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_STALE_REVISION, "The proposal changed after this review was loaded. Reload the current revision.", ProposalReviewAction.RELOAD_PROPOSAL] as const
    : hasPriorWork
      ? [ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT, "These files also contain earlier or unattributed work.", ProposalReviewAction.ACKNOWLEDGE_PRIOR_WORK] as const
      : undefined;

const proposal = create(ProposalSchema, {
  id: "gctp-fixture-review",
  repositoryId: "fixture-repository",
  repositoryName: "Example repository",
  repositoryPath: "/fixture/repository",
  state: isClosed ? ProposalState.COMMITTED : ProposalState.OPEN,
  revision: 2,
  captured: true,
  branch: "main",
  baseHead: "0123456789abcdef0123456789abcdef01234567",
  createdBy: { subject: "fixture-operator", kind: "human", verified: true },
  message: {
    subject: "fix: retain the reviewed proposal version",
    body: "Keep the commit preview tied to its captured proposal.",
    rendered: "fix: retain the reviewed proposal version\n\nKeep the commit preview tied to its captured proposal.",
  },
  files: [{
    path: "scenarios/example/api/review.go",
    kind: FileChangeKind.MODIFIED,
    flags: hasPriorWork ? [{ code: "mixed_prior_uncommitted" }] : [],
  }],
  freshness: { state: FreshnessState.FRESH },
  review: review(blocker?.[0], blocker?.[1], blocker?.[2]),
});

function ProposalReviewFixture() {
  const [visibleProposal, setVisibleProposal] = useState(proposal);
  const [reloadingReview, setReloadingReview] = useState(false);
  return (
    <main className="mx-auto h-[100dvh] w-full max-w-3xl bg-app-background p-3 text-app-foreground sm:p-6">
      <ProposalDetail
        proposal={visibleProposal}
        repoId="fixture-repository"
        canApprove={!isUnauthorized}
        approveDisabledReason={isUnauthorized ? "Approval requires an operator session." : undefined}
        onBack={() => {}}
        reloadingReview={reloadingReview}
        onRetryReview={() => {
          if (!isStale) return;
          setReloadingReview(true);
          window.setTimeout(() => {
            setVisibleProposal(create(ProposalSchema, {
              ...proposal,
              revision: 3,
              review: { ...review(), subjectRevision: 3 },
            }));
            setReloadingReview(false);
          }, 350);
        }}
      />
    </main>
  );
}

const root = document.getElementById("root");
if (root) createRoot(root).render(
  <QueryClientProvider client={new QueryClient()}>
    <BaseStyles />
    <ProposalReviewFixture />
  </QueryClientProvider>,
);
