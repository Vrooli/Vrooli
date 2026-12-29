package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"google.golang.org/protobuf/types/known/timestamppb"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/candidateartifact"
)

const (
	CandidateArtifactAudience        = "scenario-authenticator:scenario-to-desktop"
	CandidateArtifactWriteCapability = "scenario-to-desktop:candidate-artifacts:write"
	CandidateArtifactCallerSubject   = "deployment-manager-scenario-to-desktop-candidate-builder"
)

func (s *ConnectService) MaterializeCandidateArtifact(ctx context.Context, req *connect.Request[pipelinev1.MaterializeCandidateArtifactRequest]) (*connect.Response[pipelinev1.MaterializeCandidateArtifactResponse], error) {
	// This principal has only the candidate-artifacts grant. A general
	// desktop write grant does not convey signing authority.
	principal, err := authn.RequireService(ctx)
	if err != nil || principal.Subject != CandidateArtifactCallerSubject || principal.Audience != CandidateArtifactAudience || !slices.Contains(principal.Scopes, CandidateArtifactWriteCapability) {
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
		ProfileRevision: value.GetProfileRevision(), PolicyDigest: value.GetPolicyDigest(), ExpectedLinuxSignerRef: value.GetExpectedLinuxSignerRef(), ExpectedSignerRef: value.GetExpectedSignerRef(), InstallationScopes: value.GetInstallationScopes(),
	}
	if declaration := value.GetCapabilityDeclaration(); declaration != nil {
		intent.CapabilityDeclaration = &artifactcustody.CapabilityDeclaration{SupportOwner: declaration.GetSupportOwner(), IncidentOwner: declaration.GetIncidentOwner(), CustomerContact: declaration.GetCustomerContact(), ReleaseAuthority: declaration.GetReleaseAuthority(), RollbackAuthority: declaration.GetRollbackAuthority(), DegradedModeAuthority: declaration.GetDegradedModeAuthority()}
	}
	var result candidateartifact.Result
	q := req.Msg.GetQualification()
	if q != nil || req.Msg.GetRetainedObjectId() != "" {
		if q == nil || len(q.GetTargets()) != 1 || req.Msg.GetRetainedObjectId() == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a retained object and one qualification target are required"))
		}
		result, err = s.candidateArtifacts.BindQualification(intent, req.Msg.GetRetainedObjectId(), artifactcustody.QualificationIdentity{
			Scenario: q.GetScenario(), ProfileID: q.GetProfileId(), CandidateCommit: q.GetCandidateCommit(),
			ArtifactManifestDigest: q.GetArtifactManifestDigest(), Target: q.GetTargets()[0], Channel: q.GetChannel(),
			PolicyVersion: q.GetPolicyVersion(), CandidateID: q.GetCandidateId(), DestinationRevisionID: q.GetDestinationRevisionId(),
			AuthorizationEpoch: q.GetAuthorizationEpoch(),
		})
	} else {
		result, err = s.candidateArtifacts.Materialize(ctx, intent)
	}
	if err != nil {
		code := connect.CodeFailedPrecondition
		switch {
		case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
			code = connect.CodeCanceled
		case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
			code = connect.CodeDeadlineExceeded
		case connect.CodeOf(err) == connect.CodeUnavailable:
			code = connect.CodeUnavailable
		}
		return nil, connect.NewError(code, fmt.Errorf("materialize candidate artifact: %w", err))
	}
	response := &pipelinev1.MaterializeCandidateArtifactResponse{
		CandidateIntentId:   result.Intent.CandidateIntentID,
		Qualification:       q,
		Intent:              &pipelinev1.CandidateIntent{Scenario: result.Intent.Scenario, ProfileId: result.Intent.ProfileID, CandidateCommit: result.Intent.CandidateCommit, Channel: result.Intent.Channel, PolicyVersion: result.Intent.PolicyVersion, DestinationRevisionId: result.Intent.DestinationRevisionID, AuthorizationEpoch: result.Intent.AuthorizationEpoch, SourceReleaseDigest: result.Intent.SourceReleaseDigest, ProfileRevision: result.Intent.ProfileRevision, PolicyDigest: result.Intent.PolicyDigest, ExpectedLinuxSignerRef: result.Intent.ExpectedLinuxSignerRef, ExpectedSignerRef: result.Intent.ExpectedSignerRef, InstallationScopes: result.Intent.InstallationScopes},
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
		response.Artifacts = append(response.Artifacts, candidateArtifactToProto(&artifact))
	}
	return connect.NewResponse(response), nil
}

// The staging request uses the same signed object identity as materialization.
// Its creation time is optional display metadata, never an authorization input.
func candidateArtifactToProto(a *candidateartifact.Artifact) *pipelinev1.CandidateArtifactRef {
	if a == nil {
		return nil
	}
	out := &pipelinev1.CandidateArtifactRef{
		TargetIdentity: &pipelinev1.CandidateTargetIdentity{Id: a.Target.ID, Platform: a.Target.Platform, Os: a.Target.OS, Architecture: a.Target.Architecture, Format: a.Target.Format},
		ObjectId:       a.ObjectID, Sha256: a.SHA256, Size: a.Size, SignatureDigest: a.SignatureDigest, SignerRef: a.SignerRef,
	}
	if !a.CreatedAt.IsZero() {
		out.CreatedAt = timestamppb.New(a.CreatedAt)
	}
	return out
}

func candidateArtifactFromProto(a *pipelinev1.CandidateArtifactRef) *candidateartifact.Artifact {
	if a == nil {
		return nil
	}
	target := a.GetTargetIdentity()
	out := &candidateartifact.Artifact{
		Target:   candidateartifact.TargetIdentity{ID: target.GetId(), Platform: target.GetPlatform(), OS: target.GetOs(), Architecture: target.GetArchitecture(), Format: target.GetFormat()},
		ObjectID: a.GetObjectId(), SHA256: a.GetSha256(), Size: a.GetSize(), SignatureDigest: a.GetSignatureDigest(), SignerRef: a.GetSignerRef(),
	}
	if a.GetCreatedAt() != nil {
		out.CreatedAt = a.GetCreatedAt().AsTime()
	}
	return out
}
