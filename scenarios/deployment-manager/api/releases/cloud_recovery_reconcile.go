package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"
	"github.com/gorilla/mux"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func buildCloudRecoveryHandoff(operation *Operation, step *CloudStep) *CloudRecoveryHandoff {
	if operation == nil || step == nil || step.State != "recovery_decision_required" || step.OperationID != operation.ID || operation.ID != operationIDForRelease(operation.ReleaseID) || operation.Status != OperationFailed && operation.Status != OperationAmbiguous {
		return nil
	}
	handoff := &CloudRecoveryHandoff{
		OperationID: operation.ID, ReleaseID: operation.ReleaseID, DeploymentID: step.DeploymentID,
		RecoveryKey: step.RecoveryIdempotencyKey, State: "awaiting_human_decision", VerificationState: step.VerificationState,
		EvidenceFreshness: "unknown", Available: false,
		NextAction:    "Review this exact operation in Scenario-to-Cloud and provide its separate human start authorization.",
		BlockedReason: "Deployment Manager cannot start recovery. Scenario-to-Cloud keeps recovery start human-only; no human start grant is recorded.",
	}
	if handoff.RecoveryKey != CloudRecoveryIdempotencyKey(operation.ID) {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "The durable operation-bound recovery key is unavailable."
		return handoff
	}
	failedHealth := false
	var health struct {
		Healthy      bool      `json:"healthy"`
		DeploymentID string    `json:"deployment_id"`
		ReasonCode   string    `json:"reason_code"`
		Details      string    `json:"details"`
		ObservedAt   time.Time `json:"observed_at"`
	}
	if len(step.VerificationReceipt) > 0 && json.Valid(step.VerificationReceipt) && json.Unmarshal(step.VerificationReceipt, &health) == nil {
		failedHealth = !health.Healthy && health.DeploymentID == step.DeploymentID
	}
	var deployment struct {
		Receipt struct {
			DeploymentID      string `json:"deployment_id"`
			BundleSHA256      string `json:"bundle_sha256"`
			ReleaseDigest     string `json:"release_digest"`
			TargetKey         string `json:"target_key"`
			ScenarioID        string `json:"scenario_id"`
			DestinationDomain string `json:"destination_domain"`
		} `json:"receipt"`
		Publication struct {
			ReleaseDigest            string `json:"release_digest"`
			ActivatedReleaseDigest   string `json:"activated_release_digest"`
			PredecessorReleaseDigest string `json:"predecessor_release_digest"`
			State                    string `json:"state"`
		} `json:"publication"`
	}
	if json.Unmarshal(step.Receipt, &deployment) != nil || deployment.Receipt.DeploymentID != step.DeploymentID || deployment.Publication.State != "published" {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "The persisted deployment receipt does not prove current and last-good release identities for this target."
		return handoff
	}
	handoff.CurrentReleaseDigest = deployment.Publication.ActivatedReleaseDigest
	if handoff.CurrentReleaseDigest == "" {
		handoff.CurrentReleaseDigest = deployment.Publication.ReleaseDigest
	}
	handoff.LastGoodReleaseDigest = deployment.Publication.PredecessorReleaseDigest
	if handoff.CurrentReleaseDigest == "" || handoff.LastGoodReleaseDigest == "" {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "Current or last-good release identity is missing from the durable deployment receipt."
		return handoff
	}
	if failedHealth {
		handoff.FailureKind = "cloud_health"
		digest := sha256.Sum256(step.VerificationReceipt)
		handoff.EvidenceSHA256 = "sha256:" + hex.EncodeToString(digest[:])
		handoff.VerificationReason = strings.TrimSpace(strings.Join([]string{health.ReasonCode, health.Details}, ": "))
		handoff.EvidenceObservedAt = health.ObservedAt.UTC()
		if health.ObservedAt.IsZero() && step.VerificationAttemptedAt != nil {
			handoff.EvidenceObservedAt = step.VerificationAttemptedAt.UTC()
		}
	} else if step.VerificationState == "passed" && step.TargetVerificationState == "failed" {
		failure, err := targetJourneyFailure(step, deployment.Receipt.DeploymentID, handoff.CurrentReleaseDigest, deployment.Receipt.BundleSHA256, deployment.Receipt.TargetKey)
		if err != nil {
			handoff.State = "handoff_incomplete"
			handoff.BlockedReason = "The stored target journey failure does not bind to this deployment and release: " + err.Error()
			return handoff
		}
		handoff.FailureKind = "target_journey"
		handoff.CandidateID = failure.CandidateID
		handoff.EvidenceRunID = failure.RunID
		handoff.EvidenceSHA256 = failure.EvidenceSHA256
		handoff.VerificationReason = failure.Reason
		handoff.EvidenceObservedAt = failure.ObservedAt
	} else {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "No failed health observation or exact failed target journey is available for this deployment."
		return handoff
	}
	if handoff.EvidenceObservedAt.IsZero() && step.VerificationAttemptedAt != nil {
		handoff.EvidenceObservedAt = step.VerificationAttemptedAt.UTC()
	}
	if !handoff.EvidenceObservedAt.IsZero() {
		age := time.Since(handoff.EvidenceObservedAt)
		if age >= 0 && age <= 120*time.Second || age < 0 && age >= -time.Minute {
			handoff.EvidenceFreshness = "fresh"
		} else {
			handoff.EvidenceFreshness = "stale"
		}
	}
	return handoff
}

