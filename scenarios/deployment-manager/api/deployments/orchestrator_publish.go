package deployments

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"deployment-manager/profiles"
	"deployment-manager/releases"

	"github.com/vrooli/api-core/targetmodel"
)

type publishPipelineRunner interface {
	RunPublishPipelineConnect(context.Context, *PublishPipelineRequest) (*PublishPipelineResponse, error)
	WaitForPipelineConnect(context.Context, string) (*PipelineStatus, error)
}

// publishToDestination selects the typed destination owner adapter, triggers
// its deploy-stage-only pipeline, extracts version data, and persists it. A
// commercial publication failure is terminal because a warning cannot
// establish which bytes reached the destination.
func (o *Orchestrator) publishToDestination(ctx context.Context, profile *profiles.Profile, req DeployDesktopRequest, response *DeployDesktopResponse, step *OrchestrationStep) {
	ownerEffectPossible := false
	fail := func(message string) {
		o.failStep(step, message)
		o.log("error", map[string]interface{}{"msg": "publish failed", "error": message})
		if !ownerEffectPossible {
			return
		}
		// The owner pipeline has started, so a later transport, receipt, or
		// ledger failure cannot establish whether the external effect happened.
		// Preserve that uncertainty for reconciliation instead of presenting a
		// retryable ordinary failure that could duplicate publication.
		response.Status = "ambiguous"
		if o.releasesRepo != nil && strings.TrimSpace(req.ReleaseID) != "" {
			if err := o.releasesRepo.UpdateStatus(ctx, req.ReleaseID, releases.StatusAmbiguous); err != nil {
				o.log("error", map[string]interface{}{"msg": "persist ambiguous publication status failed", "release_id": req.ReleaseID, "error": err.Error()})
			}
		}
	}
	if strings.TrimSpace(req.ReleaseID) == "" {
		step.Status = "skipped"
		step.Message = "local packaging has no governed release identity; publication was not attempted"
		return
	}
	if err := validateTargetPlatformProjection(req.Platforms); err != nil {
		// The LPBS download catalog keys one artifact per operating system. A
		// release that would map two architectures onto the same platform must
		// fail before the owner effect starts rather than silently collapse.
		fail(err.Error())
		return
	}
	pipelineReq := &PublishPipelineRequest{
		ScenarioName:            profile.Scenario,
		Platforms:               req.Platforms,
		Publish:                 true,
		ReleaseID:               req.ReleaseID,
		Channel:                 req.Channel,
		ReleaseVersion:          req.ReleaseVersion,
		ArtifactDigest:          req.ArtifactDigest,
		ExpectedArtifactDigests: req.ExpectedArtifactDigests,
		CandidateID:             req.CandidateID,
		DestinationRevisionID:   req.DestinationRevisionID,
		AuthorizationEpoch:      req.AuthorizationEpoch,
		ReadinessReviewKey:      req.ReadinessReviewKey,
	}
	var candidateQualification *PublishQualificationBinding
	if req.ReadinessPolicyVersion < 0 || req.ReadinessPolicyVersion > math.MaxInt32 {
		fail("readiness policy version is outside the supported range")
		return
	}
	if req.ReadinessPolicyVersion > 0 {
		candidateQualification = &PublishQualificationBinding{
			Scenario: profile.Scenario, ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash,
			ArtifactManifestDigest: req.ArtifactDigest, Targets: append([]string(nil), req.Platforms...),
			Channel: req.Channel, PolicyVersion: int32(req.ReadinessPolicyVersion), CandidateID: req.CandidateID,
			DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch,
		}
	}

	// Resolve and validate the immutable destination revision before selecting
	// its owner adapter. The website adapter supports
	// LPBS only; cloud/store kinds must fail before this call until their owners
	// have adapters.
	cfg := o.loadLPBSConfigForPublish(ctx, req.ProfileID)
	if o.releaseIdentity == nil || strings.TrimSpace(req.DestinationRevisionID) == "" {
		fail("commercial publication requires the approved typed destination revision")
		return
	}
	destination, err := o.releaseIdentity.GetDestinationRevision(ctx, req.DestinationRevisionID)
	if err != nil || destination == nil || destination.ID != req.DestinationRevisionID {
		fail(fmt.Sprintf("commercial publication requires the approved destination revision: %v", err))
		return
	}
	plan, err := resolveDesktopDestinationPlan(destination, cfg, req.Channel)
	if err != nil {
		fail(err.Error())
		return
	}
	pipelineReq.Channel = plan.Channel
	pipelineReq.DeployConfig = &PublishDeployConfig{
		AppImageSignatures: req.AppImageSignatures,
		RetainedArtifact:   req.RetainedArtifact, ProfileID: req.ProfileID,
		ScenarioName:            LPBSScenarioSlug,
		RemoteProfile:           plan.LPBSRemoteProfile,
		AppKey:                  plan.LPBSAppKey,
		UpdateURL:               plan.UpdateURL,
		ReleaseID:               req.ReleaseID,
		Channel:                 plan.Channel,
		ArtifactDigest:          req.ArtifactDigest,
		ExpectedArtifactDigests: req.ExpectedArtifactDigests,
		CandidateID:             req.CandidateID,
		DestinationRevisionID:   req.DestinationRevisionID,
		AuthorizationEpoch:      req.AuthorizationEpoch,
		ReadinessReviewKey:      req.ReadinessReviewKey,
		CandidateQualification:  candidateQualification,
	}

	if req.RetainedArtifact == nil {
		fail("commercial staging requires the immutable signed package")
		return
	}
	var client publishPipelineRunner = o.publishPipelineRunner
	if client == nil {
		var err error
		client, err = NewDesktopPackagerClient(o.log)
		if err != nil {
			fail(fmt.Sprintf("could not create desktop client: %v", err))
			return
		}
	}

	pipelineResp, err := client.RunPublishPipelineConnect(ctx, pipelineReq)
	if err != nil {
		fail(fmt.Sprintf("failed to trigger publish pipeline: %v", err))
		return
	}
	if pipelineResp == nil || pipelineResp.PipelineID == "" {
		fail("publish pipeline returned no operation id")
		return
	}
	ownerEffectPossible = true

	o.log("info", map[string]interface{}{
		"msg":         "publish pipeline started",
		"pipeline_id": pipelineResp.PipelineID,
	})

	status, err := client.WaitForPipelineConnect(ctx, pipelineResp.PipelineID)
	if err != nil {
		fail(fmt.Sprintf("publish pipeline failed: %v", err))
		return
	}

	deployResult, err := ExtractDeployResult(status)
	if err != nil {
		fail(fmt.Sprintf("could not extract deploy result: %v", err))
		return
	}
	if deployResult == nil || len(deployResult.Artifacts) == 0 {
		fail("publish pipeline returned no published artifacts")
		return
	}
	if !exactArtifactTargetSet(req.Platforms, deployResult.Artifacts) {
		fail(fmt.Sprintf("published target set does not match requested target set (%s)", strings.Join(req.Platforms, ",")))
		return
	}
	if err := checkStagedRelease(req, deployResult); err != nil {
		fail(err.Error())
		return
	}
	if o.publishedVersionsRepo == nil {
		fail("published-version repository is not configured")
		return
	}

	provenance, err := ExtractProvenance(status)
	if err != nil {
		fail(fmt.Sprintf("published pipeline returned invalid provenance: %v", err))
		return
	}

	version := strings.TrimSpace(provenance.Version)
	gitHash := strings.TrimSpace(provenance.GitCommitHash)
	if strings.TrimSpace(req.ReleaseVersion) != "" && version != strings.TrimSpace(req.ReleaseVersion) {
		fail(fmt.Sprintf("published pipeline provenance version %q does not match requested release version %q", version, req.ReleaseVersion))
		return
	}
	if strings.TrimSpace(req.GitCommitHash) != "" && gitHash != strings.TrimSpace(req.GitCommitHash) {
		fail(fmt.Sprintf("published pipeline provenance commit %q does not match requested commit %q", gitHash, req.GitCommitHash))
		return
	}

	var published []PublishedVersion
	receipts, hasReceipts := o.releasesRepo.(releases.PublicationReceiptRepository)
	if req.ReleaseID != "" && !hasReceipts {
		fail("commercial publication requires a durable publication-receipt repository")
		return
	}
	hasReceipts = hasReceipts && req.ReleaseID != ""
	trial, err := o.promoteWebsite(ctx, req, profile.Scenario, plan.LPBSRemoteProfile, plan.LPBSAppKey, plan.Channel, deployResult.Artifacts)
	if err != nil {
		fail(fmt.Sprintf("website promotion: %v", err))
		return
	}
	// A trial leaves the public channel and publication receipts untouched.
	if trial != nil {
		response.Status = releases.StatusTrial
		o.successStep(step, fmt.Sprintf("Trial of %s accepted for at most %d installations", trial.Version, trial.Limit))
		return
	}
	for _, artifact := range deployResult.Artifacts {
		if hasReceipts && (artifact.ArtifactID <= 0 || artifact.SHA512 == "" || strings.TrimSpace(artifact.DestinationObject) == "") {
			fail(fmt.Sprintf("published artifact %s has incomplete receipt identity", artifact.Platform))
			return
		}
		record := &PublishedVersion{
			ProfileID:     req.ProfileID,
			Platform:      artifact.Platform,
			Version:       version,
			SHA512:        artifact.SHA512,
			GitCommitHash: gitHash,
			ArtifactID:    artifact.ArtifactID,
			ReleaseID:     req.ReleaseID,
		}
		if hasReceipts {
			if err := receipts.RecordPublicationReceipt(ctx, req.ReleaseID, releases.PublicationReceipt{
				CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID,
				TargetID: artifact.Platform, ArtifactDigest: "sha512:" + artifact.SHA512,
				DestinationObject: artifact.DestinationObject,
				Producer:          "deployment-manager/website", ExternalReceipt: fmt.Sprintf("%s/%d", pipelineResp.PipelineID, artifact.ArtifactID),
				Outcome: releases.ReceiptPublished, ObservedAt: time.Now().UTC(),
			}); err != nil {
				fail(fmt.Sprintf("failed to record publication receipt for %s: %v", artifact.Platform, err))
				return
			}
		}
		if err := o.publishedVersionsRepo.RecordPublish(ctx, record); err != nil {
			fail(fmt.Sprintf("failed to record published version for %s: %v", artifact.Platform, err))
			return
		}
		published = append(published, *record)

		// Advance the per-platform release row so verify sees published state.
		if o.releasesRepo != nil && req.ReleaseID != "" {
			if err := o.releasesRepo.MarkPlatformPublished(ctx, req.ReleaseID, artifact.Platform, artifact.ArtifactID); err != nil {
				fail(fmt.Sprintf("failed to persist published platform %s: %v", artifact.Platform, err))
				return
			}
		}
	}

	if o.releasesRepo != nil && req.ReleaseID != "" && len(published) > 0 {
		if err := o.releasesRepo.UpdateStatus(ctx, req.ReleaseID, releases.StatusPublishing); err != nil {
			fail(fmt.Sprintf("failed to persist publishing status: %v", err))
			return
		}
	}
	if len(published) != len(deployResult.Artifacts) {
		fail(fmt.Sprintf("persisted %d of %d published artifact receipts", len(published), len(deployResult.Artifacts)))
		return
	}

	response.PublishedVersions = published
	o.successStep(step, fmt.Sprintf("published %d artifact(s), version %s", len(published), version))
}

