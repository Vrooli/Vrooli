package cliinstall

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
	watchdog "github.com/vrooli/vrooli/internal/safeguards/emergency-watchdog"
)

// guardPendingRootRestore is called under the root workflow lock by bundle
// mutators that already own the root install lock. Recovery of the exact
// enrolled restore uses the lower-level workflow directly.
func guardPendingRootRestore(binDir string) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	canonicalBin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if filepath.Clean(binDir) != filepath.Clean(canonicalBin) {
		return nil
	}
	return buildinfo.GuardRootBundleRestoreWorkflow(context.Background(), filepath.Join(canonicalBin, "vrooli"))
}

// handoffRootUpdateWithoutWorkflowLock prevents the parent installer from
// waiting on a coordinator child while holding the workflow lock that child
// must acquire. Reacquisition is owned by the caller because it must verify
// the exact update before publishing companions.
func handoffRootUpdateWithoutWorkflowLock(
	ctx context.Context,
	releaseWorkflow func(),
	request func(context.Context) (buildinfo.RootUpdateResult, error),
	reacquire func(context.Context, buildinfo.RootUpdateResult) (func(), error),
) (buildinfo.RootUpdateResult, func(), error) {
	if ctx == nil || releaseWorkflow == nil || request == nil || reacquire == nil {
		return buildinfo.RootUpdateResult{}, nil, fmt.Errorf("root update handoff requires context and workflow operations")
	}
	releaseWorkflow()
	update, err := request(ctx)
	if err != nil {
		return update, nil, err
	}
	release, err := reacquire(ctx, update)
	if err != nil {
		return update, nil, err
	}
	return update, release, nil
}

func handoffEnrolledRootInstall(
	ctx context.Context,
	home, root, candidate, source, expectedCandidateSHA string,
	releaseWorkflow func(),
) (func(), error) {
	if ctx == nil || releaseWorkflow == nil {
		return nil, fmt.Errorf("enrolled root install handoff requires context and workflow ownership")
	}
	if source == "" {
		var err error
		source, err = buildinfo.ResolveSourceRoot()
		if err != nil {
			return nil, err
		}
	}
	if expectedCandidateSHA == "" {
		var err error
		expectedCandidateSHA, err = installedImageSHA(candidate)
		if err != nil {
			return nil, fmt.Errorf("fingerprint enrolled root candidate: %w", err)
		}
	}
	_, release, err := handoffRootUpdateWithoutWorkflowLock(
		ctx, releaseWorkflow,
		func(ctx context.Context) (buildinfo.RootUpdateResult, error) {
			return buildinfo.RequestRootUpdateDetailed(ctx, candidate, source)
		},
		func(ctx context.Context, update buildinfo.RootUpdateResult) (func(), error) {
			if update.CandidateSHA != expectedCandidateSHA {
				return nil, fmt.Errorf("coordinator installed root %s, expected candidate %s", update.CandidateSHA, expectedCandidateSHA)
			}
			return buildinfo.AcquireVerifiedRootBundleMutationWorkflow(ctx, home, root, update)
		},
	)
	return release, err
}

// InstallPreparedBundle serializes ordinary root activation and companions
// against rebaseline workflows, including same-root updates.
func installPreparedBundle(sourceDir, binDir, manifestSHA string) error {
	return installPreparedBundleWithSource(sourceDir, binDir, manifestSHA, "")
}

func installPreparedBundleWithSource(sourceDir, binDir, manifestSHA, sourceRoot string) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	canonicalBin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if filepath.Clean(binDir) != filepath.Clean(canonicalBin) {
		return fmt.Errorf("prepared bundle destination is not the runtime bin directory")
	}
	release, err := buildinfo.AcquireRootBundleMutationWorkflow(context.Background(), home)
	if err != nil {
		return err
	}
	workflowHeld := true
	defer func() {
		if workflowHeld {
			release()
		}
	}()
	if err := buildinfo.GuardRebaselineCompletion(home); err != nil {
		return err
	}
	if _, err := config.EnsureOwnedDir(canonicalBin); err != nil {
		return fmt.Errorf("create runtime bin directory: %w", err)
	}
	servingSHA, err := qualifyOrdinaryBundle(home, sourceDir, binDir, manifestSHA, false)
	if err != nil {
		return err
	}
	retained, err := beginOrdinaryBundleWithSource(home, sourceDir, binDir, manifestSHA, false, servingSHA, sourceRoot)
	if err != nil {
		return err
	}
	manifest, err := readPreparedManifest(retained, manifestSHA)
	if err != nil {
		return err
	}
	root := filepath.Join(binDir, "vrooli")
	current, err := installedImageSHA(root)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if current != manifest["vrooli"] {
		if enrolled, err := buildinfo.EnrolledRootUpdate(root); err != nil {
			return err
		} else if enrolled {
			nextRelease, err := handoffEnrolledRootInstall(context.Background(), home, root, filepath.Join(retained, "vrooli"), sourceRoot, manifest["vrooli"], release)
			workflowHeld = false
			if err != nil {
				return fmt.Errorf("enrolled root bundle handoff failed; retained prepared bundle for recovery: %w", err)
			}
			release = nextRelease
			workflowHeld = true
		} else if err := atomicInstall(filepath.Join(retained, "vrooli"), root, "", atomicInstallOptions{purpose: atomicInstallPrepared, workflowHeld: true, sourceRoot: sourceRoot}); err != nil {
			return err
		}
	}
	if err := installPreparedCompanionsOwned(retained, binDir, manifest["vrooli"], manifestSHA, true); err != nil {
		return err
	}
	return finishOrdinaryBundle(home, binDir, manifest)
}

