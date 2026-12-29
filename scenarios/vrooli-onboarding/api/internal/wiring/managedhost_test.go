package wiring

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type wiringFakeSupervisor struct{ plan managedhost.SupervisorPlan }

func (s wiringFakeSupervisor) Describe(context.Context) (managedhost.SupervisorPlan, error) {
	return s.plan, nil
}
func (s wiringFakeSupervisor) Install(context.Context, managedhost.SupervisorPlan) (managedhost.SupervisorHealth, error) {
	return managedhost.SupervisorHealth{State: "running"}, nil
}
func (s wiringFakeSupervisor) Uninstall(context.Context, managedhost.SupervisorPlan) (managedhost.SupervisorHealth, error) {
	return managedhost.SupervisorHealth{State: "stopped"}, nil
}
func (s wiringFakeSupervisor) Status(context.Context) (managedhost.SupervisorHealth, error) {
	return managedhost.SupervisorHealth{State: "running"}, nil
}

func writeInstalledCLI(t *testing.T, home string) {
	t.Helper()
	path := filepath.Join(home, ".vrooli", "bin", "vrooli")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeReleaseReceipt(t *testing.T, home string, receipt repocontract.ReleaseReceipt) {
	t.Helper()
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"schema_version":1,"version":"v1.2.3","channel":"release","revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","installed_at":"2026-12-29T00:00:00Z","install_dir":"` + receipt.InstallDir + `","binary_path":"` + receipt.BinaryPath + `"`)
	if receipt.SetupProfile != "" {
		raw = append(raw, []byte(`,"setup_profile":"`+receipt.SetupProfile+`"`)...)
	}
	if receipt.Runtime != nil {
		raw = append(raw, []byte(`,"runtime":{"manifest_sha256":"`+receipt.Runtime.ManifestSHA256+`","binding":"`+receipt.Runtime.Binding+`","os":"windows","arch":"amd64"}`)...)
	}
	raw = append(raw, []byte(`,"runs_from":"`+receipt.InstallDir+`","data_outside":true}`)...)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledHostFactsComeFromRealInstallationNotOSOrBoolean(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	manifest := filepath.Join(repo, "scenarios", "alpha", ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeInstalledCLI(t, home)

	facts := installedHostFacts(installation.Roots{RepoRoot: repo, CatalogRoot: repo}, home)
	if !facts.FullLocal() || facts.ScenarioManifests != 1 || facts.CanonicalExecutable == "" {
		t.Fatalf("full facts = %+v", facts)
	}
	plan := managedhost.SupervisorPlan{
		UnitName: "vrooli-runtime-supervisor", UnitPath: "/fixture/unit", Scope: "user",
		OwnerKind: managedhost.OwnerKindUserService, Executable: "/fixture/vrooli",
		ExecutableSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExecutableBytes:  1024, StartsAtLogin: true, Restart: "always",
	}
	if support := managedhost.SupportFor(context.Background(), managedhost.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, facts, wiringFakeSupervisor{plan: plan}); !support.Supported {
		t.Fatalf("full facts with user owner = %+v", support)
	}

	// A signed minimal runtime receipt marks the installation minimal even
	// when other paths happen to exist.
	writeReleaseReceipt(t, home, repocontract.ReleaseReceipt{
		InstallDir: filepath.Join(home, "release"), BinaryPath: filepath.Join(home, "release", "vrooli"),
		SetupProfile: "minimal", Runtime: &repocontract.InstalledRuntime{
			ManifestSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Binding: "binding",
		},
	})
	minimal := installedHostFacts(installation.Roots{RepoRoot: repo, CatalogRoot: repo}, home)
	if minimal.FullLocal() || minimal.ReleaseProfile != managedhost.ProfileMinimal {
		t.Fatalf("minimal runtime facts = %+v", minimal)
	}

	// A packaged desktop with no source tree is never full.
	packaged := installedHostFacts(installation.Roots{CatalogRoot: repo}, home)
	if packaged.FullLocal() {
		t.Fatalf("packaged facts = %+v", packaged)
	}
}
