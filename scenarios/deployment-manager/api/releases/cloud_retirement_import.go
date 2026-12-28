package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"deployment-manager/shared"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const reservationRetired = "reservation-retired"

type retirementImportRepository interface {
	CloudStepRepository
	saveRetirementImport(context.Context, *Operation, *retirementDecision, durableDeployRequest, string) error
}

// Import is an explicit decision to attach an existing owner's evidence.
// There is no call to the release adapter, even if the owner has no receipt.
func (h *Handler) importRetirement(w http.ResponseWriter, r *http.Request, op *Operation, saved *durableDeployRequest) {
	if !h.requireRecoveryAuthorization(w, r) {
		return
	}
	ctx := r.Context()
	actor, ok := h.retirementActor(w, ctx)
	if !ok {
		return
	}
	if saved.CloudTeardownReceipt != nil {
		if !saved.observedRetirement(op) {
			shared.JSONError(w, "A retirement request is already saved. Check its own receipt.", http.StatusConflict)
			return
		}
		h.writeOperationStanding(w, r, op.ID)
		return
	}
	store, _ := h.repo.(retirementImportRepository)
	if store == nil || h.cloudComputeAcquirer == nil {
		shared.JSONError(w, "The server lookup is unavailable. Try again later.", http.StatusServiceUnavailable)
		return
	}
	decision, permitted := h.terminalStagingOrder(ctx, store, op, saved)
	if !permitted {
		shared.JSONError(w, "The original order or deployment decision couldn’t be confirmed. Check the release, customer journey and review before importing retirement.", http.StatusConflict)
		return
	}
	if !h.confirmRetirementImport(w, r, op, decision, saved, actor) {
		return
	}
	if err := store.saveRetirementImport(ctx, op, decision, *saved, actor); err != nil {
		shared.JSONError(w, "The deployment or its lease changed. Refresh before importing retirement.", http.StatusConflict)
		return
	}
	h.writeOperationStanding(w, r, op.ID)
}

// Owner reads can outlast a grant. Reconfirm the original operator before
// making a durable decision that makes a new order eligible.
func (h *Handler) confirmRetirementImport(w http.ResponseWriter, r *http.Request, op *Operation, decision *retirementDecision, saved *durableDeployRequest, actor string) bool {
	ctx := r.Context()
	if !h.authorizeAbandonment(w, r, decision) || !h.settledDispatch(w, ctx, decision, saved) || !h.readRetiredOrder(w, ctx, op.ID, saved) {
		return false
	}
	if !h.requireExecutionAuthorization(w, r) || !h.requireRecoveryAuthorization(w, r) {
		return false
	}
	current, ok := h.retirementActor(w, ctx)
	if !ok {
		return false
	}
	if current != actor {
		shared.JSONError(w, "The operator changed during the lookup. Confirm the retirement decision again.", http.StatusForbidden)
		return false
	}
	return h.authorizeAbandonment(w, r, decision) && h.reviewStillCurrent(w, ctx, decision)
}

func (d durableDeployRequest) observedRetirement(op *Operation) bool {
	return len(d.CloudRetirementObservation) > 0 && d.serverRetired(op)
}

func (op *Operation) failedDeployment() bool {
	return op.Status == OperationFailed && (op.ActiveStage == "orchestrate" || op.ActiveStage == "closed-unapproved" || op.ActiveStage == retiredUnapproved)
}

// An unused reservation has no cloud step. A dispatched deployment instead
// requires an absent dispatch, a final owner outcome, or a confirmed closure.
func (h *Handler) terminalStagingOrder(ctx context.Context, store retirementImportRepository, op *Operation, saved *durableDeployRequest) (*retirementDecision, bool) {
	step, err := store.GetCloudStep(ctx, op.ID)
	if err != nil {
		return nil, false
	}
	req, err := op.cloudObservationRequest()
	if err != nil {
		return nil, false
	}
	saved.CloudAcquirePlan = req.CloudAcquirePlan
	if step == nil {
		return &retirementDecision{}, op.eligibleUnusedOrder(*saved) && h.originalStagingOrder(ctx, op, *saved, req)
	}
	if !op.verifiedStagingServer(*saved) || !step.matchesDispatch(op) || !step.noOwnerRecovery() {
		return nil, false
	}
	return h.retirementDecision(ctx, op, step, req)
}

func (op *Operation) eligibleUnusedOrder(d durableDeployRequest) bool {
	return d.verifiedReservation(op.ID) && (op.stoppedBeforeDeployment() || op.needsOrderCheck(d) ||
		(op.Status == OperationAmbiguous && op.ActiveStage == reservationEnded))
}

func (op *Operation) verifiedStagingServer(saved durableDeployRequest) bool {
	return op.stagingReservationTarget(saved) && op.matchesOrderKeys(saved) &&
		saved.verifiedReservation(op.ID) && saved.enrolledReservation()
}

func (op *Operation) matchesStagingRelease(req DeployRequest, release *Release, step *CloudStep) bool {
	return release != nil && op.belongsTo(release) && req.matchesReleaseSnapshot(release) &&
		canCloseRelease(op.Status) && canCloseRelease(release.Status) && release.PublishedAt == nil &&
		(op.Status == OperationAmbiguous || release.Status == op.Status) &&
		(release.DeploymentID == "" || release.DeploymentID == step.DeploymentID)
}

func (d durableDeployRequest) enrolledReservation() bool {
	join := new(instancev1.EnrollmentReceipt)
	return protojson.Unmarshal(d.CloudEnrollmentReceipt, join) == nil && d.enrolledForStaging(join)
}

