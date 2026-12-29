package transport

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"deployment-manager/releases"

	"connectrpc.com/connect"

	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"google.golang.org/protobuf/proto"
)

func candidateIntentForDesktop(intent releases.CandidateIntent) (*pipelinev1.CandidateIntent, error) {
	canonical, err := intent.Canonical()
	if err != nil {
		return nil, err
	}
	targets := make([]*pipelinev1.CandidateTargetIdentity, 0, len(canonical.Targets))
	for _, target := range canonical.Targets {
		targets = append(targets, &pipelinev1.CandidateTargetIdentity{Id: target.ID, Platform: target.Platform, Os: target.OS, Architecture: target.Architecture, Format: target.Format})
	}
	var declaration *pipelinev1.CandidateCapabilityDeclaration
	if canonical.CapabilityDeclaration != nil {
		d := canonical.CapabilityDeclaration
		declaration = &pipelinev1.CandidateCapabilityDeclaration{SupportOwner: d.SupportOwner, IncidentOwner: d.IncidentOwner, CustomerContact: d.CustomerContact, ReleaseAuthority: d.ReleaseAuthority, RollbackAuthority: d.RollbackAuthority, DegradedModeAuthority: d.DegradedModeAuthority}
	}
	return &pipelinev1.CandidateIntent{Scenario: canonical.Scenario, ProfileId: canonical.ProfileID, CandidateCommit: canonical.CandidateCommit,
		Targets: targets, Channel: canonical.Channel, PolicyVersion: int32(canonical.PolicyVersion), DestinationRevisionId: canonical.DestinationRevisionID,
		AuthorizationEpoch: canonical.AuthorizationEpoch, SourceReleaseDigest: canonical.SourceReleaseDigest, ProfileRevision: canonical.ProfileRevision,
		ExpectedLinuxSignerRef: canonical.ExpectedLinuxSignerRef, ExpectedSignerRef: canonical.ExpectedSignerRef, InstallationScopes: canonical.InstallationScopes, PolicyDigest: canonical.PolicyDigest,
		CapabilityDeclaration: declaration}, nil
}

func finalizeCandidateIntent(record *releases.CandidateIntentRecord, response *pipelinev1.MaterializeCandidateArtifactResponse) (releases.Candidate, error) {
	if record == nil || response == nil {
		return releases.Candidate{}, fmt.Errorf("candidate intent and materialization response are required")
	}
	intent := record.CandidateIntent

	if err := verifyIntent(record, response); err != nil {
		return releases.Candidate{}, err
	}
	if err := verifySource(intent, response); err != nil {
		return releases.Candidate{}, err
	}
	artifacts, err := signedArtifacts(intent, response)
	if err != nil {
		return releases.Candidate{}, err
	}
	build := response.GetSourceBuildIdentity()
	result, err := (releases.Candidate{
		SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision,
		BuildInputs: build.GetBuildInputs(), DependencyLockDigest: build.GetDependencyLockDigest(),
		PolicyDigest: intent.PolicyDigest, CapabilityDeclaration: intent.CapabilityDeclaration, Artifacts: artifacts,
	}).Canonical()
	if err != nil {
		return releases.Candidate{}, err
	}
	if err := intent.ValidateFinalArtifact(result); err != nil {
		return releases.Candidate{}, err
	}
	return result, nil
}

func signedArtifacts(intent releases.CandidateIntent, response *pipelinev1.MaterializeCandidateArtifactResponse) ([]releases.CandidateArtifact, error) {
	byTarget, err := indexArtifacts(intent, response)
	if err != nil {
		return nil, err
	}
	artifacts := make([]releases.CandidateArtifact, 0, len(intent.Targets))
	for _, target := range intent.Targets {
		ref := byTarget[target]
		if ref == nil {
			return nil, fmt.Errorf("scenario-to-desktop omitted intended target %q", target.ID)
		}
		if !signedArtifact(ref, intent.SignerRef()) {
			return nil, fmt.Errorf("scenario-to-desktop artifact for target %q has incomplete bytes or signing identity", target.ID)
		}
		artifacts = append(artifacts, releases.CandidateArtifact{
			Target: target, ImmutableRef: custodyPrefix + ref.GetObjectId(), Digest: ref.GetSha256(),
			SizeBytes: ref.GetSize(), SignatureDigest: ref.GetSignatureDigest(), SignerRef: ref.GetSignerRef(),
		})
	}
	if intent.ProfileID == releases.CloudA2ProfileID {
		bundle := response.GetSource().GetBundleSha256()
		if len(artifacts) != 1 || artifacts[0].Target.Format != "tar.gz" || artifacts[0].Digest != "sha256:"+bundle ||
			response.GetSourceBuildIdentity().GetBuildInputs()["cloud_bundle_sha256"] != bundle {
			return nil, fmt.Errorf("the signed Web Console staging artifact differs from the exact cloud bundle")
		}
	}
	return artifacts, nil
}

func verifyIntent(record *releases.CandidateIntentRecord, response *pipelinev1.MaterializeCandidateArtifactResponse) error {
	intent := record.CandidateIntent
	if response.GetCandidateIntentId() != record.ID {
		return fmt.Errorf("scenario-to-desktop echoed candidate intent ID %q, expected %q", response.GetCandidateIntentId(), record.ID)
	}
	wantIntent, err := candidateIntentForDesktop(intent)
	if err != nil {
		return err
	}
	if !proto.Equal(wantIntent, response.GetIntent()) {
		return fmt.Errorf("scenario-to-desktop echoed a different candidate intent")
	}
	return nil
}

