import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  FileChangeKind,
  FreshnessState,
  ProposalReviewAction,
  ProposalReviewBlockerCode,
  ProposalReviewBlockerSchema,
  ProposalReviewProjectionSchema,
  ProposalSchema,
  ProposalState,
  type Proposal,
} from "@vrooli/proto-types/git-control-tower/v1/proposals/proposals_pb";

// One open proposal shaped like an accepted epoch, for proposal UI tests.
type ProposalInit = Exclude<MessageInitShape<typeof ProposalSchema>, Proposal>;

export function proposalFixture(overrides: ProposalInit = {}): Proposal {
  const defaultFiles = [
    { path: "scenarios/bas/api/replay.go", kind: FileChangeKind.MODIFIED, flags: [{ code: "mixed_prior_uncommitted" }] },
    { path: "scenarios/bas/api/old_template.go", kind: FileChangeKind.DELETED, deleted: true, flags: [] },
  ];
  const files = overrides.files ?? defaultFiles;
  const state = overrides.state ?? ProposalState.OPEN;
  const captured = overrides.captured ?? true;
  const blockers = [];
  if (state !== ProposalState.OPEN) {
    blockers.push(create(ProposalReviewBlockerSchema, {
      code: ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_CLOSED,
      detail: "This proposal is closed. Review its history or return to the current inbox.",
      recoveryAction: ProposalReviewAction.RETURN_CURRENT_REVIEW,
    }));
  } else if (!captured) {
    blockers.push(create(ProposalReviewBlockerSchema, {
      code: ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_CAPTURE_UNAVAILABLE,
      detail: "The original contents of this older proposal were not saved.",
      recoveryAction: ProposalReviewAction.ADOPT_LATEST_FILES,
    }));
  } else {
    const priorPaths = files.filter((file) => file.flags?.some((flag) => flag.code === "mixed_prior_uncommitted")).map((file) => file.path ?? "");
    if (priorPaths.length > 0) blockers.push(create(ProposalReviewBlockerSchema, {
      code: ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT,
      detail: "These files also contain earlier or unattributed work.",
      paths: priorPaths,
      recoveryAction: ProposalReviewAction.ACKNOWLEDGE_PRIOR_WORK,
    }));
    const stagedPaths = files.filter((file) => file.flags?.some((flag) => flag.code === "staged_version_differs")).map((file) => file.path ?? "");
    if (stagedPaths.length > 0) blockers.push(create(ProposalReviewBlockerSchema, {
      code: ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_STAGED_VERSION_DIFFERS,
      detail: "Different staged versions are kept intact until you decide what to do with them.",
      paths: stagedPaths,
      recoveryAction: ProposalReviewAction.REVIEW_STAGED_CHANGES,
    }));
    const baseChangedPaths = overrides.freshness?.baseChangedPaths ?? [];
    if (baseChangedPaths.length > 0) blockers.push(create(ProposalReviewBlockerSchema, {
      code: ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_BASE_MOVED,
      detail: "Changes were committed to these files after the proposal. Refresh to avoid replacing that committed work.",
      paths: baseChangedPaths,
      recoveryAction: ProposalReviewAction.REFRESH_PROPOSAL,
    }));
  }
  const blockerOnlyPrior = blockers.every((blocker) => blocker.code === ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT);
  const recoveryActions = blockers.map((blocker) => blocker.recoveryAction);
  const availableActions = [...new Set(recoveryActions)];
  if (blockers.length === 0 || blockerOnlyPrior) availableActions.push(ProposalReviewAction.REVIEW_COMMIT_PREVIEW);
  const review = create(ProposalReviewProjectionSchema, {
    subjectRevision: overrides.revision ?? 2,
    currentRevision: overrides.revision ?? 2,
    operatorAuthorized: true,
    nextAction: availableActions[0] ?? ProposalReviewAction.REVIEW_COMMIT_PREVIEW,
    availableActions,
    blockers,
  });
  return create(ProposalSchema, {
    id: "gctp-0123456789ab",
    repositoryId: "1",
    state: ProposalState.OPEN,
    revision: 2,
    captured: true,
    branch: "agi",
    baseHead: "0e1f1210438aaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    createdBy: { subject: "orchestrator", kind: "vrooli-agent", verified: true },
    work: { effortRef: "effort:browser-automation-studio-rehabilitation", epoch: "E27", runIds: ["70dd81be-0c15-4ef3-9b05-e18aa6ca7ccb"] },
    message: {
      subject: "bas: one ReplaySpec renderer (E27)",
      body: "Standalone replay archives use one renderer.",
      rendered: "bas: one ReplaySpec renderer (E27)\n\nStandalone replay archives use one renderer.\n\nVrooli-Epoch: effort:browser-automation-studio-rehabilitation#E27",
      trailers: [{ key: "Vrooli-Epoch", value: "effort:browser-automation-studio-rehabilitation#E27", kind: "epoch", known: true }],
    },
    files,
    freshness: { state: FreshnessState.FRESH },
    review,
    ...overrides,
  });
}
