package dnsresolution

import (
	"context"
	"fmt"
	"runtime"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

// ApplyForSetupPrivilegeWorker owns the fixed DNS policy and all of its root
// side writes and service refresh actions. The worker protocol supplies no
// caller-controlled configuration.
func ApplyForSetupPrivilegeWorker(ctx context.Context) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("DNS resolution management is unsupported on %s", runtime.GOOS)
	}
	opts := hostreqkit.EnsureOptions{Context: ctx, SudoMode: "ask"}
	if err := hostreqkit.EnsureManagedDir(resolvedConfigDir, opts); err != nil {
		return "", err
	}
	if err := hostreqkit.InstallManagedContent(resolvedConfigPath, resolvedContent, opts); err != nil {
		return "", err
	}

	var warning string
	if _, err := hostreqkit.LookPathFn("systemctl"); err == nil {
		if err := hostreqkit.RunPrivilegedCommand(opts.SudoMode, "systemctl", []string{"restart", "systemd-resolved"}, opts); err != nil {
			warning = "config installed but systemd-resolved restart failed: " + err.Error()
		}
	}
	if _, err := hostreqkit.LookPathFn("resolvectl"); err == nil {
		_ = hostreqkit.RunPrivilegedCommand(opts.SudoMode, "resolvectl", []string{"flush-caches"}, opts)
	}
	return warning, nil
}
