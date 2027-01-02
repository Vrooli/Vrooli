package windowsguest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/windowsevidence"
)

type windowTarget struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type ownedWindowTargets struct {
	SchemaVersion string         `json:"schema_version"`
	Targets       []windowTarget `json:"targets"`
}

// preservationPaths is the exact read-only protected non-personal sentinel
// baseline: declared protected profile and preserved paths. Personal install
// exclusions and app-owned writable test profiles are never hashed or read as
// unchanged sentinels.
func preservationPaths(c ApprovedCase) []string {
	if c.ExistingMachine == nil {
		return nil
	}
	paths := append([]string(nil), c.ExistingMachine.ProfilePaths...)
	paths = append(paths, c.ExistingMachine.PreservedPaths...)
	return paths
}

// writeOwnedWindowTargets builds the reviewed owned-window-targets/v1 document
// only from approved identities in the immutable case. It never fills defaults
// from a user profile or discovered process. An existing file must match the
// exact approved targets or the run refuses before recording.
func writeOwnedWindowTargets(path string, c ApprovedCase) error {
	if c.HostKind != HostKindOwnerLaptop || c.ExistingMachine == nil {
		return fmt.Errorf("owned window targets require an owner_laptop case with existing_machine identities")
	}
	targets := make([]windowTarget, 0, len(c.ExistingMachine.OwnedWindowTargets))
	for _, identity := range c.ExistingMachine.OwnedWindowTargets {
		targets = append(targets, windowTarget{Path: identity.Path, SHA256: identity.SHA256})
	}
	if len(targets) == 0 {
		return fmt.Errorf("case has no approved owned window targets")
	}
	expected := ownedWindowTargets{SchemaVersion: WindowTargetsSchema, Targets: targets}
	raw, err := json.MarshalIndent(expected, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("prepare owned window target directory: %w", err)
	}
	if _, statErr := os.Lstat(path); statErr == nil {
		existing, err := readBoundedRegular(path, MaxCaseBytes)
		if err != nil {
			return fmt.Errorf("read existing owned window targets: %w", err)
		}
		var decoded ownedWindowTargets
		if err := windowsevidence.DecodeStrictJSONLimit(existing, MaxCaseBytes, &decoded); err != nil {
			return fmt.Errorf("decode existing owned window targets: %w", err)
		}
		if decoded.SchemaVersion != expected.SchemaVersion || len(decoded.Targets) != len(expected.Targets) {
			return fmt.Errorf("existing owned window targets do not match the approved case")
		}
		for i := range expected.Targets {
			if decoded.Targets[i] != expected.Targets[i] {
				return fmt.Errorf("existing owned window targets do not match the approved case")
			}
		}
		return nil
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("inspect owned window targets: %w", statErr)
	}
	if err := writeAtomic(path, raw); err != nil {
		return fmt.Errorf("write owned window targets: %w", err)
	}
	return nil
}

var ownerActionArtifactRoles = map[string]map[string]bool{
	"install":   {"installer": true, "application_executable": true, "saved_work": true},
	"expansion": {"application_executable": true, "saved_work": true},
	"update":    {"update_artifact": true, "application_executable": true, "saved_work": true},
	"restore":   {"restore_source": true, "saved_work": true},
	"removal":   {"application_executable": true, "unrelated_data": true},
}

func validateOwnerArtifactRoles(kind string, artifacts []windowsevidence.Artifact) error {
	allowed := ownerActionArtifactRoles[kind]
	if allowed == nil {
		return fmt.Errorf("owner_laptop recording kind %q is not an approved action", kind)
	}
	for _, artifact := range artifacts {
		if !allowed[artifact.Role] {
			return fmt.Errorf("owner_laptop %s evidence contains cross-kind artifact role %q", kind, artifact.Role)
		}
	}
	return nil
}

// ownerCaptureExpectation binds the shared windowsevidence owner proof to the
// exact approved window targets and installer/rollback identities in the case.
func ownerCaptureExpectation(c ApprovedCase) windowsevidence.OwnerCaptureExpectation {
	expectation := windowsevidence.OwnerCaptureExpectation{
		InstallerSHA256: c.Installer.SHA256,
		RollbackSHA256:  c.RollbackImage.SHA256,
	}
	if c.ExistingMachine != nil {
		for _, target := range c.ExistingMachine.OwnedWindowTargets {
			expectation.ApprovedTargetSHA256 = append(expectation.ApprovedTargetSHA256, target.SHA256)
		}
	}
	return expectation
}

func sameLocalPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}
