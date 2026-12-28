package releases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"
	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

const reservationConfirmed = "reservation-confirmed"
const reservationEnded = "reservation-ended"

// CheckStagingOrder observes an order that may have reached Compute Manager.
// It deliberately constructs no execution hook. The original review may no
// longer permit deployment, but the operator still needs to find paid servers.
func (h *Handler) CheckStagingOrder(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	id := strings.TrimSpace(mux.Vars(r)["operation_id"])
	if h.computeOperation(w, r, id) == nil {
		return
	}
	ctx, fenced, lease := h.claimCloudOperation(w, r, id, operationLeaseDuration, "Another worker is checking this release. Refresh its status before trying again.")
	if lease == nil {
		return
	}
	defer func() { _ = fenced.ReleaseOperationLease(context.WithoutCancel(ctx), lease) }()
	op := h.computeOperation(w, r.WithContext(ctx), id)
	if op == nil {
		return
	}
	saved := op.computeSnapshot(w)
	if saved == nil || !h.checkSavedOrder(w, ctx, op, saved) {
		return
	}
	h.writeOperationStanding(w, r, id)
}

func (h *Handler) stagingOrderRequest(w http.ResponseWriter, ctx context.Context, op *Operation, saved *durableDeployRequest) (DeployRequest, bool) {
	req, err := op.cloudObservationRequest()
	// The snapshot reader restores policy for orders predating explicit plans.
	saved.CloudAcquirePlan = req.CloudAcquirePlan
	if err != nil || !h.originalStagingOrder(ctx, op, *saved, req) {
		shared.JSONError(w, "The original staging order could not be verified. Check the release and server before continuing.", http.StatusConflict)
		return DeployRequest{}, false
	}
	return req, true
}

