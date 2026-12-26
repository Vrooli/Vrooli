package releases

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

// ReconcileCloudRecoveryOperation observes and settles only an owner recovery
// that a human already started in Scenario-to-Cloud. It never calls Start.
func (h *Handler) ReconcileCloudRecoveryOperation(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	operationID := strings.TrimSpace(mux.Vars(r)["operation_id"])
	cloudSteps := h.recoverySteps(w, r, operationID)
	if cloudSteps == nil {
		return
	}
	fenced, ok := h.repo.(FencedOperationRepository)
	if !ok {
		shared.JSONError(w, "fenced release-operation ownership is unavailable", http.StatusServiceUnavailable)
		return
	}
	leaseCtx := context.WithoutCancel(r.Context())
	lease, acquired, err := fenced.AcquireOperationLease(leaseCtx, operationID, newOperationWorkerID(), 30*time.Second)
	if err != nil || !acquired {
		shared.JSONError(w, "release operation is currently owned by another worker", http.StatusConflict)
		return
	}
	leaseCtx = WithOperationLease(leaseCtx, operationID, lease.Owner, lease.Fence)
	defer func() { _ = fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease) }()

	x := recoveryReadback{Handler: h, w: w, r: r, operationID: operationID, fenced: fenced, lease: lease, cloudSteps: cloudSteps}
	x.reload(leaseCtx)
}

func (h *Handler) recoverySteps(w http.ResponseWriter, r *http.Request, operationID string) CloudStepRepository {
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil || operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "canonical release operation was not found", http.StatusNotFound)
		return nil
	}
	if operation.Status != OperationFailed && operation.Status != OperationAmbiguous {
		shared.JSONError(w, "cloud recovery readback requires a failed or ambiguous release operation", http.StatusConflict)
		return nil
	}
	cloudSteps, ok := h.repo.(CloudStepRepository)
	if !ok {
		shared.JSONError(w, "durable cloud-step storage is unavailable", http.StatusServiceUnavailable)
		return nil
	}
	step, err := cloudSteps.GetCloudStep(r.Context(), operationID)
	if err != nil || step == nil || step.State != "recovery_decision_required" {
		shared.JSONError(w, "release has no persisted failed-verification recovery decision", http.StatusConflict)
		return nil
	}
	return cloudSteps
}

// All readback and settlement calls share one operation fence. The owner
// identity is loaded only after the fence has been acquired.
type recoveryReadback struct {
	*Handler
	w           http.ResponseWriter
	r           *http.Request
	operationID string
	fenced      FencedOperationRepository
	lease       *OperationLease
	cloudSteps  CloudStepRepository
	step        *CloudStep
}

func (x *recoveryReadback) respond() { x.writeRecoveryStanding(x.w, x.r, x.operationID) }
func (x *recoveryReadback) persist(ctx context.Context, state, reason, status string) bool {
	return x.persistCloudRecoveryStanding(x.w, ctx, x.fenced, x.lease, x.cloudSteps, x.step, state, reason, status)
}

func (x *recoveryReadback) reload(ctx context.Context) {
	// Reload all durable inputs after taking the fence. No browser field is
	// accepted for the owner key, deployment, release or preview identity.
	operation, err := x.repo.GetOperation(ctx, x.operationID)
	if err != nil || operation == nil {
		shared.JSONError(x.w, "release operation disappeared during reconciliation", http.StatusServiceUnavailable)
		return
	}
	x.step, err = x.cloudSteps.GetCloudStep(ctx, x.operationID)
	if err != nil || x.step == nil {
		shared.JSONError(x.w, "durable cloud-step readback is unavailable", http.StatusServiceUnavailable)
		return
	}
	if x.step.State != "recovery_decision_required" || x.step.RecoveryIdempotencyKey != CloudRecoveryIdempotencyKey(x.operationID) {
		shared.JSONError(x.w, "durable recovery identity is missing or mismatched", http.StatusConflict)
		return
	}
	reader, ok := x.orch.(CloudRecoveryOperationReader)
	if !ok {
		if !x.persist(ctx, "readback_unavailable", "Scenario-to-Cloud recovery readback is not configured", OperationAmbiguous) {
			return
		}
		shared.JSONError(x.w, "Scenario-to-Cloud recovery readback is not configured", http.StatusServiceUnavailable)
		return
	}
	x.resolve(ctx, operation, reader)
}

