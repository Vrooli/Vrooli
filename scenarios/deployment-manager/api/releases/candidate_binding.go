package releases

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/desktopupdate"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// ValidateFinalArtifact is shared by materialization, qualification and
// review. An old candidate may still be read even if it lacks the observations
// now required for a new shipping decision.
func (i CandidateIntent) ValidateFinalArtifact(c Candidate) error {
	if i.CandidateCommit != c.SourceRevision || i.ProfileRevision != c.ProfileRevision || i.PolicyDigest != c.PolicyDigest ||
		len(i.Targets) != 1 || len(c.Artifacts) != 1 {
		return errors.New("final candidate does not match the pre-build intent and one target")
	}
	a := c.Artifacts[0]
	if (i.CapabilityDeclaration == nil) != (c.CapabilityDeclaration == nil) ||
		i.CapabilityDeclaration != nil && *i.CapabilityDeclaration != *c.CapabilityDeclaration {
		return errors.New("the final candidate changed the release capability declaration")
	}
	if a.Target != i.Targets[0] || a.SignerRef != i.SignerRef() {
		return errors.New("the retained target or signer differs from the signed intent")
	}
	id, ok := strings.CutPrefix(a.ImmutableRef, "s2d-custody:")
	if !ok || id == "" || strings.ContainsAny(id, "/\\?# \r\n\t") {
		return errors.New("the candidate requires a retained S2D custody object")
	}
	if a.Target.Format == "tar.gz" {
		if i.Scenario != "web-console" || i.ProfileID != CloudA2ProfileID || a.Target.OS != "linux" {
			return errors.New("unexpected cloud archive target")
		}
		return nil
	}
	target := deliveryramp.DesktopReleaseTarget(a.Target)
	resolved, err := deliveryramp.DesktopRelease(target.ID, target.Format)
	if err != nil || resolved != target {
		return errors.New("incorrect desktop release target, architecture or package format")
	}
	inputs := c.BuildInputs
	if i.ExpectedSignerRef == "" {
		if a.Target.OS != "linux" || inputs["linux_signer_ref"] != i.ExpectedLinuxSignerRef || inputs["signer_ref"] != "" {
			return errors.New("inconsistent legacy Linux candidate signing inputs")
		}
	} else {
		if !desktopupdate.ValidVersion(inputs["desktop.version"]) {
			return errors.New("invalid signed desktop version")
		}
		if _, err := desktopupdate.PinnedDistribution(inputs["desktop.monetization"]); err != nil {
			return err
		}
		if target.OS == "windows" {
			if _, err := c.WindowsPackageDigest(target.ID, inputs["desktop.version"]); err != nil {
				return err
			}
		}
		if err := target.ValidateSigner(i.SignerRef()); err != nil {
			return err
		}
		if inputs["source.scenario"] != i.Scenario || inputs["source.commit"] != i.CandidateCommit || inputs["source.release_digest"] != i.SourceReleaseDigest {
			return errors.New("the final package does not identify the admitted source")
		}
		for _, digest := range []string{inputs["source.bundle_sha256"], strings.TrimPrefix(c.DependencyLockDigest, "sha256:")} {
			if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
				return errors.New("the final package needs complete source bundle and dependency lock checksums")
			}
		}
		if !strings.HasPrefix(a.Digest, "sha256:") || a.SizeBytes <= 0 {
			return errors.New("the final package needs an installer checksum and size")
		}
		if inputs["linux_signer_ref"] != "" {
			return errors.New("inconsistent desktop signing inputs")
		}
		for key, value := range target.BuildInputs(i.SignerRef(), i.InstallationScopes) {
			if inputs[key] != value {
				return fmt.Errorf("desktop materialization changed the selected %q", key)
			}
		}
	}
	if inputs["delivery.installation_scopes"] != strings.Join(i.InstallationScopes, ",") {
		return errors.New("the installer scopes differ from the signed intent")
	}
	return deliveryramp.CheckDesktopEvidence(a.Target.OS, a.SignatureDigest, inputs)
}

// WindowsPackageDigest projects the reviewed installed contents independently
// of the staging response and the website's asserted package metadata.
func (c Candidate) WindowsPackageDigest(target, version string) (string, error) {
	receipt, err := c.windowsPackage(target, version)
	if err != nil {
		return "", err
	}
	return receipt.Digest()
}

func (c Candidate) windowsPackage(target, version string) (desktopupdate.WindowsPackage, error) {
	if len(c.Artifacts) != 1 || c.Artifacts[0].Target.ID != target || c.Artifacts[0].Target.OS != "windows" || c.Artifacts[0].Target.Format != "nsis" {
		return desktopupdate.WindowsPackage{}, errors.New("Windows updates require the exact approved installer")
	}
	a := c.Artifacts[0]
	id, ok := strings.CutPrefix(a.ImmutableRef, "s2d-custody:")
	if !ok {
		return desktopupdate.WindowsPackage{}, errors.New("Windows updates require a retained signed object")
	}
	return desktopupdate.BindWindows(desktopupdate.WindowsPackage{
		TargetID: target, Version: version, SourceCommit: c.SourceRevision, ObjectID: id,
		Installer: a.Digest, InstallerBytes: a.SizeBytes, SignatureDigest: a.SignatureDigest, SignerRef: a.SignerRef,
	}, c.BuildInputs)
}