func (h *Handler) readRetiredOrder(w http.ResponseWriter, ctx context.Context, id string, saved *durableDeployRequest) bool {
	lookup := saved.CloudAcquirePlan.ownerRequest()
	lookup.ReceiptExpected, lookup.ObserveOnly = true, true
	result, err := h.cloudComputeAcquirer.AcquireCloudCompute(ctx, lookup)
	if err != nil || result == nil {
		shared.JSONError(w, "Compute Manager couldn’t verify the original order and price. Check the server and try again.", http.StatusServiceUnavailable)
		return false
	}
	if result.InstanceID != saved.CloudComputeManagerInstanceID || result.QuoteIdempotencyKey != lookup.IdempotencyKey {
		shared.JSONError(w, "The server or order no longer matches. Check the original server in Compute Manager.", http.StatusConflict)
		return false
	}
	if len(result.InstanceRelease) == 0 {
		shared.JSONError(w, "Compute Manager hasn’t confirmed retirement. Billing may continue. Check the server and try again after retirement.", http.StatusConflict)
		return false
	}
	if err := saved.attachRetirement(id, result); err != nil {
		shared.JSONError(w, "Compute Manager hasn’t confirmed retirement of this exact server. Check its receipt and billing before trying again.", http.StatusConflict)
		return false
	}
	return true
}

// The local audit key is never a key to send to Compute Manager. GetInstance
// reports the rental's end, including lease expiry, without a caller key.
func (d durableDeployRequest) retirementKey(id string) string {
	if len(d.CloudRetirementObservation) > 0 {
		return "dm-observed-retirement:" + id
	}
	return "dm-release:" + id
}

func (d *durableDeployRequest) attachRetirement(id string, result *CloudAcquireResult) error {
	receipt, err := pendingCloudTeardown(id, *d, time.Now().UTC())
	if err != nil || len(result.Receipt) == 0 {
		return errors.New("original purchase unavailable")
	}
	d.CloudRetirementObservation = append(json.RawMessage(nil), result.Receipt...)
	receipt.TeardownKey = d.retirementKey(id)
	receipt.State = "released"
	receipt.Reason = "Compute Manager confirmed this server was already retired. Deployment Manager recorded the receipt without sending a retirement request."
	receipt.OwnerReceipt = append(json.RawMessage(nil), result.InstanceRelease...)
	d.CloudTeardownReceipt = receipt
	return validateCloudTeardownReceipt(id, *d)
}

func (d durableDeployRequest) validateObservedRetirement(id string, original *instancev1.GetAcquireReceiptResponse) error {
	end := new(instancev1.ReleaseReceipt)
	receipt := d.CloudTeardownReceipt
	if protojson.Unmarshal(receipt.OwnerReceipt, end) != nil || !receipt.matchesRelease(end, "deployment-manager", "") ||
		receipt.State != "released" || end.State != instancev1.ReleaseState_RELEASE_STATE_RELEASED {
		return errors.New("missing exact independent owner release")
	}
	current := new(instancev1.GetAcquireReceiptResponse)
	if protojson.Unmarshal(d.CloudRetirementObservation, current) != nil || d.validateAcquireReadback(id, current) != nil ||
		!proto.Equal(original.SpendReceipt, current.SpendReceipt) || !d.retirementEnrollment(current.GetInstance()) {
		return errors.New("the original order or enrollment changed")
	}
	return d.validateRetiredInstance(original.Instance, current.Instance)
}

func (d durableDeployRequest) validateRetiredInstance(prior, live *instancev1.Instance) error {
	if live.GetState() != instancev1.InstanceState_INSTANCE_STATE_DESTROYED || live.GetRemainingSeconds() != 0 ||
		live.GetSpendIdempotencyKey() != d.CloudAcquireIdempotencyKey || !live.GetDestroyedAt().IsValid() {
		return errors.New("the owner has not confirmed the server is gone")
	}
	if !d.confirmedRetirementTime(prior, live) {
		return errors.New("server end is outside the observed order")
	}
	// A manual end can shorten the lease. Compare every other fixed
	// instance fact, including provider ID and address, to the acquisition.
	server := proto.CloneOf(live)
	server.State, server.DestroyedAt, server.ExpiresAt = prior.State, prior.DestroyedAt, prior.ExpiresAt
	if !SameProviderReservation(prior, server) || validateRentalBridge(prior, live, d.CloudTargetID) != nil {
		return errors.New("the retired server differs from the enrolled target")
	}
	return nil
}

// A first observation after expiry can precede local receipt persistence.
// In this case both owner observations must name the same retirement.
func (d durableDeployRequest) confirmedRetirementTime(prior, live *instancev1.Instance) bool {
	ended := live.DestroyedAt.AsTime()
	if ended.After(d.CloudTeardownReceipt.PersistedAt) {
		return false
	}
	if prior.GetState() == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		return proto.Equal(prior.DestroyedAt, live.DestroyedAt)
	}
	return !ended.Before(d.CloudAcquireReceipt.PersistedAt)
}

// A rental can expire before Bridge finishes. Require the same enrollment
// if one was recorded, without claiming that a pending machine became ready.
func (d durableDeployRequest) retirementEnrollment(live *instancev1.Instance) bool {
	if d.CloudTargetID != "" {
		return d.enrolledReservation()
	}
	if len(d.CloudEnrollmentReceipt) == 0 {
		return true
	}
	join := new(instancev1.EnrollmentReceipt)
	return protojson.Unmarshal(d.CloudEnrollmentReceipt, join) == nil &&
		join.GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_READY &&
		join.GetIdempotencyKey() == d.CloudEnrollmentIdempotencyKey &&
		join.GetAcquisitionIdempotencyKey() == d.CloudAcquireIdempotencyKey &&
		join.GetInstanceId() == d.CloudComputeManagerInstanceID &&
		(join.GetBridgeMachineId() == "" || join.GetBridgeMachineId() == live.GetBridgeMachineId())
}
