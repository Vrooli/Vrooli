package proposals

import "slices"

type ReviewAction string

const (
	ReviewActionCommitPreview ReviewAction = "review_commit_preview"
	ReviewActionAuthenticate  ReviewAction = "authenticate_operator"
	ReviewActionReload        ReviewAction = "reload_proposal"
	ReviewActionAdoptLatest   ReviewAction = "adopt_latest_files"
	ReviewActionAcknowledge   ReviewAction = "acknowledge_prior_work"
	ReviewActionRefresh       ReviewAction = "refresh_proposal"
	ReviewActionReviewStaged  ReviewAction = "review_staged_changes"
	ReviewActionCheckStatus   ReviewAction = "check_status"
	ReviewActionReturnCurrent ReviewAction = "return_current_review"
)

type ReviewBlockerCode string

const (
	ReviewBlockerClosed        ReviewBlockerCode = "closed"
	ReviewBlockerHistorical    ReviewBlockerCode = "historical_revision"
	ReviewBlockerStaleRevision ReviewBlockerCode = "stale_revision"
	ReviewBlockerLegacy        ReviewBlockerCode = "capture_unavailable"
	ReviewBlockerPriorWork     ReviewBlockerCode = "prior_work_acknowledgment"
	ReviewBlockerBranchMissing ReviewBlockerCode = "destination_branch_required"
	ReviewBlockerBranchChanged ReviewBlockerCode = "branch_changed"
	ReviewBlockerStatusUnknown ReviewBlockerCode = "status_unknown"
	ReviewBlockerContentDrift  ReviewBlockerCode = "content_drift"
	ReviewBlockerBaseMoved     ReviewBlockerCode = "base_moved"
	ReviewBlockerStagedDiff    ReviewBlockerCode = "staged_version_differs"
	ReviewBlockerForeignStaged ReviewBlockerCode = "foreign_staged"
)

type ReviewBlocker struct {
	Code           ReviewBlockerCode
	Detail         string
	Paths          []string
	RecoveryAction ReviewAction
}

// EligibilityFacts are the exact read-time facts used to project review
// actions and the freshly loaded facts used by Apply. The evaluator is pure;
// it neither reads repository state nor grants authority.
type EligibilityFacts struct {
	State                State
	SubjectRevision      int
	CurrentRevision      int
	Historical           bool
	Captured             bool
	PriorWorkPaths       []string
	AcknowledgePriorWork bool
	Branch               string
	CurrentBranch        string
	StatusChecked        bool
	StatusError          bool
	ContentDrift         []string
	KeepLaterChanges     bool
	BaseChanged          []string
	StagedVersionDiffers []string
	ForeignStaged        []string
}

// EvaluateEligibility returns blockers in the order the operator should
// resolve them. Both the read projection and Apply use this predicate.
func EvaluateEligibility(f EligibilityFacts) []ReviewBlocker {
	var blockers []ReviewBlocker
	add := func(code ReviewBlockerCode, detail string, paths []string, recovery ReviewAction) {
		blockers = append(blockers, ReviewBlocker{Code: code, Detail: detail, Paths: slices.Clone(paths), RecoveryAction: recovery})
	}
	if f.State != StateOpen {
		add(ReviewBlockerClosed, "This proposal is closed. Review its history or return to the current inbox.", nil, ReviewActionReturnCurrent)
		return blockers
	}
	if f.Historical {
		add(ReviewBlockerHistorical, "This is a retained proposal revision. Return to the current review to continue.", nil, ReviewActionReturnCurrent)
		return blockers
	}
	if f.CurrentRevision > 0 && f.SubjectRevision != f.CurrentRevision {
		add(ReviewBlockerStaleRevision, "The proposal changed after this review was loaded. Reload the current revision.", nil, ReviewActionReload)
		return blockers
	}
	if !f.Captured {
		add(ReviewBlockerLegacy, "This proposal has no retained file contents. Adopt current files and review the new revision.", nil, ReviewActionAdoptLatest)
	}
	if len(f.PriorWorkPaths) > 0 && !f.AcknowledgePriorWork {
		add(ReviewBlockerPriorWork, "These whole files include earlier or unattributed work. Acknowledge them before continuing.", f.PriorWorkPaths, ReviewActionAcknowledge)
	}
	if f.StatusChecked && f.StatusError {
		add(ReviewBlockerStatusUnknown, "Repository status could not be confirmed. Check it again before continuing.", nil, ReviewActionCheckStatus)
		return blockers
	}
	if f.StatusChecked {
		if f.Branch == "" {
			add(ReviewBlockerBranchMissing, "Check out a named destination branch and adopt a new revision before approval.", nil, ReviewActionRefresh)
		} else if f.CurrentBranch != f.Branch {
			add(ReviewBlockerBranchChanged, "The destination branch changed. Review a new proposal revision.", nil, ReviewActionRefresh)
		}
	}
	if !f.KeepLaterChanges && len(f.ContentDrift) > 0 {
		add(ReviewBlockerContentDrift, "Working files changed after the proposal was saved. Refresh and review the new contents.", f.ContentDrift, ReviewActionRefresh)
	}
	if len(f.BaseChanged) > 0 {
		add(ReviewBlockerBaseMoved, "New commits changed proposal files. Refresh and review the proposal.", f.BaseChanged, ReviewActionRefresh)
	}
	if len(f.StagedVersionDiffers) > 0 {
		add(ReviewBlockerStagedDiff, "Different versions of proposal files are staged. Review or unstage those changes first.", f.StagedVersionDiffers, ReviewActionReviewStaged)
	}
	if len(f.ForeignStaged) > 0 {
		add(ReviewBlockerForeignStaged, "Other files are staged. Review or unstage them before creating this commit.", f.ForeignStaged, ReviewActionReviewStaged)
	}
	return blockers
}

type ReviewProjection struct {
	SubjectRevision int
	CurrentRevision int
	Historical      bool
	Blockers        []ReviewBlocker
}

func ProjectReview(facts EligibilityFacts) ReviewProjection {
	return ReviewProjection{
		SubjectRevision: facts.SubjectRevision,
		CurrentRevision: facts.CurrentRevision,
		Historical:      facts.Historical,
		Blockers:        EvaluateEligibility(facts),
	}
}

func IsVerifiedOperator(actor Actor) bool {
	return actor.Verified && actor.Kind == "human"
}

func refusalForBlocker(blocker ReviewBlocker) Refusal {
	switch blocker.Code {
	case ReviewBlockerClosed:
		blocker.Code = ReviewBlockerCode(RefuseState)
	case ReviewBlockerStaleRevision:
		blocker.Code = ReviewBlockerCode(RefuseRevision)
	}
	return Refusal{Code: string(blocker.Code), Paths: blocker.Paths, Detail: blocker.Detail}
}
