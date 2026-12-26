package deployments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/releases"
)

// ResumeCloudVerification performs a read-only health observation for the
// persisted deployment receipt. It never replays acquisition, enrollment,
// deployment, publication, DNS, or recovery operations.
func (o *Orchestrator) ResumeCloudVerification(ctx context.Context, req releases.DeployRequest) (*releases.CloudStep, error) {
	if req.OperationID == "" || req.ReleaseID == "" || len(req.CloudManifest) == 0 || o.cloudClient == nil {
		return nil, fmt.Errorf("canonical operation, release manifest, and cloud health client are required")
	}
	repository, ok := o.releasesRepo.(releases.CloudStepRepository)
	if !ok {
		return nil, fmt.Errorf("durable cloud-step storage is unavailable")
	}
	step, err := repository.GetCloudStep(ctx, req.OperationID)
	if err != nil || step == nil {
		return nil, fmt.Errorf("durable cloud-step standing is unavailable")
	}
	if step.OperationID != req.OperationID || step.RequestKey != "dm-cloud:"+req.OperationID || step.RequestDigest == "" || (step.State != "downstream_started" && step.State != "verification_pending" && step.State != "verification_ambiguous" && step.State != "verification_passed" && step.State != "recovery_decision_required") {
		return nil, fmt.Errorf("cloud step is outside the read-only verification resume boundary")
	}
	var receipt CloudDeploymentReceipt
	if len(step.Receipt) == 0 || json.Unmarshal(step.Receipt, &receipt) != nil || receipt.DeploymentID == "" || receipt.DeploymentID != step.DeploymentID || receipt.OperationID != req.OperationID || receipt.BundleSHA256 == "" || receipt.BundleSHA256 != req.CloudBundleSHA256 || receipt.TargetKey == "" {
		return nil, fmt.Errorf("persisted deployment receipt does not bind the canonical target and release")
	}
	verificationDigest, err := cloudVerificationRequestDigest(req, step, receipt)
	if err != nil {
		return nil, err
	}
	wantKey := releases.CloudVerificationIdempotencyKey(req.OperationID)
	if step.VerificationKey != "" && step.VerificationKey != wantKey {
		return nil, fmt.Errorf("stored verification key conflicts with canonical operation")
	}
	if step.VerificationRequestDigest != "" && step.VerificationRequestDigest != verificationDigest {
		return nil, fmt.Errorf("stored verification request does not match immutable release and target")
	}
	if step.VerificationState == "failed" || step.State == "recovery_decision_required" {
		return step, nil
	}
	if step.VerificationState == "passed" {
		if requiresCloudTargetJourneyEvidence(req.CandidateID, req.CloudManifest) {
			return o.resumeCloudTargetVerification(ctx, req, step, receipt)
		}
		return step, nil
	}
	now := time.Now().UTC()
	step.VerificationKey, step.VerificationRequestDigest, step.VerificationState, step.VerificationAttemptedAt = wantKey, verificationDigest, "pending", &now
	step.State = "verification_pending"
	step.Reason = "read-only cloud health verification resumed for the exact persisted deployment receipt"
	if err := repository.RecordCloudStep(ctx, *step); err != nil {
		return nil, fmt.Errorf("persist verification attempt: %w", err)
	}
	result, callErr := o.cloudClient.CheckDeploymentHealth(ctx, DeploymentHealthRequest{DeploymentID: receipt.DeploymentID, ExpectedReleaseDigest: receipt.BundleSHA256})
	if callErr != nil || result == nil {
		step.VerificationState, step.State = "ambiguous", "verification_ambiguous"
		if callErr != nil {
			step.Reason = "health observation was inconclusive: " + callErr.Error()
		} else {
			step.Reason = "health observation returned no result"
		}
		if err := repository.RecordCloudStep(ctx, *step); err != nil {
			return nil, fmt.Errorf("persist ambiguous verification result: %w", err)
		}
		return step, nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	step.VerificationReceipt = encoded
	if result.Healthy && result.DeploymentID == receipt.DeploymentID && result.ObservedReleaseDigest == receipt.BundleSHA256 {
		step.VerificationState, step.State = "passed", "verification_passed"
		step.Reason = "exact deployment passed the current health and release-digest checks"
	} else {
		step.VerificationState, step.State = "failed", "recovery_decision_required"
		step.Reason = "cloud health did not prove the exact deployment and release digest: " + result.Explain()
		if step.RecoveryIdempotencyKey == "" {
			step.RecoveryIdempotencyKey = releases.CloudRecoveryIdempotencyKey(req.OperationID)
		}
		if step.RecoveryState == "" {
			step.RecoveryState = "awaiting_human_recovery"
			step.RecoveryReason = "no human-started Scenario-to-Cloud recovery operation has been observed"
		}
	}
	if err := repository.RecordCloudStep(ctx, *step); err != nil {
		return nil, fmt.Errorf("persist verification result: %w", err)
	}
	if step.VerificationState == "passed" && requiresCloudTargetJourneyEvidence(req.CandidateID, req.CloudManifest) {
		return o.resumeCloudTargetVerification(ctx, req, step, receipt)
	}
	return step, nil
}

func (o *Orchestrator) resumeCloudTargetVerification(ctx context.Context, req releases.DeployRequest, step *releases.CloudStep, receipt CloudDeploymentReceipt) (*releases.CloudStep, error) {
	if step == nil || step.VerificationState != "passed" {
		return step, fmt.Errorf("exact S2C health verification must pass before target verification can resume")
	}
	verified, err := o.verifyCloudTarget(ctx, req, receipt)
	if err != nil {
		return verified, err
	}
	return verified, nil
}

func (o *Orchestrator) deployVerifyCloudTarget(ds *deployState) int {
	if ds == nil || !requiresCloudTargetJourneyEvidence(ds.req.CandidateID, ds.req.CloudManifest) {
		return 0
	}
	step := o.startStep("Verify deployed cloud target evidence")
	if ds.response.CloudReceipt == nil {
		o.failStep(&step, "S2C deployment receipt is unavailable for target verification")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		o.markReleaseFailed(ds, releases.StatusFailed)
		return http.StatusFailedDependency
	}
	targetRequest := releases.DeployRequest{
		OperationID: ds.req.OperationID, ReleaseID: ds.req.ReleaseID, ProfileID: ds.req.ProfileID,
		Channel: ds.req.Channel, GitCommitHash: ds.req.GitCommitHash, ArtifactDigest: ds.req.ArtifactDigest,
		CandidateID: ds.req.CandidateID, DestinationRevisionID: ds.req.DestinationRevisionID,
		AuthorizationEpoch: ds.req.AuthorizationEpoch, CloudManifest: ds.req.CloudManifest,
		CloudExistingDeploymentID: ds.req.CloudExistingDeploymentID, CloudBundleSHA256: ds.req.CloudBundleSHA256,
		CloudCandidateReleaseDigest: ds.req.CloudCandidateReleaseDigest,
	}
	verified, err := o.verifyCloudTarget(ds.ctx, targetRequest, *ds.response.CloudReceipt)
	if err != nil {
		o.failStep(&step, err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		status := releases.StatusFailed
		if verified != nil && (verified.TargetVerificationState == "pending" || verified.TargetVerificationState == "ambiguous") {
			status = releases.StatusAmbiguous
			ds.response.Status = "ambiguous"
		} else {
			ds.response.Status = "failed"
		}
		if verified != nil && verified.TargetVerificationState == "failed" {
			if repository, ok := o.releasesRepo.(releases.CloudStepRepository); ok {
				verified.State = "recovery_decision_required"
				verified.RecoveryIdempotencyKey = releases.CloudRecoveryIdempotencyKey(ds.req.OperationID)
				verified.RecoveryState = "awaiting_human_recovery"
				verified.RecoveryReason = "Test Genie failed the exact target journey after cloud health passed; a human may review and start recovery in Scenario-to-Cloud"
				verified.Reason = err.Error()
				if persistErr := repository.RecordCloudStep(ds.ctx, *verified); persistErr != nil {
					status = releases.StatusAmbiguous
					ds.response.Status = "ambiguous"
				}
			}
		}
		o.markReleaseFailed(ds, status)
		return http.StatusFailedDependency
	}
	o.successStep(&step, "Test Genie returned SUCCEEDED with the exact deployment binding and retained evidence set")
	ds.response.Steps = append(ds.response.Steps, step)
	return 0
}

// Candidate-bound cloud releases require independent target journeys regardless
// of scenario. Older cloud operations without a finalized candidate retain
// their existing health-only behavior and cannot claim candidate verification.
func requiresCloudTargetJourneyEvidence(candidateID string, cloudManifest json.RawMessage) bool {
	return len(cloudManifest) > 0 && strings.TrimSpace(candidateID) != "" && strings.TrimSpace(cloudManifestScenario(cloudManifest)) != ""
}

func cloudVerificationRequestDigest(req releases.DeployRequest, step *releases.CloudStep, receipt CloudDeploymentReceipt) (string, error) {
	if step == nil || req.OperationID == "" || req.ReleaseID == "" || receipt.DeploymentID == "" || receipt.TargetKey == "" {
		return "", fmt.Errorf("verification request identity is incomplete")
	}
	digestInput, err := json.Marshal(struct {
		OperationID, ReleaseID, RequestDigest, DeploymentID, BundleSHA256, TargetKey, DestinationID, DestinationHost, DestinationWorkdir, DestinationDomain, ManagerInstanceID, Manifest string
	}{req.OperationID, req.ReleaseID, step.RequestDigest, receipt.DeploymentID, receipt.BundleSHA256, receipt.TargetKey, receipt.DestinationID, receipt.DestinationHost, receipt.DestinationWorkdir, receipt.DestinationDomain, req.CloudComputeManagerInstanceID, string(req.CloudManifest)})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(digestInput)
	return "sha256:" + hex.EncodeToString(hash[:]), nil
}

// markCloudDownstreamStarted closes the retry window before any later
// publication/packaging effects. The resume endpoint may replay a release
// only while the persisted owner step proves execution has not crossed here.
func (o *Orchestrator) markCloudDownstreamStarted(ds *deployState) int {
	if ds == nil || len(strings.TrimSpace(string(ds.req.CloudManifest))) == 0 {
		return 0
	}
	repo, ok := o.releasesRepo.(releases.CloudStepRepository)
	if !ok {
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return http.StatusServiceUnavailable
	}
	step, err := repo.GetCloudStep(ds.ctx, ds.req.OperationID)
	if err != nil || step == nil {
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return http.StatusServiceUnavailable
	}
	step.State = "downstream_started"
	step.Reason = "cloud deployment receipt verified; subsequent release steps may have effects"
	if err := repo.RecordCloudStep(ds.ctx, *step); err != nil {
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return http.StatusServiceUnavailable
	}
	return 0
}

// deployCheckCloudHealth asks scenario-to-cloud whether the exact cloud
// deployment this release targets is healthy, current and running the
// expected bundle. The deployment is identified by the receipt id when the
// cloud step ran, otherwise by the manifest's scenario + domain/environment
// selector; never by a product-specific slug. A failed gate fails the step
// and marks the release failed, but does not panic.
func (o *Orchestrator) deployCheckCloudHealth(ds *deployState) {
	const stepName = "Check cloud deployment health"
	request := DeploymentHealthRequest{
		Selector:              cloudManifestSelector(ds.req.CloudManifest),
		ExpectedReleaseDigest: ds.req.CloudBundleSHA256,
	}
	if ds.response.CloudReceipt != nil {
		request.DeploymentID = ds.response.CloudReceipt.DeploymentID
		if request.ExpectedReleaseDigest == "" {
			request.ExpectedReleaseDigest = ds.response.CloudReceipt.BundleSHA256
		}
	}
	if request.DeploymentID == "" && request.Selector.IsZero() {
		step := o.startStep(stepName)
		step.Status = "skipped"
		step.Message = "release has no cloud deployment identity; cloud health not asserted"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}
	if o.cloudClient == nil {
		if ds.req.ReleaseID != "" {
			step := o.startStep(stepName)
			o.failStep(&step, "cloud-health client is not configured for commercial publication")
			ds.response.Steps = append(ds.response.Steps, step)
			if err := o.persistCloudVerificationFailure(ds, nil, "cloud-health client is not configured for commercial publication"); err != nil {
				ds.response.Status = "ambiguous"
				o.markReleaseFailed(ds, releases.StatusAmbiguous)
			} else {
				o.markReleaseFailed(ds, releases.StatusFailed)
			}
		}
		return
	}
	step := o.startStep(stepName)
	if err := o.persistCloudVerification(ds, "verification_pending", nil, "requesting a fresh health observation for the exact deployment and release digest"); err != nil {
		o.failStep(&step, "persist verification intent: "+err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return
	}
	result, err := o.cloudClient.CheckDeploymentHealth(ds.ctx, request)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("cloud-health probe failed: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		if persistErr := o.persistCloudVerificationFailure(ds, nil, "cloud-health probe failed: "+err.Error()); persistErr != nil {
			ds.response.Status = "ambiguous"
			o.markReleaseFailed(ds, releases.StatusAmbiguous)
		} else {
			o.markReleaseFailed(ds, releases.StatusFailed)
		}
		return
	}
	if result == nil {
		o.failStep(&step, "cloud-health probe returned no response")
		ds.response.Steps = append(ds.response.Steps, step)
		if persistErr := o.persistCloudVerificationFailure(ds, nil, "cloud-health probe returned no response"); persistErr != nil {
			ds.response.Status = "ambiguous"
			o.markReleaseFailed(ds, releases.StatusAmbiguous)
		} else {
			o.markReleaseFailed(ds, releases.StatusFailed)
		}
		return
	}
	if !result.Healthy {
		o.failStep(&step, "cloud deployment not proven healthy: "+result.Explain())
		ds.response.Steps = append(ds.response.Steps, step)
		if persistErr := o.persistCloudVerificationFailure(ds, result, "cloud deployment not proven healthy: "+result.Explain()); persistErr != nil {
			ds.response.Status = "ambiguous"
			o.markReleaseFailed(ds, releases.StatusAmbiguous)
		} else {
			o.markReleaseFailed(ds, releases.StatusFailed)
		}
		return
	}
	if err := o.persistCloudVerification(ds, "verification_passed", result, "exact deployment passed the current health and release-digest checks"); err != nil {
		o.failStep(&step, "persist verified cloud observation: "+err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return
	}
	message := fmt.Sprintf("cloud deployment %s healthy and current (observed %s", result.DeploymentID, result.ObservedAt.UTC().Format(time.RFC3339))
	if result.ObservedReleaseDigest != "" {
		message += ", release " + result.ObservedReleaseDigest
	}
	o.successStep(&step, message+")")
	ds.response.Steps = append(ds.response.Steps, step)
}

const cloudRollbackGeneratedContractGap = "rollback decision is required: a human may start recovery in Scenario-to-Cloud; Deployment Manager will only read back and settle the operation under this stable key"

func (o *Orchestrator) persistCloudVerificationFailure(ds *deployState, result *CloudHealthResult, reason string) error {
	reason = strings.TrimSpace(reason)
	return o.persistCloudVerification(ds, "recovery_decision_required", result, reason+"; "+cloudRollbackGeneratedContractGap)
}

func (o *Orchestrator) persistCloudVerification(ds *deployState, state string, result *CloudHealthResult, reason string) error {
	if ds == nil || ds.req.ReleaseID == "" || len(strings.TrimSpace(string(ds.req.CloudManifest))) == 0 {
		return nil
	}
	repository, ok := o.releasesRepo.(releases.CloudStepRepository)
	if !ok {
		return fmt.Errorf("durable cloud-step storage is unavailable")
	}
	cloudStep, err := repository.GetCloudStep(ds.ctx, ds.req.OperationID)
	if err != nil {
		return fmt.Errorf("read durable cloud-step: %w", err)
	}
	if cloudStep == nil || cloudStep.OperationID != ds.req.OperationID || cloudStep.RequestKey != "dm-cloud:"+ds.req.OperationID || cloudStep.RequestDigest == "" {
		return fmt.Errorf("durable cloud-step identity is unavailable or mismatched")
	}
	expectedDeploymentID := ""
	if ds.response.CloudReceipt != nil {
		expectedDeploymentID = ds.response.CloudReceipt.DeploymentID
	}
	if expectedDeploymentID != "" && cloudStep.DeploymentID != expectedDeploymentID {
		return fmt.Errorf("durable cloud-step deployment identity does not match the verified receipt")
	}
	if ds.response.CloudReceipt != nil {
		verificationDigest, err := cloudVerificationRequestDigest(releases.DeployRequest{OperationID: ds.req.OperationID, ReleaseID: ds.req.ReleaseID, CloudManifest: ds.req.CloudManifest, CloudBundleSHA256: ds.req.CloudBundleSHA256, CloudComputeManagerInstanceID: ds.req.CloudComputeManagerInstanceID}, cloudStep, *ds.response.CloudReceipt)
		if err != nil {
			return err
		}
		key := releases.CloudVerificationIdempotencyKey(ds.req.OperationID)
		if cloudStep.VerificationKey != "" && cloudStep.VerificationKey != key {
			return fmt.Errorf("stored verification key conflicts with canonical operation")
		}
		if cloudStep.VerificationRequestDigest != "" && cloudStep.VerificationRequestDigest != verificationDigest {
			return fmt.Errorf("stored verification request does not match immutable release and target")
		}
		cloudStep.VerificationKey, cloudStep.VerificationRequestDigest = key, verificationDigest
		if state == "verification_pending" {
			cloudStep.VerificationState = "pending"
			now := time.Now().UTC()
			cloudStep.VerificationAttemptedAt = &now
		}
		if state == "verification_passed" {
			cloudStep.VerificationState = "passed"
		}
		if state == "recovery_decision_required" {
			cloudStep.VerificationState = "failed"
		}
	}
	if result != nil {
		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("encode cloud verification receipt: %w", err)
		}
		cloudStep.VerificationReceipt = encoded
	}
	if state == "recovery_decision_required" {
		wantRecoveryKey := releases.CloudRecoveryIdempotencyKey(ds.req.OperationID)
		if cloudStep.RecoveryIdempotencyKey != "" && cloudStep.RecoveryIdempotencyKey != wantRecoveryKey {
			return fmt.Errorf("stored cloud recovery key does not match this release operation")
		}
		cloudStep.RecoveryIdempotencyKey = wantRecoveryKey
		if cloudStep.RecoveryState == "" {
			cloudStep.RecoveryState = "awaiting_human_recovery"
			cloudStep.RecoveryReason = "no human-started Scenario-to-Cloud recovery operation has been observed"
		}
	}
	cloudStep.State = state
	cloudStep.Reason = reason
	return repository.RecordCloudStep(ds.ctx, *cloudStep)
}
