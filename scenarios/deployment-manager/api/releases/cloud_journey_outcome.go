package releases

import (
	"encoding/json"
	"errors"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

const (
	JourneyInconclusive = "inconclusive"
	JourneyNotStarted   = "not_started"
)

func (step *CloudStep) JourneyNeedsDecision() bool {
	return step != nil && (step.TargetVerificationState == JourneyInconclusive || step.TargetVerificationState == JourneyNotStarted)
}

// The same immutable binding travels to Test Genie and into the durable
// cloud step, where it is rechecked before reusing any prior evidence.
type CloudJourneyRecord struct {
	Binding              *validationv1.CloudTargetVerification      `json:"binding"`
	ReleaseQualification *validationv1.ReleaseQualificationIdentity `json:"release_qualification"`
	S2DCandidateArtifact *validationv1.S2DCandidateArtifactBinding  `json:"s2d_candidate_artifact"`
	Receipt              json.RawMessage                            `json:"receipt,omitempty"`
}

func (r CloudJourneyRecord) MatchesBinding(binding *validationv1.CloudTargetVerification, release *validationv1.ReleaseQualificationIdentity, artifact *validationv1.S2DCandidateArtifactBinding) bool {
	return proto.Equal(r.Binding, binding) && proto.Equal(r.ReleaseQualification, release) && proto.Equal(r.S2DCandidateArtifact, artifact)
}

// Outcome distinguishes an owner-confirmed end of a run from evidence
// proving how the customer journey behaved. Conflicting identities cannot
// authorize either publication or closure.
func (r CloudJourneyRecord) Outcome(receipt *validationv1.ValidationReceipt) (string, error) {
	if err := r.verifyOwner(receipt); err != nil {
		return "", err
	}
	switch receipt.GetState() {
	case validationv1.ReceiptState_RECEIPT_STATE_CANCELLED, validationv1.ReceiptState_RECEIPT_STATE_DEGRADED, validationv1.ReceiptState_RECEIPT_STATE_SUPERSEDED:
		return JourneyInconclusive, nil
	case validationv1.ReceiptState_RECEIPT_STATE_FAILED, validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED:
		if !r.hasObservation(receipt) {
			return JourneyInconclusive, nil
		}
		if receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
			return "passed", nil
		}
		return "failed", nil
	default:
		return "", errors.New("Test Genie has no terminal result for this journey")
	}
}

func (r CloudJourneyRecord) verifyOwner(receipt *validationv1.ValidationReceipt) error {
	if receipt.GetReceiptId() == "" || !r.bound() ||
		!r.MatchesBinding(receipt.GetCloudTargetVerification(), receipt.GetReleaseQualification(), receipt.GetS2DCandidateArtifact()) {
		return errors.New("Test Genie receipt does not echo this cloud, release and artifact")
	}
	commit := r.ReleaseQualification.GetCandidateCommit()
	for _, identity := range []*validationv1.SourceIdentity{receipt.GetAdmittedIdentity(), receipt.GetObservedIdentity()} {
		if identity != nil && identity.GetCommit() != commit {
			return errors.New("Test Genie returned a different candidate")
		}
	}
	if r.evidenceConflicts(receipt) {
		return errors.New("Test Genie returned evidence for a different producer, receipt or target")
	}
	return nil
}

func (r CloudJourneyRecord) bound() bool {
	return r.Binding != nil && r.S2DCandidateArtifact != nil && r.ReleaseQualification.GetCandidateId() != "" && r.ReleaseQualification.GetCandidateCommit() != ""
}

func (r CloudJourneyRecord) evidenceConflicts(receipt *validationv1.ValidationReceipt) bool {
	set := receipt.GetProducedEvidenceSet()
	if id := receipt.GetAdmittedIdentity().GetIdentity(); id != "" && set.GetCandidateIdentity() != "" && id != set.GetCandidateIdentity() {
		return true
	}
	return (set.GetProducerReceiptId() != "" && set.GetProducerReceiptId() != receipt.GetReceiptId()) ||
		(set.GetProducer() != "" && set.GetProducer() != "target-journey-verification") ||
		(set.GetTarget() != "" && set.GetTarget() != r.ReleaseQualification.GetScenario())
}

func (r CloudJourneyRecord) hasObservation(receipt *validationv1.ValidationReceipt) bool {
	switch receipt.GetReasonCode() {
	case validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_DEADLINE_EXCEEDED,
		validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_ABORTED,
		validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_SUPERSEDED:
		return false
	}
	return receipt.GetAdmittedIdentity() != nil && receipt.GetObservedIdentity() != nil &&
		journeyEvidenceComplete(receipt, r.ReleaseQualification.GetScenario())
}