type targetJourneyFailureEvidence struct {
	CandidateID    string
	RunID          string
	Reason         string
	EvidenceSHA256 string
	ObservedAt     time.Time
}

func targetJourneyFailure(step *CloudStep, deploymentID, releaseDigest, bundleSHA256, targetKey string) (targetJourneyFailureEvidence, error) {
	if step == nil || step.TargetVerificationState != "failed" || step.TargetVerificationKey != CloudTargetVerificationIdempotencyKey(step.OperationID) || step.TargetVerificationRequestDigest == "" || len(step.TargetVerificationReceipt) == 0 {
		return targetJourneyFailureEvidence{}, errors.New("durable failed target verification is incomplete")
	}
	var record struct {
		Binding              *validationv1.CloudTargetVerification      `json:"binding"`
		ReleaseQualification *validationv1.ReleaseQualificationIdentity `json:"release_qualification"`
		S2DCandidateArtifact *validationv1.S2DCandidateArtifactBinding  `json:"s2d_candidate_artifact"`
		Receipt              json.RawMessage                            `json:"receipt"`
	}
	if err := json.Unmarshal(step.TargetVerificationReceipt, &record); err != nil || record.Binding == nil || record.ReleaseQualification == nil || record.S2DCandidateArtifact == nil || len(record.Receipt) == 0 {
		return targetJourneyFailureEvidence{}, errors.New("target-verification binding or terminal receipt is missing")
	}
	if record.Binding.GetDeploymentId() != deploymentID || !sameSHA256(record.Binding.GetExpectedS2CReleaseDigest(), releaseDigest) || !sameSHA256(record.Binding.GetExpectedDeployedBundleSha256(), bundleSHA256) || targetKey != "" && record.Binding.GetTargetKey() != targetKey {
		return targetJourneyFailureEvidence{}, errors.New("target-verification binding differs from the exact deployment")
	}
	var receipt validationv1.ValidationReceipt
	if err := protojson.Unmarshal(record.Receipt, &receipt); err != nil || receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_FAILED || receipt.GetReceiptId() == "" || receipt.GetProducedEvidenceSet() == nil || receipt.GetProducedEvidenceSet().GetProducerReceiptId() != receipt.GetReceiptId() || receipt.GetProducedEvidenceSet().GetRunId() == "" {
		return targetJourneyFailureEvidence{}, errors.New("Test Genie did not retain an exact failed target-journey receipt")
	}
	if !proto.Equal(receipt.GetCloudTargetVerification(), record.Binding) || !proto.Equal(receipt.GetReleaseQualification(), record.ReleaseQualification) || !proto.Equal(receipt.GetS2DCandidateArtifact(), record.S2DCandidateArtifact) || receipt.GetReleaseQualification().GetCandidateId() == "" || receipt.GetAdmittedIdentity() == nil || receipt.GetObservedIdentity() == nil || receipt.GetAdmittedIdentity().GetCommit() == "" || receipt.GetObservedIdentity().GetCommit() != receipt.GetAdmittedIdentity().GetCommit() {
		return targetJourneyFailureEvidence{}, errors.New("failed target-journey receipt does not echo its exact candidate and deployment binding")
	}
	digest := sha256.Sum256(step.TargetVerificationReceipt)
	reason := receipt.GetReasonCode().String()
	if receipt.GetDetail() != "" {
		reason = strings.TrimSpace(reason + ": " + receipt.GetDetail())
	}
	observedAt := time.Time{}
	if receipt.GetTerminalAt() != nil {
		observedAt = receipt.GetTerminalAt().AsTime().UTC()
	}
	return targetJourneyFailureEvidence{CandidateID: receipt.GetReleaseQualification().GetCandidateId(), RunID: receipt.GetProducedEvidenceSet().GetRunId(), Reason: reason, EvidenceSHA256: "sha256:" + hex.EncodeToString(digest[:]), ObservedAt: observedAt}, nil
}

