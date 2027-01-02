package deployments

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	internalEvidence "deployment-manager/internal/evidence"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type candidateLookup func(context.Context, string, string) (*releases.CandidateRecord, error)

// WithCandidateLookup resolves the newest review for the exact profile and
// commit. A platform approval alone cannot select the candidate to publish.
func (r *SQLApprovalsRepository) WithCandidateLookup(lookup candidateLookup) *SQLApprovalsRepository {
	r.candidate = lookup
	return r
}

type desktopCoverage struct {
	candidate    *releases.CandidateRecord
	observations map[RequiredTarget]internalEvidence.Observation
	latest       time.Time
	reason       string
	validationID string
}

func (r *SQLApprovalsRepository) desktopCoverage(ctx context.Context, profileID, commit string, required []RequiredTarget, verdicts []*commonv1.TargetVerdict) (desktopCoverage, error) {
	var coverage desktopCoverage
	if !slices.ContainsFunc(required, func(target RequiredTarget) bool { return target.Ramp == internalEvidence.DesktopRamp }) {
		return coverage, nil
	}
	if r.candidate == nil {
		coverage.reason = "candidate_lookup_unavailable"
		return coverage, nil
	}
	candidate, err := r.candidate(ctx, profileID, commit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return coverage, err
	}
	if candidate == nil {
		coverage.reason = "candidate_missing"
		return coverage, nil
	}
	coverage.candidate = candidate
	if err := internalEvidence.CheckCandidate(candidate, commit, candidate.ArtifactManifestDigest); err != nil {
		coverage.reason = err.Error()
		return coverage, nil
	}
	artifacts, err := internalEvidence.DesktopRequirements(candidate, required)
	if err != nil {
		coverage.reason = err.Error()
		return coverage, nil
	}
	coverage.observations = make(map[RequiredTarget]internalEvidence.Observation)
	var runs []string
	for _, t := range required {
		if t.Ramp != internalEvidence.DesktopRamp {
			continue
		}
		o := internalEvidence.CurrentDesktop(candidate, artifacts[t.DeliveryTargetID], t, verdicts)
		coverage.observations[t] = o
		if o.Reason == "" {
			runs = append(runs, o.Verdict.GetRunId())
			if at := o.Verdict.GetCompletedAt().AsTime(); at.After(coverage.latest) {
				coverage.latest = at
			}
		}
	}
	if len(runs) == len(coverage.observations) {
		coverage.validationID = validationSetID(runs)
	}
	return coverage, nil
}

// A single desktop run can be reviewed directly. For multiple required
// architectures/scopes the existing platform decision binds to the complete
// immutable run set. Every change to a member requires a new review.
func validationSetID(runs []string) string {
	switch len(runs) {
	case 0:
		return ""
	case 1:
		return runs[0]
	}
	ids := slices.Clone(runs)
	slices.Sort(ids)
	data, _ := json.Marshal(ids)
	return fmt.Sprintf("validation-set-%x", sha256.Sum256(data))
}

func (d desktopCoverage) assess(t RequiredTarget, approval *DeploymentApproval) TargetGateStatus {
	status := TargetGateStatus{Target: t, EvidenceDisposition: "missing", ApprovalStatus: "missing", ExpectedValidationID: d.validationID}
	if approval != nil {
		status.ApprovalStatus = approval.Status
		if d.validationID == "" || approval.ValidationID != d.validationID ||
			(approval.Status == ApprovalStatusApproved && (approval.ApprovedAt == nil || approval.ApprovedAt.Before(d.latest))) {
			status.ApprovalStatus = ApprovalStatusStale
		}
	}
	if d.reason != "" {
		status.Reason = d.reason
		return status
	}
	o, ok := d.observations[t]
	if !ok {
		status.Reason = "target_evidence_missing"
		return status
	}
	status.EvidenceRunID = o.Verdict.GetRunId()
	status.Reason = o.Reason
	if o.Verdict != nil {
		status.EvidenceDisposition = o.Verdict.GetDisposition().String()
		if status.Reason != "" && o.Verdict.GetDisposition() == commonv1.Disposition_DISPOSITION_PASSED {
			status.EvidenceDisposition = "invalid"
		}
	}
	return status
}

func evidenceReason(status TargetGateStatus) string {
	if status.Reason != "" {
		return status.Reason
	}
	switch status.EvidenceDisposition {
	case commonv1.Disposition_DISPOSITION_PASSED.String():
		return ""
	case commonv1.Disposition_DISPOSITION_FAILED.String():
		return "target_evidence_failed"
	case "invalid":
		return "target_evidence_invalid"
	default:
		return "target_evidence_missing"
	}
}

// ReviewCoverage is the reference-only view used before a human approval.
// It shares target selection with CheckReleaseGate and ignores historic rows
// once a newer attempt exists.
func (r *SQLApprovalsRepository) ReviewCoverage(ctx context.Context, profileID, commit string, verdicts []*commonv1.TargetVerdict) (string, error) {
	required, err := r.GetRequiredTargets(ctx, profileID)
	if err != nil {
		return "", err
	}
	if len(required) == 0 {
		return "no_required_targets_configured", nil
	}
	coverage, err := r.desktopCoverage(ctx, profileID, commit, required, verdicts)
	if err != nil {
		return "", err
	}
	for _, target := range required {
		var status TargetGateStatus
		if target.Ramp == internalEvidence.DesktopRamp {
			status = coverage.assess(target, nil)
		} else {
			status = assessTarget(target, nil, verdicts)
		}
		if reason := evidenceReason(status); reason != "" {
			return reason, nil
		}
	}
	return "", nil
}

// WithCurrentReview gives the legacy commit gate the same read-only check as
// release execution. A platform approval does not authorize a different
// candidate, an unmeasured installation or a superseded review.
func (r *SQLApprovalsRepository) WithCurrentReview(lookup func(context.Context, string, string) (*releases.ReadinessApproval, error)) *SQLApprovalsRepository {
	r.currentReview = lookup
	return r
}

func (r *SQLApprovalsRepository) checkCurrentWindowsReview(ctx context.Context, gate *ReleaseGateStatus) {
	if !gate.Ready {
		return
	}
	for _, row := range gate.Targets {
		target := row.Target
		if target.Ramp != internalEvidence.DesktopRamp || target.OS != "windows" {
			continue
		}
		var review *releases.ReadinessApproval
		var err error
		if r.currentReview != nil {
			review, err = r.currentReview(ctx, gate.ProfileID, gate.GitCommitHash)
		}
		if err != nil || review == nil || review.Status != string(readiness.ReviewApproved) || review.ApprovedAt == nil ||
			review.ProfileID != gate.ProfileID || review.CandidateCommit != gate.GitCommitHash || review.CandidateID != gate.CandidateID ||
			review.ArtifactDigest != gate.ArtifactManifestDigest || len(review.Targets) != 1 || review.Targets[0] != target.DeliveryTargetID ||
			review.AuthorizationEpoch == 0 || review.DestinationRevisionID == "" || review.EvidenceSetDigest == "" {
			gate.Ready = false
			gate.Reason = "current_windows_delivery_review_required"
		}
		return
	}
}
