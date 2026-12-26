package transport

import (
	"fmt"
	"strings"

	"deployment-manager/releases"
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
		ExpectedLinuxSignerRef: canonical.ExpectedLinuxSignerRef, PolicyDigest: canonical.PolicyDigest,
		CapabilityDeclaration: declaration}, nil
}

func candidateIntentsEqual(want, got *pipelinev1.CandidateIntent) bool {
	return want != nil && got != nil && proto.Equal(want, got)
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
	byTarget, err := indexArtifacts(intent, response)
	if err != nil {
		return releases.Candidate{}, err
	}
	buildIdentity := response.GetSourceBuildIdentity()
	artifacts := make([]releases.CandidateArtifact, 0, len(intent.Targets))
	expectedSigner := strings.TrimSpace(intent.ExpectedLinuxSignerRef)
	if expectedSigner == "" {
		return releases.Candidate{}, fmt.Errorf("candidate intent must declare build_inputs.linux_signer_ref")
	}
	for _, target := range intent.Targets {
		key := targetKey(&pipelinev1.CandidateTargetIdentity{Id: target.ID, Platform: target.Platform, Os: target.OS, Architecture: target.Architecture, Format: target.Format})
		ref := byTarget[key]
		if ref == nil {
			return releases.Candidate{}, fmt.Errorf("scenario-to-desktop omitted intended target %q", target.ID)
		}
		if !signedArtifact(ref, expectedSigner) {
			return releases.Candidate{}, fmt.Errorf("scenario-to-desktop artifact for target %q has incomplete bytes or signing identity", target.ID)
		}
		artifacts = append(artifacts, releases.CandidateArtifact{Target: target, ImmutableRef: "s2d-custody:" + ref.GetObjectId(), Digest: ref.GetSha256(), SizeBytes: ref.GetSize(), SignatureDigest: ref.GetSignatureDigest(), SignerRef: ref.GetSignerRef()})
	}
	return (releases.Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: buildIdentity.GetBuildInputs(),
		DependencyLockDigest: buildIdentity.GetDependencyLockDigest(), PolicyDigest: intent.PolicyDigest, CapabilityDeclaration: intent.CapabilityDeclaration, Artifacts: artifacts}).Canonical()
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
	if !candidateIntentsEqual(wantIntent, response.GetIntent()) {
		return fmt.Errorf("scenario-to-desktop echoed a different candidate intent")
	}
	return nil
}

func verifySource(intent releases.CandidateIntent, response *pipelinev1.MaterializeCandidateArtifactResponse) error {
	source := response.GetSource()
	if source == nil || source.GetReleaseDigest() != intent.SourceReleaseDigest || source.GetSourceCommit() != intent.CandidateCommit || source.GetSourceSnapshot() != "pinned-git-commit" || !isDigest(source.GetSourceContentManifestSha256()) || !isDigest(source.GetBundleSha256()) {
		return fmt.Errorf("scenario-to-desktop source provenance does not match the exact candidate intent")
	}
	buildIdentity := response.GetSourceBuildIdentity()
	if buildIdentity == nil || strings.TrimSpace(buildIdentity.GetDependencyLockDigest()) == "" || len(buildIdentity.GetBuildInputs()) == 0 {
		return fmt.Errorf("scenario-to-desktop omitted source-derived dependency lock or build inputs")
	}
	return nil
}

func indexArtifacts(intent releases.CandidateIntent, response *pipelinev1.MaterializeCandidateArtifactResponse) (map[string]*pipelinev1.CandidateArtifactRef, error) {
	if len(response.GetArtifacts()) != len(intent.Targets) {
		return nil, fmt.Errorf("scenario-to-desktop returned %d artifacts for %d intended targets", len(response.GetArtifacts()), len(intent.Targets))
	}
	byTarget := make(map[string]*pipelinev1.CandidateArtifactRef, len(response.GetArtifacts()))
	for _, ref := range response.GetArtifacts() {
		if ref == nil || ref.GetTargetIdentity() == nil {
			return nil, fmt.Errorf("scenario-to-desktop returned an artifact without target identity")
		}
		key := targetKey(ref.GetTargetIdentity())
		if _, exists := byTarget[key]; exists {
			return nil, fmt.Errorf("scenario-to-desktop returned duplicate artifact target %q", ref.GetTargetIdentity().GetId())
		}
		byTarget[key] = ref
	}

	return byTarget, nil
}

func targetKey(target *pipelinev1.CandidateTargetIdentity) string {
	if target == nil {
		return ""
	}
	return strings.Join([]string{target.GetId(), target.GetPlatform(), target.GetOs(), target.GetArchitecture(), target.GetFormat()}, "\x00")
}

func isDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

func isSignatureDigest(value string) bool {
	const prefix = "sha512:"
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+128 {
		return false
	}
	for _, char := range value[len(prefix):] {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

func signedArtifact(ref *pipelinev1.CandidateArtifactRef, expectedSigner string) bool {
	return isDigest(ref.GetSha256()) && ref.GetObjectId() != "" && ref.GetSize() > 0 && isSignatureDigest(ref.GetSignatureDigest()) && ref.GetSignerRef() == expectedSigner
}