// ReconcileCloudRecoveryOperation observes and settles only an owner recovery
// that a human already started in Scenario-to-Cloud. It never calls Start.
func (h *Handler) ReconcileCloudRecoveryOperation(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	operationID := strings.TrimSpace(mux.Vars(r)["operation_id"])
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil || operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "canonical release operation was not found", http.StatusNotFound)
		return
	}
	if operation.Status != OperationFailed && operation.Status != OperationAmbiguous {
		shared.JSONError(w, "cloud recovery readback requires a failed or ambiguous release operation", http.StatusConflict)
		return
	}
	cloudSteps, ok := h.repo.(CloudStepRepository)
	if !ok {
		shared.JSONError(w, "durable cloud-step storage is unavailable", http.StatusServiceUnavailable)
		return
	}
	step, err := cloudSteps.GetCloudStep(r.Context(), operationID)
	if err != nil || step == nil || step.State != "recovery_decision_required" {
		shared.JSONError(w, "release has no persisted failed-verification recovery decision", http.StatusConflict)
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

	// Reload all durable inputs after taking the fence. No browser field is
	// accepted for the owner key, deployment, release or preview identity.
	operation, err = h.repo.GetOperation(leaseCtx, operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "release operation disappeared during reconciliation", http.StatusServiceUnavailable)
		return
	}
	step, err = cloudSteps.GetCloudStep(leaseCtx, operationID)
	if err != nil || step == nil {
		shared.JSONError(w, "durable cloud-step readback is unavailable", http.StatusServiceUnavailable)
		return
	}
	if step.State != "recovery_decision_required" || step.RecoveryIdempotencyKey != CloudRecoveryIdempotencyKey(operationID) {
		shared.JSONError(w, "durable recovery identity is missing or mismatched", http.StatusConflict)
		return
	}
	reader, ok := h.orch.(CloudRecoveryOperationReader)
	if !ok {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "readback_unavailable", "Scenario-to-Cloud recovery readback is not configured", OperationAmbiguous) {
			return
		}
		shared.JSONError(w, "Scenario-to-Cloud recovery readback is not configured", http.StatusServiceUnavailable)
		return
	}
	release, err := h.repo.Get(leaseCtx, operation.ReleaseID)
	if err != nil || release == nil || (release.Status != StatusFailed && release.Status != StatusAmbiguous) {
		shared.JSONError(w, "release status no longer permits recovery reconciliation", http.StatusConflict)
		return
	}
	if operation.ProfileID == "" || release.ProfileID == "" || operation.ProfileID != release.ProfileID {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "identity_mismatch", "release operation profile does not match the persisted release profile", OperationAmbiguous) {
			return
		}
		h.writeRecoveryStanding(w, r, operationID)
		return
	}
	identity, err := h.cloudRecoveryIdentity(leaseCtx, operation, step, release)
	if err != nil {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "identity_unavailable", err.Error(), OperationAmbiguous) {
			return
		}
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return
	}

	var owner *CloudRecoveryOperation
	if step.RecoveryOwnerOperationID != "" {
		owner, err = reader.GetCloudRecoveryOperation(leaseCtx, step.DeploymentID, step.RecoveryOwnerOperationID)
	} else {
		owner, err = reader.FindCloudRecoveryOperation(leaseCtx, step.DeploymentID, step.RecoveryIdempotencyKey)
	}
	if err != nil {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "readback_unavailable", "S2C recovery readback failed: "+err.Error(), OperationAmbiguous) {
			return
		}
		shared.JSONError(w, "Scenario-to-Cloud recovery readback failed", http.StatusServiceUnavailable)
		return
	}
	if owner == nil {
		if step.RecoveryOwnerOperationID != "" {
			step.RecoveryState = "owner_operation_missing"
			step.RecoveryReason = "the previously attached exact S2C recovery operation is no longer readable"
			if err := cloudSteps.RecordCloudStep(leaseCtx, *step); err != nil {
				shared.JSONError(w, "could not persist missing owner operation", http.StatusServiceUnavailable)
				return
			}
			if err := fenced.UpdateOperationFenced(leaseCtx, lease, OperationAmbiguous, "recovery_owner_missing", step.RecoveryReason); err != nil {
				shared.JSONError(w, "could not persist missing owner operation standing", http.StatusServiceUnavailable)
				return
			}
			h.writeRecoveryStanding(w, r, operationID)
			return
		}
		step.RecoveryState = "awaiting_human_recovery"
		step.RecoveryReason = "no human-started recovery operation exists under the DM-owned stable key"
		if err := cloudSteps.RecordCloudStep(leaseCtx, *step); err != nil {
			shared.JSONError(w, "could not persist recovery lookup result", http.StatusServiceUnavailable)
			return
		}
		h.writeRecoveryStanding(w, r, operationID)
		return
	}
	if reason := validateCloudRecoveryOperation(*owner, identity, step); reason != "" {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "identity_mismatch", reason, OperationAmbiguous) {
			return
		}
		h.writeRecoveryStanding(w, r, operationID)
		return
	}
	if step.RecoveryOwnerOperationID != "" && step.RecoveryOwnerOperationID != owner.OperationID {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "identity_mismatch", "S2C returned a different owner operation ID than the persisted exact ID", OperationAmbiguous) {
			return
		}
		h.writeRecoveryStanding(w, r, operationID)
		return
	}
	if step.RecoveryPreviewRef != "" && step.RecoveryPreviewRef != owner.PreviewRef {
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "identity_mismatch", "S2C recovery preview identity changed after it was attached", OperationAmbiguous) {
			return
		}
		h.writeRecoveryStanding(w, r, operationID)
		return
	}
	step.RecoveryOwnerOperationID = owner.OperationID
	step.RecoveryPreviewRef = owner.PreviewRef
	step.RecoveryReleaseDigest = owner.ReleaseDigest
	step.RecoveryReason = owner.Error
	switch owner.Status {
	case "pending", "running":
		step.RecoveryState = "owner_pending"
		step.RecoveryReason = "human-started S2C rollback is still pending"
		if err := cloudSteps.RecordCloudStep(leaseCtx, *step); err != nil {
			shared.JSONError(w, "could not persist pending recovery identity", http.StatusServiceUnavailable)
			return
		}
		if err := fenced.UpdateOperationFenced(leaseCtx, lease, OperationAmbiguous, "recovery_pending", step.RecoveryReason); err != nil {
			shared.JSONError(w, "could not persist pending recovery standing", http.StatusServiceUnavailable)
			return
		}
	case "failed":
		step.RecoveryState = "owner_failed"
		if step.RecoveryReason == "" {
			step.RecoveryReason = "Scenario-to-Cloud reports the human-started rollback failed"
		}
		if err := cloudSteps.RecordCloudStep(leaseCtx, *step); err != nil {
			shared.JSONError(w, "could not persist failed recovery standing", http.StatusServiceUnavailable)
			return
		}
		if err := fenced.UpdateOperationFenced(leaseCtx, lease, OperationFailed, "recovery_failed", step.RecoveryReason); err != nil {
			shared.JSONError(w, "could not persist failed recovery operation", http.StatusServiceUnavailable)
			return
		}
	case "succeeded":
		ownerReceipt, receipt, err := validateCloudRecoveryReceipt(*owner, identity, step, release)
		if err != nil {
			if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "receipt_invalid", err.Error(), OperationAmbiguous) {
				return
			}
			h.writeRecoveryStanding(w, r, operationID)
			return
		}
		store, ok := h.repo.(RecoveryReceiptRepository)
		if !ok {
			shared.JSONError(w, "durable release recovery receipt store is unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := store.RecordRecoveryReceipt(leaseCtx, receipt); err != nil {
			if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "settlement_pending", "owner receipt is valid but DM recovery receipt settlement failed: "+err.Error(), OperationAmbiguous) {
				return
			}
			shared.JSONError(w, "could not settle owner recovery receipt", http.StatusServiceUnavailable)
			return
		}
		step.RecoveryReceipt = append(json.RawMessage(nil), ownerReceipt...)
		step.RecoveryReleaseDigest = receipt.ReleaseDigest
		if err := cloudSteps.RecordCloudStep(leaseCtx, *step); err != nil {
			shared.JSONError(w, "recovery receipt was recorded but the cloud-step settlement is pending reconciliation", http.StatusServiceUnavailable)
			return
		}
		intent, candidate, bindErr := h.resolveRecoveredCandidate(leaseCtx, release, identity, receipt.ReleaseDigest)
		if bindErr != nil {
			step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
			step.RecoveryReason = bindErr.Error()
			if err := h.persistRecoveryVerificationStanding(leaseCtx, fenced, lease, cloudSteps, step, OperationAmbiguous, "recovery_candidate_unresolved"); err != nil {
				shared.JSONError(w, "owner recovery receipt was recorded but candidate resolution standing could not be persisted", http.StatusServiceUnavailable)
				return
			}
			h.writeRecoveryStanding(w, r, operationID)
			return
		}
		verifier, ok := h.orch.(CloudRecoveryTargetVerifier)
		if !ok {
			step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
			step.RecoveryReason = "Deployment Manager has no recovered-target Test Genie verifier configured"
			if err := h.persistRecoveryVerificationStanding(leaseCtx, fenced, lease, cloudSteps, step, OperationAmbiguous, "recovery_verifier_unavailable"); err != nil {
				shared.JSONError(w, "owner recovery receipt was recorded but verifier standing could not be persisted", http.StatusServiceUnavailable)
				return
			}
			h.writeRecoveryStanding(w, r, operationID)
			return
		}
		verified, verifyErr := verifier.VerifyRecoveredCloudTarget(leaseCtx, CloudRecoveryTargetVerificationRequest{
			OperationID: operationID, RecoveryOwnerOperationID: owner.OperationID, ReleaseID: release.ID, ProfileID: release.ProfileID,
			DeploymentID: identity.DeploymentID, TargetKey: identity.TargetKey, DestinationDomain: identity.DestinationDomain,
			ReleaseDigest: receipt.ReleaseDigest, BundleSHA256: receipt.BundleSHA256, CandidateIntent: intent, Candidate: candidate,
		})
		if verified != nil {
			step.RecoveryTargetVerificationReceipt = append(json.RawMessage(nil), verified.RecoveryTargetVerificationReceipt...)
			step.RecoveryTargetVerificationKey = verified.RecoveryTargetVerificationKey
			step.RecoveryTargetVerificationRequestDigest = verified.RecoveryTargetVerificationRequestDigest
			step.RecoveryTargetVerificationState = verified.RecoveryTargetVerificationState
			step.RecoveryTargetVerificationAttemptedAt = verified.RecoveryTargetVerificationAttemptedAt
		}
		operationStatus, stage := OperationAmbiguous, "recovery_target_verification_incomplete"
		switch step.RecoveryTargetVerificationState {
		case "passed":
			step.RecoveryState = verifiedRecoveryState(receipt.Outcome)
			step.RecoveryReason = "S2C recovery and fresh Test Genie target journeys verify the exact recovered release and finalized candidate"
			operationStatus, stage = OperationComplete, "recovery_verified"
		case "failed":
			step.RecoveryState = failedRecoveryVerificationState(receipt.Outcome)
			step.RecoveryReason = "the recovered release failed fresh Test Genie target journeys: " + errorText(verifyErr)
		case "pending", "ambiguous":
			step.RecoveryState = pendingRecoveryVerificationState(receipt.Outcome)
			step.RecoveryReason = "fresh Test Genie target journeys for the recovered release remain pending: " + errorText(verifyErr)
		default:
			step.RecoveryState = unverifiedRecoveryState(receipt.Outcome)
			step.RecoveryReason = "fresh Test Genie target journeys could not be established for the recovered release: " + errorText(verifyErr)
		}
		if err := h.persistRecoveryVerificationStanding(leaseCtx, fenced, lease, cloudSteps, step, operationStatus, stage); err != nil {
			shared.JSONError(w, "owner recovery receipt was recorded but recovered journey verification standing could not be persisted", http.StatusServiceUnavailable)
			return
		}
	default:
		if !h.persistCloudRecoveryStanding(w, leaseCtx, fenced, lease, cloudSteps, step, "owner_state_unknown", fmt.Sprintf("S2C recovery operation returned unsupported state %q", owner.Status), OperationAmbiguous) {
			return
		}
	}
	h.writeRecoveryStanding(w, r, operationID)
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

