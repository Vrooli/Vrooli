package cliinstall

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
	watchdog "github.com/vrooli/vrooli/internal/safeguards/emergency-watchdog"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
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
	return runOrdinaryBundle(sourceDir, binDir, manifestSHA, sourceRoot, bundleOptions{})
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
	return runOrdinaryBundle(sourceDir, binDir, manifestSHA, sourceRoot, bundleOptions{sameContract: true, checkSource: check})
}

type bundleOptions struct {
	sameContract bool
	checkOnly    bool
	checkSource  func() error
}

// Keep qualification, recovery and enrollment checks common to previews and publication.
func runOrdinaryBundle(sourceDir, binDir, manifestSHA, sourceRoot string, opts bundleOptions) error {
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
	acquire := buildinfo.AcquireRootBundleMutationWorkflow
	if opts.checkOnly {
		acquire = buildinfo.AcquireRootBundleCheckWorkflow
	}
	release, err := acquire(context.Background(), home)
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
	if check := opts.checkSource; check != nil {
		if err := check(); err != nil {
			return fmt.Errorf("recheck prepared source: %w", err)
		}
	}
	if !opts.sameContract {
		if _, err := config.EnsureOwnedDir(canonicalBin); err != nil {
			return fmt.Errorf("create runtime bin directory: %w", err)
		}
	}
	// New transactions must qualify before recording intent. Recovery must
	// qualify the retained bytes, even if the original snapshot disappeared.
	intent, err := buildinfo.ReadPreparedBundleIntent(home)
	if err != nil {
		return err
	}
	var servingSHA string
	if intent == nil {
		servingSHA, err = qualifyOrdinaryBundle(sourceDir, binDir, manifestSHA, opts.sameContract)
		if err != nil {
			return err
		}
	}
	retained, err := beginOrdinaryBundleWithSource(home, sourceDir, binDir, manifestSHA, opts, servingSHA, sourceRoot)
	if err != nil {
		return err
	}
	if intent != nil {
		servingSHA, err = qualifyOrdinaryBundle(retained, binDir, manifestSHA, opts.sameContract)
		if err != nil {
			return err
		}
	}
	manifest, err := readPreparedManifest(retained, manifestSHA)
	if err != nil {
		return err
	}
	privateRoot := filepath.Join(retained, "vrooli")
	root := filepath.Join(binDir, "vrooli")
	var enrolled bool
	if opts.sameContract || servingSHA != manifest["vrooli"] {
		enrolled, err = buildinfo.EnrolledRootUpdate(root)
		if err != nil {
			return err
		}
	}
	if opts.checkOnly {
		return nil
	}
	expected := ""
	if opts.sameContract {
		expected = servingSHA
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
	} else if err := atomicInstall(privateRoot, root, expected, atomicInstallOptions{purpose: atomicInstallPrepared, workflowHeld: true, sourceRoot: sourceRoot}); err != nil {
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

// qualifyOrdinaryBundle binds the serving digest to the identity observed
// under the root install lock. A first install still needs a valid candidate.
func qualifyOrdinaryBundle(source, bin, manifestSHA string, requireIdentity bool) (string, error) {
	// Only the digest-bound root is used here. The intent owner verifies
	// the complete bundle under the publication locks before accepting it.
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
		if requireIdentity {
			return "", fmt.Errorf("same-contract installation requires an existing serving root")
		}
		prior = "absent"
	} else if err != nil {
		return "", err
	} else if prior == manifest["vrooli"] && !requireIdentity {
		// This fast path keeps the existing file. A matching digest does
		// not imply that the operator can execute it.
		if runtime.GOOS != "windows" {
			if _, err := exec.LookPath(root); err != nil {
				return "", fmt.Errorf("serving root %s is not executable. Restore execute permission and retry: %w", root, err)
			}
		}
		return prior, nil
	}
	var serving *cliv1.CliVersion
	if prior != "absent" {
		serving, err = probeRootCLIIdentity(context.Background(), root)
		if err != nil {
			return "", fmt.Errorf("qualify serving root: %w", err)
		}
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
	if serving == nil {
		return prior, nil
	}
	if err := coreactivation.QualifyRollbackImages(context.Background(), serving, candidate, root, candidatePath); err != nil {
		return "", fmt.Errorf("ordinary bundle requires a compatible serving contract; use rebaseline (run make rebaseline-dry-run first): %w", err)
	}
	return prior, nil
}
