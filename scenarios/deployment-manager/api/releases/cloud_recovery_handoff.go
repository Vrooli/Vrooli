package releases

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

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
	return handoff.bindFailure(step)
}

type failedCloudHealth struct {
	Healthy      bool      `json:"healthy"`
	DeploymentID string    `json:"deployment_id"`
	ReasonCode   string    `json:"reason_code"`
	Details      string    `json:"details"`
	ObservedAt   time.Time `json:"observed_at"`
}
type handoffDeployment struct {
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

func (handoff *CloudRecoveryHandoff) bindFailure(step *CloudStep) *CloudRecoveryHandoff {
	var deployment handoffDeployment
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
	return handoff.bindEvidence(step, deployment)
}

func (handoff *CloudRecoveryHandoff) bindEvidence(step *CloudStep, deployment handoffDeployment) *CloudRecoveryHandoff {
	var health failedCloudHealth
	failedHealth := false
	if len(step.VerificationReceipt) > 0 && json.Unmarshal(step.VerificationReceipt, &health) == nil {
		failedHealth = !health.Healthy && health.DeploymentID == step.DeploymentID
	}
	if failedHealth {
		handoff.FailureKind = "cloud_health"
		digest := sha256.Sum256(step.VerificationReceipt)
		handoff.EvidenceSHA256 = "sha256:" + hex.EncodeToString(digest[:])
		handoff.VerificationReason = strings.TrimSpace(strings.Join([]string{health.ReasonCode, health.Details}, ": "))
		handoff.EvidenceObservedAt = health.ObservedAt.UTC()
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
	handoff.assessFreshness(step)
	return handoff
}

func (handoff *CloudRecoveryHandoff) assessFreshness(step *CloudStep) {
	if handoff.EvidenceObservedAt.IsZero() && step.VerificationAttemptedAt != nil {
		handoff.EvidenceObservedAt = step.VerificationAttemptedAt.UTC()
	}
	if !handoff.EvidenceObservedAt.IsZero() {
		age := time.Since(handoff.EvidenceObservedAt)
		if age >= -time.Minute && age <= 120*time.Second {
			handoff.EvidenceFreshness = "fresh"
		} else {
			handoff.EvidenceFreshness = "stale"
		}
	}
}

type targetJourneyFailureEvidence struct {
	CandidateID    string
	RunID          string
	Reason         string
	EvidenceSHA256 string
	ObservedAt     time.Time
}

type failedJourneyRecord struct {
	Binding              *validationv1.CloudTargetVerification      `json:"binding"`
	ReleaseQualification *validationv1.ReleaseQualificationIdentity `json:"release_qualification"`
	S2DCandidateArtifact *validationv1.S2DCandidateArtifactBinding  `json:"s2d_candidate_artifact"`
	Receipt              json.RawMessage                            `json:"receipt"`
}

func targetJourneyFailure(step *CloudStep, deploymentID, releaseDigest, bundleSHA256, targetKey string) (targetJourneyFailureEvidence, error) {
	if step == nil || step.TargetVerificationState != "failed" || step.TargetVerificationKey != CloudTargetVerificationIdempotencyKey(step.OperationID) || step.TargetVerificationRequestDigest == "" || len(step.TargetVerificationReceipt) == 0 {
		return targetJourneyFailureEvidence{}, errors.New("durable failed target verification is incomplete")
	}
	var record failedJourneyRecord
	if !record.decode(step.TargetVerificationReceipt) {
		return targetJourneyFailureEvidence{}, errors.New("target-verification binding or terminal receipt is missing")
	}
	return record.evidence(step, deploymentID, releaseDigest, bundleSHA256, targetKey)
}

func (record *failedJourneyRecord) decode(raw json.RawMessage) bool {
	return json.Unmarshal(raw, record) == nil && record.Binding != nil && record.ReleaseQualification != nil && record.S2DCandidateArtifact != nil && len(record.Receipt) > 0
}

func (record failedJourneyRecord) evidence(step *CloudStep, deploymentID, releaseDigest, bundleSHA256, targetKey string) (targetJourneyFailureEvidence, error) {
	if record.Binding.GetDeploymentId() != deploymentID || !sameSHA256(record.Binding.GetExpectedS2CReleaseDigest(), releaseDigest) || !sameSHA256(record.Binding.GetExpectedDeployedBundleSha256(), bundleSHA256) || targetKey != "" && record.Binding.GetTargetKey() != targetKey {
		return targetJourneyFailureEvidence{}, errors.New("target-verification binding differs from the exact deployment")
	}
	var receipt validationv1.ValidationReceipt
	if !decodeFailedJourney(record.Receipt, &receipt) {
		return targetJourneyFailureEvidence{}, errors.New("Test Genie did not retain an exact failed target-journey receipt")
	}
	if !record.matches(&receipt) {
		return targetJourneyFailureEvidence{}, errors.New("failed target-journey receipt does not echo its exact candidate and deployment binding")
	}
	return journeyEvidence(step, &receipt), nil
}

func decodeFailedJourney(raw json.RawMessage, receipt *validationv1.ValidationReceipt) bool {
	if err := protojson.Unmarshal(raw, receipt); err != nil || receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_FAILED || receipt.GetReceiptId() == "" || receipt.GetProducedEvidenceSet() == nil || receipt.GetProducedEvidenceSet().GetProducerReceiptId() != receipt.GetReceiptId() || receipt.GetProducedEvidenceSet().GetRunId() == "" {
		return false
	}
	return true
}

func (record failedJourneyRecord) matches(receipt *validationv1.ValidationReceipt) bool {
	return proto.Equal(receipt.GetCloudTargetVerification(), record.Binding) &&
		proto.Equal(receipt.GetReleaseQualification(), record.ReleaseQualification) &&
		proto.Equal(receipt.GetS2DCandidateArtifact(), record.S2DCandidateArtifact) &&
		receipt.GetReleaseQualification().GetCandidateId() != "" &&
		receipt.GetAdmittedIdentity() != nil &&
		receipt.GetObservedIdentity() != nil &&
		receipt.GetAdmittedIdentity().GetCommit() != "" &&
		receipt.GetObservedIdentity().GetCommit() == receipt.GetAdmittedIdentity().GetCommit()
}

func journeyEvidence(step *CloudStep, receipt *validationv1.ValidationReceipt) targetJourneyFailureEvidence {
	digest := sha256.Sum256(step.TargetVerificationReceipt)
	reason := receipt.GetReasonCode().String()
	if receipt.GetDetail() != "" {
		reason = strings.TrimSpace(reason + ": " + receipt.GetDetail())
	}
	observedAt := time.Time{}
	if receipt.GetTerminalAt() != nil {
		observedAt = receipt.GetTerminalAt().AsTime().UTC()
	}
	return targetJourneyFailureEvidence{CandidateID: receipt.GetReleaseQualification().GetCandidateId(), RunID: receipt.GetProducedEvidenceSet().GetRunId(), Reason: reason, EvidenceSHA256: "sha256:" + hex.EncodeToString(digest[:]), ObservedAt: observedAt}
}
