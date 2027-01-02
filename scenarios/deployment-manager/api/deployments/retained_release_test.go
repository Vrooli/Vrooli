package deployments

import (
	"context"
	"errors"
	"strings"
	"testing"

	"deployment-manager/profiles"
	"deployment-manager/releases"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
)

type retainedTestLedger struct {
	candidateIdentityFake
	releases.CandidateIntentRepository
	intent *releases.CandidateIntentRecord
}

func (f *retainedTestLedger) CandidateIntentForCandidate(context.Context, string) (string, error) {
	return f.intent.ID, nil
}
func (f *retainedTestLedger) GetCandidateIntent(context.Context, string) (*releases.CandidateIntentRecord, error) {
	return f.intent, nil
}

func TestRetainedWindowsReleaseUsesQualifiedBytes(t *testing.T) {
	ctx := t.Context()
	profile := &profiles.Profile{ID: "test-desktop", Scenario: "demo", Version: 3}
	target, err := deliveryramp.DesktopRelease("win-x64", "nsis")
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("1", 64)
	intent := releases.CandidateIntent{ProfileID: profile.ID, Scenario: profile.Scenario, ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version),
		Targets: []releases.TargetIdentity{releases.TargetIdentity(target)}, ExpectedSignerRef: "authenticode:" + strings.Repeat("A", 40), InstallationScopes: []string{"all-users", "current-user"},
		Channel: "stable", PolicyVersion: 6, AuthorizationEpoch: 2, DestinationRevisionID: "destination-test", PolicyDigest: digest, SourceReleaseDigest: strings.Repeat("2", 64), CandidateCommit: strings.Repeat("3", 40)}
	a := releases.CandidateArtifact{Target: intent.Targets[0], SizeBytes: 42, ImmutableRef: "s2d-custody:only-reviewed", Digest: digest, SignatureDigest: "sha512:" + strings.Repeat("d", 128), SignerRef: intent.ExpectedSignerRef}
	inputs := target.BuildInputs(a.SignerRef, intent.InstallationScopes)
	for k, v := range map[string]string{
		"desktop.version": "1.2.3", "desktop.monetization": "null", "desktop.license": "TEST", "desktop.notice_sha256": digest,
		"source.scenario": profile.Scenario, "source.release_digest": intent.SourceReleaseDigest, "source.commit": intent.CandidateCommit, "source.bundle_sha256": strings.Repeat("4", 64),
		"windows.payload_sha256": "sha256:" + strings.Repeat("6", 64), "windows.inventory_sha256": "sha256:" + strings.Repeat("7", 64), "windows.executable_sha256": "sha256:" + strings.Repeat("8", 64), "windows.uninstaller_sha256": "sha256:" + strings.Repeat("9", 64),
		"windows.signed_binaries": "3", "windows.payload_files": "2", "windows.payload_bytes": "2048", "windows.signature_digest": a.SignatureDigest,
	} {
		inputs[k] = v
	}
	c := releases.Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, DependencyLockDigest: digest, PolicyDigest: intent.PolicyDigest, BuildInputs: inputs, Artifacts: []releases.CandidateArtifact{a}}
	id, err := c.Identity()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := c.ArtifactManifestDigest()
	if err != nil {
		t.Fatal(err)
	}
	candidate := &releases.CandidateRecord{ID: id, Candidate: c, ArtifactManifestDigest: manifest}
	store := &retainedTestLedger{intent: &releases.CandidateIntentRecord{ID: "test-intent", CandidateIntent: intent}}
	o := &Orchestrator{releaseIdentity: store}
	request := releases.DeployRequest{ProfileID: profile.ID, ReleaseID: "release-test", CandidateID: id, ArtifactDigest: manifest, GitCommitHash: c.SourceRevision, Platforms: []string{a.Target.ID}, ReleaseVersion: inputs["desktop.version"], AuthorizationEpoch: intent.AuthorizationEpoch, DestinationRevisionID: intent.DestinationRevisionID, ReadinessPolicyVersion: int(intent.PolicyVersion), ReadinessReviewKey: "review-test", Channel: intent.Channel, AuthorizationCheck: func(context.Context) error { return nil }}
	ref, err := o.retainedRelease(ctx, request, profile, candidate)
	if err != nil || ref.GetObjectId() != "only-reviewed" || ref.GetTargetIdentity().GetId() != target.ID || ref.GetSha256() != digest || ref.GetSize() != 42 || ref.GetSignerRef() != a.SignerRef || ref.GetSignatureDigest() != a.SignatureDigest {
		t.Fatalf("wrong signed package: %v %v", ref, err)
	}
	for name, mutate := range map[string]func(*releases.DeployRequest){
		"version":       func(r *releases.DeployRequest) { r.ReleaseVersion = "1.2.4" },
		"target":        func(r *releases.DeployRequest) { r.Platforms = []string{"windows-amd64"} },
		"authorization": func(r *releases.DeployRequest) { r.AuthorizationCheck = nil },
		"epoch":         func(r *releases.DeployRequest) { r.AuthorizationEpoch-- },
		"policy":        func(r *releases.DeployRequest) { r.ReadinessPolicyVersion++ },
	} {
		t.Run(name, func(t *testing.T) {
			r := request
			mutate(&r)
			if _, err := o.retainedRelease(ctx, r, profile, candidate); err == nil {
				t.Fatal("substitution accepted")
			}
		})
	}
	original, err := c.WindowsPackageDigest(a.Target.ID, request.ReleaseVersion)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"desktop.version", "desktop.monetization", "windows.executable_sha256"} {
		before := inputs[key]
		delete(inputs, key)
		if err := intent.ValidateFinalArtifact(c); err == nil {
			t.Fatal("admitted missing release input", key)
		}
		inputs[key] = before
	}
	inputs["windows.payload_sha256"] = "sha256:" + strings.Repeat("f", 64)
	changed, err := c.WindowsPackageDigest(a.Target.ID, request.ReleaseVersion)
	if err != nil || changed == original {
		t.Fatal("altered payload aliased release package", err)
	}
	if _, err := o.retainedRelease(ctx, request, profile, candidate); err == nil {
		t.Fatal("altered payload accepted")
	}
	receipt := &pipelinev1.DeployArtifactResult{TargetId: target.ID, CustodyObjectId: ref.ObjectId, ArtifactId: 7, Sha256: strings.TrimPrefix(digest, "sha256:"), Sha512: strings.Repeat("f", 128), DestinationObject: "fixture://installer"}
	details := &pipelinev1.DeployStageDetails{Artifacts: []*pipelinev1.DeployArtifactResult{receipt}, SourceCommit: intent.CandidateCommit, ReleaseVersion: request.ReleaseVersion, ReleaseId: request.ReleaseID, ReadinessReviewKey: request.ReadinessReviewKey}
	status := pipelineStatusFromProto(&pipelinev1.PipelineStatus{Stages: map[string]*pipelinev1.StageResult{"deploy": {Details: &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Deploy{Deploy: details}}}}})
	provenance, err := ExtractProvenance(status)
	if err != nil || provenance.GitCommitHash != intent.CandidateCommit || provenance.Version != request.ReleaseVersion {
		t.Fatalf("missing retained provenance: %#v %v", provenance, err)
	}
	result, err := ExtractDeployResult(status)
	if err != nil {
		t.Fatal(err)
	}
	promoted := DeployDesktopRequest{RetainedArtifact: ref, ReleaseID: request.ReleaseID, ReadinessReviewKey: request.ReadinessReviewKey}
	if err := checkStagedRelease(promoted, result); err != nil {
		t.Fatal(err)
	}
	result.Artifacts[0].CustodyObjectID = "other"
	if err := checkStagedRelease(promoted, result); err == nil {
		t.Fatal("mismatched object accepted")
	}
	result.Artifacts[0].CustodyObjectID = ref.ObjectId
	result.ReadinessReviewKey = "other"
	if err := checkStagedRelease(promoted, result); err == nil {
		t.Fatal("mismatched review accepted")
	}
	revoked := errors.New("revoked during staging")
	promoted.AuthorizationCheck = func(context.Context) error { return revoked }
	if !errors.Is(checkPromotionAuthority(ctx, promoted), revoked) {
		t.Fatal("revocation ignored")
	}
}
