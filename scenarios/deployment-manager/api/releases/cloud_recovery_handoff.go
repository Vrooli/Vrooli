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
)

func buildCloudRecoveryHandoff(operation *Operation, step *CloudStep) *CloudRecoveryHandoff {
	if operation == nil || step == nil || step.State != "recovery_decision_required" || step.OperationID != operation.ID || operation.ID != operationIDForRelease(operation.ReleaseID) || operation.Status != OperationFailed && operation.Status != OperationAmbiguous {
		return nil
	}
	handoff := &CloudRecoveryHandoff{
		OperationID: operation.ID, ReleaseID: operation.ReleaseID, DeploymentID: step.DeploymentID,
		RecoveryKey: step.RecoveryIdempotencyKey, State: "awaiting_human_decision", VerificationState: step.VerificationState,
		EvidenceFreshness: "unknown", Available: false,
		NextAction:    "Inspect the failed deployment and verify data compatibility before previewing rollback with the Scenario to Cloud CLI.",
		BlockedReason: "Only Scenario to Cloud can accept a separate human start authorization.",
	}
	if handoff.RecoveryKey != CloudRecoveryIdempotencyKey(operation.ID) {
		handoff.RecoveryKey = ""
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "The durable operation-bound recovery key is unavailable."
		return handoff
	}
	return handoff.bindFailure(step)
}

type failedCloudHealth struct {
	Healthy      *bool     `json:"healthy"`
	DeploymentID string    `json:"deployment_id"`
	ReasonCode   string    `json:"reason_code"`
	Details      string    `json:"details"`
	ObservedAt   time.Time `json:"observed_at"`
}

func failedHealthForStep(step *CloudStep) (failedCloudHealth, bool) {
	var health failedCloudHealth
	if len(step.VerificationReceipt) == 0 || json.Unmarshal(step.VerificationReceipt, &health) != nil {
		return health, false
	}
	return health, health.Healthy != nil && !*health.Healthy && health.DeploymentID == step.DeploymentID
}

func (handoff *CloudRecoveryHandoff) bindFailure(step *CloudStep) *CloudRecoveryHandoff {
	var deployment cloudPublication
	if json.Unmarshal(step.Receipt, &deployment) != nil || step.DeploymentID == "" || deployment.Receipt.DeploymentID != step.DeploymentID || deployment.Publication == nil || deployment.Publication.State != "published" {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "The persisted deployment receipt does not prove current and last-good release identities for this target."
		return handoff
	}
	handoff.CurrentReleaseDigest = deployment.publicationDigest()
	handoff.LastGoodReleaseDigest = deployment.Publication.PredecessorReleaseDigest
	handoff.CurrentBundleSHA256 = deployment.Receipt.BundleSHA256
	handoff.ReviewRef = deployment.Publication.ReviewRef
	if handoff.CurrentReleaseDigest == "" || handoff.LastGoodReleaseDigest == "" {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "Current or last-good release identity is missing from the durable deployment receipt."
		return handoff
	}
	if _, err := deployment.identity(step); err != nil {
		handoff.State = "handoff_incomplete"
		handoff.BlockedReason = "The published review reference or the current bundle checksum is missing. Check the publication receipt in Scenario to Cloud."
		return handoff
	}
	return handoff.bindEvidence(step, &deployment)
}

func (handoff *CloudRecoveryHandoff) bindEvidence(step *CloudStep, deployment *cloudPublication) *CloudRecoveryHandoff {
	if closure := step.PublicationClosure; closure != nil {
		encoded, _ := json.Marshal(closure)
		digest := sha256.Sum256(encoded)
		handoff.FailureKind = "publication_approval"
		handoff.EvidenceSHA256 = "sha256:" + hex.EncodeToString(digest[:])
		handoff.VerificationReason = "The service and journey passed before publication. Confirm the current server and review any data changes before deciding on recovery."
		handoff.EvidenceObservedAt = closure.ObservedAt
	} else if health, failed := failedHealthForStep(step); failed {
		handoff.FailureKind = "cloud_health"
		digest := sha256.Sum256(step.VerificationReceipt)
		handoff.EvidenceSHA256 = "sha256:" + hex.EncodeToString(digest[:])
		handoff.VerificationReason = strings.Trim(strings.Join([]string{health.ReasonCode, health.Details}, ": "), ": ")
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

func targetJourneyFailure(step *CloudStep, deploymentID, releaseDigest, bundleSHA256, targetKey string) (targetJourneyFailureEvidence, error) {
	if step == nil || step.TargetVerificationState != "failed" || step.TargetVerificationKey != CloudTargetVerificationIdempotencyKey(step.OperationID) || step.TargetVerificationRequestDigest == "" || len(step.TargetVerificationReceipt) == 0 {
		return targetJourneyFailureEvidence{}, errors.New("durable failed target verification is incomplete")
	}
	var record CloudJourneyRecord
	if !record.decode(step.TargetVerificationReceipt) {
		return targetJourneyFailureEvidence{}, errors.New("target-verification binding or terminal receipt is missing")
	}
	return record.evidence(step, deploymentID, releaseDigest, bundleSHA256, targetKey)
}

func (record *CloudJourneyRecord) decode(raw json.RawMessage) bool {
	return json.Unmarshal(raw, record) == nil && record.Binding != nil && record.ReleaseQualification != nil && record.S2DCandidateArtifact != nil && len(record.Receipt) > 0
}

func (record CloudJourneyRecord) evidence(step *CloudStep, deploymentID, releaseDigest, bundleSHA256, targetKey string) (targetJourneyFailureEvidence, error) {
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

func (record CloudJourneyRecord) matches(receipt *validationv1.ValidationReceipt) bool {
	return record.MatchesBinding(receipt.GetCloudTargetVerification(), receipt.GetReleaseQualification(), receipt.GetS2DCandidateArtifact()) &&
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
