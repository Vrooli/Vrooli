package releases

import (
	"context"
	"net/http"

	"deployment-manager/shared"
)

// An empty local receipt can mean the process stopped after saving the
// request. This decision only allows Compute Manager to dispatch if a fresh
// lookup finds no request under the original key and the instance matches.
func (h *Handler) confirmRetirementRetry(w http.ResponseWriter, r *http.Request, op *Operation, req durableDeployRequest) bool {
	if !h.requireRecoveryAuthorization(w, r) {
		return false
	}
	if len(req.CloudTeardownReceipt.OwnerReceipt) != 0 {
		shared.JSONError(w, "Compute Manager has recorded this request. Check retirement for the latest receipt.", http.StatusConflict)
		return false
	}
	if !h.sameRetirementTarget(r.Context(), op, req) {
		shared.JSONError(w, "The original server or deployment changed. Check the saved order before continuing.", http.StatusConflict)
		return false
	}
	actor, ok := h.retirementActor(w, r.Context())
	if !ok {
		return false
	}
	if !h.recordRetirementRetry(r.Context(), op, actor) {
		shared.JSONError(w, "Couldn’t save the retirement decision. Refresh before trying again.", http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) sameRetirementTarget(ctx context.Context, op *Operation, req durableDeployRequest) bool {
	if op.Status == OperationComplete {
		return true
	}
	if op.Status != OperationCanceled || op.ActiveStage != reservationCanceled || !op.stagingReservationTarget(req) {
		return false
	}
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || release == nil || !op.belongsTo(release) || release.ReadinessReviewKey != req.ReadinessReviewKey {
		return false
	}
	return h.undeployedReservation(ctx, op.ID, release)
}

func (h *Handler) undeployedReservation(ctx context.Context, id string, release *Release) bool {
	steps, ok := h.repo.(CloudStepRepository)
	if !ok || release.DeploymentID != "" || release.Status != StatusFailed || release.Channel != "staging" || release.PublishedAt != nil {
		return false
	}
	step, err := steps.GetCloudStep(ctx, id)
	return err == nil && step == nil
}

func (h *Handler) recordRetirementRetry(ctx context.Context, op *Operation, actor string) bool {
	repo, ok := h.repo.(FencedOperationRepository)
	fence, valid := operationLeaseFromContext(ctx)
	if !ok || !valid || fence.OperationID != op.ID {
		return false
	}
	lease := &OperationLease{OperationID: op.ID, Owner: fence.Owner, Fence: fence.Fence}
	return repo.AppendOperationEvent(ctx, lease, op.Status, op.ActiveStage, "Retirement retry confirmed by "+actor+" for the original request if absent in Compute Manager.") == nil
}