func (h *Handler) resolveRecoveredCandidate(ctx context.Context, release *Release, identity cloudRecoveryIdentity, releaseDigest string) (*CandidateIntentRecord, *CandidateRecord, error) {
	intents, ok := h.identity.(CandidateIntentSourceDigestRepository)
	if !ok {
		return nil, nil, errors.New("DM candidate intent repository is unavailable for recovered release verification")
	}
	if identity.ScenarioID == "" || identity.TargetKey == "" {
		return nil, nil, errors.New("recovered cloud scenario and target identity are incomplete")
	}
	digest := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(releaseDigest), "sha256:"))
	matches, err := intents.CandidateIntentsBySourceReleaseDigest(ctx, digest)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve recovered release candidate: %w", err)
	}
	var eligible []FinalizedCandidateIntent
	for _, match := range matches {
		intent := match.Intent.CandidateIntent
		candidate := match.Candidate
		if match.Intent.ID == "" || candidate == nil || intent.ProfileID != release.ProfileID || intent.Scenario != identity.ScenarioID || intent.SourceReleaseDigest != digest || len(intent.Targets) != 1 || intent.Targets[0].ID != identity.TargetKey || len(candidate.Candidate.Artifacts) != 1 || candidate.Candidate.Artifacts[0].Target != intent.Targets[0] || !strings.HasPrefix(candidate.Candidate.Artifacts[0].ImmutableRef, "s2d-custody:") || candidate.Candidate.SourceRevision != intent.CandidateCommit || candidate.Candidate.ProfileRevision != intent.ProfileRevision || candidate.Candidate.PolicyDigest != intent.PolicyDigest {
			continue
		}
		eligible = append(eligible, match)
	}
	if len(eligible) != 1 {
		if len(eligible) == 0 {
			return nil, nil, errors.New("no finalized CandidateIntent and S2D artifact exactly bind the recovered release digest to this profile, scenario, and target")
		}
		return nil, nil, fmt.Errorf("recovered release digest ambiguously binds %d finalized candidates for this profile, scenario, and target", len(eligible))
	}
	return eligible[0].Intent, eligible[0].Candidate, nil
}

