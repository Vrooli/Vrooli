package conformance

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

func digestID(value, prefix string) bool {
	digest, ok := strings.CutPrefix(value, prefix)
	if !ok || len(digest) != sha256.Size*2 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// Candidate identity is part of the structural contract. Human-readable detail
// cannot supply a target, a provider observation, or the installer digest.
func checkCandidate(v *commonv1.TargetVerdict) []Violation {
	target := v.GetTarget()
	var violations []Violation
	if !digestID(v.GetCandidateId(), "candidate-") || !digestID(v.GetArtifactManifestDigest(), "artifact-manifest-") {
		violations = append(violations, Violation{"candidate_id", "candidate and artifact manifest identities are required together"})
	}
	if v.GetCompletedAt() == nil {
		violations = append(violations, Violation{"completed_at", "candidate observations require a fixed completion time"})
	}
	// Cloud coverage names its declared deployment target in platform and
	// references the signed source release, independently of desktop custody.
	if target.GetRamp() == "scenario-to-cloud" && v.GetEvidenceClass() == "cloud-capability-profile" {
		return violations
	}
	if strings.TrimSpace(target.GetDeliveryTargetId()) == "" || strings.TrimSpace(target.GetArchitecture()) == "" || strings.TrimSpace(target.GetFormat()) == "" {
		violations = append(violations, Violation{"target", "delivery target, architecture and format are required"})
	}
	if v.GetEvidenceClass() != "release-grade" {
		violations = append(violations, Violation{"evidence_class", "candidate evidence must be produced by a release validation"})
	}
	if target.GetRamp() != "scenario-to-desktop" {
		return violations
	}
	if target.GetPlatform() != "desktop" || target.GetDeviceKind() != commonv1.DeviceKind_DEVICE_KIND_HOST {
		violations = append(violations, Violation{"target", "desktop candidate requires a desktop host observation"})
	}
	if target.GetOs() == "windows" && target.GetInstallationScope() != "current-user" && target.GetInstallationScope() != "all-users" {
		violations = append(violations, Violation{"target.installation_scope", "Windows requires a measured installation scope"})
	}
	if v.GetDisposition() != commonv1.Disposition_DISPOSITION_PASSED {
		return violations
	}
	required := map[string]bool{
		domainv1.LayeredEvidence_KIND_BAS_WORKFLOW.String():      true,
		domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME.String():   true,
		domainv1.LayeredEvidence_KIND_TARGET.String():            true,
		domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION.String(): true,
	}
	artifacts := 0
	for _, ref := range v.GetRefs() {
		if ref.GetProducer() != target.GetRamp() || !digestID(ref.GetChecksum(), "sha256:") {
			violations = append(violations, Violation{"refs", "candidate evidence requires the authenticated ramp and full checksums"})
		}
		if ref.GetKind() == target.GetFormat() {
			artifacts++
			if ref.GetSizeBytes() <= 0 {
				violations = append(violations, Violation{"refs.size_bytes", "installer size must be positive"})
			}
		}
		delete(required, ref.GetKind())
	}
	if len(required) > 0 || artifacts != 1 {
		violations = append(violations, Violation{"refs", "one installer plus workflow, runtime, target and machine assertion references are required"})
	}
	return violations
}