func (h *Handler) checkSavedOrder(w http.ResponseWriter, ctx context.Context, op *Operation, saved *durableDeployRequest) bool {
	req, ok := h.stagingOrderRequest(w, ctx, op, saved)
	if !ok {
		return false
	}
	// A lost HTTP response after commit can be replayed without consulting
	// the owner again or reinterpreting a settled decision.
	if op.checkedOrder(*saved) {
		return true
	}
	if !op.needsOrderCheck(*saved) {
		shared.JSONError(w, "This operation has no unresolved staging purchase.", http.StatusConflict)
		return false
	}
	store, ok := h.repo.(reservationRepository)
	if !ok || h.cloudComputeAcquirer == nil {
		shared.JSONError(w, "The order lookup is unavailable. Keep this order and try again.", http.StatusServiceUnavailable)
		return false
	}
	result, err := h.observeOrder(ctx, req, saved)
	if err != nil {
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return false
	}
	if err := store.saveStagingResult(ctx, op, *saved, result); err != nil {
		shared.JSONError(w, "The order or lease changed while checking. Refresh before trying again.", http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) originalStagingOrder(ctx context.Context, op *Operation, saved durableDeployRequest, req DeployRequest) bool {
	steps, ok := h.repo.(CloudStepRepository)
	if !ok || !op.stagingReservationTarget(saved) || !op.matchesOrderKeys(saved) || saved.validateAcquisitionPolicy() != nil {
		return false
	}
	step, err := steps.GetCloudStep(ctx, op.ID)
	if err != nil || step != nil {
		return false
	}
	release, err := h.repo.Get(ctx, op.ReleaseID)
	return err == nil && op.unusedStagingRelease(req, release)
}

func (op *Operation) matchesOrderKeys(d durableDeployRequest) bool {
	start := StartRequest{IdempotencyKey: d.IdempotencyKey, ReadinessReviewKey: d.ReadinessReviewKey}
	return start.stagingOrderKey() && d.CloudSpendQuoteIdempotencyKey == d.CloudAcquireIdempotencyKey &&
		(d.CloudEnrollmentIdempotencyKey == "" || d.CloudEnrollmentIdempotencyKey == "dm-enroll:"+op.ID)
}

func (op *Operation) unusedStagingRelease(req DeployRequest, release *Release) bool {
	return release != nil && op.belongsTo(release) && req.matchesReleaseSnapshot(release) &&
		release.Status == op.Status && release.DeploymentID == "" && release.PublishedAt == nil
}

func (op *Operation) needsOrderCheck(saved durableDeployRequest) bool {
	uncertain := op.Status == OperationAmbiguous && op.ActiveStage == "acquire-reconcile"
	blocked := op.Status == OperationFailed && op.ActiveStage == "acquire-blocked"
	if !uncertain && !blocked {
		return false
	}
	if saved.unassignedOrder() {
		return validateAcquireManifest(StartRequest{CloudManifest: saved.CloudManifest}) == nil
	}
	return saved.verifiedReservation(op.ID)
}

func (d durableDeployRequest) verifiedReservation(id string) bool {
	return d.CloudAcquireReceipt != nil && len(d.CloudOrderRefusal) == 0 &&
		d.CloudTeardownReceipt == nil && validateCloudAcquireReceipt(id, d) == nil
}

func (d durableDeployRequest) unassignedOrder() bool {
	return d.CloudComputeManagerInstanceID == "" && d.CloudTargetID == "" &&
		d.CloudAcquireReceipt == nil && len(d.CloudOrderRefusal) == 0 &&
		d.CloudTeardownReceipt == nil && d.CloudLeaseRenewalReceipt == nil && len(d.CloudEnrollmentReceipt) == 0
}

func (op *Operation) checkedOrder(saved durableDeployRequest) bool {
	switch op.ActiveStage {
	case refusedStage:
		return op.Status == OperationFailed && len(saved.CloudOrderRefusal) > 0 && saved.validateRefusal(op.ID) == nil
	case reservationConfirmed, reservationEnded:
		return op.Status == OperationAmbiguous && saved.verifiedReservation(op.ID)
	}
	return false
}

func (h *Handler) observeOrder(ctx context.Context, req DeployRequest, saved *durableDeployRequest) (stagingResult, error) {
	lookup := req.CloudAcquirePlan.ownerRequest()
	lookup.ReceiptExpected, lookup.ObserveOnly = true, true
	acquired, err := h.cloudComputeAcquirer.AcquireCloudCompute(ctx, lookup)
	at := time.Now().UTC()
	if saved.CloudAcquireReceipt == nil && err != nil {
		return saved.observeRefusal(req.OperationID, acquired, err, at)
	}
	// A later refusal or an outage cannot supersede an existing receipt.
	// Binding again compares live provider identity, spend, and enrollment
	// while keeping the original observation and its fingerprint intact.
	if err != nil {
		return stagingResult{}, errors.New("Compute Manager couldn’t confirm the original server. The saved reservation is unchanged. Check the server and try again.")
	}
	if saved.CloudAcquireReceipt != nil && acquired != nil && len(acquired.InstanceRelease) != 0 {
		return stagingResult{}, errors.New("Compute Manager has recorded retirement activity for this server. Import its retirement receipt once Compute Manager confirms the server has been retired.")
	}
	if err := req.bindOrderReceipt(acquired, at); err != nil {
		return stagingResult{}, errors.New("The server receipt doesn’t match the original order. Check the order in Compute Manager.")
	}
	if saved.CloudAcquireReceipt == nil {
		saved.CloudManifest, saved.CloudComputeManagerInstanceID = req.CloudManifest, req.CloudComputeManagerInstanceID
		saved.CloudAcquireReceipt, saved.CloudEnrollmentIdempotencyKey = req.CloudAcquireReceipt, req.CloudEnrollmentIdempotencyKey
		return saved.firstOrderObservation(req.OperationID, acquired, at)
	}
	return confirmedOrder(at), nil
}

// A lost purchase response can first be recovered after expiry. Verify the
// owner's evidence, but keep the order unresolved until a separate import.
func (saved durableDeployRequest) firstOrderObservation(id string, acquired *CloudAcquireResult, at time.Time) (stagingResult, error) {
	source, err := saved.acquisitionSource(id)
	if err != nil {
		return stagingResult{}, errors.New("The original purchase couldn’t be verified. Check the order in Compute Manager.")
	}
	if len(acquired.InstanceRelease) == 0 && source.GetInstance().GetState() != instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		return confirmedOrder(at), nil
	}
	if saved.attachRetirement(id, acquired) != nil {
		return stagingResult{}, errors.New("Compute Manager has not confirmed retirement of this exact server. Check the order again after retirement.")
	}
	return stagingResult{status: OperationAmbiguous, stage: reservationEnded, message: "Compute Manager confirmed the rental ended. Import its retirement receipt to close this order.", at: at}, nil
}

func confirmedOrder(at time.Time) stagingResult {
	return stagingResult{status: OperationAmbiguous, stage: reservationConfirmed, message: "Compute Manager confirmed the original reservation. Deployment has not started.", at: at}
}

func (saved *durableDeployRequest) observeRefusal(id string, acquired *CloudAcquireResult, err error, at time.Time) (stagingResult, error) {
	var refusal *CloudOrderRefusal
	if acquired != nil || errors.Is(err, ErrCloudAcquireAmbiguous) || !errors.As(err, &refusal) || refusal == nil || len(refusal.Receipt) == 0 {
		return stagingResult{}, errors.New("Compute Manager hasn’t confirmed the order. Check again before requesting another server.")
	}
	saved.CloudOrderRefusal = refusal.Receipt
	if saved.validateRefusal(id) != nil {
		return stagingResult{}, errors.New("The refusal doesn’t match this order. No other server can be ordered yet.")
	}
	return stagingResult{status: OperationFailed, stage: refusedStage, message: refusal.Error(), at: at}, nil
}
