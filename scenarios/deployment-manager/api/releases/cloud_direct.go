package releases

import (
	"context"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

const directFailureAction = "This deployment has no governed rollback. Inspect it in Scenario to Cloud, then confirm the serving bundle and close without promotion before reviewing a fix."

// Execute and candidate update can activate a signed release without a
// governed publication. A reserved rollback key alone is not a request.
func (h *Handler) recoveryHandoff(ctx context.Context, op *Operation, step *CloudStep) *CloudRecoveryHandoff {
	if op.CloudTeardownReceipt != nil {
		return nil
	}
	item := buildCloudRecoveryHandoff(op, step)
	if item == nil || item.State != "handoff_incomplete" {
		return item
	}
	item.NextAction = "Check the deployment and its original publication evidence in Scenario to Cloud."
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || release == nil || !canCloseRelease(release.Status) {
		return item
	}
	cloud, err := boundCloudPublication(op, step, release)
	if err != nil || !cloud.directFailure(release) || h.checkRecoveryPublication(ctx, release, cloud) != nil {
		return item
	}
	item.State, item.RecoveryKey = "direct_activation", ""
	item.CurrentReleaseDigest, item.CurrentBundleSHA256 = cloud.Receipt.ReleaseDigest, cloud.Receipt.BundleSHA256
	item.NextAction, item.BlockedReason = directFailureAction, ""
	return item.bindEvidence(step, cloud)
}

func canCloseRelease(status string) bool {
	return status == StatusFailed || status == StatusAmbiguous
}

// identity_unavailable is the old local refusal written before any owner
// lookup. Do not convert an actual or uncertain owner recovery to a closure.
func (c *cloudPublication) directFailure(release *Release) bool {
	s := c.step
	if c.Publication != nil || !c.request.StandaloneCloud() || s.State != "recovery_decision_required" ||
		s.RecoveryIdempotencyKey != CloudRecoveryIdempotencyKey(s.OperationID) || !s.noOwnerRecovery() {
		return false
	}
	if s.RecoveryState != "awaiting_human_recovery" && s.RecoveryState != "identity_unavailable" {
		return false
	}
	return c.confirmedDirectOutcome(release)
}

func (s *CloudStep) noOwnerRecovery() bool {
	return s.RecoveryOwnerOperationID == "" && s.RecoveryPreviewRef == "" && s.RecoveryReleaseDigest == "" &&
		len(s.RecoveryReceipt) == 0 && s.RecoveryTargetVerificationState == "" &&
		s.RecoveryTargetVerificationKey == "" && s.RecoveryTargetVerificationRequestDigest == "" &&
		s.RecoveryTargetVerificationAttemptedAt == nil && len(s.RecoveryTargetVerificationReceipt) == 0
}

func (c *cloudPublication) confirmedDirectOutcome(release *Release) bool {
	s := c.step
	if s.OwnerOperationID == "" || c.Receipt.OperationID != s.OwnerOperationID {
		return false
	}
	if s.PublicationClosure != nil && (s.State != "closed_direct" || s.TargetVerificationState == "passed") {
		return c.closedWithoutPromotion(release)
	}
	if s.VerificationState == "failed" {
		return s.failedHealthCheck()
	}
	return c.serviceVerified() && s.TargetVerificationState == "failed" &&
		c.matchesJourney(release, validationv1.ReceiptState_RECEIPT_STATE_FAILED)
}

func (s *CloudStep) failedHealthCheck() bool {
	_, failed := failedHealthForStep(s)
	return failed && s.VerificationKey == CloudVerificationIdempotencyKey(s.OperationID) &&
		s.VerificationRequestDigest != "" && s.noJourneyStarted()
}

func (s *CloudStep) noJourneyStarted() bool {
	return s.TargetVerificationState == "" && s.TargetVerificationKey == "" &&
		s.TargetVerificationRequestDigest == "" && len(s.TargetVerificationReceipt) == 0 && s.TargetVerificationAttemptedAt == nil
}
