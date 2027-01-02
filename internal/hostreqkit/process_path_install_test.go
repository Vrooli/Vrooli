package hostreqkit

import (
	"errors"
	"testing"
)

func TestRunInstallCommandRefreshesProcessPathAfterPackageInstall(t *testing.T) {
	previousProbe, previousRecord := ProbePackageStateFn, RecordPackageInstallFn
	previousRun, previousRefresh := RunCommandFn, RefreshProcessPathFn
	t.Cleanup(func() {
		ProbePackageStateFn, RecordPackageInstallFn = previousProbe, previousRecord
		RunCommandFn, RefreshProcessPathFn = previousRun, previousRefresh
	})
	ran := false
	refreshed := false
	ProbePackageStateFn = func(string, string) (PackageObservation, string, error) { return PackageAbsent, "", nil }
	RecordPackageInstallFn = func(PackageInstallRecord) error { return nil }
	RunCommandFn = func(string, []string, EnsureOptions) error { ran = true; return nil }
	RefreshProcessPathFn = func() string { refreshed = true; return "" }

	if err := RunInstallCommand("winget", []string{"install", "--id", "Git.Git", "--accept-package-agreements"}, EnsureOptions{}); err != nil {
		t.Fatalf("RunInstallCommand: %v", err)
	}
	if !ran || !refreshed {
		t.Fatalf("ran=%v refreshed=%v; install must refresh PATH after success", ran, refreshed)
	}
}

func TestRunInstallCommandDoesNotRefreshProcessPathAfterFailure(t *testing.T) {
	previousRun, previousRefresh := RunCommandFn, RefreshProcessPathFn
	t.Cleanup(func() { RunCommandFn, RefreshProcessPathFn = previousRun, previousRefresh })
	refreshed := false
	RunCommandFn = func(string, []string, EnsureOptions) error { return errors.New("package manager failed") }
	RefreshProcessPathFn = func() string { refreshed = true; return "" }

	if err := RunInstallCommand("apt-get", []string{"install", "-y", "git"}, EnsureOptions{}); err == nil {
		t.Fatal("RunInstallCommand succeeded unexpectedly")
	}
	if refreshed {
		t.Fatal("PATH refresh ran after a failed command")
	}
}
