package releases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"deployment-manager/shared"
)

type issuedJourneyReader interface {
	ReadIssuedCloudJourney(context.Context, DeployRequest, *CloudStep) error
}

type issuedJourneyStore interface {
	settleIssuedJourney(context.Context, *OperationLease, *Release, *CloudStep) error
}

func (step *CloudStep) issuedJourney(req DeployRequest, op *Operation) bool {
	var journey CloudJourneyRecord
	return req.StandaloneCloud() && op.Status == OperationAmbiguous &&
		step.State == "verification_passed" && step.VerificationState == "passed" &&
		slices.Contains([]string{"ambiguous", "pending", "failed"}, step.TargetVerificationState) &&
		step.TargetVerificationKey == CloudTargetVerificationIdempotencyKey(op.ID) &&
		step.TargetVerificationRequestDigest != "" && journey.decode(step.TargetVerificationReceipt)
}

// The caller holds execution capability and the operation lease. A lapsed
// review can never authorize a new journey or publication. It can still be
// necessary to reconcile the exact receipt already issued under that review.
func (h *Handler) reconcileInterruptedJourney(w http.ResponseWriter, r *http.Request, op *Operation, req DeployRequest, step *CloudStep, lease *OperationLease) bool {
	if !step.issuedJourney(req, op) {
		message := "current release authorization no longer permits verification"
		if step.unfinishedPublication(req, op.Status) && step.TargetVerificationState == "passed" {
			message += ". If review evidence changed, a release decision maker can close without promotion"
		}
		shared.JSONError(w, message, http.StatusPreconditionFailed)
		return false
	}
	if err := h.readIssuedJourney(r.Context(), op, step, lease); err != nil {
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) readIssuedJourney(ctx context.Context, op *Operation, step *CloudStep, lease *OperationLease) error {
	reader, ok := h.orch.(issuedJourneyReader)
	store, durable := h.repo.(issuedJourneyStore)
	if !ok || !durable || h.identity == nil {
		return errors.New("durable customer journey readback is unavailable")
	}
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || release == nil || release.Status != StatusAmbiguous {
		return errors.New("the unresolved release is unavailable")
	}
	if err := h.observeIssuedJourney(ctx, op, step, release, reader); err != nil {
		return err
	}
	return store.settleIssuedJourney(ctx, lease, release, step)
}

func (h *Handler) observeIssuedJourney(ctx context.Context, op *Operation, step *CloudStep, release *Release, reader issuedJourneyReader) error {
	cloud, err := boundCloudPublication(op, step, release)
	if err != nil || !cloud.serviceVerified() {
		return errors.New("saved service evidence does not match this deployment")
	}
	if _, err := h.originalCloudReview(ctx, release); err != nil {
		return err
	}
	if err := h.checkRecoveryPublication(ctx, release, cloud); err != nil {
		return err
	}
	if step.TargetVerificationState == "failed" {
		return cloud.restoreFailedJourney(release)
	}
	// Use the saved snapshot with no execution callback attached.
	cloud.request.OperationID = op.ID
	return reader.ReadIssuedCloudJourney(ctx, cloud.request, step)
}

func (r *SQLRepository) settleIssuedJourney(ctx context.Context, lease *OperationLease, release *Release, step *CloudStep) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := recordCloudStep(ctx, tx, *step); err != nil {
		return err
	}
	status, stage := OperationAmbiguous, "journey-pending"
	switch step.TargetVerificationState {
	case "passed":
		stage = "publication-decision"
	case JourneyInconclusive:
		stage = "journey-decision"
	case "failed":
		if err := failCloudRelease(ctx, tx, release, time.Now().UTC()); err != nil {
			return err
		}
		status, stage = OperationFailed, "orchestrate"
	}
	if err := updateOperationFenced(ctx, tx, lease, status, stage, step.Reason); err != nil {
		return err
	}
	if err := appendOperationEvent(ctx, tx, lease, status, stage, step.Reason); err != nil {
		return err
	}
	return tx.Commit()
}
