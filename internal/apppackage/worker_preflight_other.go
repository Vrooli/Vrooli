//go:build !windows

package apppackage

import (
	"context"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreq"
)

func collectWindowsReleaseWorkerFacts(ctx context.Context, cli string) (hostreq.WindowsReleaseWorkerFacts, error) {
	if err := ctx.Err(); err != nil {
		return hostreq.WindowsReleaseWorkerFacts{}, err
	}
	path := strings.TrimSpace(cli)
	cliState := hostreq.WorkerSandboxCLINotSelected
	cliReason := "no Windows Sandbox executable was selected"
	if path != "" {
		cliState = hostreq.WorkerSandboxCLIUnsupported
		cliReason = "Windows Sandbox path trust can only be verified on a native Windows worker"
	}
	return hostreq.WindowsReleaseWorkerFacts{
		Platform:            runtime.GOOS,
		Architecture:        runtime.GOARCH,
		FeatureState:        hostreq.WindowsSandboxFeatureUnsupported,
		FeatureReason:       "Windows Sandbox is available only on native Windows 11 24H2 or later",
		PendingRebootKnown:  false,
		PendingRebootReason: "pending reboot detection is available only on Windows",
		SandboxCLI:          hostreq.WorkerSandboxCLIObservation{State: cliState, Path: path, Reason: cliReason},
		SizeReason:          "not measured on a non-Windows host; no size is assumed",
	}, nil
}
