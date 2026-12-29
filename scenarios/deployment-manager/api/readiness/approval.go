package readiness

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ApprovalChecks holds the current decisions about stored observations.
// The review view, approval and release gate must all apply the same rules.
type ApprovalChecks struct {
	Waivers         map[string]ReviewWaiver
	Human           map[string]HumanCheck
	now             time.Time
	predecessor     *Predecessor
	ComparisonIssue error
	CoverageIssue   error
}

func LoadApprovalChecks(ctx context.Context, repo ReviewRepository, review Review, evidence []EvidenceItem, resolver PredecessorResolver, now time.Time, policy Checklist, coverage map[string]EvidenceProducer) (ApprovalChecks, error) {
	active, err := repo.ListActiveWaivers(ctx, review.Key, now)
	if err != nil {
		return ApprovalChecks{}, err
	}
	checks, err := repo.ListHumanChecks(ctx, review.Key)
	if err != nil {
		return ApprovalChecks{}, err
	}
	result := approvalChecks(active, checks, now)
	// Recheck the saved preview against durable publication history. This
	// covers earlier approvals without contacting the deployment owner again.
	if resolver != nil && review.ComparisonMode == ComparisonComparable && review.Identity.DestinationRevisionID != "" {
		for _, item := range evidence {
			if item.CriterionID == "existing-cloud-update-preview" && item.Status == SignalPassed {
				result.predecessor, result.ComparisonIssue = resolver.LatestDeployed(ctx, review.Identity, evidence)
				break
			}
		}
	}
	if review.Status == ReviewAgentReview || review.Status == ReviewApproved {
		result.CoverageIssue = recheckCurrentEvidence(ctx, coverage, policy, review, evidence)
	}
	return result, nil
}

func approvalChecks(active []ReviewWaiver, checks []HumanCheck, now time.Time) ApprovalChecks {
	result := ApprovalChecks{Waivers: waiversByCriterion(active), Human: make(map[string]HumanCheck, len(checks)), now: now}
	for _, check := range checks {
		result.Human[check.CriterionID] = check
	}
	return result
}

func waiversByCriterion(active []ReviewWaiver) map[string]ReviewWaiver {
	waivers := make(map[string]ReviewWaiver, len(active))
	for _, waiver := range active {
		waivers[waiver.CriterionID] = waiver
	}
	return waivers
}

func (checks ApprovalChecks) Validate(policy Checklist, review Review, evidence []EvidenceItem) error {
	if review.Identity.PolicyVersion != policy.Version {
		return errors.New("the readiness policy has changed. Prepare a new review")
	}
	if review.GoalClosedAt == nil && review.GoalRef != "" {
		return errors.New("independent goal closure has not been synchronized")
	}
	if err := checks.validateEvidence(policy, review, evidence); err != nil {
		return err
	}
	return checks.CoverageIssue
}

// ValidateCurrentEvidence accepts the repository's active waivers and human
// checks for callers that already hold these observations.
func ValidateCurrentEvidence(policy Checklist, review Review, evidence []EvidenceItem, activeWaivers []ReviewWaiver, humanChecks []HumanCheck, now time.Time) error {
	return approvalChecks(activeWaivers, humanChecks, now).validateEvidence(policy, review, evidence)
}

func (checks ApprovalChecks) validateEvidence(policy Checklist, review Review, evidence []EvidenceItem) error {
	if len(policy.Items) == 0 {
		policy = DefaultChecklist()
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	if checks.now.IsZero() {
		checks.now = time.Now().UTC()
	}
	if len(evidence) != len(policy.Items) {
		return fmt.Errorf("required evidence set is incomplete")
	}
	// Equal counts plus one distinct observation per policy item prove completeness.
	items := policy.ByID()
	for _, item := range evidence {
		criterion, ok := items[item.CriterionID]
		if !ok {
			return fmt.Errorf("evidence %q is missing from the active policy or duplicated", item.CriterionID)
		}
		delete(items, item.CriterionID)
		if criterion.Applicability == "existing_cloud_update" && review.Identity.DestinationRevisionID != "" && item.Status == SignalPassed {
			if checks.ComparisonIssue != nil {
				return checks.ComparisonIssue
			}
			p := checks.predecessor
			if review.ComparisonMode != ComparisonComparable || p == nil || p.PolicyVersion <= 0 || p.ReleaseID == "" ||
				p.ReleaseID != review.PredecessorReleaseID || p.Commit != review.PredecessorCommit || p.ArtifactDigest != review.PredecessorArtifactDigest {
				return errors.New("the existing cloud deployment needs a verified predecessor. Restore its release history and prepare the review again")
			}
		}
		if err := checks.validateItem(review.Identity, criterion, item); err != nil {
			return err
		}
	}
	return nil
}

func (policy Checklist) ByID() map[string]Item {
	items := make(map[string]Item, len(policy.Items))
	for _, item := range policy.Items {
		items[item.ID] = item
	}
	return items
}

func (item EvidenceItem) matches(identity ReviewIdentity) bool {
	return item.CandidateCommit == identity.CandidateCommit && item.ArtifactDigest == identity.ArtifactDigest && item.PolicyVersion == identity.PolicyVersion
}

func (criterion Item) Expiry(observed time.Time) (time.Time, bool) {
	if criterion.Freshness.Basis != "max_age" {
		return time.Time{}, false
	}
	return observed.Add(time.Duration(criterion.Freshness.MaxAgeSeconds) * time.Second), true
}

// EvidenceExpiry follows the observation used for the decision. Preparing a
// human check timestamps the pending item, even when a prior result survives.
func (checks ApprovalChecks) EvidenceExpiry(criterion Item, item EvidenceItem) (time.Time, bool) {
	if criterion.HumanReview != nil && item.Status == SignalUnknown {
		check, recorded := checks.Human[item.CriterionID]
		if !recorded || item.Applicability == "unknown" {
			return time.Time{}, false
		}
		return criterion.Expiry(check.ReviewedAt)
	}
	return criterion.Expiry(item.ObservedAt)
}

func (checks ApprovalChecks) validateItem(identity ReviewIdentity, criterion Item, item EvidenceItem) error {
	if !item.matches(identity) {
		return fmt.Errorf("evidence %q no longer matches the review identity", item.CriterionID)
	}
	if expiry, ok := checks.EvidenceExpiry(criterion, item); ok && checks.now.After(expiry) {
		return fmt.Errorf("evidence %q is stale", item.CriterionID)
	}
	if scopeFact(criterion.Applicability) && item.Applicability == "unknown" {
		return fmt.Errorf("evidence %q needs a release declaration. Prepare again after choosing the release details", item.CriterionID)
	}
	return checks.validateDisposition(criterion, item)
}

func (checks ApprovalChecks) validateDisposition(criterion Item, item EvidenceItem) error {
	switch item.Status {
	case SignalPassed, SignalNotApplicable:
	case SignalWaived:
		if _, ok := checks.Waivers[item.CriterionID]; !ok {
			return fmt.Errorf("evidence %q no longer has an active waiver", item.CriterionID)
		}
	case SignalUnknown:
		if criterion.HumanReview == nil || checks.Human[item.CriterionID].Verdict != "passed" {
			return fmt.Errorf("evidence %q has no passed independent human check", item.CriterionID)
		}
	default:
		return fmt.Errorf("evidence %q has blocking disposition %q", item.CriterionID, item.Status)
	}
	return nil
}
