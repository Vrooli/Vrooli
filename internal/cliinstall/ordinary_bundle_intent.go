package cliinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	watchdog "github.com/vrooli/vrooli/internal/safeguards/emergency-watchdog"
)

// beginOrdinaryBundle retains the complete image set before recording intent.
// All readers of the fence serialize with at least one of these locks.
func beginOrdinaryBundle(home, source, bin, manifestSHA string, sameContract bool, qualifiedPrior string) (string, error) {
	return beginOrdinaryBundleWithSource(home, source, bin, manifestSHA, sameContract, qualifiedPrior, "")
}

func beginOrdinaryBundleWithSource(home, source, bin, manifestSHA string, sameContract bool, qualifiedPrior, sourceRoot string) (string, error) {
	if sourceRoot != "" && (!filepath.IsAbs(sourceRoot) || filepath.Clean(sourceRoot) != sourceRoot) {
		return "", fmt.Errorf("source root must be a canonical absolute path")
	}
	_, retained, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		return "", err
	}
	transition, err := buildinfo.AcquireRebaselineTransition(context.Background(), home)
	if err != nil {
		return "", err
	}
	defer transition()
	publication, err := watchdog.AcquirePublicationLock(context.Background(), home)
	if err != nil {
		return "", err
	}
	defer publication()
	rootLock, err := buildinfo.AcquireBinaryInstallLock(filepath.Join(bin, "vrooli"))
	if err != nil {
		return "", err
	}
	defer rootLock()
	if err := buildinfo.GuardRebaselineCompletion(home); err != nil {
		return "", err
	}
	if err := buildinfo.GuardRootActivationOperation(context.Background(), filepath.Join(bin, "vrooli")); err != nil {
		return "", err
	}
	existing, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return "", err
	}
	if existing != nil {
		if existing.Manifest != manifestSHA || existing.SameContract != sameContract || existing.SourceRoot != sourceRoot {
			return "", fmt.Errorf("an ordinary bundle install is incomplete; resume it with %q --resume-bundle %q (manifest %s), or, when the installed images still match the recorded prior state, discard it with %q --abort-bundle %q", filepath.Join(retained, "vrooli-atomic-install"), bin, existing.Manifest, filepath.Join(retained, "vrooli-atomic-install"), bin)
		}
		if err := VerifyPreparedBundle(retained, existing.Manifest); err != nil {
			return "", fmt.Errorf("retained bundle recovery failed: %w", err)
		}
		return retained, nil
	}
	if qualifiedPrior != "" {
		actual, err := installedImageSHA(filepath.Join(bin, "vrooli"))
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if actual == "" {
			actual = "absent"
		}
		if actual != qualifiedPrior {
			return "", fmt.Errorf("serving root changed after bundle qualification")
		}
	}
	if err := VerifyPreparedBundle(source, manifestSHA); err != nil {
		return "", err
	}
	manifest, err := readPreparedManifest(source, manifestSHA)
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(retained); err != nil {
		return "", err
	}
	if _, err := config.EnsureOwnedDirMode(retained, 0o700); err != nil {
		return "", err
	}
	// Persist the newly created recovery-directory entry as well as the files
	// inside it before making the intent durable.
	parent, err := os.Open(filepath.Dir(filepath.Dir(retained)))
	if err != nil {
		return "", err
	}
	err = parent.Sync()
	closeErr := parent.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}

	for _, name := range append(append([]string{}, manifestBundleNames(manifest)...), "SHA256SUMS") {
		data, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			return "", err
		}
		if err := config.WriteOwnedFileDurable(filepath.Join(retained, name), data, 0o700); err != nil {
			return "", err
		}
	}
	if err := VerifyPreparedBundle(retained, manifestSHA); err != nil {
		return "", err
	}
	prior := map[string]string{}
	for _, name := range append([]string{"vrooli"}, companionNames...) {
		digest, err := installedImageSHA(filepath.Join(bin, name))
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		prior[name] = digest
	}
	if err := buildinfo.WritePreparedBundleIntent(home, buildinfo.PreparedBundleIntent{Version: 1, Manifest: manifestSHA, Root: manifest["vrooli"], Prior: prior, SameContract: sameContract, SourceRoot: sourceRoot}); err != nil {
		return "", err
	}
	return retained, nil
}

func finishOrdinaryBundle(home, bin string, expected map[string]string) error {
	lock, err := buildinfo.AcquireBinaryInstallLock(filepath.Join(bin, "vrooli"))
	if err != nil {
		return err
	}
	defer lock()
	for _, name := range append([]string{"vrooli"}, companionNames...) {
		actual, err := installedImageSHA(filepath.Join(bin, name))
		if err != nil {
			return err
		}
		if actual != expected[name] {
			return fmt.Errorf("installed bundle image %s differs before completion", name)
		}
	}
	intent, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return err
	}
	if intent == nil {
		return fmt.Errorf("ordinary bundle intent disappeared before completion")
	}
	if intent.SourceRoot != "" {
		if err := config.WriteOwnedFileDurable(repocontract.SourceRootPointerPath(home), []byte(intent.SourceRoot+"\n"), 0o600); err != nil {
			return err
		}
	}
	return clearOrdinaryBundleIntent(home)
}

// clearOrdinaryBundleIntent retires the durable intent and the retained bundle
// copy it describes. Removing only the intent would leave the candidate
// binaries behind, and an empty bundle directory reads to the recovery guard as
// an install that is still in progress.
func clearOrdinaryBundleIntent(home string) error {
	path, bundle, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.RemoveAll(bundle); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
