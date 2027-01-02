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
	return beginOrdinaryBundleWithSource(home, source, bin, manifestSHA, bundleOptions{sameContract: sameContract}, qualifiedPrior, "")
}

func beginOrdinaryBundleWithSource(home, source, bin, manifestSHA string, opts bundleOptions, qualifiedPrior, sourceRoot string) (string, error) {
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
	if sourceRoot != "" {
		pointer := repocontract.SourceRootPointerPath(home)
		if info, err := os.Lstat(pointer); err == nil && info.IsDir() {
			return "", fmt.Errorf("source pointer %s is a directory", pointer)
		} else if err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}
	existing, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return "", err
	}
	if existing != nil {
		if existing.Manifest != manifestSHA || existing.SameContract != opts.sameContract || existing.SourceRoot != sourceRoot {
			return "", errors.New(existing.RecoveryMessage())
		}
		if err := VerifyPreparedBundle(retained, existing.Manifest); err != nil {
			return "", fmt.Errorf("retained bundle recovery failed: %w", err)
		}
		return retained, nil
	}
	manifest, err := verifyPreparedImages(source, manifestSHA)
	if err != nil {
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
	if qualifiedPrior != "" {
		actual := prior["vrooli"]
		if actual == "" {
			actual = "absent"
		}
		if actual != qualifiedPrior {
			return "", fmt.Errorf("serving root changed after bundle qualification")
		}
	}
	intent := buildinfo.PreparedBundleIntent{Version: 1, Manifest: manifestSHA, Root: manifest["vrooli"], Prior: prior, SameContract: opts.sameContract, SourceRoot: sourceRoot}
	dir := filepath.Dir(retained)
	if _, err := config.EnsureOwnedDirMode(dir, 0o700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("expected recovery directory at %s", dir)
	}
	if opts.checkOnly {
		// The workflow lock serializes use of this private home. Reuse one
		// slot so killed checks cannot accumulate abandoned image sets.
		scratch := filepath.Join(dir, ".install-rehearsal")
		if err := os.RemoveAll(scratch); err != nil {
			return "", err
		}
		if err := os.Mkdir(scratch, 0o700); err != nil {
			return "", err
		}
		_, err = retainOrdinaryBundle(scratch, source, manifest, intent, config.SyncOwnedDirectoryChain)
		return source, errors.Join(err, os.RemoveAll(scratch))
	}
	return retainOrdinaryBundle(home, source, manifest, intent, config.SyncOwnedDirectoryChain)
}

func retainOrdinaryBundle(home, source string, manifest map[string]string, intent buildinfo.PreparedBundleIntent, syncDir func(string) error) (string, error) {
	_, retained, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(retained); err == nil {
		if err := discardRetiredBundle(retained, syncDir); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := config.EnsureOwnedDirMode(retained, 0o700); err != nil {
		return "", err
	}
	if err := copyPreparedBundle(source, retained, intent.Manifest, manifest, copyRootCLIImage); err != nil {
		return "", err
	}
	if err := syncDir(retained); err != nil {
		return "", err
	}
	if err := buildinfo.WritePreparedBundleIntent(home, intent); err != nil {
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
	return clearOrdinaryBundleIntentWith(home, config.SyncOwnedDirectoryChain)
}

func clearOrdinaryBundleIntentWith(home string, syncDir func(string) error) error {
	path, bundle, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return discardRetiredBundle(bundle, syncDir)
}

// Until the unlink is durable a crash can bring the intent back. A fresh
// install finding an abandoned bundle must enforce the same ordering.
func discardRetiredBundle(bundle string, syncDir func(string) error) error {
	parent := filepath.Dir(bundle)
	if err := syncDir(parent); err != nil {
		return fmt.Errorf("confirm retirement of bundle intent: %w", err)
	}
	if err := os.RemoveAll(bundle); err != nil {
		return err
	}
	return syncDir(parent)
}
