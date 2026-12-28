package releases

import (
	"context"
	"errors"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

func (step *CloudStep) MarkDownstreamStarted() {
	step.State = "downstream_started"
	step.Reason = "cloud deployment receipt verified; subsequent release steps may have effects"
}

func (step *CloudStep) RequireJourneyRecovery(reason string) {
	step.State = "recovery_decision_required"
	step.RecoveryIdempotencyKey = CloudRecoveryIdempotencyKey(step.OperationID)
	step.RecoveryState = "awaiting_human_recovery"
	step.RecoveryReason = "The service passed its health check, but the customer journey failed. Inspect the deployment and its recovery options."
	step.Reason = reason
}

// PublishVerifiedCloud is the only local completion path for a standalone
// deployment. A long wait for Test Genie can outlive the original approval.
func PublishVerifiedCloud(ctx context.Context, repo Repository, req DeployRequest) error {
	if !req.StandaloneCloud() || req.AuthorizationCheck == nil {
		return errors.New("approved standalone cloud release required")
	}
	if err := req.AuthorizationCheck(ctx); err != nil {
		return err
	}
	if err := markCloudPublication(ctx, repo, req); err != nil {
		return err
	}
	if err := VerifyCloudPublication(ctx, repo, req.ReleaseID); err != nil {
		return err
	}
	if err := repo.UpdateStatus(ctx, req.ReleaseID, StatusPublished); err != nil {
		return err
	}
	return repo.MarkSuperseded(ctx, req.ProfileID, req.Channel, req.ReleaseID)
}

// A process can stop between the terminal receipt and local publication.
// Retrying that write must never launch another deployment or journey.
func (step *CloudStep) unfinishedPublication(req DeployRequest, operationStatus string) bool {
	return req.StandaloneCloud() && operationStatus == OperationAmbiguous &&
		step.VerificationState == "passed" && step.RecoveryState == "" &&
		(step.State == "verification_passed" || step.State == "downstream_started") &&
		(step.TargetVerificationState == "passed" || step.TargetVerificationState == "failed")
}

func (x *releaseExecution) resumeStandaloneVerification(ctx context.Context, op *Operation, step *CloudStep, verifier CloudVerificationResumer, steps CloudStepRepository) error {
	release, err := x.repo.Get(ctx, x.releaseID)
	if err != nil || release == nil {
		return errors.New("saved release is unavailable")
	}
	cloud, err := boundCloudPublication(op, step, release)
	if err != nil {
		return err
	}
	if release.Status != StatusFailed && release.Status != StatusAmbiguous && release.Status != StatusPublishing && release.Status != StatusPending {
		return errors.New("release is no longer awaiting verification")
	}
	if err := x.running(ctx, "verify-cloud", "Checking the saved deployment and customer journey"); err != nil {
		return err
	}
	if err := x.continueCloudChecks(ctx, release, cloud, verifier, steps); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "reconcile", err.Error())
		return err
	}
	return nil
}

func (x *releaseExecution) continueCloudChecks(ctx context.Context, release *Release, cloud *cloudPublication, verifier CloudVerificationResumer, steps CloudStepRepository) error {
	if release.Status != StatusPublishing {
		if err := x.repo.UpdateStatus(ctx, x.releaseID, StatusPending); err != nil {
			return err
		}
		if err := x.repo.UpdateStatus(ctx, x.releaseID, StatusPublishing); err != nil {
			return err
		}
	}
	step, err := x.resumeJourney(ctx, release, cloud, verifier, steps)
	if err != nil {
		return err
	}
	if step == nil {
		return errors.New("verification returned no result")
	}
	return x.finishCloudChecks(ctx, step)
}

func (x *releaseExecution) finishCloudChecks(ctx context.Context, step *CloudStep) error {
	if step.JourneyNeedsDecision() {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "journey-decision", step.Reason)
		return nil
	}
	if step.State == "recovery_decision_required" {
		name := "Verify deployed cloud target evidence"
		if step.VerificationState == "failed" {
			name = "Check cloud deployment health"
		}
		x.successful(ctx, &DeployResult{Status: StatusFailed, Steps: []Step{{Name: name, Status: StatusFailed, Error: step.Reason}}})
		return nil
	}
	if err := PublishVerifiedCloud(ctx, x.repo, *x.DeployRequest); err != nil {
		return err
	}
	x.finish(ctx)
	return nil
}

func markCloudPublication(ctx context.Context, repo Repository, req DeployRequest) error {
	steps, ok := repo.(CloudStepRepository)
	if !ok {
		return errors.New("durable cloud-step storage is unavailable")
	}
	step, err := steps.GetCloudStep(ctx, req.OperationID)
	if err != nil || !step.verifiable(req.OperationID) || step.VerificationState != "passed" ||
		step.TargetVerificationState != "passed" || step.RecoveryState != "" ||
		(step.State != "verification_passed" && step.State != "downstream_started") {
		return errors.New("cloud publication requires a verified service and customer journey")
	}
	step.MarkDownstreamStarted()
	return steps.RecordCloudStep(ctx, *step)

}

func (x *releaseExecution) resumeJourney(ctx context.Context, release *Release, cloud *cloudPublication, verifier CloudVerificationResumer, steps CloudStepRepository) (*CloudStep, error) {
	step := cloud.step
	if step.CanResumeVerification() {
		var err error
		step, err = verifier.ResumeCloudVerification(ctx, *x.DeployRequest)
		if err != nil && !step.JourneyNeedsDecision() && (step == nil || step.State != "recovery_decision_required") {
			return nil, err
		}
	} else if step.TargetVerificationState == "failed" {
		// Repair the durable failure left by a previous interrupted completion.
		if err := cloud.restoreFailedJourney(release); err != nil {
			return nil, err
		}
		if err := steps.RecordCloudStep(ctx, *step); err != nil {
			return nil, err
		}
	}

	return step, nil
}

func (cloud *cloudPublication) restoreFailedJourney(release *Release) error {
	if !cloud.serviceVerified() || !cloud.matchesJourney(release, validationv1.ReceiptState_RECEIPT_STATE_FAILED) {
		return errors.New("saved journey failure does not match this release and deployment")
	}
	cloud.step.RequireJourneyRecovery("Test Genie reported a failed customer journey")
	return nil
}
