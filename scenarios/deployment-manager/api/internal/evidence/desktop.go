package evidence

import (
	"fmt"
	"strings"

	"deployment-manager/internal/evidence/conformance"
	"deployment-manager/releases"

	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

const DesktopRamp = "scenario-to-desktop"

// RequiredTarget is a profile declaration. The runner and Bridge job belong to
// an observation, never to the profile. Separate installation scopes require
// separate observations of the same final bytes.
type RequiredTarget struct {
	Ramp              string              `json:"ramp"`
	Platform          string              `json:"platform"`
	OS                string              `json:"os"`
	DeviceKind        commonv1.DeviceKind `json:"device_kind"`
	DeliveryTargetID  string              `json:"delivery_target_id,omitempty"`
	Architecture      string              `json:"architecture,omitempty"`
	Format            string              `json:"format,omitempty"`
	InstallationScope string              `json:"installation_scope,omitempty"`
}

func (t RequiredTarget) Matches(actual *commonv1.EvidenceTarget) bool {
	return actual != nil && t.Ramp == actual.Ramp && t.Platform == actual.Platform && t.OS == actual.Os && t.DeviceKind == actual.DeviceKind &&
		t.DeliveryTargetID == actual.DeliveryTargetId && t.Architecture == actual.Architecture && t.Format == actual.Format && t.InstallationScope == actual.InstallationScope
}

func (t RequiredTarget) Validate() error {
	if strings.TrimSpace(t.Ramp) == "" || strings.TrimSpace(t.Platform) == "" || strings.TrimSpace(t.OS) == "" || t.DeviceKind == commonv1.DeviceKind_DEVICE_KIND_UNSPECIFIED {
		return fmt.Errorf("required target is incomplete")
	}
	if t.Ramp != DesktopRamp {
		if t.DeliveryTargetID != "" || t.Architecture != "" || t.Format != "" || t.InstallationScope != "" {
			return fmt.Errorf("delivery coordinates require the desktop ramp")
		}
		return nil
	}
	name, arch, err := targetmodel.ProjectDesktopPlatform(t.DeliveryTargetID)
	if err != nil || arch == "" || arch != t.Architecture || name != t.OS || t.Platform != "desktop" ||
		t.DeviceKind != commonv1.DeviceKind_DEVICE_KIND_HOST || strings.TrimSpace(t.Format) == "" {
		return fmt.Errorf("desktop target requires an exact platform, OS, architecture, delivery target and format")
	}
	if t.OS == targetmodel.DesktopOSWindows {
		if t.InstallationScope != "current-user" && t.InstallationScope != "all-users" {
			return fmt.Errorf("Windows target requires an explicit installation scope")
		}
	} else if t.InstallationScope != "" {
		return fmt.Errorf("unsupported desktop installation scope")
	}
	return nil
}

func (t RequiredTarget) MatchesArtifact(artifact releases.CandidateArtifact) bool {
	identity := artifact.Target
	name, arch, err := targetmodel.ProjectDesktopPlatform(identity.OS + "-" + identity.Architecture)
	return err == nil && identity.ID == t.DeliveryTargetID && identity.Format == t.Format && name == t.OS && arch == t.Architecture &&
		(identity.Platform == t.Platform || identity.Platform == name)
}

func CheckCandidate(record *releases.CandidateRecord, commit, manifest string) error {
	if record == nil || record.ID == "" {
		return fmt.Errorf("candidate_missing")
	}
	if record.Candidate.SourceRevision != commit {
		return fmt.Errorf("candidate_commit_mismatch")
	}
	id, err := record.Candidate.Identity()
	if err != nil || id != record.ID {
		return fmt.Errorf("candidate_identity_mismatch")
	}
	digest, err := record.Candidate.ArtifactManifestDigest()
	if err != nil || digest != record.ArtifactManifestDigest || digest != manifest {
		return fmt.Errorf("candidate_manifest_mismatch")
	}
	return nil
}

// DesktopRequirements checks both directions. Neither an extra installer nor
// a missing profile target can disappear from a release by filtering the list.
func DesktopRequirements(record *releases.CandidateRecord, required []RequiredTarget) (map[string]releases.CandidateArtifact, error) {
	if record == nil {
		return nil, fmt.Errorf("candidate_missing")
	}
	artifacts := make(map[string]releases.CandidateArtifact)
	for _, artifact := range record.Candidate.Artifacts {
		id := artifact.Target.ID
		if _, duplicate := artifacts[id]; duplicate {
			return nil, fmt.Errorf("ambiguous_candidate_target")
		}
		artifacts[id] = artifact
	}
	covered := make(map[string]bool)
	for _, target := range required {
		if target.Ramp != DesktopRamp {
			continue
		}
		if target.Validate() != nil {
			return nil, fmt.Errorf("desktop_target_incomplete")
		}
		if !target.MatchesArtifact(artifacts[target.DeliveryTargetID]) {
			return nil, fmt.Errorf("candidate_target_mismatch")
		}
		covered[target.DeliveryTargetID] = true
	}
	if len(covered) == 0 || len(covered) != len(artifacts) {
		return nil, fmt.Errorf("candidate_target_omitted")
	}
	return artifacts, nil
}

type Observation struct {
	Verdict *commonv1.TargetVerdict
	Reason  string
}

// CurrentDesktop joins the newest observation before checking it. A newer
// failure, different candidate or wrong machine must never uncover an older pass.
func CurrentDesktop(record *releases.CandidateRecord, artifact releases.CandidateArtifact, target RequiredTarget, verdicts []*commonv1.TargetVerdict) Observation {
	for _, v := range verdicts {
		actual := v.GetTarget()
		if actual.GetRamp() != DesktopRamp || actual.GetDeliveryTargetId() != target.DeliveryTargetID || actual.GetInstallationScope() != target.InstallationScope {
			continue
		}
		result := Observation{Verdict: v}
		switch {
		case !target.Matches(actual):
			result.Reason = "target_identity_mismatch"
		case record == nil || v.GetCandidateId() != record.ID:
			result.Reason = "candidate_identity_mismatch"
		case v.GetArtifactManifestDigest() != record.ArtifactManifestDigest:
			result.Reason = "candidate_manifest_mismatch"
		case v.GetEvidenceClass() != "release-grade" || v.GetCompletedAt() == nil || len(conformance.Validate(v)) > 0:
			result.Reason = "target_evidence_invalid"
		case v.GetDisposition() != commonv1.Disposition_DISPOSITION_PASSED:
			result.Reason = "target_evidence_failed"
		default:
			result.Reason = "candidate_artifact_mismatch"
			if !target.MatchesArtifact(artifact) || artifact.SignerRef == "" || artifact.SignatureDigest == "" || artifact.SizeBytes <= 0 {
				return result
			}
			for _, ref := range v.GetRefs() {
				if ref.GetProducer() == target.Ramp && ref.GetKind() == target.Format && ref.GetArtifactId() == artifact.ImmutableRef &&
					ref.GetChecksum() == "sha256:"+strings.TrimPrefix(artifact.Digest, "sha256:") && ref.GetSizeBytes() == artifact.SizeBytes {
					result.Reason = ""
					break
				}
			}
		}
		return result
	}
	return Observation{Reason: "target_evidence_missing"}
}
