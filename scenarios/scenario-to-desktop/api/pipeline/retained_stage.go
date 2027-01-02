package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/candidateartifact"
	"scenario-to-desktop-api/deploy"
)

const (
	releaseStagerSubject = "deployment-manager-scenario-to-desktop-release-stager"
	releaseStagerScope   = "scenario-to-desktop:release-staging:write"
)

type releaseCustody interface {
	Open(string) (io.ReadCloser, artifactcustody.ArtifactRef, error)
	AssociatePromotion(string, string, string, uint64, string) (artifactcustody.PromotionAssociation, error)
}

func isReleaseStage(config *PipelineConfig) bool {
	return config != nil && config.DeployConfig != nil && config.DeployConfig.ReleaseID != ""
}

// A release decision is rechecked by Deployment Manager at execution time.
// Build permission and user-supplied review fields convey no staging authority.
func authorizeReleaseStage(ctx context.Context, config *PipelineConfig) error {
	if config == nil || config.DeployConfig == nil {
		return nil
	}
	d := config.DeployConfig
	if !isReleaseStage(config) {
		if d.RetainedArtifact != nil || d.CandidateQualification != nil || d.CandidateID != "" || d.DestinationRevisionID != "" || d.AuthorizationEpoch != 0 || d.ReadinessReviewKey != "" {
			return errors.New("release identity requires an approved release operation")
		}
		return nil
	}
	service, err := authn.RequireService(ctx)
	if err != nil || service.Subject != releaseStagerSubject || service.Audience != CandidateArtifactAudience || !slices.Contains(service.Scopes, releaseStagerScope) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("release staging requires the Deployment Manager release stager"))
	}
	return validateRetainedStage(config)
}

func validateRetainedStage(config *PipelineConfig) error {
	if err := validateCandidateQualification(config); err != nil {
		return err
	}
	d := config.DeployConfig
	if !isReleaseStage(config) || strings.TrimSpace(d.ReleaseID) == "" || strings.TrimSpace(d.ReadinessReviewKey) == "" || strings.TrimSpace(d.AppKey) == "" || d.TargetName != "" {
		return errors.New("release staging requires an exact destination and approved review")
	}
	if !slices.Equal(config.Stages, []string{StageDeploy}) || config.ResumeFromStage != "" || config.StopAfterStage != "" || config.IdempotencyKey != "" ||
		config.ArtifactTrustMode != resourcedeployment.ArtifactTrustProduction || config.Sign == nil || *config.Sign || !config.Publish {
		return errors.New("release staging requires only the production deploy stage with signing disabled and explicit staging authority")
	}
	a, q := d.RetainedArtifact, d.CandidateQualification
	if a == nil || q == nil || len(q.Targets) != 1 || q.Targets[0] != a.Target.ID || d.DeploymentManagerProfileID != q.ProfileID ||
		a.ObjectID == "" || a.Size <= 0 || a.SignatureDigest == "" || len(config.ExpectedArtifactDigests) != 1 || !strings.HasPrefix(a.SHA256, "sha256:") ||
		a.SHA256 != config.ExpectedArtifactDigests[a.Target.ID] || strings.TrimSpace(config.Version) == "" {
		return errors.New("release staging requires one retained signed object and exact approved artifact target set")
	}
	if err := deliveryramp.DesktopReleaseTarget(a.Target).ValidateSigner(a.SignerRef); err != nil {
		return err
	}
	if a.Target.OS == "linux" {
		expected := deploy.AppImageSignatureIdentity{SignerRef: a.SignerRef, Digest: a.SignatureDigest}
		if len(d.AppImageSignatures) != 1 || d.AppImageSignatures[a.Target.ID] != expected {
			return errors.New("Linux staging requires the approved detached signature")
		}
	} else if len(d.AppImageSignatures) != 0 {
		return errors.New("an AppImage signature cannot qualify this package")
	}
	return nil
}

// Only the object bound during candidate materialization may be opened here.
// Never select a later build from a working tree or accept an uploaded path.
func (s *DeployStage) retainedUpload(ctx context.Context, config *PipelineConfig) (*deploy.UploadRequest, io.Closer, error) {
	if err := authorizeReleaseStage(ctx, config); err != nil {
		return nil, nil, err
	}
	if s.custody == nil {
		return nil, nil, errors.New("release artifact custody is unavailable")
	}
	d := config.DeployConfig
	a, q := d.RetainedArtifact, d.CandidateQualification
	f, r, err := s.custody.Open(a.ObjectID)
	if err != nil {
		return nil, nil, fmt.Errorf("open approved installer in custody: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
		}
	}()
	expected := artifactcustody.QualificationIdentity{
		Scenario: q.Scenario, ProfileID: q.ProfileID, CandidateCommit: q.CandidateCommit, ArtifactManifestDigest: q.ArtifactManifestDigest,
		Target: a.Target.ID, Channel: q.Channel, PolicyVersion: q.PolicyVersion, CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, AuthorizationEpoch: q.AuthorizationEpoch,
	}
	if r.Prebuild == nil || len(r.Prebuild.Targets) != 1 || r.ObjectID != a.ObjectID || r.Qualification != expected || r.SourceCommit != q.CandidateCommit || r.Target != a.Target.ID ||
		r.SHA256 != a.SHA256 || r.Size != a.Size || r.SignerRef != a.SignerRef || r.SignatureDigest != a.SignatureDigest ||
		!r.SignatureMatches() || r.Prebuild.Targets[0] != a.Target {
		return nil, nil, errors.New("retained signed object differs from the approved candidate, destination or policy")
	}
	inputs := r.Prebuild.SourceBuildIdentity.BuildInputs
	if err := deliveryramp.CheckDesktopEvidence(a.Target.OS, a.SignatureDigest, inputs); err != nil {
		return nil, nil, err
	}
	if inputs["desktop.version"] != config.Version {
		return nil, nil, errors.New("release version differs from the retained desktop package")
	}
	if r.SourceReleaseDigest == "" || r.Prebuild.SourceReleaseDigest != r.SourceReleaseDigest ||
		inputs["source.release_digest"] != r.SourceReleaseDigest || inputs["source.commit"] != r.SourceCommit ||
		inputs["source.scenario"] != q.Scenario || strings.TrimSpace(inputs["source.bundle_sha256"]) == "" {
		return nil, nil, errors.New("retained candidate source provenance is incomplete or inconsistent")
	}
	if err := candidateartifact.VerifyPublisherNoticeSource(ctx, s.sourceProvider, q.Scenario, q.CandidateCommit, r.SourceReleaseDigest, inputs); err != nil {
		return nil, nil, fmt.Errorf("verify retained publisher notice against pinned source: %w", err)
	}
	reader, ok := f.(io.ReaderAt)
	if !ok {
		return nil, nil, errors.New("approved desktop custody requires a seekable object")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	keep = true
	return &deploy.UploadRequest{Platform: a.Target.ID, Retained: &deploy.RetainedArtifact{Bytes: reader, Ref: r}}, f, nil
}