func (x *recoveryReadback) resolve(ctx context.Context, operation *Operation, reader CloudRecoveryOperationReader) {
	release, err := x.repo.Get(ctx, operation.ReleaseID)
	if err != nil || release == nil || (release.Status != StatusFailed && release.Status != StatusAmbiguous) {
		shared.JSONError(x.w, "release status no longer permits recovery reconciliation", http.StatusConflict)
		return
	}
	if operation.ProfileID == "" || operation.ProfileID != release.ProfileID {
		if !x.persist(ctx, "identity_mismatch", "release operation profile does not match the persisted release profile", OperationAmbiguous) {
			return
		}
		x.respond()
		return
	}
	identity, err := x.cloudRecoveryIdentity(ctx, operation, x.step, release)
	if err != nil {
		if !x.persist(ctx, "identity_unavailable", err.Error(), OperationAmbiguous) {
			return
		}
		shared.JSONError(x.w, err.Error(), http.StatusConflict)
		return
	}

	x.observe(ctx, reader, release, identity)
}

func (x *recoveryReadback) observe(ctx context.Context, reader CloudRecoveryOperationReader, release *Release, identity cloudRecoveryIdentity) {
	var err error
	var owner *CloudRecoveryOperation
	if x.step.RecoveryOwnerOperationID != "" {
		owner, err = reader.GetCloudRecoveryOperation(ctx, x.step.DeploymentID, x.step.RecoveryOwnerOperationID)
	} else {
		owner, err = reader.FindCloudRecoveryOperation(ctx, x.step.DeploymentID, x.step.RecoveryIdempotencyKey)
	}
	if err != nil {
		if !x.persist(ctx, "readback_unavailable", "S2C recovery readback failed: "+err.Error(), OperationAmbiguous) {
			return
		}
		shared.JSONError(x.w, "Scenario-to-Cloud recovery readback failed", http.StatusServiceUnavailable)
		return
	}
	if owner == nil {
		x.missingOwner(ctx)
		return
	}
	if reason := x.ownerMismatch(owner, identity); reason != "" {
		if !x.persist(ctx, "identity_mismatch", reason, OperationAmbiguous) {
			return
		}
		x.respond()
		return
	}
	x.apply(ctx, owner, release, identity)
}

func (x *recoveryReadback) missingOwner(ctx context.Context) {
	if x.step.RecoveryOwnerOperationID != "" {
		x.step.RecoveryState = "owner_operation_missing"
		x.step.RecoveryReason = "the previously attached exact S2C recovery operation is no longer readable"
		if err := x.cloudSteps.RecordCloudStep(ctx, *x.step); err != nil {
			shared.JSONError(x.w, "could not persist missing owner operation", http.StatusServiceUnavailable)
			return
		}
		if err := x.fenced.UpdateOperationFenced(ctx, x.lease, OperationAmbiguous, "recovery_owner_missing", x.step.RecoveryReason); err != nil {
			shared.JSONError(x.w, "could not persist missing owner operation standing", http.StatusServiceUnavailable)
			return
		}
		x.respond()
		return
	}
	x.step.RecoveryState = "awaiting_human_recovery"
	x.step.RecoveryReason = "no human-started recovery operation exists under the DM-owned stable key"
	if err := x.cloudSteps.RecordCloudStep(ctx, *x.step); err != nil {
		shared.JSONError(x.w, "could not persist recovery lookup result", http.StatusServiceUnavailable)
		return
	}
	x.respond()
}

func (x *recoveryReadback) ownerMismatch(owner *CloudRecoveryOperation, identity cloudRecoveryIdentity) string {
	if reason := validateCloudRecoveryOperation(*owner, identity, x.step); reason != "" {
		return reason
	}
	if x.step.RecoveryOwnerOperationID != "" && x.step.RecoveryOwnerOperationID != owner.OperationID {
		return "S2C returned a different owner operation ID than the persisted exact ID"
	}
	if x.step.RecoveryPreviewRef != "" && x.step.RecoveryPreviewRef != owner.PreviewRef {
		return "S2C recovery preview identity changed after it was attached"
	}
	return ""
}

