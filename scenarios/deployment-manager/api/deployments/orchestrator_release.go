package deployments

import (
	"context"
	"fmt"
	"strings"
	"time"

	"deployment-manager/profiles"
	"deployment-manager/releases"

	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
)

// RunDeploy drives a release through the same pipeline used by DeployDesktop,
// but from a programmatic call site (the releases handler). It returns a
// summary result shaped for the releases.Orchestrator seam.
func (o *Orchestrator) RunDeploy(ctx context.Context, req releases.DeployRequest) (*releases.DeployResult, error) {
	internal := DeployDesktopRequest{
		OperationID:                       req.OperationID,
		ProfileID:                         req.ProfileID,
		Platforms:                         req.Platforms,
		GitCommitHash:                     req.GitCommitHash,
		ArtifactDigest:                    req.ArtifactDigest,
		ReleaseID:                         req.ReleaseID,
		Channel:                           req.Channel,
		ReleaseVersion:                    req.ReleaseVersion,
		CandidateID:                       req.CandidateID,
		DestinationRevisionID:             req.DestinationRevisionID,
		AuthorizationEpoch:                req.AuthorizationEpoch,
		IdempotencyKey:                    req.IdempotencyKey,
		AuthorizationCheck:                req.AuthorizationCheck,
		ReadinessReviewKey:                req.ReadinessReviewKey,
		ReadinessPolicyVersion:            req.ReadinessPolicyVersion,
		CloudManifest:                     req.CloudManifest,
		CloudExistingDeploymentID:         req.CloudExistingDeploymentID,
		CloudTargetID:                     req.CloudTargetID,
		CloudDataCompatibility:            req.CloudDataCompatibility,
		CloudExpectedTargetFingerprint:    req.CloudExpectedTargetFingerprint,
		CloudExpectedDeploymentFence:      req.CloudExpectedDeploymentFence,
		CloudExpectedCurrentBundleSHA256:  req.CloudExpectedCurrentBundleSHA256,
		CloudExpectedCurrentReleaseDigest: req.CloudExpectedCurrentReleaseDigest,
		CloudDeploymentName:               req.CloudDeploymentName,
		CloudBundlePath:                   req.CloudBundlePath,
		CloudBundleSHA256:                 req.CloudBundleSHA256,
		CloudBundleSizeBytes:              req.CloudBundleSizeBytes,
		CloudReviewedPlanDigest:           req.CloudReviewedPlanDigest,
		CloudCandidateReleaseDigest:       req.CloudCandidateReleaseDigest,
		CloudCandidateSourceRevision:      req.CloudCandidateSourceRevision,
		CloudComputeManagerInstanceID:     req.CloudComputeManagerInstanceID,
		CloudRunPreflight:                 req.CloudRunPreflight,
	}
	var candidate *releases.CandidateRecord
	if req.ReleaseID != "" {
		if o.releaseIdentity == nil {
			return nil, fmt.Errorf("release identity repository is required for release execution")
		}
		var err error
		candidate, err = o.validateCandidateTargets(ctx, req)
		if err != nil {
			return nil, err
		}
		if err := o.validateReleaseDestination(ctx, req); err != nil {
			return nil, err
		}
		internal.ExpectedArtifactDigests = candidateArtifactDigests(candidate)
		internal.AppImageSignatures = candidateAppImageSignatures(candidate)
	}

	if req.CloudAcquireCompute {
		internal.CloudStagingOperationID = req.OperationID
	}
	ds := &deployState{
		req: internal,
		response: &DeployDesktopResponse{
			ProfileID: internal.ProfileID,
			Steps:     make([]OrchestrationStep, 0),
		},
		ctx:             ctx,
		scenarioBaseDir: resolveTopLevelScenarioDir(o.vrooli),
	}
	ds.effectiveTimeout = 20 * time.Minute
	ds.deploymentMode = "bundled"
	if req.ReleaseID == "" {
		ds.buildPlatforms = resolveBuildPlatforms(internal.Platforms)
		ds.installerTargets = resolveInstallerTargets(internal.Platforms)
	}

	if code := o.deployLoadProfile(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	standaloneCloud := req.StandaloneCloud()
	if !standaloneCloud && req.ReleaseID != "" {
		retained, err := o.retainedRelease(ctx, req, ds.profile, candidate)
		if err != nil {
			return nil, err
		}
		ds.req.RetainedArtifact = retained
		if retained.GetTargetIdentity().GetOs() == "windows" {
			digest, err := candidate.Candidate.WindowsPackageDigest(retained.GetTargetIdentity().GetId(), req.ReleaseVersion)
			if err != nil {
				return nil, err
			}
			ds.req.WindowsPackageDigest = digest
			owner, ok := o.releasesRepo.(interface {
				WindowsPromotionPredecessor(context.Context, string, string) (string, error)
			})
			if !ok {
				return nil, fmt.Errorf("missing reviewed Windows update history")
			}
			ds.req.WindowsPredecessorDigest, err = owner.WindowsPromotionPredecessor(ctx, req.ReleaseID, retained.GetTargetIdentity().GetId())
			if err != nil {
				return nil, err
			}
		}
	}
	if standaloneCloud {
		if o.releasesRepo == nil {
			return nil, fmt.Errorf("cloud deployment requires a durable release repository")
		}
		if !req.HasCloudTarget() || req.CandidateID == "" || req.CloudCandidateSourceRevision != req.GitCommitHash || req.CloudBundleSHA256 == "" || (req.CloudExpectedTargetFingerprint == "" && !req.CloudAcquireCompute) || !req.CloudRunPreflight {
			return nil, fmt.Errorf("stored cloud release is missing its exact preview binding")
		}
		if err := o.releasesRepo.UpdateStatus(ctx, req.ReleaseID, releases.StatusPublishing); err != nil {
			return nil, fmt.Errorf("record cloud update in progress: %w", err)
		}
	}
	if code := o.deployCloud(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	o.deployCheckCloudHealth(ds)
	if releaseStageFailed(ds) {
		return summarizeResult(ds), nil
	}
	if code := o.deployVerifyCloudTarget(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	if standaloneCloud {
		// The signed candidate qualifies the build. Only the verified server
		// becomes current, and no desktop downloads are authorized here.
		step := o.startStep("Record cloud publication")
		err := releases.PublishVerifiedCloud(ctx, o.releasesRepo, req)
		if err != nil {
			o.failStep(&step, fmt.Sprintf("persist current cloud release: %v", err))
			ds.response.Status = releases.StatusAmbiguous
			o.persistReleaseStatus(ds, releases.StatusAmbiguous)
		} else {
			o.successStep(&step, "Verified release is current on this server")
			ds.response.Status = releases.StatusPublished
		}
		ds.response.Steps = append(ds.response.Steps, step)
		return summarizeResult(ds), nil
	}
	if code := o.markCloudDownstreamStarted(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	o.deployCheckLPBSReadiness(ds)
	if releaseStageFailed(ds) {
		return summarizeResult(ds), nil
	}
	if code := o.deployValidateAndSign(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	if ds.req.RetainedArtifact != nil {
		step := o.startStep("Select approved signed installer")
		o.successStep(&step, "Reusing the retained package for "+ds.req.Platforms[0])
		ds.response.Steps = append(ds.response.Steps, step)
		o.finalizeAndVerifyRelease(ds)
		return summarizeResult(ds), nil
	}
	if code := o.deployAssembleManifest(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	if code := o.deployBuildBinaries(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	if code := o.deployPackageAndInstall(ds); code != 0 {
		return summarizeResult(ds), nil
	}
	o.finalizeAndVerifyRelease(ds)

	return summarizeResult(ds), nil
}

// finalizeAndVerifyRelease keeps verification behind the publication gate.
// A refused or failed finalization must not trigger an owner read or allow a
// later verification result to obscure the failed publication stage.
func (o *Orchestrator) finalizeAndVerifyRelease(ds *deployState) {
	o.deployFinalizeAndPublish(ds)
	if ds.response.Status == releases.StatusTrial || releaseStageFailed(ds) {
		return
	}
	o.deployVerifyUpdateEndpoints(ds)
}

func (o *Orchestrator) validateCandidateTargets(ctx context.Context, req releases.DeployRequest) (*releases.CandidateRecord, error) {
	if req.CandidateID == "" {
		return nil, fmt.Errorf("candidate identity is required for release execution")
	}
	record, err := o.releaseIdentity.GetCandidate(ctx, req.CandidateID)
	if err != nil || record == nil {
		return nil, fmt.Errorf("load release candidate %q: %w", req.CandidateID, err)
	}
	expected := make(map[string]struct{}, len(record.Candidate.Artifacts))
	for _, artifact := range record.Candidate.Artifacts {
		expected[artifact.Target.ID] = struct{}{}
	}
	requested := make(map[string]struct{}, len(req.Platforms))
	for _, platform := range req.Platforms {
		requested[platform] = struct{}{}
	}
	if len(expected) != len(requested) || len(requested) != len(req.Platforms) || len(expected) != len(record.Candidate.Artifacts) {
		return nil, fmt.Errorf("release target set does not match candidate %q", req.CandidateID)
	}
	for target := range expected {
		if _, ok := requested[target]; !ok {
			return nil, fmt.Errorf("release target %q is not present in candidate %q", target, req.CandidateID)
		}
	}
	if strings.TrimSpace(req.ArtifactDigest) == "" || req.ArtifactDigest != record.ArtifactManifestDigest {
		return nil, fmt.Errorf("release artifact digest does not match candidate %q", req.CandidateID)
	}
	return record, nil
}

func (o *Orchestrator) validateReleaseDestination(ctx context.Context, req releases.DeployRequest) error {
	if strings.TrimSpace(req.DestinationRevisionID) == "" {
		return fmt.Errorf("destination identity is required for release execution")
	}
	record, err := o.releaseIdentity.GetDestinationRevision(ctx, req.DestinationRevisionID)
	if err != nil {
		return fmt.Errorf("load release destination %q: %w", req.DestinationRevisionID, err)
	}
	if record == nil {
		return fmt.Errorf("release destination %q is not registered", req.DestinationRevisionID)
	}
	if record.ID != req.DestinationRevisionID {
		return fmt.Errorf("stored release destination identity %q does not match requested identity %q", record.ID, req.DestinationRevisionID)
	}
	if req.CloudExistingDeploymentID != "" && (record.Revision.Kind != "cloud" || record.Revision.DestinationID != req.CloudExistingDeploymentID) {
		return fmt.Errorf("cloud deployment does not match the reviewed release destination")
	}
	if req.CloudAcquireCompute && record.Revision.Kind != "cloud-provision" {
		return fmt.Errorf("cloud provisioning does not match the reviewed release destination")
	}
	channel := effectiveChannel(req.Channel, "")
	if strings.TrimSpace(record.Revision.Channel) != channel {
		return fmt.Errorf("release destination %q is bound to channel %q, not %q", req.DestinationRevisionID, record.Revision.Channel, channel)
	}
	return nil
}

func candidateArtifactDigests(record *releases.CandidateRecord) map[string]string {
	if record == nil {
		return nil
	}
	digests := make(map[string]string, len(record.Candidate.Artifacts))
	for _, artifact := range record.Candidate.Artifacts {
		digests[artifact.Target.ID] = artifact.Digest
	}
	return digests
}

func candidateAppImageSignatures(record *releases.CandidateRecord) map[string]*pipelinev1.AppImageSignatureIdentity {
	if record == nil {
		return nil
	}
	var signatures map[string]*pipelinev1.AppImageSignatureIdentity
	for _, artifact := range record.Candidate.Artifacts {
		if !strings.EqualFold(artifact.Target.OS, "linux") || !strings.EqualFold(artifact.Target.Format, "appimage") {
			continue
		}
		if signatures == nil {
			signatures = make(map[string]*pipelinev1.AppImageSignatureIdentity)
		}
		signatures[artifact.Target.ID] = &pipelinev1.AppImageSignatureIdentity{Digest: artifact.SignatureDigest, SignerRef: artifact.SignerRef}
	}
	return signatures
}

func releaseStageFailed(ds *deployState) bool {
	if ds == nil || ds.response == nil {
		return true
	}
	if ds.response.Status == "failed" || ds.response.Status == "blocked" {
		return true
	}
	for _, step := range ds.response.Steps {
		if step.Status == "failed" {
			return true
		}
	}
	return false
}

// markReleaseFailed transitions the release record to failed, if wired.
func (o *Orchestrator) markReleaseFailed(ds *deployState, status string) {
	if o.releasesRepo == nil || ds.req.ReleaseID == "" {
		return
	}
	o.persistReleaseStatus(ds, status)
}

func (o *Orchestrator) persistReleaseStatus(ds *deployState, status string) {
	if o.releasesRepo == nil || ds == nil || ds.req.ReleaseID == "" {
		return
	}
	if err := o.releasesRepo.UpdateStatus(ds.ctx, ds.req.ReleaseID, status); err != nil {
		o.log("error", map[string]interface{}{
			"msg":        "persist release status failed",
			"release_id": ds.req.ReleaseID,
			"status":     status,
			"error":      err.Error(),
		})
		if ds.response != nil && ds.response.Status != "published" {
			ds.response.Status = "ambiguous"
		}
	}
}

// effectiveChannel picks an explicit request channel over the profile default.
func effectiveChannel(requested, defaultChannel string) string {
	if requested != "" {
		return requested
	}
	if defaultChannel != "" {
		return defaultChannel
	}
	return "stable"
}

// loadLPBSConfigForPublish loads legacy LPBS owner coordinates that the
// typed destination plan must bind before any owner effect.
func (o *Orchestrator) loadLPBSConfigForPublish(ctx context.Context, profileID string) *profiles.LPBSReleaseConfig {
	if o.lpbsConfigRepo == nil {
		return nil
	}
	cfg, err := o.lpbsConfigRepo.Get(ctx, profileID)
	if err != nil {
		o.log("warn", map[string]interface{}{
			"msg":   "load lpbs config failed",
			"error": err.Error(),
		})
		return nil
	}
	return cfg
}

// summarizeResult converts the internal deployState into the releases-package
// result shape expected by the releases.Handler.
func summarizeResult(ds *deployState) *releases.DeployResult {
	result := &releases.DeployResult{
		Status:               ds.response.Status,
		ReleaseID:            ds.req.ReleaseID,
		CloudDispatchRefusal: ds.cloudDispatchRefusal,
	}
	if ds.response.CloudReceipt != nil {
		result.CloudDeploymentID = ds.response.CloudReceipt.DeploymentID
	}
	for _, s := range ds.response.Steps {
		result.Steps = append(result.Steps, releases.Step{
			Name:    s.Name,
			Status:  s.Status,
			Message: s.Message,
			Error:   s.Error,
		})
	}
	for _, pv := range ds.response.PublishedVersions {
		result.PublishedVersions = append(result.PublishedVersions, releases.PublishedVersionRef{
			Platform:      pv.Platform,
			Version:       pv.Version,
			GitCommitHash: pv.GitCommitHash,
			ArtifactID:    pv.ArtifactID,
		})
	}
	return result
}

// Compile-time check that the Orchestrator satisfies the releases.Orchestrator seam.
var _ releases.Orchestrator = (*Orchestrator)(nil)
