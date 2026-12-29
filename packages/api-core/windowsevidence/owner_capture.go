package windowsevidence

import (
	"fmt"
	"strings"
)

// OwnerCaptureExpectation binds every phase recording in an owner_laptop pack
// to the exact approved application-window targets and installer identity from
// the immutable case. It never treats recorder flags as proof.
type OwnerCaptureExpectation struct {
	ApprovedTargetSHA256 []string
	InstallerSHA256      string
	RollbackSHA256       string
}

func (e OwnerCaptureExpectation) allowedTargets() (map[string]bool, error) {
	allowed := make(map[string]bool, len(e.ApprovedTargetSHA256))
	for _, digest := range e.ApprovedTargetSHA256 {
		if !sha256Pattern.MatchString(digest) {
			return nil, fmt.Errorf("approved target digest must be sha256:<64 lowercase hex>")
		}
		allowed[digest] = true
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("owner_laptop capture requires at least one approved owned window target digest")
	}
	if e.InstallerSHA256 != "" && !sha256Pattern.MatchString(e.InstallerSHA256) {
		return nil, fmt.Errorf("approved installer digest must be sha256:<64 lowercase hex>")
	}
	if e.RollbackSHA256 != "" && !sha256Pattern.MatchString(e.RollbackSHA256) {
		return nil, fmt.Errorf("approved rollback digest must be sha256:<64 lowercase hex>")
	}
	return allowed, nil
}

// ValidatePack verifies that every recorded phase carries owned_window_only
// proof, all captured executable digests are approved targets, clip metadata
// is fully bound, and installer/restore identities match the approved case.
func (e OwnerCaptureExpectation) ValidatePack(pack Pack) error {
	allowed, err := e.allowedTargets()
	if err != nil {
		return err
	}
	if len(pack.Recordings) == 0 {
		return fmt.Errorf("owner_laptop evidence contains no recordings")
	}
	for _, recording := range pack.Recordings {
		if err := e.validateRecording(recording, allowed); err != nil {
			return err
		}
	}
	return nil
}

// ValidateRecording verifies one owner_laptop recording against approved
// identities. It refuses generic desktop media, unbound clip metadata and any
// captured executable digest absent from the approved target list.
func (e OwnerCaptureExpectation) ValidateRecording(recording Recording) error {
	allowed, err := e.allowedTargets()
	if err != nil {
		return err
	}
	return e.validateRecording(recording, allowed)
}

func (e OwnerCaptureExpectation) validateRecording(recording Recording, allowed map[string]bool) error {
	if recording.CaptureMode != OwnedWindowCaptureMode {
		return fmt.Errorf("owner_laptop recording %q must carry capture_mode %q, not generic desktop capture", recording.ID, OwnedWindowCaptureMode)
	}
	if err := validateOwnedWindowMetadata(recording); err != nil {
		return err
	}
	appDigest := ""
	installerDigest := ""
	restoreDigest := ""
	for _, artifact := range recording.Artifacts {
		switch artifact.Role {
		case "application_executable":
			if artifact.State == "present" {
				appDigest = artifact.SHA256
			}
		case "installer":
			if artifact.State == "present" {
				installerDigest = artifact.SHA256
			}
		case "restore_source":
			if artifact.State == "present" {
				restoreDigest = artifact.SHA256
			}
		}
	}
	if appDigest != "" && !allowed[appDigest] {
		return fmt.Errorf("owner_laptop recording %q captured application digest is absent from approved owned window targets", recording.ID)
	}
	if appDigest == "" && (recording.Kind == KindInstall || recording.Kind == KindExpansion || recording.Kind == KindUpdate) {
		return fmt.Errorf("owner_laptop recording %q has no present application_executable identity", recording.ID)
	}
	for index, item := range recording.Discontinuities {
		if !allowed[item.FromSHA256] || !allowed[item.ToSHA256] {
			return fmt.Errorf("owner_laptop recording %q discontinuity %d captured digest is absent from approved owned window targets", recording.ID, index)
		}
	}
	switch recording.Kind {
	case KindInstall:
		if e.InstallerSHA256 == "" {
			return fmt.Errorf("owner_laptop install recording %q requires the approved installer identity", recording.ID)
		}
		if recording.Release.ArtifactSHA256 == nil || *recording.Release.ArtifactSHA256 != e.InstallerSHA256 {
			return fmt.Errorf("owner_laptop install recording %q is not bound to the exact approved installer digest", recording.ID)
		}
		if installerDigest != "" && installerDigest != e.InstallerSHA256 {
			return fmt.Errorf("owner_laptop install recording %q installer witness does not match the approved installer", recording.ID)
		}
	case KindRestore:
		if e.RollbackSHA256 != "" && restoreDigest != "" && restoreDigest != e.RollbackSHA256 {
			return fmt.Errorf("owner_laptop restore recording %q is not bound to the approved rollback image", recording.ID)
		}
	}
	if strings.TrimSpace(recording.Release.ID) == "" || strings.TrimSpace(recording.Release.Version) == "" {
		return fmt.Errorf("owner_laptop recording %q release identity is incomplete", recording.ID)
	}
	return nil
}
