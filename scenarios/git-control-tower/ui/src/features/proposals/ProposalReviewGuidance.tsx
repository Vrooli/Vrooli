import { ProposalGuidance, type GuidanceAction } from "./ProposalGuidance";
import {
  ProposalReviewAction,
  type ProposalReviewBlocker,
} from "@vrooli/proto-types/git-control-tower/v1/proposals/proposals_pb";

export type ProposalGuide = "blocked" | "version" | "update";
export type LocalReviewBlocker = {
  detail: string;
  paths: string[];
  recoveryAction: "show-saved-version" | "save-message" | ProposalReviewAction;
};
type ReviewBlocker = ProposalReviewBlocker | LocalReviewBlocker;

export function ProposalReviewGuidance({
  guide,
  blocker,
  busy,
  error,
  captured,
  open,
  onClose,
  onUpdateGuide,
  onUpdate,
  onSave,
  onAcknowledge,
  onCompare,
  onReturn,
  onWorkingChanges,
  onRetry,
}: {
  guide: ProposalGuide;
  blocker?: ReviewBlocker;
  busy: boolean;
  error?: string;
  captured: boolean;
  open: boolean;
  onClose: () => void;
  onUpdateGuide: () => void;
  onUpdate: () => void;
  onSave?: () => void;
  onAcknowledge: () => void;
  onCompare?: () => void;
  onReturn?: () => void;
  onWorkingChanges?: () => void;
  onRetry?: () => void;
}) {
  const closeAfter = (action: () => void) => () => {
    action();
    onClose();
  };
  const action = (label: string, callback?: () => void): GuidanceAction[] =>
    callback ? [{ label, onClick: closeAfter(callback) }] : [];
  const recovery = (value: ReviewBlocker["recoveryAction"]): GuidanceAction[] => {
    switch (value) {
      case "show-saved-version":
        return action("Show proposal version", onReturn);
      case "save-message":
        return onSave ? [{ label: "Save message", onClick: onSave }] : [];
      case ProposalReviewAction.AUTHENTICATE_OPERATOR:
        return [];
      case ProposalReviewAction.RELOAD_PROPOSAL:
        return action("Reload latest proposal", onRetry);
      case ProposalReviewAction.ADOPT_LATEST_FILES:
        return [{ label: "Use latest working files", onClick: onUpdateGuide }];
      case ProposalReviewAction.ACKNOWLEDGE_PRIOR_WORK:
        return action("Include these whole files", onAcknowledge);
      case ProposalReviewAction.REFRESH_PROPOSAL:
        return [{ label: "Refresh proposal", onClick: onUpdateGuide }];
      case ProposalReviewAction.REVIEW_STAGED_CHANGES:
        return action("Review staged changes", onWorkingChanges);
      case ProposalReviewAction.CHECK_STATUS:
        return action("Check status again", onRetry);
      case ProposalReviewAction.RETURN_CURRENT_REVIEW:
        return action("Return to current review", onRetry);
      default:
        return [];
    }
  };
  let actions: GuidanceAction[] = [];
  if (guide === "update")
    actions = [{ label: "Update proposal", onClick: onUpdate }];
  else if (guide === "version")
    actions = [
      ...(captured ? action("Compare later edits", onCompare) : []),
      ...(open
        ? [{ label: "Use latest working files", onClick: onUpdateGuide }]
        : []),
    ];
  else if (!busy) {
    actions = blocker ? recovery(blocker.recoveryAction) : [];
  }
  const title =
    guide === "version"
      ? "Which file version gets committed?"
      : guide === "update"
        ? "Update proposal from working files?"
        : busy
          ? "An action is running"
          : "Before you create this commit";
  const descriptions: Partial<Record<ReviewBlocker["recoveryAction"], string>> = {
    [ProposalReviewAction.AUTHENTICATE_OPERATOR]: "You can continue reviewing the retained proposal. Commit approval remains an operator action.",
    [ProposalReviewAction.RELOAD_PROPOSAL]: "Reload to review the current saved revision before continuing.",
    [ProposalReviewAction.ADOPT_LATEST_FILES]: "Adopting current files creates a new proposal revision. Review its captured contents before committing.",
    [ProposalReviewAction.ACKNOWLEDGE_PRIOR_WORK]: "Acknowledging includes the complete listed files in the proposed commit.",
    [ProposalReviewAction.REFRESH_PROPOSAL]: "Refresh creates a new proposal revision from current repository state.",
    [ProposalReviewAction.REVIEW_STAGED_CHANGES]: "Review or unstage the listed changes. Nothing is discarded by this action.",
    [ProposalReviewAction.CHECK_STATUS]: "Retry the repository status check before requesting a commit preview.",
    [ProposalReviewAction.RETURN_CURRENT_REVIEW]: "The retained record stays available; return to the current review to continue.",
    "show-saved-version": "The commit preview must match the saved proposal version. Later working edits remain uncommitted.",
    "save-message": "Save your message edits before requesting a commit preview. Your unsaved text stays here.",
  };
  return (
    <ProposalGuidance
      error={error}
      title={title}
      onClose={onClose}
      pending={busy}
      actions={actions}
    >
      {guide === "version" ? (
        <>
          <p>
            {captured
              ? "A proposal saves the file versions you are reviewing. Creating the commit records exactly those versions and the message above."
              : "This older proposal names files but has no saved file contents. Choose the latest working files, then review the new proposal version before committing."}
          </p>
          <p>
            Edits made afterward stay in your working files, uncommitted.
            Nothing is deleted or reverted.
          </p>
          <p>
            If you want the latest edits in this commit, choose{" "}
            <strong>Use latest working files</strong>. That updates the proposal
            and opens a new version for review.
          </p>
        </>
      ) : guide === "update" ? (
        <>
          <p>
            This saves the latest working file contents as a new proposal
            version. It updates the review record; it does not change your code,
            staged changes, or Git history.
          </p>
          <p>
            Review the new diff before committing. The previous proposal version
            stays in its history.
          </p>
        </>
      ) : busy ? (
        <p>
          The current save, check, or commit must finish before another action
          can start. Your review text stays here.
        </p>
      ) : (
        <>
          <p className="font-medium text-amber-200">
            {blocker?.detail || "Confirm the preview above to continue."}
          </p>
          {blocker && <p>{descriptions[blocker.recoveryAction]}</p>}
          {blocker && blocker.paths.length > 0 && (
            <ul className="max-h-40 overflow-auto break-all text-xs">
              {blocker.paths.map((path) => (
                <li key={path}>{path}</li>
              ))}
            </ul>
          )}
        </>
      )}
    </ProposalGuidance>
  );
}