type cloudRecoveryIdentity struct {
	DeploymentID        string
	CurrentBundleSHA256 string
	LastGoodRelease     string
	ReviewRef           string
	TargetKey           string
	ScenarioID          string
	DestinationDomain   string
}

func (h *Handler) cloudRecoveryIdentity(ctx context.Context, operation *Operation, step *CloudStep, release *Release) (cloudRecoveryIdentity, error) {
	if operation == nil || step == nil || release == nil || step.DeploymentID == "" || release.DeploymentID != step.DeploymentID {
		return cloudRecoveryIdentity{}, errors.New("DM release and cloud-step deployment identities do not match")
	}
	var deploymentReceipt struct {
		Receipt struct {
			DeploymentID      string `json:"deployment_id"`
			BundleSHA256      string `json:"bundle_sha256"`
			ReleaseDigest     string `json:"release_digest"`
			TargetKey         string `json:"target_key"`
			ScenarioID        string `json:"scenario_id"`
			DestinationDomain string `json:"destination_domain"`
		} `json:"receipt"`
		Publication struct {
			ReviewRef                string `json:"review_ref"`
			ReleaseDigest            string `json:"release_digest"`
			ActivatedReleaseDigest   string `json:"activated_release_digest"`
			PredecessorReleaseDigest string `json:"predecessor_release_digest"`
			State                    string `json:"state"`
		} `json:"publication"`
	}
	if err := json.Unmarshal(step.Receipt, &deploymentReceipt); err != nil {
		return cloudRecoveryIdentity{}, fmt.Errorf("decode persisted S2C deployment receipt: %w", err)
	}
	currentDigest := deploymentReceipt.Publication.ActivatedReleaseDigest
	if currentDigest == "" {
		currentDigest = deploymentReceipt.Publication.ReleaseDigest
	}
	if currentDigest == "" {
		currentDigest = deploymentReceipt.Receipt.ReleaseDigest
	}
	healthFailure := false
	var health struct {
		Healthy      bool   `json:"healthy"`
		DeploymentID string `json:"deployment_id"`
	}
	if len(step.VerificationReceipt) > 0 && json.Valid(step.VerificationReceipt) && json.Unmarshal(step.VerificationReceipt, &health) == nil {
		healthFailure = !health.Healthy && health.DeploymentID == step.DeploymentID
	}
	journeyFailure := false
	if !healthFailure && step.VerificationState == "passed" && step.TargetVerificationState == "failed" {
		_, verifyErr := targetJourneyFailure(step, step.DeploymentID, currentDigest, deploymentReceipt.Receipt.BundleSHA256, deploymentReceipt.Receipt.TargetKey)
		journeyFailure = verifyErr == nil
	}
	if !healthFailure && !journeyFailure {
		return cloudRecoveryIdentity{}, errors.New("no durable failed health observation or exact failed target journey is available to bind recovery")
	}
	publications, ok := h.repo.(PublicationReceiptRepository)
	if !ok {
		return cloudRecoveryIdentity{}, errors.New("DM publication receipt store is unavailable")
	}
	stored, err := publications.ListPublicationReceipts(ctx, release.ID)
	if err != nil {
		return cloudRecoveryIdentity{}, fmt.Errorf("read DM publication receipt: %w", err)
	}
	matched := false
	for _, candidate := range stored {
		if candidate.Producer != "scenario-to-cloud" || candidate.DestinationObject == "" || candidate.ExternalReceipt == "" || candidate.Outcome != ReceiptVerified {
			continue
		}
		if candidate.DestinationRevisionID != release.DestinationRevisionID || candidate.CandidateID != release.CandidateID || candidate.DestinationObject != deploymentReceipt.Receipt.DeploymentID || candidate.ArtifactDigest != currentDigest {
			continue
		}
		if candidate.PredecessorArtifactDigest != deploymentReceipt.Publication.PredecessorReleaseDigest || candidate.ReviewKey != deploymentReceipt.Publication.ReviewRef {
			return cloudRecoveryIdentity{}, errors.New("stored DM publication receipt does not match the S2C predecessor or review binding")
		}
		matched = true
		break
	}
	if !matched {
		return cloudRecoveryIdentity{}, errors.New("no exact trusted DM publication receipt binds the failed release to S2C publication history")
	}
	if deploymentReceipt.Receipt.DeploymentID != step.DeploymentID || deploymentReceipt.Receipt.BundleSHA256 == "" || deploymentReceipt.Publication.State != "published" || deploymentReceipt.Publication.PredecessorReleaseDigest == "" || deploymentReceipt.Publication.ReviewRef == "" {
		return cloudRecoveryIdentity{}, errors.New("persisted S2C publication lacks the exact current, last-good, or review binding")
	}
	return cloudRecoveryIdentity{DeploymentID: step.DeploymentID, CurrentBundleSHA256: deploymentReceipt.Receipt.BundleSHA256, LastGoodRelease: deploymentReceipt.Publication.PredecessorReleaseDigest, ReviewRef: deploymentReceipt.Publication.ReviewRef, TargetKey: deploymentReceipt.Receipt.TargetKey, ScenarioID: deploymentReceipt.Receipt.ScenarioID, DestinationDomain: deploymentReceipt.Receipt.DestinationDomain}, nil
}

