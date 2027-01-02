package evidence

import (
	"strings"
	"testing"
	"time"

	"deployment-manager/releases"

	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestCurrentDesktopRequiresTheExactRegisteredInstaller(t *testing.T) {
	target := RequiredTarget{Ramp: DesktopRamp, Platform: "desktop", OS: "windows", DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST,
		DeliveryTargetID: "win-x64", Architecture: "amd64", Format: "nsis", InstallationScope: "current-user"}
	artifact := releases.CandidateArtifact{
		Target:       releases.TargetIdentity{ID: "win-x64", Platform: "desktop", OS: "windows", Architecture: "x64", Format: "nsis"},
		ImmutableRef: "s2d-custody:fixture", Digest: "sha256:" + strings.Repeat("a", 64), SizeBytes: 7611,
		SignerRef: "test", SignatureDigest: "sha256:" + strings.Repeat("b", 64)}
	candidate := &releases.CandidateRecord{ID: "candidate-" + strings.Repeat("a", 64), ArtifactManifestDigest: "artifact-manifest-" + strings.Repeat("b", 64), Candidate: releases.Candidate{Artifacts: []releases.CandidateArtifact{artifact}}}
	_, err := DesktopRequirements(candidate, []RequiredTarget{target})
	require.NoError(t, err)
	prior := &commonv1.TargetVerdict{RunId: "prior", CompletedAt: timestamppb.New(time.Unix(1760000000, 0)), Target: &commonv1.EvidenceTarget{
		Ramp: target.Ramp, Platform: target.Platform, Os: target.OS, DeviceKind: target.DeviceKind,
		DeliveryTargetId: target.DeliveryTargetID, Architecture: target.Architecture, Format: target.Format, InstallationScope: target.InstallationScope},
		Disposition: commonv1.Disposition_DISPOSITION_PASSED, EvidenceClass: "release-grade", CandidateId: candidate.ID, ArtifactManifestDigest: candidate.ArtifactManifestDigest}
	for _, kind := range []string{"nsis", "KIND_TARGET", "KIND_MACHINE_ASSERTION", "KIND_BAS_WORKFLOW", "KIND_DESKTOP_RUNTIME"} {
		prior.Refs = append(prior.Refs, &commonv1.EvidenceRef{Producer: target.Ramp, ArtifactId: "proof-" + kind, Kind: kind, Checksum: "sha256:" + strings.Repeat("c", 64), CreatedAt: prior.CompletedAt})
	}
	prior.Refs[0].ArtifactId = artifact.ImmutableRef
	prior.Refs[0].Checksum = artifact.Digest
	prior.Refs[0].SizeBytes = artifact.SizeBytes
	for _, tc := range []struct {
		name, want string
		change     func(*commonv1.TargetVerdict)
	}{
		{"same bytes", "", nil},
		{"wrong OS", "target_identity_mismatch", func(v *commonv1.TargetVerdict) { v.Target.Os = "linux" }},
		{"wrong architecture", "target_identity_mismatch", func(v *commonv1.TargetVerdict) { v.Target.Architecture = "arm64" }},
		{"wrong format", "target_identity_mismatch", func(v *commonv1.TargetVerdict) { v.Target.Format = "msi" }},
		{"other candidate at same commit", "candidate_identity_mismatch", func(v *commonv1.TargetVerdict) { v.CandidateId = "candidate-" + strings.Repeat("d", 64) }},
		{"other manifest", "candidate_manifest_mismatch", func(v *commonv1.TargetVerdict) {
			v.ArtifactManifestDigest = "artifact-manifest-" + strings.Repeat("e", 64)
		}},
		{"other digest", "candidate_artifact_mismatch", func(v *commonv1.TargetVerdict) { v.Refs[0].Checksum = "sha256:" + strings.Repeat("f", 64) }},
		{"other object", "candidate_artifact_mismatch", func(v *commonv1.TargetVerdict) { v.Refs[0].ArtifactId = "other" }},
		{"other size", "candidate_artifact_mismatch", func(v *commonv1.TargetVerdict) { v.Refs[0].SizeBytes++ }},
		{"missing workflow", "target_evidence_invalid", func(v *commonv1.TargetVerdict) { v.Refs[3].Kind = "launch" }},
		{"missing time", "target_evidence_invalid", func(v *commonv1.TargetVerdict) { v.CompletedAt = nil }},
		{"other ramp source", "target_evidence_invalid", func(v *commonv1.TargetVerdict) { v.Refs[1].Producer = "other" }},
		{"advisory", "target_evidence_invalid", func(v *commonv1.TargetVerdict) { v.EvidenceClass = "platform-smoke" }},
		{"failed", "target_evidence_failed", func(v *commonv1.TargetVerdict) { v.Disposition = commonv1.Disposition_DISPOSITION_FAILED }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			latest := proto.Clone(prior).(*commonv1.TargetVerdict)
			latest.RunId = "newer"
			latest.CompletedAt = timestamppb.New(prior.CompletedAt.AsTime().Add(time.Minute))
			if tc.change != nil {
				tc.change(latest)
			}
			got := CurrentDesktop(candidate, artifact, target, []*commonv1.TargetVerdict{latest, prior})
			require.Equal(t, tc.want, got.Reason)
			require.Equal(t, "newer", got.Verdict.GetRunId())
		})
	}
	other := target
	other.InstallationScope = "all-users"
	require.Equal(t, "target_evidence_missing", CurrentDesktop(candidate, artifact, other, []*commonv1.TargetVerdict{prior}).Reason)
	unsigned := artifact
	unsigned.SignerRef = ""
	require.Equal(t, "candidate_artifact_mismatch", CurrentDesktop(candidate, unsigned, target, []*commonv1.TargetVerdict{prior}).Reason)
	missing := artifact
	missing.Target.ID = "win-arm64"
	missing.Target.Architecture = "arm64"
	candidate.Candidate.Artifacts = append(candidate.Candidate.Artifacts, missing)
	_, err = DesktopRequirements(candidate, []RequiredTarget{target})
	require.ErrorContains(t, err, "candidate_target_omitted")
}