// InstallPreparedBundleSameContract requalifies under the bundle workflow
// lock. Unenrolled publication binds the comparison to the root install lock;
// enrolled publication delegates qualification to the watchdog admission owner.
func installPreparedBundleSameContract(sourceDir, binDir, manifestSHA string) error {
	return installPreparedBundleSameContractWithSource(sourceDir, binDir, manifestSHA, "")
}

func installPreparedBundleSameContractWithSource(sourceDir, binDir, manifestSHA, sourceRoot string) error {
	return installPreparedBundleSameContractWithSourceChecked(sourceDir, binDir, manifestSHA, sourceRoot, nil)
}

// InstallPreparedBundleSameContractWithSourceChecked rechecks a caller's source
// binding while holding the bundle workflow fence and before recording intent.
func installPreparedBundleSameContractWithSourceChecked(sourceDir, binDir, manifestSHA, sourceRoot string, check func() error) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	canonicalBin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if filepath.Clean(binDir) != filepath.Clean(canonicalBin) {
		return fmt.Errorf("prepared bundle destination is not the runtime bin directory")
	}
	release, err := buildinfo.AcquireRootBundleMutationWorkflow(context.Background(), home)
	if err != nil {
		return err
	}
	workflowHeld := true
	defer func() {
		if workflowHeld {
			release()
		}
	}()
	if err := buildinfo.GuardRebaselineCompletion(home); err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return fmt.Errorf("recheck prepared source: %w", err)
		}
	}
	qualifiedPrior, err := qualifyOrdinaryBundle(home, sourceDir, binDir, manifestSHA, true)
	if err != nil {
		return err
	}
	if qualifiedPrior == "absent" {
		return fmt.Errorf("same-contract installation requires an existing serving root")
	}
	retained, err := beginOrdinaryBundleWithSource(home, sourceDir, binDir, manifestSHA, true, qualifiedPrior, sourceRoot)
	if err != nil {
		return err
	}
	manifest, err := readPreparedManifest(retained, manifestSHA)
	if err != nil {
		return err
	}
	privateRoot := filepath.Join(retained, "vrooli")
	root := filepath.Join(binDir, "vrooli")
	// Bind the observed identity to its digest while holding the same lock
	// used by root publication. AtomicInstallExpected checks it again.
	servingSHA := qualifiedPrior
	if servingSHA == "" {
		servingSHA, err = func() (string, error) {
			releaseRoot, err := buildinfo.AcquireBinaryInstallLock(root)
			if err != nil {
				return "", err
			}
			defer releaseRoot()
			digest, err := installedImageSHA(root)
			if err != nil {
				return "", err
			}
			serving, err := probeRootCLIIdentity(context.Background(), root)
			if err != nil {
				return "", err
			}
			candidate, err := probeRootCLIIdentity(context.Background(), privateRoot)
			if err != nil {
				return "", err
			}
			if err := coreactivation.QualifyRollbackImages(context.Background(), serving, candidate, root, privateRoot); err != nil {
				return "", fmt.Errorf("serving root changed or is incompatible with prepared candidate: %w", err)
			}
			return digest, nil
		}()
		if err != nil {
			return err
		}
	}
	enrolled, err := buildinfo.EnrolledRootUpdate(root)
	if err != nil {
		return err
	}
	if servingSHA == manifest["vrooli"] {
		// The exact root already serves. Companion publication rechecks it
		// under the publication lock, so no root trial is necessary.
	} else if enrolled {
		nextRelease, err := handoffEnrolledRootInstall(context.Background(), home, root, privateRoot, sourceRoot, manifest["vrooli"], release)
		workflowHeld = false
		if err != nil {
			return fmt.Errorf("enrolled root bundle handoff failed; retained prepared bundle for recovery: %w", err)
		}
		release = nextRelease
		workflowHeld = true
	} else if err := atomicInstall(privateRoot, root, servingSHA, atomicInstallOptions{purpose: atomicInstallPrepared, workflowHeld: true, sourceRoot: sourceRoot}); err != nil {
		return err
	}
	if err := installPreparedCompanionsOwned(retained, binDir, manifest["vrooli"], manifestSHA, true); err != nil {
		return err
	}
	return finishOrdinaryBundle(home, binDir, manifest)
}

