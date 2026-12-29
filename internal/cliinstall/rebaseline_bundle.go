package cliinstall

import (
	"fmt"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
)

// RebaselineBundlePath resolves the runtime-owned, content-addressed recovery
// location. The manifest digest is a locator and does not itself grant authority.
func RebaselineBundlePath(home, manifestSHA string) (string, error) {
	if !rootCLIBuildIdentity.MatchString(manifestSHA) {
		return "", fmt.Errorf("exact bundle SHA-256 required")
	}
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", err
	}
	return filepath.Join(state, "root-rebaseline", "prepared-bundles", manifestSHA), nil
}

// PendingRebaselineCandidate checks the complete recorded bundle before a
// dispatcher may use it. A broken recovery must never look like a fresh start.
func PendingRebaselineCandidate(home string) (string, bool, error) {
	p, err := rebaselineprogress.Pending(home)
	if err != nil || p == nil {
		return "", false, err
	}
	if p.Bundle == "" {
		return "", false, fmt.Errorf("interrupted rebaseline has no prepared bundle identity. Inspect the original recovery record for candidate %s before continuing", p.Candidate)
	}
	dir, err := RebaselineBundlePath(home, p.Bundle)
	if err != nil {
		return "", false, err
	}
	if err := verifyRecoveryBundle(dir, p); err != nil {
		return "", false, fmt.Errorf("cannot resume rebaseline: %w. Restore the exact verified bundle %s at %s from the retained copy or backup before retrying", err, p.Bundle, dir)
	}
	return filepath.Join(dir, "vrooli"), true, nil
}

func verifyRecoveryBundle(dir string, p *rebaselineprogress.Progress) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("recovery path is not a directory")
	}
	manifest, err := verifyPreparedImages(dir, p.Bundle)
	if err != nil {
		return err
	}
	if manifest["vrooli"] != p.Candidate || manifest["vrooli-watchdog"] != p.Watchdog {
		return fmt.Errorf("root or watchdog identity differs from the interrupted transition")
	}
	return nil
}

// RetainRebaselineBundle persists the exact manifest-bound image set before a
// progress record may refer to it. Callers serialize this operation with the
// root bundle workflow lock, including cleanup. A previous complete copy is
// reused only after checking every digest. Interrupted staging is discarded.
func RetainRebaselineBundle(home, source, manifestSHA string) (string, error) {
	return retainRebaselineBundle(home, source, manifestSHA, copyRootCLIImage, config.SyncOwnedDirectoryChain)
}

func retainRebaselineBundle(home, source, manifestSHA string, copyImage func(string, string, string, os.FileMode) (string, error), syncDirectories func(string) error) (string, error) {
	dest, err := RebaselineBundlePath(home, manifestSHA)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(dest); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("retained bundle is not a directory")
		}
		if err := VerifyPreparedBundle(dest, manifestSHA); err != nil {
			return "", fmt.Errorf("retained bundle invalid: %w", err)
		}
		return dest, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	manifest, err := readPreparedManifest(source, manifestSHA)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(dest)
	if _, err := config.EnsureOwnedDirMode(parent, 0o700); err != nil {
		return "", err
	}
	if err := syncDirectories(parent); err != nil {
		return "", err
	}
	stage := dest + ".staging"
	if err := os.RemoveAll(stage); err != nil {
		return "", err
	}
	if _, err := config.EnsureOwnedDirMode(stage, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := copyPreparedBundle(source, stage, manifestSHA, manifest, copyImage); err != nil {
		return "", err
	}
	if err := syncDirectories(stage); err != nil {
		return "", err
	}
	if err := os.Rename(stage, dest); err != nil {
		return "", err
	}
	if err := syncDirectories(parent); err != nil {
		// Rename may already have made the bundle visible even though directory
		// durability is uncertain. Return its known location so recovery guidance
		// can inspect it instead of losing the content-addressed path.
		return dest, err
	}
	return dest, nil
}

// Ordinary installation and rebaseline retain the same verified bundle.
func copyPreparedBundle(source, stage, manifestSHA string, manifest map[string]string, copyImage func(string, string, string, os.FileMode) (string, error)) error {
	for _, name := range bundleNames {
		if _, err := copyImage(filepath.Join(source, name), filepath.Join(stage, name), manifest[name], 0o700); err != nil {
			return fmt.Errorf("retain %s: %w", name, err)
		}
	}
	data, err := readBundleManifest(source)
	if err != nil {
		return err
	}
	if err := config.WriteOwnedFileDurable(filepath.Join(stage, "SHA256SUMS"), data, 0o600); err != nil {
		return err
	}
	if err := VerifyPreparedBundle(stage, manifestSHA); err != nil {
		return fmt.Errorf("verify retained bundle: %w", err)
	}
	return nil
}

// RemoveRebaselineBundle retires only the named recovery bundle after its
// owner has durably recorded completion. Call under the workflow lock.
func RemoveRebaselineBundle(home, manifestSHA string) error {
	path, err := RebaselineBundlePath(home, manifestSHA)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return config.SyncOwnedDirectoryChain(filepath.Dir(path))
}
