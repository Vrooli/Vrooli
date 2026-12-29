package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// Do not redirect a registered service to an unreviewed command, or leave a
// background agent and its operator using different signed generations.
func (r runtimeRelease) checkDetached(home string) error {
	if err := repocontract.PinRuntimeHomeSnapshot(r.layout); err != nil {
		return err
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return err
	}
	for _, entry := range record.Entries {
		if entry.Kind == cliinstall.EntryService && entry.Scope == cliinstall.ScopeAgent && entry.ServiceName == nodestate.AgentServiceName {
			return errors.New("the Bridge task is still registered or its removal is incomplete. Use the installed command to review node disconnect before switching releases")
		}
		if entry.Kind == cliinstall.EntryService && (entry.Scope == cliinstall.ScopeAgent || entry.Scope == cliinstall.ScopeRuntime) {
			return errors.New("an installed service still uses this runtime. Disconnect the service before switching releases")
		}
	}
	if runtime.GOOS == "windows" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		return verifyDetachedTask(cfg, nodestate.DefaultStateDir("windows", home, os.Getenv), platform.ObserveWindowsTask)
	}
	return nil
}

// A missing ledger entry alone is insufficient after enrollment. A retained
// task definition must be accounted for. If Bridge state exists, also check
// the native scheduler before redirecting the active release.
func verifyDetachedTask(config, state string, observe func(string, string) (platform.WindowsTaskObservation, error)) error {
	name := nodestate.AgentServiceName
	if _, err := os.Lstat(nodestate.WindowsTaskDefinitionPath(config, name)); !os.IsNotExist(err) {
		return errors.New("an unrecorded Bridge task definition remains. Resolve its ownership before switching releases")
	}
	if _, err := os.Lstat(state); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("check Bridge state before switching releases: %w", err)
	}
	task, err := observe(name, "")
	if err != nil {
		return fmt.Errorf("Windows could not confirm that the Bridge task was removed: %w", err)
	}
	if task.Registered {
		return errors.New("Windows still reports a Bridge task outside this installation. Resolve its ownership before switching releases")
	}
	return nil
}

// HoldRuntime serializes linking a background service with activation and
// recovery. Verify the selected bytes again after acquiring the account lock.
func HoldRuntime(ctx context.Context, home, expected string) (func(), error) {
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return nil, err
	}
	receipt, selected, err := VerifiedRuntime(ctx, home)
	if err != nil || !selected || receipt.Runtime.ManifestSHA256 != expected {
		unlock()
		return nil, errors.Join(errors.New("the selected connection changed before enrollment"), err)
	}
	return unlock, nil
}

// RecoverRuntime restores only the explicitly selected predecessor. The
// caller must confirm both digests. A verified external installer can restore
// the old version even when the active program can no longer start. No
// network, workload writes or service changes are part of this operation.
func RecoverRuntime(ctx context.Context, home, current, previous string) (Result, error) {
	return recoverRuntime(ctx, home, current, previous, publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, installtrust.ReleasePublicKey())
}

func recoverRuntime(ctx context.Context, home, current, previous string, target publicbundle.Target, anchor []byte) (Result, error) {
	if !publicbundle.RuntimeTarget(target) || !isHexSHA256(current) || !isHexSHA256(previous) || current == previous {
		return Result{}, errors.New("choose the active release and its retained recovery copy")
	}
	record, ok, err := runtimeRecord(home, target, anchor)
	if err != nil {
		return Result{}, err
	}
	if !ok || record.Runtime.ManifestSHA256 != current || record.Runtime.PreviousSHA256 != previous {
		return Result{}, errors.New("the installed release or its recovery copy has changed")
	}
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	base := filepath.Dir(filepath.Dir(record.InstallDir))
	reconcileRuntimeDirectory(filepath.Join(base, runtimeDirectory))
	fresh, managed, err := runtimeRecord(home, target, anchor)
	if err != nil {
		return Result{}, err
	}
	if !managed || *fresh.Runtime != *record.Runtime || fresh.InstallDir != record.InstallDir {
		return Result{}, errors.New("the installed release changed while waiting for recovery")
	}

	o := Options{Home: home, InstallDir: base}
	root := o.runtimeRoot(previous)
	r, err := readGeneration(ctx, root, previous, target, anchor)
	if err != nil {
		return Result{}, err
	}
	if err := r.checkDetached(home); err != nil {
		return Result{}, err
	}
	cli, _, _ := publicbundle.Paths(target, false)
	result := Result{InstallDir: root, BinaryPath: filepath.Join(root, cli), ReceiptPath: ReceiptPath(home), Release: &r.info}
	plan := RuntimePlan{Target: target, Profile: r.metadata.Profile, Version: r.info.Version, ManifestSHA256: previous, PreviousSHA256: current, Binding: record.Runtime.Binding}
	if err := o.recordRuntime(r); err != nil {
		return Result{}, err
	}
	if err := o.activateRuntime(ctx, plan, r, result); err != nil {
		return Result{}, err
	}
	return result, nil
}