func verifySource(intent releases.CandidateIntent, response *pipelinev1.MaterializeCandidateArtifactResponse) error {
	source := response.GetSource()
	if source == nil || source.GetReleaseDigest() != intent.SourceReleaseDigest || source.GetSourceCommit() != intent.CandidateCommit || source.GetSourceSnapshot() != "pinned-git-commit" || !isDigest(source.GetSourceContentManifestSha256()) || !isDigest(source.GetBundleSha256()) {
		return fmt.Errorf("scenario-to-desktop source provenance does not match the exact candidate intent")
	}
	return verifyBuildInputs(intent, source.GetBundleSha256(), response.GetSourceBuildIdentity())
}

func verifyBuildInputs(intent releases.CandidateIntent, bundle string, buildIdentity *pipelinev1.CandidateBuildIdentity) error {
	if buildIdentity == nil || !isDigest(strings.TrimPrefix(buildIdentity.GetDependencyLockDigest(), "sha256:")) || len(buildIdentity.GetBuildInputs()) == 0 {
		return fmt.Errorf("scenario-to-desktop omitted source-derived dependency lock or build inputs")
	}
	inputs := buildIdentity.GetBuildInputs()
	if inputs["source.scenario"] != intent.Scenario || inputs["source.commit"] != intent.CandidateCommit || inputs["source.release_digest"] != intent.SourceReleaseDigest || inputs["source.bundle_sha256"] != bundle {
		return fmt.Errorf("scenario-to-desktop build inputs differ from the requested app, source or signer")
	}
	if intent.ExpectedSignerRef == "" && (inputs["linux_signer_ref"] != intent.ExpectedLinuxSignerRef || inputs["signer_ref"] != "") {
		return fmt.Errorf("scenario-to-desktop build inputs differ from the requested Linux signer")
	}
	return nil
}

func indexArtifacts(intent releases.CandidateIntent, response *pipelinev1.MaterializeCandidateArtifactResponse) (map[releases.TargetIdentity]*pipelinev1.CandidateArtifactRef, error) {
	if len(response.GetArtifacts()) != len(intent.Targets) {
		return nil, fmt.Errorf("scenario-to-desktop returned %d artifacts for %d intended targets", len(response.GetArtifacts()), len(intent.Targets))
	}
	byTarget := make(map[releases.TargetIdentity]*pipelinev1.CandidateArtifactRef, len(response.GetArtifacts()))
	for _, ref := range response.GetArtifacts() {
		target := ref.GetTargetIdentity()
		if target == nil {
			return nil, fmt.Errorf("scenario-to-desktop returned an artifact without target identity")
		}
		key := releases.TargetIdentity{ID: target.Id, Platform: target.Platform, OS: target.Os, Architecture: target.Architecture, Format: target.Format}
		if _, exists := byTarget[key]; exists {
			return nil, fmt.Errorf("scenario-to-desktop returned duplicate artifact target %q", key.ID)
		}
		byTarget[key] = ref
	}

	return byTarget, nil
}

func isDigest(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func signedArtifact(ref *pipelinev1.CandidateArtifactRef, expectedSigner string) bool {
	digest, sha256 := strings.CutPrefix(ref.GetSha256(), "sha256:")
	signature, sha512 := strings.CutPrefix(ref.GetSignatureDigest(), "sha512:")
	return sha256 && isDigest(digest) && sha512 && len(signature) == 128 && strings.Trim(signature, "0123456789abcdef") == "" &&
		ref.GetObjectId() != "" && !strings.ContainsAny(ref.GetObjectId(), "/\\?#") && ref.GetSize() > 0 && ref.GetSignerRef() == expectedSigner
}

func candidateOwnerError(err error) error {
	switch code := connect.CodeOf(err); code {
	case connect.CodeFailedPrecondition, connect.CodeInvalidArgument, connect.CodePermissionDenied, connect.CodeDeadlineExceeded, connect.CodeCanceled:
		return connect.NewError(code, err)
	default:
		return connect.NewError(connect.CodeUnavailable, err)
	}
}

// A prebuild has no final candidate ID. Record it in custody only after
// computing it from the returned bytes. Retrying this call must never build.
func (s releasesService) bindRetainedCandidate(ctx context.Context, record *releases.CandidateRecord, materialized *pipelinev1.MaterializeCandidateArtifactResponse) error {
	if record == nil || len(materialized.GetArtifacts()) != 1 {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("one finalized artifact is required for qualification"))
	}
	a := materialized.GetArtifacts()[0]
	intent := materialized.GetIntent()
	q := &pipelinev1.CandidateQualificationBinding{
		Scenario: intent.GetScenario(), ProfileId: intent.GetProfileId(), CandidateCommit: intent.GetCandidateCommit(),
		ArtifactManifestDigest: record.ArtifactManifestDigest, Targets: []string{a.GetTargetIdentity().GetId()},
		Channel: intent.GetChannel(), PolicyVersion: intent.GetPolicyVersion(), CandidateId: record.ID,
		DestinationRevisionId: intent.GetDestinationRevisionId(), AuthorizationEpoch: intent.GetAuthorizationEpoch(),
	}
	expected := proto.Clone(materialized).(*pipelinev1.MaterializeCandidateArtifactResponse)
	expected.Qualification = q
	response, err := s.candidateMaterializer.MaterializeCandidateArtifact(ctx, &pipelinev1.MaterializeCandidateArtifactRequest{
		CandidateIntentId: materialized.GetCandidateIntentId(), Intent: intent, RetainedObjectId: a.GetObjectId(), Qualification: q,
	})
	if err != nil {
		return candidateOwnerError(err)
	}
	if !proto.Equal(expected, response) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("scenario-to-desktop did not confirm qualification for this exact retained artifact"))
	}
	return nil
}