// ResumePreparedBundle completes the exact durable bundle after interruption.
func resumePreparedBundle(binDir string) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	intent, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return err
	}
	if intent == nil {
		return ordinaryBundleNoRecoveryError()
	}
	_, retained, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		return err
	}
	if intent.SameContract {
		return installPreparedBundleSameContractWithSource(retained, binDir, intent.Manifest, intent.SourceRoot)
	}
	return installPreparedBundleWithSource(retained, binDir, intent.Manifest, intent.SourceRoot)
}

// AbortPreparedBundle discards an unstarted or fully rolled-back transaction
// only when every installed image still matches the recorded prior state.
func abortPreparedBundle(binDir string) error {
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	canonical, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if filepath.Clean(binDir) != filepath.Clean(canonical) {
		return fmt.Errorf("prepared bundle destination is not the runtime bin directory")
	}
	workflow, err := buildinfo.AcquireRootBundleMutationWorkflow(context.Background(), home)
	if err != nil {
		return err
	}
	defer workflow()
	transition, err := buildinfo.AcquireRebaselineTransition(context.Background(), home)
	if err != nil {
		return err
	}
	defer transition()
	publication, err := watchdog.AcquirePublicationLock(context.Background(), home)
	if err != nil {
		return err
	}
	defer publication()
	root, err := buildinfo.AcquireBinaryInstallLock(filepath.Join(binDir, "vrooli"))
	if err != nil {
		return err
	}
	defer root()
	if err := buildinfo.GuardRootActivationOperation(context.Background(), filepath.Join(binDir, "vrooli")); err != nil {
		return err
	}
	intent, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return err
	}
	if intent == nil {
		return ordinaryBundleNoRecoveryError()
	}
	for _, name := range append([]string{"vrooli"}, companionNames...) {
		prior, present := intent.Prior[name]
		if !present {
			return fmt.Errorf("recovery intent lacks prior identity for %s", name)
		}
		actual, err := installedImageSHA(filepath.Join(binDir, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if actual != prior {
			return fmt.Errorf("cannot abort: installed %s differs from its prior identity; resume the retained bundle", name)
		}
	}
	return clearOrdinaryBundleIntent(home)
}

// qualifyOrdinaryBundle prevents direct unenrolled upgrades across persistence
// contracts. A missing root is a first install; a durable intent was already
// qualified at admission and resumes using its recorded mode.
func qualifyOrdinaryBundle(home, source, bin, manifestSHA string, requireIdentity bool) (string, error) {
	intent, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return "", err
	}
	if intent != nil {
		return "", nil
	}
	if err := VerifyPreparedBundle(source, manifestSHA); err != nil {
		return "", err
	}
	manifest, err := readPreparedManifest(source, manifestSHA)
	if err != nil {
		return "", err
	}
	root := filepath.Join(bin, "vrooli")
	lock, err := buildinfo.AcquireBinaryInstallLock(root)
	if err != nil {
		return "", err
	}
	defer lock()
	prior, err := installedImageSHA(root)
	if os.IsNotExist(err) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	if prior == manifest["vrooli"] && !requireIdentity {
		return prior, nil
	}
	serving, err := probeRootCLIIdentity(context.Background(), root)
	if err != nil {
		return "", fmt.Errorf("qualify serving root: %w", err)
	}
	private, err := os.MkdirTemp(source, ".qualified-root-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(private)
	candidatePath := filepath.Join(private, "vrooli")
	if _, err := copyRootCLIImage(filepath.Join(source, "vrooli"), candidatePath, manifest["vrooli"], 0o700); err != nil {
		return "", err
	}
	candidate, err := probeRootCLIIdentity(context.Background(), candidatePath)
	if err != nil {
		return "", fmt.Errorf("qualify candidate root: %w", err)
	}
	if err := coreactivation.QualifyRollbackImages(context.Background(), serving, candidate, root, candidatePath); err != nil {
		return "", fmt.Errorf("ordinary bundle requires a compatible serving contract; use rebaseline: %w", err)
	}
	return prior, nil
}
