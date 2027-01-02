package clifreshness

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// A checkout that is being changed can be ahead of what is installed: its build
// needs a newer runtime registry or newer settings, and only the installed CLI
// may move those. Until it has, the build steps aside for it, so every command
// keeps working while the next version is being written, and the step that
// moves the settings can be taken at all.

// installedCLIToStepAsideFor returns the installed CLI when the registry or the
// settings are still in the older form and this program may not move them.
func installedCLIToStepAsideFor(ctx context.Context, root string) (string, bool) {
	home, err := config.HomeDir()
	if err != nil || !awaitsInstalledCLI(ctx, root, home) {
		return "", false
	}
	cli, isInstalled, err := runtimesupervisor.ExecutablePath(home, "")
	if err != nil || !isInstalled {
		return "", false
	}
	return cli, true
}

// awaitsInstalledCLI: what cannot be read here is left to the command that
// needs it, which says what is wrong.
func awaitsInstalledCLI(ctx context.Context, root, home string) bool {
	if registry, err := scenarioruntime.DefaultDBPath(home); err == nil && scenarioruntime.AwaitsInstall(ctx, registry) {
		return true
	}
	awaits, err := operatorstate.New(operatorstate.ConfigForOperator(root, home)).AwaitsInstalledMove(ctx)
	return err == nil && awaits
}

func stepAside(installedCLI string, args []string, stderr io.Writer) RefreshResult {
	code, started, err := runInstalledCLI(installedCLI, args)
	if started {
		return RefreshResult{Disposition: RefreshReexecuted, ExitCode: code}
	}
	_, _ = fmt.Fprintf(stderr, "vrooli: this checkout is ahead of the installed vrooli, which could not be started (%v).\n", firstLine(err))
	return freshnessFailure(args, stderr, FailureLaunchFailed)
}

// runWithoutRefresh runs the installed CLI for this one command. Without the
// opt-out it would hand the command straight back to the build that stepped
// aside.
func runWithoutRefresh(cli string, args []string) (int, bool, error) {
	return runInPlace(cli, args, append(os.Environ(), EnvDisable+"=0"), nil)
}
