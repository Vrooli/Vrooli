package deployments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"deployment-manager/profiles"
	"deployment-manager/releases"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
)

// A desktop release is a transfer of the object already signed and qualified
// for this decision. Neither a path nor an independently rebuilt package can
// replace the retained object.
func (o *Orchestrator) retainedRelease(ctx context.Context, req releases.DeployRequest, profile *profiles.Profile, record *releases.CandidateRecord) (*pipelinev1.CandidateArtifactRef, error) {
	repo, ok := o.releaseIdentity.(releases.CandidateIntentRepository)
	if !ok || record == nil || record.ID != req.CandidateID || profile == nil || profile.ID != req.ProfileID ||
		req.AuthorizationCheck == nil || req.ReadinessReviewKey == "" || req.ReadinessPolicyVersion <= 0 || len(req.Platforms) != 1 {
		return nil, errors.New("desktop release requires a registered intent and current authority for one exact target")
	}
	id, err := record.Candidate.Identity()
	if err != nil || id != record.ID {
		return nil, errors.New("candidate identity changed since review")
	}
	manifest, err := record.Candidate.ArtifactManifestDigest()
	if err != nil || manifest != req.ArtifactDigest || manifest != record.ArtifactManifestDigest {
		return nil, errors.New("candidate artifact manifest changed since review")
	}
	intentID, err := repo.CandidateIntentForCandidate(ctx, record.ID)
	if err != nil || intentID == "" {
		return nil, errors.New("no signed intent bound to this package")
	}
	intent, err := repo.GetCandidateIntent(ctx, intentID)
	if err != nil || intent == nil || intent.ID != intentID || intent.ProfileID != req.ProfileID || intent.Scenario != profile.Scenario ||
		intent.ProfileRevision != releases.CurrentProfileRevision(profile.ID, profile.Version) || intent.CandidateCommit != req.GitCommitHash ||
		intent.Channel != req.Channel || intent.DestinationRevisionID != req.DestinationRevisionID || intent.AuthorizationEpoch != req.AuthorizationEpoch ||
		int(intent.PolicyVersion) != req.ReadinessPolicyVersion {
		return nil, errors.New("release no longer matches the signed profile, source, destination and review epoch")
	}
	if err := intent.ValidateFinalArtifact(record.Candidate); err != nil {
		return nil, err
	}
	a := record.Candidate.Artifacts[0]
	if a.Target.Format == "tar.gz" || a.Target.ID != req.Platforms[0] || req.ReleaseVersion == "" || record.Candidate.BuildInputs["desktop.version"] != req.ReleaseVersion || record.Candidate.BuildInputs["desktop.monetization"] == "" {
		return nil, errors.New("release requires the retained installer for this version, target and source policy")
	}
	return &pipelinev1.CandidateArtifactRef{
		TargetIdentity: &pipelinev1.CandidateTargetIdentity{Id: a.Target.ID, Platform: a.Target.Platform, Os: a.Target.OS, Architecture: a.Target.Architecture, Format: a.Target.Format},
		ObjectId:       strings.TrimPrefix(a.ImmutableRef, "s2d-custody:"), Sha256: a.Digest, Size: a.SizeBytes, SignatureDigest: a.SignatureDigest, SignerRef: a.SignerRef,
	}, nil
}

// A completed pipeline alone does not identify the bytes or release it staged.
// Refuse to promote any result which cannot be joined to the reviewed object.
func checkStagedRelease(req DeployDesktopRequest, result *PipelineDeployResult) error {
	expected := req.RetainedArtifact
	if expected == nil || result == nil || len(result.Artifacts) != 1 || result.ReleaseID != req.ReleaseID || result.ReadinessReviewKey != req.ReadinessReviewKey {
		return errors.New("staging did not return the reviewed release identity")
	}
	got := result.Artifacts[0]
	if got.Platform != expected.GetTargetIdentity().GetId() || expected.GetObjectId() == "" || got.CustodyObjectID != expected.ObjectId ||
		"sha256:"+got.SHA256 != expected.Sha256 || got.ArtifactID <= 0 || got.DestinationObject == "" || len(got.SHA512) != 128 || strings.Trim(got.SHA512, "0123456789abcdef") != "" {
		return fmt.Errorf("staged %q receipt differs from the approved package", got.Platform)
	}
	return nil
}

func checkPromotionAuthority(ctx context.Context, req DeployDesktopRequest) error {
	if req.AuthorizationCheck == nil {
		return errors.New("release promotion requires current authority")
	}
	if err := req.AuthorizationCheck(ctx); err != nil {
		return fmt.Errorf("current release authorization failed after staging: %w", err)
	}
	return nil
}
