package cliinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/shell"

	"github.com/vrooli/vrooli/internal/buildrepair"

	"github.com/vrooli/cli-core/cliutil"
)

type GoInstaller struct{}

func (GoInstaller) Install(ctx context.Context, item InstallableCLI, installDir string) error {
	switch item.Kind {
	case KindScenario, KindResource:
		if item.CLI == nil {
			return fmt.Errorf("%s CLI manifest is required", item.Kind)
		}
		if item.CLI.Adapter.Kind != installationGoModule {
			return fmt.Errorf("unsupported %s CLI adapter kind %q", item.Kind, item.CLI.Adapter.Kind)
		}
		return withCLIInstallAdmission(ctx, string(item.Kind)+"-"+item.Name, func(buildCtx context.Context) error {
			err := runGoModuleInstaller(buildCtx, item, installDir)
			if err == nil {
				return nil
			}
			repoRoot, ok := findInstallerRepoRoot(item.ModulePath)
			if !ok {
				return err
			}
			repairModule := filepath.Join(repoRoot, "packages", "cli-core")
			if strings.Contains(err.Error(), "go build failed in "+filepath.Clean(item.ModulePath)+":") {
				// cli-installer includes its exact target module in nested build
				// errors. The outer `go run ./cmd/cli-installer` is built from
				// packages/cli-core, so keep those two module owners distinct.
				repairModule = item.ModulePath
			}
			repair, repairErr := buildrepair.Recover(buildCtx, repoRoot, repairModule, err.Error())
			if repairErr != nil {
				return fmt.Errorf("%w; automatic repair %s failed: %v", err, repair.Action, repairErr)
			}
			if !repair.Changed {
				return err
			}
			if retryErr := runGoModuleInstaller(buildCtx, item, installDir); retryErr != nil {
				return fmt.Errorf("CLI build still failed after automatic repair %s: %w", repair.Action, retryErr)
			}
			return nil
		})
	default:
		return fmt.Errorf("unsupported installable CLI kind %q", item.Kind)
	}
}

func runGoModuleInstaller(ctx context.Context, item InstallableCLI, installDir string) error {
	repoRoot, ok := findInstallerRepoRoot(item.ModulePath)
	if !ok {
		return fmt.Errorf("locate repo root for %s CLI %q", item.Kind, item.Name)
	}
	installerDir := filepath.Join(repoRoot, "packages", "cli-core")

	spec, err := item.FreshnessSpec()
	if err != nil {
		return err
	}

	args := cliutil.GoModuleInstallerArgs(item.ModulePath, item.ManifestPath, item.BinaryName, installDir, spec)

	cmd := shell.NewCommandContext(ctx, "go", args...)
	cmd.Dir = installerDir
	diagnostics := buildrepair.NewDiagnosticBuffer(cliCompilerDiagnosticLimit)
	cmd.Stdout = diagnostics
	cmd.Stderr = diagnostics
	cmd.Stdin = os.Stdin
	if err := RunOwnedCLICommand(ctx, cmd); err != nil {
		detail := strings.Join(strings.Fields(diagnostics.String()), " ")
		if detail == "" {
			detail = "compiler produced no diagnostic output"
		}
		return fmt.Errorf("%w; compiler output: %s", err, detail)
	}
	return nil
}

// RunOwnedCLICommand runs a CLI compiler and verifies its process group has
// drained before the caller releases its build lock. Construct cmd with ctx.
func RunOwnedCLICommand(ctx context.Context, cmd *exec.Cmd) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if cmd == nil {
		return fmt.Errorf("owned CLI build command is nil")
	}
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return fmt.Errorf("configure owned CLI build process group: %w", err)
	}
	cmd.Cancel = func() error { return platform.GracefulStopProcess(cmd.Process) }
	cmd.WaitDelay = cliBuildStopGrace
	if err := cmd.Start(); err != nil {
		return err
	}
	// DetachedProcessAttrs creates a new session/process group whose identity
	// is the child PID on Unix. Capture that identity while the child is alive;
	// looking it up after Wait can fail once a short-lived root exits.
	groupID := cmd.Process.Pid
	runErr := cmd.Wait()
	if ctx.Err() != nil {
		cleanupErr := terminateAndWaitCLIProcessGroup(ctx, groupID)
		if errors.Is(cleanupErr, platform.ErrUnsupported) {
			// Preserve the pre-admission cross-platform behavior when the native
			// backend cannot verify descendants. The root command has exited, but
			// this path does not claim that its child processes have.
			return errors.Join(runErr, ctx.Err(), errors.New("descendant cleanup could not be verified on this platform"))
		}
		return errors.Join(runErr, ctx.Err(), cleanupErr)
	}

	// A successful root process is not sufficient evidence that its compiler
	// descendants exited. The installer owns this process group, so keep the
	// admission until the whole group is empty. If a descendant outlives a
	// successful root, stop the exact group and fail this install.
	waitCtx, cancelWait := context.WithTimeout(context.Background(), cliBuildCleanupTimeout)
	waitErr := platform.WaitProcessGroupContext(waitCtx, groupID, cliBuildGroupPollInterval)
	waitTimedOut := errors.Is(waitErr, context.DeadlineExceeded)
	cancelWait()
	if waitErr == nil {
		return runErr
	}
	if errors.Is(waitErr, platform.ErrUnsupported) {
		// On unsupported hosts, keep the existing install result after the root
		// exits. Descendant completion is explicitly outside this guarantee.
		return runErr
	}

	cleanupErr := terminateAndWaitCLIProcessGroup(context.Background(), groupID)
	if cleanupErr != nil {
		return errors.Join(runErr, fmt.Errorf("owned CLI build descendants could not be verified after root exit: %w", waitErr), cleanupErr)
	}
	if waitTimedOut {
		return errors.Join(runErr, fmt.Errorf("owned CLI build descendants remained after root exit and were stopped"))
	}
	return errors.Join(runErr, fmt.Errorf("owned CLI build process-group verification failed and the group was stopped: %w", waitErr))
}

func terminateAndWaitCLIProcessGroup(ctx context.Context, groupID int) error {
	probeCtx, cancelProbe := context.WithTimeout(context.WithoutCancel(ctx), cliBuildGroupProbe)
	probeErr := platform.WaitProcessGroupContext(probeCtx, groupID, cliBuildGroupPollInterval)
	cancelProbe()
	if probeErr == nil {
		return nil
	}
	if errors.Is(probeErr, platform.ErrUnsupported) {
		return errors.Join(errCLIProcessGroupCleanupUnverified, fmt.Errorf("verify owned CLI build process group %d before stopping it: %w", groupID, probeErr))
	}
	if !errors.Is(probeErr, context.DeadlineExceeded) {
		return errors.Join(errCLIProcessGroupCleanupUnverified, fmt.Errorf("inspect owned CLI build process group %d before stopping it: %w", groupID, probeErr))
	}
	signalErr := platform.SignalProcessGroup(groupID, true)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cliBuildCleanupTimeout)
	defer cancel()
	if err := platform.WaitProcessGroupContext(cleanupCtx, groupID, cliBuildGroupPollInterval); err != nil {
		waitErr := fmt.Errorf("wait for owned CLI build process group %d to exit: %w", groupID, err)
		if signalErr != nil {
			return errors.Join(errCLIProcessGroupCleanupUnverified, fmt.Errorf("force-stop owned CLI build process group %d: %w", groupID, signalErr), waitErr)
		}
		return errors.Join(errCLIProcessGroupCleanupUnverified, waitErr)
	}
	return nil
}