func validateCloudRecoveryOperation(owner CloudRecoveryOperation, expected cloudRecoveryIdentity, step *CloudStep) string {
	switch {
	case owner.OperationID == "":
		return "S2C returned no recovery operation ID"
	case owner.DeploymentID != expected.DeploymentID || owner.DeploymentID != step.DeploymentID:
		return "S2C recovery belongs to a different deployment"
	case owner.IdempotencyKey != step.RecoveryIdempotencyKey:
		return "S2C recovery idempotency key does not match the DM-owned key"
	case owner.Action != "rollback" && owner.Action != "forward_repair":
		return "S2C recovery action is not a supported rollback or forward repair"
	case !sameSHA256(owner.ExpectedCurrentBundleSHA256, expected.CurrentBundleSHA256):
		return "S2C recovery current bundle does not match the failed DM release"
	case !sameSHA256(owner.LastGoodReleaseDigest, expected.LastGoodRelease):
		return "S2C recovery last-good release does not match the trusted DM publication predecessor"
	case owner.ReleaseDigest == "":
		return "S2C recovery binding has no resulting release digest"
	case owner.Action == "rollback" && !sameSHA256(owner.ReleaseDigest, expected.LastGoodRelease):
		return "S2C rollback binding release digest does not match the trusted DM publication predecessor"
	case owner.ReviewRef != expected.ReviewRef:
		return "S2C recovery review does not match the published DM release"
	case owner.DataCompatibility != "compatible":
		return "S2C recovery does not carry the required compatible data-state qualification"
	case strings.TrimSpace(owner.PreviewRef) == "":
		return "S2C recovery has no owner-issued preview identity"
	default:
		return ""
	}
}

