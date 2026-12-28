package releases

import (
	"context"
	"net/http"

	"deployment-manager/shared"
)

const retiredUnapproved = "retired-unapproved"

// A release awaiting a local decision still owns its profile. Capture the
// same review binding as closure, without fabricating a serving observation.
type retirementDecision struct {
	step    *CloudStep
	release *Release
	review  *CloudPublicationClosure
}

func (h *Handler) retirementDecision(ctx context.Context, op *Operation, step *CloudStep, req DeployRequest) (*retirementDecision, bool) {
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || !op.matchesStagingRelease(req, release, step) {
		return nil, false
	}
	d := &retirementDecision{step: step, release: release}
	if op.Status == OperationAmbiguous {
		return d, h.pendingRetirementReview(ctx, op, d)
	}
	if !op.failedDeployment() || !step.terminalDeployment(op) {
		return nil, false
	}
	if step.PublicationClosure != nil {
		cloud, err := boundCloudPublication(op, step, release)
		return d, err == nil && cloud.confirmedClosure(release) && h.checkRecoveryPublication(ctx, release, cloud) == nil
	}
	if step.State == "recovery_decision_required" {
		_, err := h.confirmRecordedChecks(ctx, op, step, release)
		return d, err == nil
	}
	return d, true
}

func (h *Handler) pendingRetirementReview(ctx context.Context, op *Operation, d *retirementDecision) bool {
	if h.actor == nil || h.identity == nil || h.closureEvidence == nil {
		return false
	}
	// Direct activation can retain an old local refusal before any owner recovery.
	// The closure checks distinguish that case from an unresolved owner effect.
	if _, err := h.confirmRecordedChecks(ctx, op, d.step, d.release); err != nil {
		return false
	}
	review, err := h.cloudClosureReview(ctx, d.release, d.step)
	if err != nil {
		return false
	}
	d.review = &review
	return true
}

func (h *Handler) authorizeAbandonment(w http.ResponseWriter, r *http.Request, d *retirementDecision) bool {
	return d.review == nil || h.requireAuthorization(w, r)
}

func (h *Handler) reviewStillCurrent(w http.ResponseWriter, ctx context.Context, d *retirementDecision) bool {
	if d.review == nil {
		return true
	}
	current, err := h.cloudClosureReview(ctx, d.release, d.step)
	if err != nil || current != *d.review {
		shared.JSONError(w, "The review changed during the server checks. Refresh the operation before deciding.", http.StatusConflict)
		return false
	}
	return true
}
