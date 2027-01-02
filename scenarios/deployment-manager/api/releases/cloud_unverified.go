package releases

import (
	"context"
	"encoding/json"
	"errors"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
)

type journeyAdmissionVerifier interface {
	ValidateCloudJourneyBinding(context.Context, DeployRequest, *CloudStep) error
}

func (h *Handler) checkClosureJourney(ctx context.Context, cloud *cloudPublication, release *Release) error {
	step := cloud.step
	if !cloud.request.StandaloneCloud() || !cloud.serviceVerified() || step.PublicationClosure != nil || !step.noRecoveryStarted() {
		return errors.New("closure requires a confirmed service check for this exact deployment")
	}
	if step.unfinishedPublication(cloud.request, OperationAmbiguous) && cloud.journeyVerified(release) {
		return nil
	}
	if step.State != "verification_passed" || !cloud.unverifiedJourney(release) {
		return errors.New("the saved journey is still unresolved. Check the exact Test Genie receipt before closing")
	}
	verifier, ok := h.orch.(journeyAdmissionVerifier)
	if !ok {
		return errors.New("the original journey binding cannot be verified")
	}
	cloud.request.OperationID = step.OperationID
	return verifier.ValidateCloudJourneyBinding(ctx, cloud.request, step)
}

// A pending intent without a receipt may have reached Test Genie. Only a
// recorded pre-dispatch stop or an exact terminal receipt can be closed here.
func (c *cloudPublication) unverifiedJourney(release *Release) bool {
	step := c.step
	var record CloudJourneyRecord
	if !step.JourneyNeedsDecision() || step.TargetVerificationKey != CloudTargetVerificationIdempotencyKey(step.OperationID) ||
		step.TargetVerificationRequestDigest == "" || json.Unmarshal(step.TargetVerificationReceipt, &record) != nil || !record.bound() ||
		!c.matchesJourneyTarget(release, record.Binding) || !c.matchesJourneyQualification(release, record.ReleaseQualification) {
		return false
	}
	if step.TargetVerificationState == JourneyNotStarted {
		return step.TargetVerificationAttemptedAt == nil && len(record.Receipt) == 0
	}
	return record.inconclusive()
}

func (record CloudJourneyRecord) inconclusive() bool {
	var receipt validationv1.ValidationReceipt
	if protojson.Unmarshal(record.Receipt, &receipt) != nil {
		return false
	}
	outcome, err := record.Outcome(&receipt)
	return err == nil && outcome == JourneyInconclusive
}

// A freshly confirmed serving build can be compared by the next review.
// Only the separate, passed-journey approval conflict grants a recovery handoff.
func (c *cloudPublication) confirmedClosure(release *Release) bool {
	if c.step.State == "closed_direct" {
		return c.Publication == nil && c.step.noRecoveryStarted() && c.step.noOwnerRecovery() &&
			c.closedOnServingBundle(release) && c.confirmedDirectOutcome(release)
	}
	if c.closedWithoutPromotion(release) {
		return true
	}
	return c.step.State == "closed_unverified" && c.step.noRecoveryStarted() &&
		c.closureMatches(release) && c.unverifiedJourney(release)
}

// The original deployment reserves a stable key before making any owner
// request. That key alone neither establishes a failure nor starts recovery.
func (step *CloudStep) noRecoveryStarted() bool {
	return step.RecoveryState == "" && step.RecoveryOwnerOperationID == "" && len(step.RecoveryReceipt) == 0 &&
		(step.RecoveryIdempotencyKey == "" || step.RecoveryIdempotencyKey == CloudRecoveryIdempotencyKey(step.OperationID))
}