func sameSHA256(left, right string) bool {
	left = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(left), "sha256:"))
	right = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(right), "sha256:"))
	return left != "" && left == right
}

func validateCloudRecoveryReceipt(owner CloudRecoveryOperation, expected cloudRecoveryIdentity, step *CloudStep, release *Release) (json.RawMessage, RecoveryReceipt, error) {
	var receipt struct {
		SchemaVersion   int    `json:"schema_version"`
		DeploymentID    string `json:"deployment_id"`
		OperationID     string `json:"operation_id"`
		Action          string `json:"action"`
		Outcome         string `json:"outcome"`
		Health          string `json:"health"`
		BundleSHA256    string `json:"bundle_sha256"`
		ExternalReceipt string `json:"external_receipt"`
		ObservedAt      string `json:"observed_at"`
		DryRun          bool   `json:"dry_run"`
		PreviewRef      string `json:"preview_ref"`
		ReviewKey       string `json:"review_key"`
		ReleaseDigest   string `json:"release_digest"`
	}
	if len(owner.ReceiptJSON) == 0 || json.Unmarshal(owner.ReceiptJSON, &receipt) != nil {
		return nil, RecoveryReceipt{}, errors.New("S2C succeeded without a decodable terminal receipt")
	}
	observedAt, err := time.Parse(time.RFC3339Nano, receipt.ObservedAt)
	wantOutcome := map[string]string{"rollback": "rolled_back", "forward_repair": "forward_repaired"}[owner.Action]
	if err != nil || receipt.SchemaVersion != 1 || receipt.DeploymentID != expected.DeploymentID || receipt.OperationID != owner.OperationID || receipt.Action != owner.Action || receipt.Outcome != wantOutcome || receipt.Health != "healthy" || receipt.ExternalReceipt == "" || receipt.DryRun || receipt.BundleSHA256 == "" || receipt.PreviewRef != owner.PreviewRef || receipt.ReviewKey != expected.ReviewRef || !sameSHA256(receipt.ReleaseDigest, owner.ReleaseDigest) || (owner.Action == "rollback" && !sameSHA256(receipt.ReleaseDigest, expected.LastGoodRelease)) {
		return nil, RecoveryReceipt{}, errors.New("S2C terminal recovery receipt is incomplete or mismatched")
	}
	if step.RecoveryPreviewRef != "" && step.RecoveryPreviewRef != owner.PreviewRef {
		return nil, RecoveryReceipt{}, errors.New("S2C terminal rollback preview differs from the DM attached preview")
	}
	return append(json.RawMessage(nil), owner.ReceiptJSON...), RecoveryReceipt{
		ReceiptID: fmt.Sprintf("%s:%s", release.ID, receipt.ExternalReceipt), ReleaseID: release.ID,
		CandidateID: release.CandidateID, DestinationRevisionID: release.DestinationRevisionID,
		DeploymentID: receipt.DeploymentID, Action: receipt.Action, Outcome: receipt.Outcome,
		Health: receipt.Health, BundleSHA256: receipt.BundleSHA256, ReleaseDigest: receipt.ReleaseDigest, ExternalReceipt: receipt.ExternalReceipt,
		ObservedAt: observedAt, DryRun: false, PreviewRef: receipt.PreviewRef,
	}, nil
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
