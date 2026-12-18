package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"google.golang.org/protobuf/types/known/timestamppb"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/candidateartifact"
)

const (
	CandidateArtifactWriteCapability = "scenario-to-desktop:write"
	CandidateArtifactCallerSubject   = "deployment-manager-scenario-to-desktop-candidate-builder"
)

func (s *ConnectService) MaterializeCandidateArtifact(ctx context.Context, req *connect.Request[pipelinev1.MaterializeCandidateArtifactRequest]) (*connect.Response[pipelinev1.MaterializeCandidateArtifactResponse], error) {
	principal, err := authn.RequireCapability(ctx, CandidateArtifactWriteCapability)
	if err != nil || principal.Kind != identity.ActorService || principal.Subject != CandidateArtifactCallerSubject {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("candidate artifact materialization requires the Deployment Manager service principal"))
	}
	if s.candidateArtifacts == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("S2D candidate artifact materializer is unavailable"))
	}
	if req == nil || req.Msg == nil || req.Msg.GetIntent() == nil || strings.TrimSpace(req.Msg.GetCandidateIntentId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("candidate intent ID and immutable intent are required"))
	}
	value := req.Msg.GetIntent()
	targets := make([]candidateartifact.TargetIdentity, 0, len(value.GetTargets()))
	for _, target := range value.GetTargets() {
		targets = append(targets, candidateartifact.TargetIdentity{ID: target.GetId(), Platform: target.GetPlatform(), OS: target.GetOs(), Architecture: target.GetArchitecture(), Format: target.GetFormat()})
	}
	intent := candidateartifact.CandidateIntent{
		CandidateIntentID: req.Msg.GetCandidateIntentId(), Scenario: value.GetScenario(), ProfileID: value.GetProfileId(),
		CandidateCommit: value.GetCandidateCommit(), Targets: targets, Channel: value.GetChannel(),
		PolicyVersion: value.GetPolicyVersion(), DestinationRevisionID: value.GetDestinationRevisionId(),
		AuthorizationEpoch: value.GetAuthorizationEpoch(), SourceReleaseDigest: value.GetSourceReleaseDigest(),
		ProfileRevision: value.GetProfileRevision(), PolicyDigest: value.GetPolicyDigest(), ExpectedLinuxSignerRef: value.GetExpectedLinuxSignerRef(),
	}
	if declaration := value.GetCapabilityDeclaration(); declaration != nil {
		intent.CapabilityDeclaration = &artifactcustody.CapabilityDeclaration{SupportOwner: declaration.GetSupportOwner(), IncidentOwner: declaration.GetIncidentOwner(), CustomerContact: declaration.GetCustomerContact(), ReleaseAuthority: declaration.GetReleaseAuthority(), RollbackAuthority: declaration.GetRollbackAuthority(), DegradedModeAuthority: declaration.GetDegradedModeAuthority()}
	}
	result, err := s.candidateArtifacts.Materialize(ctx, intent)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("materialize candidate artifact: %w", err))
	}
	response := &pipelinev1.MaterializeCandidateArtifactResponse{
		CandidateIntentId:   result.Intent.CandidateIntentID,
		Intent:              &pipelinev1.CandidateIntent{Scenario: result.Intent.Scenario, ProfileId: result.Intent.ProfileID, CandidateCommit: result.Intent.CandidateCommit, Channel: result.Intent.Channel, PolicyVersion: result.Intent.PolicyVersion, DestinationRevisionId: result.Intent.DestinationRevisionID, AuthorizationEpoch: result.Intent.AuthorizationEpoch, SourceReleaseDigest: result.Intent.SourceReleaseDigest, ProfileRevision: result.Intent.ProfileRevision, PolicyDigest: result.Intent.PolicyDigest, ExpectedLinuxSignerRef: result.Intent.ExpectedLinuxSignerRef},
		Source:              &pipelinev1.CandidateSourceProvenance{ReleaseDigest: result.Source.ReleaseDigest, SourceCommit: result.Source.SourceCommit, SourceSnapshot: result.Source.SourceSnapshot, SourceContentManifestSha256: result.Source.SourceContentManifestSHA256, BundleSha256: result.Source.BundleSHA256},
		SourceBuildIdentity: &pipelinev1.CandidateBuildIdentity{DependencyLockDigest: result.SourceBuildIdentity.DependencyLockDigest, BuildInputs: result.SourceBuildIdentity.BuildInputs},
	}
	for _, target := range result.Intent.Targets {
		response.Intent.Targets = append(response.Intent.Targets, &pipelinev1.CandidateTargetIdentity{Id: target.ID, Platform: target.Platform, Os: target.OS, Architecture: target.Architecture, Format: target.Format})
	}
	if declaration := result.Intent.CapabilityDeclaration; declaration != nil {
		response.Intent.CapabilityDeclaration = &pipelinev1.CandidateCapabilityDeclaration{SupportOwner: declaration.SupportOwner, IncidentOwner: declaration.IncidentOwner, CustomerContact: declaration.CustomerContact, ReleaseAuthority: declaration.ReleaseAuthority, RollbackAuthority: declaration.RollbackAuthority, DegradedModeAuthority: declaration.DegradedModeAuthority}
	}
	for _, artifact := range result.Artifacts {
		response.Artifacts = append(response.Artifacts, &pipelinev1.CandidateArtifactRef{TargetIdentity: &pipelinev1.CandidateTargetIdentity{Id: artifact.Target.ID, Platform: artifact.Target.Platform, Os: artifact.Target.OS, Architecture: artifact.Target.Architecture, Format: artifact.Target.Format}, ObjectId: artifact.ObjectID, Sha256: artifact.SHA256, Size: artifact.Size, CreatedAt: timestamppb.New(artifact.CreatedAt), SignatureDigest: artifact.SignatureDigest, SignerRef: artifact.SignerRef})
	}
	return connect.NewResponse(response), nil
}
