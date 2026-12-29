package deliveryramp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

// QualificationCoordinate is shared by the reader, the pinned producer and
// receipt readback. None of these may substitute a different candidate.
func QualificationCoordinate(binding *validationv1.S2DCandidateArtifactBinding) ArtifactQualification {
	q := binding.GetQualification()
	return ArtifactQualification{
		Scenario: q.GetScenario(), ProfileID: q.GetProfileId(), CandidateCommit: q.GetCandidateCommit(),
		ArtifactManifestDigest: q.GetArtifactManifestDigest(), Target: q.GetTarget(), Channel: q.GetChannel(),
		PolicyVersion: q.GetPolicyVersion(), CandidateID: q.GetCandidateId(), DestinationRevisionID: q.GetDestinationRevisionId(),
		AuthorizationEpoch: q.GetAuthorizationEpoch(), Package: QualificationPackage(binding),
	}
}

// WindowsPackageReport is the deterministic output of a successful portable
// inspection. It records the exact bytes checked and the qualification to
// which they belong. No execution, native trust or user journey is asserted.
// The catalog stores its content digest and length, so the release owner can
// recheck both without reading the producer's filesystem.
func WindowsPackageReport(q ArtifactQualification) ([]byte, error) {
	p := q.Package
	if err := p.Validate(q.Target); err != nil {
		return nil, err
	}
	if p.Platform != "windows" || !validDeclaration(q.Scenario) || !validDeclaration(q.ProfileID) ||
		!validDeclaration(q.CandidateCommit) || !validDeclaration(q.ArtifactManifestDigest) ||
		!validDeclaration(q.Channel) || q.PolicyVersion <= 0 || q.AuthorizationEpoch == 0 ||
		!validDeclaration(q.CandidateID) || !validDeclaration(q.DestinationRevisionID) {
		return nil, errors.New("an exact Windows package qualification is required")
	}
	coordinate, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	report := struct {
		Schema         string `json:"schema"`
		Claim          string `json:"claim"`
		Scenario       string `json:"scenario"`
		Target         string `json:"target"`
		Installer      string `json:"installer_sha256"`
		InstallerBytes int64  `json:"installer_bytes"`
		Payload        string `json:"payload_sha256"`
		Qualification  string `json:"qualification_sha256"`
	}{
		Schema: "test-genie.desktop-package.v1", Claim: "windows.nsis.contents", Scenario: q.Scenario,
		Target: q.Target, Installer: p.ArtifactDigest, InstallerBytes: p.SizeBytes, Payload: p.PayloadDigest,
		Qualification: fmt.Sprintf("sha256:%x", sha256.Sum256(coordinate)),
	}
	result, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	return append(result, '\n'), nil
}

func CheckWindowsPackageReport(q ArtifactQualification, size int64, checksum string) error {
	report, err := WindowsPackageReport(q)
	if err != nil {
		return err
	}
	if size != int64(len(report)) || checksum != fmt.Sprintf("%x", sha256.Sum256(report)) {
		return errors.New("retained output does not match the Windows package inspection for this release")
	}
	return nil
}
