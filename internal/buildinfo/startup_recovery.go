package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/coreactivation"
)

// RecoverPendingEnrolledRootBundleAtStartup replays a durable enrolled-root
// restore before the CLI serves a command. Its ordinary path performs only a
// canonical runtime-home lookup and bounded filesystem probes; compiler inputs are not
// resolved unless an interrupted bundle actually exists.
//
// The caller must stop dispatch and ask the operator to retry when recovered is
// true. The current process may still have candidate bytes mapped even though
// the prior executable has been restored on disk.
func RecoverPendingEnrolledRootBundleAtStartup(ctx context.Context) (recovered bool, resultErr error) {
	if ctx == nil {
		return false, errors.New("root bundle startup recovery context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// An installed CLI can start from an SSH login directory before command
	// setup exports the source root. Recovery and the activation guard must
	// inspect the same layout, even if a different checkout is in the cwd.
	// Pin only runtime paths. Freshness still checks the selected source.
	// Unstamped development builds resolve paths from their source contract.
	if RuntimeHomeSnapshotBase64 != "" {
		if err := PinCompiledRuntimeHome(); err != nil {
			return false, fmt.Errorf("resolve installed runtime home for root bundle recovery: %w", err)
		}
	}
	home, err := homeDirFn()
	if err != nil {
		return false, fmt.Errorf("resolve runtime home for root bundle startup recovery: %w", err)
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return false, fmt.Errorf("resolve canonical root executable directory: %w", err)
	}
	if info, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("inspect canonical root executable directory: %w", err)
	} else if !info.IsDir() {
		return false, fmt.Errorf("canonical root executable path %s is not a directory", bin)
	}
	destination := filepath.Join(bin, "vrooli")
	canonicalHome, canonical, err := canonicalRootTarget(destination)
	if err != nil || !canonical || canonicalHome != home {
		if err != nil {
			return false, fmt.Errorf("resolve canonical root executable: %w", err)
		}
		return false, errors.New("runtime home did not resolve to its canonical root executable")
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		return false, fmt.Errorf("resolve enrolled root bundle restore journal: %w", err)
	}
	if _, err := os.Lstat(journalPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("inspect enrolled root bundle restore journal: %w", err)
	}

	releaseWorkflow, err := AcquireRootBundleWorkflow(ctx, home)
	if err != nil {
		return false, fmt.Errorf("lock root workflow for startup bundle recovery: %w", err)
	}
	workflowHeld := true
	defer func() {
		if workflowHeld {
			releaseWorkflow()
		}
	}()
	if err := ResolvePendingEnrolledBundleRestoreIntent(ctx, destination); err != nil {
		return false, fmt.Errorf("reconcile enrolled root bundle restore intent: %w", err)
	}
	if _, err := os.Lstat(journalPath); errors.Is(err, os.ErrNotExist) {
		// An unsubmitted pre-handoff intent was safely abandoned. No executable
		// image changed, so the current process may continue through freshness.
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("recheck enrolled root bundle restore journal: %w", err)
	}

	store, err := coreactivation.NewStore(home)
	if err != nil {
		return false, fmt.Errorf("open root activation state for bundle recovery: %w", err)
	}
	current, exists, err := store.Current()
	if err != nil {
		return false, fmt.Errorf("read exact root activation identity for bundle recovery: %w", err)
	}
	if !exists || current.ID == "" || current.CandidateSHA == "" {
		return false, errors.New("pending enrolled bundle restore has no exact current coordinator identity")
	}
	update := RootUpdateResult{ID: current.ID, CandidateSHA: current.CandidateSHA}
	replayed, err := RecoverExecutableBuildBundleContext(ctx, destination, update)
	if err != nil {
		return false, fmt.Errorf("validate pending enrolled root bundle recovery: %w", err)
	}
	if replayed {
		// The pending journal fences all competing bundle mutations while the
		// workflow lock is released for the coordinator handoff. That lets the
		// watchdog acquire its normal locks without permitting a new update ID.
		releaseWorkflow()
		workflowHeld = false
		if err := resumeEnrolledBundleRestore(ctx, destination, update, current, requestVerifiedRootRollbackFn); err != nil {
			return false, fmt.Errorf("replay pending enrolled root bundle restore: %w", err)
		}
	}
	// A committed journal may be finalized by RecoverExecutableBuildBundleContext
	// without restoring bytes. Its cleanup is also a recovery boundary: force the
	// current process to stop so it cannot continue across an ambiguous terminal
	// publication.
	if workflowHeld {
		releaseWorkflow()
		workflowHeld = false
	}
	releaseWorkflow, err = AcquireRootBundleWorkflow(ctx, home)
	if err != nil {
		return false, fmt.Errorf("relock root workflow after startup bundle recovery: %w", err)
	}
	workflowHeld = true
	if err := GuardRootBundleRestoreWorkflow(ctx, destination); err != nil {
		return false, fmt.Errorf("root bundle recovery did not clear its mutation fence: %w", err)
	}
	return true, nil
}
