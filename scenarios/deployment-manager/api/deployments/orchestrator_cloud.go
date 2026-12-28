package deployments

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"deployment-manager/readiness"
	"deployment-manager/releases"
)

func (r DeployDesktopRequest) hasCloudTarget() bool {
	return len(strings.TrimSpace(string(r.CloudManifest))) > 0 || r.CloudExistingDeploymentID != ""
}

// A later invocation can also fail authorization after an earlier request
// reached the owner. Only an intact ledger with no prior intent proves a
// first dispatch was refused.
func (ds *deployState) refuseCloudDispatch(steps releases.CloudStepRepository) {
	req := ds.req
	if req.OperationID == "" || req.CloudExistingDeploymentID != "" || req.CloudComputeManagerInstanceID == "" || req.CloudTargetID == "" {
		return
	}
	prior, err := steps.GetCloudStep(ds.ctx, req.OperationID)
	if err == nil && prior == nil {
		ds.cloudDispatchRefusal = &releases.CloudDispatchRefusal{
			OperationID: req.OperationID, InstanceID: req.CloudComputeManagerInstanceID, TargetKey: req.CloudTargetID,
		}
	}
}

// deployCloud delegates the remote lifecycle to scenario-to-cloud and only
// advances after its durable receipt validates. DM never reports the create
// or execute response as a deployment effect.
func (o *Orchestrator) deployCloud(ds *deployState) int {
	if !ds.req.hasCloudTarget() {
		return 0
	}
	step := o.startStep("Deploy cloud target")
	if strings.TrimSpace(ds.req.ReleaseID) == "" || strings.TrimSpace(ds.req.CandidateID) == "" || strings.TrimSpace(ds.req.DestinationRevisionID) == "" {
		o.failStep(&step, "cloud deployment requires a governed release, candidate, and destination identity")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "blocked"
		return http.StatusPreconditionFailed
	}
	if o.releasesRepo == nil {
		o.failStep(&step, "cloud deployment requires a durable release repository")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusServiceUnavailable
	}
	if _, ok := o.releasesRepo.(releases.PublicationReceiptRepository); !ok {
		o.failStep(&step, "cloud deployment requires a durable publication-receipt repository")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusServiceUnavailable
	}
	cloudSteps, ok := o.releasesRepo.(releases.CloudStepRepository)
	if !ok {
		o.failStep(&step, "cloud deployment requires durable cloud-step storage")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusServiceUnavailable
	}
	client, ok := o.cloudClient.(CloudDeploymentClient)
	if !ok {
		o.failStep(&step, "cloud deployment client is not configured")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		o.markReleaseFailed(ds, releases.StatusFailed)
		return http.StatusServiceUnavailable
	}
	if strings.TrimSpace(ds.req.ReleaseID) != "" {
		if ds.req.AuthorizationCheck == nil {
			o.failStep(&step, "canonical release authorization is required before cloud deployment")
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "blocked"
			return http.StatusPreconditionFailed
		}
		if err := ds.req.AuthorizationCheck(ds.ctx); err != nil {
			ds.refuseCloudDispatch(cloudSteps)
			o.failStep(&step, fmt.Sprintf("current release authorization failed before cloud deployment: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "blocked"
			return http.StatusPreconditionFailed
		}
	}
	if strings.TrimSpace(ds.req.OperationID) == "" {
		o.failStep(&step, "cloud deployment requires its durable release operation identity")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "blocked"
		return http.StatusPreconditionFailed
	}
	requestKey := "dm-cloud:" + ds.req.OperationID
	digestPayload, _ := json.Marshal(struct {
		Name                    string               `json:"name"`
		Manifest                json.RawMessage      `json:"manifest"`
		BundlePath              string               `json:"bundle_path"`
		BundleSHA256            string               `json:"bundle_sha256"`
		BundleSize              int64                `json:"bundle_size_bytes"`
		RunPreflight            bool                 `json:"run_preflight"`
		DeploymentID            string               `json:"existing_deployment_id,omitempty"`
		PlanDigest              string               `json:"reviewed_plan_digest,omitempty"`
		CandidateReleaseDigest  string               `json:"candidate_release_digest,omitempty"`
		CandidateSourceRevision string               `json:"candidate_source_revision,omitempty"`
		TargetID                string               `json:"target_id,omitempty"`
		DataCompatibility       string               `json:"data_compatibility,omitempty"`
		TargetFingerprint       string               `json:"expected_target_fingerprint,omitempty"`
		DeploymentFence         uint64               `json:"expected_deployment_fence,omitempty"`
		CurrentBundleSHA        string               `json:"expected_current_bundle_sha256,omitempty"`
		CurrentReleaseDigest    string               `json:"expected_current_release_digest,omitempty"`
		Review                  *CloudReviewIdentity `json:"review"`
	}{ds.req.CloudDeploymentName, ds.req.CloudManifest, ds.req.CloudBundlePath, ds.req.CloudBundleSHA256, ds.req.CloudBundleSizeBytes, ds.req.CloudRunPreflight, ds.req.CloudExistingDeploymentID, ds.req.CloudReviewedPlanDigest, ds.req.CloudCandidateReleaseDigest, ds.req.CloudCandidateSourceRevision, ds.req.CloudTargetID, ds.req.CloudDataCompatibility, ds.req.CloudExpectedTargetFingerprint, ds.req.CloudExpectedDeploymentFence, ds.req.CloudExpectedCurrentBundleSHA256, ds.req.CloudExpectedCurrentReleaseDigest, cloudReviewIdentity(ds.req)})
	digestBytes := sha256.Sum256(digestPayload)
	requestDigest := hex.EncodeToString(digestBytes[:])
	cloudStep, err := cloudSteps.GetCloudStep(ds.ctx, ds.req.OperationID)
	if err != nil {
		o.failStep(&step, "read cloud deployment recovery state: "+err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusServiceUnavailable
	}
	if cloudStep == nil {
		dnsState := "not_configured"
		if managedDNSConfigured(ds.req.CloudManifest) {
			dnsState = "pending"
		}
		cloudStep = &releases.CloudStep{OperationID: ds.req.OperationID, RequestKey: requestKey, RequestDigest: requestDigest, State: "intent", ManagedDNSState: dnsState, RecoveryIdempotencyKey: releases.CloudRecoveryIdempotencyKey(ds.req.OperationID)}
		if err := cloudSteps.RecordCloudStep(ds.ctx, *cloudStep); err != nil {
			o.failStep(&step, "persist cloud deployment intent: "+err.Error())
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusServiceUnavailable
		}
	} else if cloudStep.RequestKey != requestKey || cloudStep.RequestDigest != requestDigest {
		o.failStep(&step, "stored cloud deployment intent does not match this immutable release request")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "blocked"
		return http.StatusConflict
	}
	progress := func(update CloudStepProgress) error {
		cloudStep.State = update.State
		cloudStep.DeploymentID = update.DeploymentID
		cloudStep.OwnerOperationID = update.OwnerOperationID
		cloudStep.Reason = update.Reason
		if update.ManagedDNSState != "" {
			cloudStep.ManagedDNSState, cloudStep.ManagedDNSReason, cloudStep.ManagedDNSEvidenceSHA256 = mergeManagedDNSReadback(
				cloudStep.ManagedDNSState, cloudStep.ManagedDNSReason, cloudStep.ManagedDNSEvidenceSHA256,
				update.ManagedDNSState, update.ManagedDNSReason, update.ManagedDNSEvidenceSHA256,
			)
		}
		if len(update.Receipt) > 0 {
			cloudStep.Receipt = append(json.RawMessage(nil), update.Receipt...)
		}
		return cloudSteps.RecordCloudStep(ds.ctx, *cloudStep)
	}
	existingDeploymentID := strings.TrimSpace(cloudStep.DeploymentID)
	if existingDeploymentID == "" {
		existingDeploymentID = strings.TrimSpace(ds.req.CloudExistingDeploymentID)
	}
	receipt, err := client.DeployCloud(ds.ctx, &CloudDeploymentRequest{
		RequestKey: requestKey, ExistingDeploymentID: existingDeploymentID,
		StagingOperationID:              ds.req.CloudStagingOperationID,
		DeploymentCreatedForThisRelease: strings.TrimSpace(ds.req.CloudExistingDeploymentID) == "",
		ExistingOperationID:             cloudStep.OwnerOperationID, OnProgress: progress,
		Name: ds.req.CloudDeploymentName, Manifest: ds.req.CloudManifest,
		BundlePath: ds.req.CloudBundlePath, BundleSHA256: ds.req.CloudBundleSHA256,
		BundleSizeBytes: ds.req.CloudBundleSizeBytes, RunPreflight: ds.req.CloudRunPreflight,
		ReviewedPlanDigest:      ds.req.CloudReviewedPlanDigest,
		ExpectedReleaseDigest:   ds.req.CloudCandidateReleaseDigest,
		CandidateReleaseDigest:  ds.req.CloudCandidateReleaseDigest,
		CandidateSourceRevision: ds.req.CloudCandidateSourceRevision,
		TargetID:                ds.req.CloudTargetID, DataCompatibility: ds.req.CloudDataCompatibility,
		ExpectedTargetFingerprint:    ds.req.CloudExpectedTargetFingerprint,
		ExpectedDeploymentFence:      ds.req.CloudExpectedDeploymentFence,
		ExpectedCurrentBundleSHA256:  ds.req.CloudExpectedCurrentBundleSHA256,
		ExpectedCurrentReleaseDigest: ds.req.CloudExpectedCurrentReleaseDigest,
		Review:                       cloudReviewIdentity(ds.req),
	})
	if err != nil {
		o.failStep(&step, err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		if errors.Is(err, ErrCloudOperationAmbiguous) {
			ds.response.Status = "ambiguous"
			o.markReleaseFailed(ds, releases.StatusAmbiguous)
		} else {
			ds.response.Status = "failed"
			o.markReleaseFailed(ds, releases.StatusFailed)
		}
		return http.StatusBadGateway
	}
	if receipt == nil {
		o.failStep(&step, "cloud deployment client returned no receipt")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		o.markReleaseFailed(ds, releases.StatusFailed)
		return http.StatusBadGateway
	}
	expectedDeploymentID := ds.req.CloudExistingDeploymentID
	if expectedDeploymentID == "" {
		expectedDeploymentID = receipt.DeploymentID
	}
	if err := validateCloudReceipt(*receipt, expectedDeploymentID, &CloudDeploymentRequest{
		TargetID: ds.req.CloudTargetID, ExpectedReleaseDigest: ds.req.CloudCandidateReleaseDigest,
		Manifest: ds.req.CloudManifest, BundleSHA256: ds.req.CloudBundleSHA256,
	}); err != nil {
		o.failStep(&step, err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		o.markReleaseFailed(ds, releases.StatusFailed)
		return http.StatusBadGateway
	}
	ds.response.CloudReceipt = receipt
	// Governance gate: the owner's per-cell evidence must be complete for the
	// exact release and target the receipt names. A green build, a healthy
	// observation or the receipt alone never promotes (GOV-01, GOV-02).
	if err := checkCloudEvidence(receipt); err != nil {
		o.failStep(&step, "cloud evidence refuses promotion: "+err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		o.markReleaseFailed(ds, releases.StatusFailed)
		return http.StatusPreconditionFailed
	}
	markAmbiguous := func(message string, status int) int {
		o.failStep(&step, message)
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return status
	}
	if err := o.releasesRepo.SetDeploymentID(ds.ctx, ds.req.ReleaseID, receipt.DeploymentID); err != nil {
		o.failStep(&step, fmt.Sprintf("persist cloud deployment identity: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "ambiguous"
		o.markReleaseFailed(ds, releases.StatusAmbiguous)
		return http.StatusBadGateway
	}
	receiptRepo := o.releasesRepo.(releases.PublicationReceiptRepository)
	if err := receiptRepo.RecordPublicationReceipt(ds.ctx, ds.req.ReleaseID, cloudPublicationReceipt(ds.req, receipt)); err != nil {
		return markAmbiguous(fmt.Sprintf("persist cloud deployment receipt: %v", err), http.StatusBadGateway)
	}
	o.successStep(&step, "cloud deployment receipt verified for "+receipt.DestinationID)
	ds.response.Steps = append(ds.response.Steps, step)
	return 0
}

// cloudReviewIdentity projects the release request onto the cloud owner's
// review identity. The target set is left to the owner (its target key);
// the policy version is the active readiness checklist version.
func cloudReviewIdentity(req DeployDesktopRequest) *CloudReviewIdentity {
	if strings.TrimSpace(req.ProfileID) == "" || strings.TrimSpace(req.GitCommitHash) == "" {
		return nil
	}
	return &CloudReviewIdentity{
		ReviewKey: req.ReadinessReviewKey, ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash,
		ArtifactDigest: req.ArtifactDigest, Channel: req.Channel, PolicyVersion: readiness.ChecklistVersion,
		CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch,
	}
}

// cloudPublicationReceipt records the ACTUAL activated release from the
// owner's publication (target receipt) when one exists, otherwise the
// receipt's own release binding, plus the predecessor the owner resolved
// from its published history and the evidence drill-down reference.
// DestinationObject is the owner's digest of the destination coordinates.
// SetDeploymentID stores the assigned server separately for recovery.
func cloudPublicationReceipt(req DeployDesktopRequest, receipt *CloudDeploymentReceipt) releases.PublicationReceipt {
	artifact := receipt.ReleaseDigest
	if artifact == "" {
		artifact = receipt.BundleSHA256
	}
	predecessor := ""
	reviewKey := req.ReadinessReviewKey
	if pub := receipt.Publication; pub != nil {
		if pub.ActivatedReleaseDigest != "" && pub.State == "published" {
			artifact = pub.ActivatedReleaseDigest
		}
		predecessor = pub.PredecessorReleaseDigest
		if pub.ReviewRef != "" {
			reviewKey = pub.ReviewRef
		}
	}
	evidenceRef := ""
	if receipt.Evidence != nil {
		evidenceRef = "scenario-to-cloud:/api/v1/deployments/" + receipt.DeploymentID + "/evidence?release_digest=" + receipt.Evidence.ReleaseDigest
	}
	return releases.PublicationReceipt{
		CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID,
		TargetID: "cloud:" + receipt.ScenarioID, ArtifactDigest: artifact,
		DestinationObject: receipt.DestinationID, Producer: receipt.ProducerRef,
		ExternalReceipt: receipt.ExternalReceipt, Outcome: releases.ReceiptVerified,
		ObservedAt: receipt.ObservedAt, ReviewKey: reviewKey, PredecessorArtifactDigest: predecessor, EvidenceRef: evidenceRef,
	}
}

func cloudManifestScenario(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var envelope struct {
		Scenario struct {
			ID string `json:"id"`
		} `json:"scenario"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return ""
	}
	return strings.TrimSpace(envelope.Scenario.ID)
}
