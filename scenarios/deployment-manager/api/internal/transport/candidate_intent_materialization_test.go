package transport

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
)

func TestStagingQualificationRequiresTheExactCloudBytesAndCustodyConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*candidateMaterializerFake)
		ok     bool
	}{
		{"confirmed", func(*candidateMaterializerFake) {}, true},
		{"wrong app", func(f *candidateMaterializerFake) {
			f.response.SourceBuildIdentity.BuildInputs["source.scenario"] = "landing-page-business-suite"
		}, false},
		{"wrong bytes", func(f *candidateMaterializerFake) {
			f.response.Artifacts[0].Sha256 = "sha256:" + strings.Repeat("a", 64)
		}, false},
		{"wrong cloud input", func(f *candidateMaterializerFake) {
			f.response.SourceBuildIdentity.BuildInputs["cloud_bundle_sha256"] = strings.Repeat("a", 64)
		}, false},
		{"missing artifact", func(f *candidateMaterializerFake) { f.response.Artifacts[0] = nil }, false},
		{"wrong target", func(f *candidateMaterializerFake) {
			f.response.Artifacts[0].TargetIdentity = &pipelinev1.CandidateTargetIdentity{Id: "linux-x64", Platform: "linux", Os: "linux", Architecture: "x64", Format: "appimage"}
		}, false},
		{"absent signature", func(f *candidateMaterializerFake) { f.response.Artifacts[0].SignatureDigest = "" }, false},
		{"malformed signature", func(f *candidateMaterializerFake) {
			f.response.Artifacts[0].SignatureDigest = "sha512:" + strings.Repeat("d", 63) + "Z" + strings.Repeat("e", 64)
		}, false},
		{"owner ignored qualification", func(f *candidateMaterializerFake) { f.ignoreBinding = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			repo := &releaseIdentityFake{}
			record, err := repo.RegisterCandidateIntent(ctx, releases.CandidateIntent{
				Scenario: "web-console", ProfileID: releases.CloudA2ProfileID, CandidateCommit: strings.Repeat("a", 40),
				ProfileRevision: "revision", ExpectedLinuxSignerRef: "gpg:fixture", PolicyDigest: "sha256:policy", PolicyVersion: 4,
				Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "tar.gz"}},
				Channel: "staging", DestinationRevisionID: "destination", AuthorizationEpoch: 1, SourceReleaseDigest: strings.Repeat("a", 64),
			})
			if err != nil {
				t.Fatal(err)
			}
			intent, err := candidateIntentForDesktop(record.CandidateIntent)
			if err != nil {
				t.Fatal(err)
			}
			bundle := strings.Repeat("b", 64)
			owner := &candidateMaterializerFake{response: &pipelinev1.MaterializeCandidateArtifactResponse{
				Intent:              intent,
				Source:              &pipelinev1.CandidateSourceProvenance{ReleaseDigest: record.SourceReleaseDigest, SourceCommit: record.CandidateCommit, SourceSnapshot: "pinned-git-commit", SourceContentManifestSha256: strings.Repeat("f", 64), BundleSha256: bundle},
				SourceBuildIdentity: &pipelinev1.CandidateBuildIdentity{DependencyLockDigest: "sha256:" + strings.Repeat("c", 64), BuildInputs: map[string]string{"source.scenario": record.Scenario, "source.commit": record.CandidateCommit, "source.release_digest": record.SourceReleaseDigest, "source.bundle_sha256": bundle, "cloud_bundle_sha256": bundle, "linux_signer_ref": record.ExpectedLinuxSignerRef}},
				Artifacts:           []*pipelinev1.CandidateArtifactRef{{TargetIdentity: intent.Targets[0], ObjectId: "object", Sha256: "sha256:" + bundle, Size: 321, SignatureDigest: "sha512:" + strings.Repeat("d", 128), SignerRef: record.ExpectedLinuxSignerRef}},
			}}
			tc.mutate(owner)
			svc := releasesService{(&Handler{}).WithReleaseIdentityRepository(repo).WithCandidateArtifactMaterializer(owner).WithCandidateIntentValidator(func(context.Context, releases.CandidateIntent) error { return nil })}
			_, err = svc.materializeIntent(ctx, repo, record)
			if tc.ok {
				if err != nil || repo.boundCandidate == "" || repo.boundCandidate != owner.bound.GetQualification().GetCandidateId() {
					t.Fatalf("missing confirmation: %v", err)
				}
			} else if connect.CodeOf(err) != connect.CodeFailedPrecondition || repo.boundCandidate != "" {
				t.Fatalf("invalid response finalized candidate %s: %v", repo.boundCandidate, err)
			}
		})
	}
}

func TestCandidateOwnerErrorRetainsActionableCode(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeFailedPrecondition, connect.CodePermissionDenied, connect.CodeCanceled, connect.CodeDeadlineExceeded} {
		if got := connect.CodeOf(candidateOwnerError(connect.NewError(code, context.Canceled))); got != code {
			t.Fatalf("lost owner code %s, got %s", code, got)
		}
	}
}