func exactArtifactTargetSet(requested []string, artifacts []PipelineDeployArtifact) bool {
	if len(requested) == 0 || len(requested) != len(artifacts) {
		return false
	}
	want := make(map[string]struct{}, len(requested))
	for _, target := range requested {
		target = strings.TrimSpace(target)
		if target == "" {
			return false
		}
		if _, exists := want[target]; exists {
			return false
		}
		want[target] = struct{}{}
	}
	for _, artifact := range artifacts {
		if _, exists := want[artifact.Platform]; !exists {
			return false
		}
		delete(want, artifact.Platform)
	}
	return len(want) == 0
}

// validateTargetPlatformProjection rejects a governed release whose target set
// maps two distinct architectures onto the same desktop operating system. The
// LPBS download catalog keys one artifact per platform, so collapsing two
// targets would lose an architecture and advertise the wrong bytes. It also
// refuses an unknown target so a release never guesses a machine.
func validateTargetPlatformProjection(platforms []string) error {
	if len(platforms) == 0 {
		return nil
	}
	seen := make(map[string]string, len(platforms))
	for _, target := range platforms {
		target = strings.TrimSpace(target)
		osPlatform, _, err := targetmodel.ProjectDesktopPlatform(target)
		if err != nil {
			return fmt.Errorf("release target %q: %w", target, err)
		}
		if prior, exists := seen[osPlatform]; exists && prior != target {
			return fmt.Errorf("release targets %q and %q both map to desktop platform %q; one architecture per platform is supported", prior, target, osPlatform)
		}
		seen[osPlatform] = target
	}
	return nil
}
