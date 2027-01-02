package cliinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/artifactlease"
	scenariotest "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

type refreshTestInstaller struct {
	calls int
}

func (i *refreshTestInstaller) Install(_ context.Context, item InstallableCLI, installDir string) error {
	i.calls++
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(installDir, item.installedFilename()), append(validNativeExecutableHeader(), 1), 0o755)
}

func TestRefreshCLIRequiresManagerDiscoveredCanonicalExecutable(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "alpha")
	writeGoScenarioCLIManifest(t, fixture.Root, "alpha")
	scenariotest.WriteScenarioCLIGoMod(t, fixture.Root, "alpha", "alpha/cli")

	manager := mustManager(t, fixture.Root, fixture.Home)
	installer := &refreshTestInstaller{}
	manager.Installer = installer
	item, err := manager.DiscoverScenarioCLI("alpha")
	if err != nil {
		t.Fatalf("discover scenario CLI: %v", err)
	}
	canonical := manager.InstalledBinaryPath(item)

	if err := manager.RefreshCLI(context.Background(), KindScenario, "alpha", filepath.Join(fixture.Home, "bin", "unrelated")); err == nil {
		t.Fatal("RefreshCLI accepted an unrelated running executable path")
	}
	if installer.calls != 0 {
		t.Fatalf("installer calls after path mismatch = %d, want 0", installer.calls)
	}

	if err := manager.RefreshCLI(context.Background(), KindScenario, "alpha", canonical); err != nil {
		t.Fatalf("RefreshCLI with canonical target: %v", err)
	}
	if installer.calls != 1 {
		t.Fatalf("installer calls = %d, want one manager-discovered install", installer.calls)
	}
	refresh := func(wantCalls int) string {
		digest, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, canonical)
		if err != nil || digest == "" || installer.calls != wantCalls {
			t.Fatalf("refresh receipt=%q err=%v, installs=%d want %d", digest, err, installer.calls, wantCalls)
		}
		return digest
	}
	original := refresh(1)
	// Different executable bytes with the same platform header, size and mtime.
	info, err := os.Stat(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canonical, append(validNativeExecutableHeader(), 2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(canonical, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if repaired := refresh(2); repaired != original {
		t.Fatal("repair changed source receipt")
	}
	if err := manager.InstallScenarioCLI(item.Name); err != nil {
		t.Fatal(err)
	}
	if installer.calls != 3 {
		t.Fatalf("explicit reinstall skipped: %d calls", installer.calls)
	}
	if err := os.WriteFile(filepath.Join(item.ModulePath, "new.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed := refresh(4); changed == original {
		t.Fatal("source edit reused old receipt")
	}
	refresh(4)
	manifestPath := cliutil.FreshnessManifestPath(canonical)
	manifest, ok, err := cliutil.ReadFreshnessManifest(manifestPath)
	if err != nil || !ok {
		t.Fatalf("read manifest: %v, found %v", err, ok)
	}
	// A manifest that lost its recorded inputs cannot vouch for the running image.
	manifest.Inputs = nil
	if err := cliutil.WriteFreshnessManifest(manifestPath, manifest); err != nil {
		t.Fatal(err)
	}
	refresh(5)
	refresh(5)
	// A pre-receipt manifest cannot vouch for the running image.
	manifest, ok, err = cliutil.ReadFreshnessManifest(manifestPath)
	if err != nil || !ok {
		t.Fatalf("re-read manifest: %v, found %v", err, ok)
	}
	manifest.ImageSHA256 = ""
	if err := cliutil.WriteFreshnessManifest(manifestPath, manifest); err != nil {
		t.Fatal(err)
	}
	refresh(6)
	refresh(6)
	expected := "alpha"
	if runtime.GOOS == "windows" {
		expected += ".exe"
		// An extensionless legacy sibling must not hide the canonical executable.
		if err := os.WriteFile(filepath.Join(manager.InstallDir(), "alpha"), []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	resolved, err := manager.ResolveScenarioCLIExecutable(item.Name)
	if err != nil || resolved != canonical || filepath.Base(resolved) != expected {
		t.Fatalf("resolved %q, canonical %q, expected %q, error %v", resolved, canonical, expected, err)
	}
	names, err := manager.InstalledScenarioCLINames()
	if err != nil || len(names) != 1 || names[0] != item.Name {
		t.Fatalf("installed names %v, error %v", names, err)
	}
}

// Exercise the production Go installer and the cross-process target lock.
// Each process has its own isolated admission broker, so a single publication
// can only result from the target lock and receipt check.
func TestRefreshCLIReceiptThirtyCallers(t *testing.T) {
	const helperHome = "VROOLI_TEST_REFRESH_HOME"
	const helperReceipt = "VROOLI_TEST_REFRESH_RECEIPT"
	home := os.Getenv(helperHome)
	child := home != ""
	if !child {
		home = t.TempDir()
	}
	withIsolatedCLIAdmission(t)
	manager := mustManager(t, testkitgo.ProjectRoot(t), home)
	item, err := manager.DiscoverResourceCLI("postgres")
	if err != nil {
		t.Fatal(err)
	}
	path := manager.InstalledBinaryPath(item)
	refresh := func() string {
		t.Helper()
		digest, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path)
		if err != nil || digest == "" {
			t.Fatalf("refresh digest %q, error %v", digest, err)
		}
		return digest
	}
	if child {
		if err := os.WriteFile(os.Getenv(helperReceipt), []byte(refresh()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const callers = 30
	errors := make(chan error, callers)
	receipts := make([]string, callers)
	for i := range callers {
		receipt := filepath.Join(home, "receipt-"+strconv.Itoa(i))
		receipts[i] = receipt
		go func() {
			cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestRefreshCLIReceiptThirtyCallers$")
			cmd.Env = append(os.Environ(), helperHome+"="+home, helperReceipt+"="+receipt, "GOMAXPROCS=2")
			out, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("caller %d: %w: %s", i, err, out)
			}
			errors <- err
		}()
	}
	for range callers {
		if err := <-errors; err != nil {
			t.Error(err)
		}
	}
	if t.Failed() {
		return
	}
	// This caller missed the entire race.
	late := refresh()
	for _, receipt := range receipts {
		digest, err := os.ReadFile(receipt)
		if err != nil || string(digest) != late {
			t.Fatalf("receipt %q, error %v, late caller selected %q", digest, err, late)
		}
	}
	lease, ok, err := artifactlease.Load(path)
	if err != nil || !ok || lease.Generation != 1 {
		t.Fatalf("expected one publication, got %+v, found %v, err %v", lease, ok, err)
	}

	// Run the published image. An unknown verb exercises dispatch without
	// performing any resource operation.
	const verb = "zzzz-receipt-probe"
	const unknown = "Unknown command: " + verb
	const mismatch = "refresh receipt mismatch"
	for _, tc := range []struct{ name, digest, want, reject string }{
		{"selected", late, unknown, mismatch},
		{"wrong", strings.Repeat("0", 64), mismatch, unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), path, verb)
			cmd.Env = append(os.Environ(), "CLI_CORE_REBUILD_FINGERPRINT=v1:"+tc.digest)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), tc.reject) {
				t.Fatalf("expected %q, got %v and %s", tc.want, err, out)
			}
		})
	}
}

func TestRefreshLockCancellationReleasesTarget(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "alpha")
	writeGoScenarioCLIManifest(t, fixture.Root, "alpha")
	scenariotest.WriteScenarioCLIGoMod(t, fixture.Root, "alpha", "alpha/cli")
	m := mustManager(t, fixture.Root, fixture.Home)
	installer := &refreshTestInstaller{}
	m.Installer = installer
	item, err := m.DiscoverScenarioCLI("alpha")
	if err != nil {
		t.Fatal(err)
	}
	path := m.InstalledBinaryPath(item)
	for _, stage := range []string{"target", "inventory"} {
		t.Run(stage, func(t *testing.T) {
			var release func()
			var err error
			if stage == "target" {
				release, err = m.lockInstall(t.Context(), item)
			} else {
				release, err = lockInstallRecord(t.Context(), m.Home)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
			defer cancel()
			if err = m.RefreshCLI(ctx, item.Kind, item.Name, path); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), stage+" timed out") {
				t.Fatalf("%s wait: %v", stage, err)
			}
			release()
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err = m.RefreshCLI(ctx, item.Kind, item.Name, path); err != nil || installer.calls != 1 {
		t.Fatalf("recovery: %v, installs %d", err, installer.calls)
	}
}

type editingInstaller struct{ refreshTestInstaller }

func (i *editingInstaller) Install(ctx context.Context, item InstallableCLI, dir string) error {
	if err := i.refreshTestInstaller.Install(ctx, item, dir); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(item.ModulePath, "edited.go"), []byte("package main"), 0o644)
}

func TestManagerRejectsUnprovenBuildAndRecoversInterruptedPublication(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "alpha")
	writeGoScenarioCLIManifest(t, fixture.Root, "alpha")
	scenariotest.WriteScenarioCLIGoMod(t, fixture.Root, "alpha", "alpha/cli")
	m := mustManager(t, fixture.Root, fixture.Home)
	item, err := m.DiscoverScenarioCLI("alpha")
	if err != nil {
		t.Fatal(err)
	}
	path := m.InstalledBinaryPath(item)
	m.Installer = &editingInstaller{}
	digest, err := m.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path)
	if digest != "" || err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("issued receipt %q after concurrent edit, err %v", digest, err)
	}
	if _, err := os.Stat(m.InstallMetadataPath(item)); !os.IsNotExist(err) {
		t.Fatalf("unexpected metadata after concurrent edit: %v", err)
	}
	installer := &refreshTestInstaller{}
	m.Installer = installer
	ensure := func(want int) {
		t.Helper()
		if err := m.EnsureScenarioCLI(item.Name); err != nil || installer.calls != want {
			t.Fatalf("ensure err %v, installations %d want %d", err, installer.calls, want)
		}
	}
	ensure(1)
	// Simulate losing the publisher after executable replacement but
	// before the matching sidecars are written.
	if err := os.WriteFile(path, append(validNativeExecutableHeader(), 2), 0o755); err != nil {
		t.Fatal(err)
	}
	ensure(2)
	ensure(2)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, err := installedBinaryLooksRunnable(path, item); err != nil || ok {
			t.Fatalf("non-executable image considered runnable: %v, %v", ok, err)
		}
	}
}