func (x *recoveryReadback) apply(ctx context.Context, owner *CloudRecoveryOperation, release *Release, identity cloudRecoveryIdentity) {
	x.step.RecoveryOwnerOperationID = owner.OperationID
	x.step.RecoveryPreviewRef = owner.PreviewRef
	x.step.RecoveryReleaseDigest = owner.ReleaseDigest
	x.step.RecoveryReason = owner.Error
	switch owner.Status {
	case "pending", "running":
		x.step.RecoveryState = "owner_pending"
		x.step.RecoveryReason = "human-started S2C rollback is still pending"
		if err := x.cloudSteps.RecordCloudStep(ctx, *x.step); err != nil {
			shared.JSONError(x.w, "could not persist pending recovery identity", http.StatusServiceUnavailable)
			return
		}
		if err := x.fenced.UpdateOperationFenced(ctx, x.lease, OperationAmbiguous, "recovery_pending", x.step.RecoveryReason); err != nil {
			shared.JSONError(x.w, "could not persist pending recovery standing", http.StatusServiceUnavailable)
			return
		}
	case "failed":
		x.step.RecoveryState = "owner_failed"
		if x.step.RecoveryReason == "" {
			x.step.RecoveryReason = "Scenario-to-Cloud reports the human-started rollback failed"
		}
		if err := x.cloudSteps.RecordCloudStep(ctx, *x.step); err != nil {
			shared.JSONError(x.w, "could not persist failed recovery standing", http.StatusServiceUnavailable)
			return
		}
		if err := x.fenced.UpdateOperationFenced(ctx, x.lease, OperationFailed, "recovery_failed", x.step.RecoveryReason); err != nil {
			shared.JSONError(x.w, "could not persist failed recovery operation", http.StatusServiceUnavailable)
			return
		}
	case "succeeded":
		x.settle(ctx, owner, release, identity)
		return
	default:
		if !x.persist(ctx, "owner_state_unknown", fmt.Sprintf("S2C recovery operation returned unsupported state %q", owner.Status), OperationAmbiguous) {
			return
		}
	}
	x.respond()
}

func (x *recoveryReadback) settle(ctx context.Context, owner *CloudRecoveryOperation, release *Release, identity cloudRecoveryIdentity) {
	ownerReceipt, receipt, err := validateCloudRecoveryReceipt(*owner, identity, x.step, release)
	if err != nil {
		if !x.persist(ctx, "receipt_invalid", err.Error(), OperationAmbiguous) {
			return
		}
		x.respond()
		return
	}
	store, ok := x.repo.(RecoveryReceiptRepository)
	if !ok {
		shared.JSONError(x.w, "durable release recovery receipt store is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := store.RecordRecoveryReceipt(ctx, receipt); err != nil {
		if !x.persist(ctx, "settlement_pending", "owner receipt is valid but DM recovery receipt settlement failed: "+err.Error(), OperationAmbiguous) {
			return
		}
		shared.JSONError(x.w, "could not settle owner recovery receipt", http.StatusServiceUnavailable)
		return
	}
	x.step.RecoveryReceipt = append(json.RawMessage(nil), ownerReceipt...)
	x.step.RecoveryReleaseDigest = receipt.ReleaseDigest
	if err := x.cloudSteps.RecordCloudStep(ctx, *x.step); err != nil {
		shared.JSONError(x.w, "recovery receipt was recorded but the cloud-step settlement is pending reconciliation", http.StatusServiceUnavailable)
		return
	}
	x.verify(ctx, owner, release, identity, receipt)
}

func (x *recoveryReadback) verify(ctx context.Context, owner *CloudRecoveryOperation, release *Release, identity cloudRecoveryIdentity, receipt RecoveryReceipt) {
	intent, candidate, bindErr := x.resolveRecoveredCandidate(ctx, release, identity, receipt.ReleaseDigest)
	if bindErr != nil {
		x.step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
		x.step.RecoveryReason = bindErr.Error()
		if err := x.persistRecoveryVerificationStanding(ctx, x.fenced, x.lease, x.cloudSteps, x.step, OperationAmbiguous, "recovery_candidate_unresolved"); err != nil {
			shared.JSONError(x.w, "owner recovery receipt was recorded but candidate resolution standing could not be persisted", http.StatusServiceUnavailable)
			return
		}
		x.respond()
		return
	}
	verifier, ok := x.orch.(CloudRecoveryTargetVerifier)
	if !ok {
		x.step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
		x.step.RecoveryReason = "Deployment Manager has no recovered-target Test Genie verifier configured"
		if err := x.persistRecoveryVerificationStanding(ctx, x.fenced, x.lease, x.cloudSteps, x.step, OperationAmbiguous, "recovery_verifier_unavailable"); err != nil {
			shared.JSONError(x.w, "owner recovery receipt was recorded but verifier standing could not be persisted", http.StatusServiceUnavailable)
			return
		}
		x.respond()
		return
	}
	verified, verifyErr := verifier.VerifyRecoveredCloudTarget(ctx, CloudRecoveryTargetVerificationRequest{
		OperationID: x.operationID, RecoveryOwnerOperationID: owner.OperationID, ReleaseID: release.ID, ProfileID: release.ProfileID,
		DeploymentID: identity.DeploymentID, TargetKey: identity.TargetKey, DestinationDomain: identity.DestinationDomain,
		ReleaseDigest: receipt.ReleaseDigest, BundleSHA256: receipt.BundleSHA256, CandidateIntent: intent, Candidate: candidate,
	})
	if verified != nil {
		x.step.RecoveryTargetVerificationReceipt = append(json.RawMessage(nil), verified.RecoveryTargetVerificationReceipt...)
		x.step.RecoveryTargetVerificationKey = verified.RecoveryTargetVerificationKey
		x.step.RecoveryTargetVerificationRequestDigest = verified.RecoveryTargetVerificationRequestDigest
		x.step.RecoveryTargetVerificationState = verified.RecoveryTargetVerificationState
		x.step.RecoveryTargetVerificationAttemptedAt = verified.RecoveryTargetVerificationAttemptedAt
	}
	x.complete(ctx, receipt, verifyErr)
}

func (x *recoveryReadback) complete(ctx context.Context, receipt RecoveryReceipt, verifyErr error) {
	operationStatus, stage := OperationAmbiguous, "recovery_target_verification_incomplete"
	switch x.step.RecoveryTargetVerificationState {
	case "passed":
		x.step.RecoveryState = verifiedRecoveryState(receipt.Outcome)
		x.step.RecoveryReason = "S2C recovery and fresh Test Genie target journeys verify the exact recovered release and finalized candidate"
		operationStatus, stage = OperationComplete, "recovery_verified"
	case "failed":
		x.step.RecoveryState = failedRecoveryVerificationState(receipt.Outcome)
		x.step.RecoveryReason = "the recovered release failed fresh Test Genie target journeys: " + errorText(verifyErr)
	case "pending", "ambiguous":
		x.step.RecoveryState = pendingRecoveryVerificationState(receipt.Outcome)
		x.step.RecoveryReason = "fresh Test Genie target journeys for the recovered release remain pending: " + errorText(verifyErr)
	default:
		x.step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
		x.step.RecoveryReason = "fresh Test Genie target journeys could not be established for the recovered release: " + errorText(verifyErr)
	}
	if err := x.persistRecoveryVerificationStanding(ctx, x.fenced, x.lease, x.cloudSteps, x.step, operationStatus, stage); err != nil {
		shared.JSONError(x.w, "owner recovery receipt was recorded but recovered journey verification standing could not be persisted", http.StatusServiceUnavailable)
		return
	}
	x.respond()
}

func unverifiedRecoveryState(outcome string) string {
	if outcome == "rolled_back" {
		return "rolled_back_unverified"
	}
	return "forward_repaired_unverified"
}

func verifiedRecoveryState(outcome string) string {
	if outcome == "rolled_back" {
		return "rolled_back_verified"
	}
	return "forward_repaired_verified"
}

func failedRecoveryVerificationState(outcome string) string {
	if outcome == "rolled_back" {
		return "rolled_back_journey_failed"
	}
	return "forward_repaired_journey_failed"
}

func pendingRecoveryVerificationState(outcome string) string {
	if outcome == "rolled_back" {
		return "rolled_back_verification_pending"
	}
	return "forward_repair_verification_pending"
}

func errorText(err error) string {
	if err == nil {
		return "no terminal evidence receipt was returned"
	}
	return err.Error()
}

func (h *Handler) persistRecoveryVerificationStanding(ctx context.Context, fenced FencedOperationRepository, lease *OperationLease, cloudSteps CloudStepRepository, step *CloudStep, status, stage string) error {
	if err := cloudSteps.RecordCloudStep(ctx, *step); err != nil {
		return fmt.Errorf("persist recovery target verification: %w", err)
	}
	if err := fenced.UpdateOperationFenced(ctx, lease, status, stage, step.RecoveryReason); err != nil {
		return fmt.Errorf("persist recovery operation standing: %w", err)
	}
	return nil
}

func (h *Handler) persistCloudRecoveryStanding(w http.ResponseWriter, ctx context.Context, fenced FencedOperationRepository, lease *OperationLease, cloudSteps CloudStepRepository, step *CloudStep, state, reason, operationStatus string) bool {
	step.RecoveryState, step.RecoveryReason = state, reason
	if err := cloudSteps.RecordCloudStep(ctx, *step); err != nil {
		shared.JSONError(w, "could not persist cloud recovery readback state", http.StatusServiceUnavailable)
		return false
	}
	if err := fenced.UpdateOperationFenced(ctx, lease, operationStatus, "recovery_"+state, reason); err != nil {
		shared.JSONError(w, "could not persist release operation recovery state", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func (h *Handler) writeRecoveryStanding(w http.ResponseWriter, r *http.Request, operationID string) {
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "recovery standing was persisted but could not be read", http.StatusServiceUnavailable)
		return
	}
	if cloudSteps, ok := h.repo.(CloudStepRepository); ok {
		operation.CloudStep, _ = cloudSteps.GetCloudStep(r.Context(), operationID)
	}
	shared.JSONOK(w, operation)
}
