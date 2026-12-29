package wiring

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// ManagedHost is the optional local managed host owner for a private desktop
// choosing local operation. It is separate from Bridge/network enrollment and
// never pairs, opens network access or silently falls back to an elevated
// task. Support is decided from concrete installed facts and the real runtime
// supervisor owner's readiness; minimal media and packaged desktops stay on
// demand with typed evidence.
func ManagedHost() *managedhost.Service {
	roots, err := installation.ResolveRoots()
	if err != nil {
		return nil
	}
	home, err := config.HomeDir()
	if err != nil || home == "" {
		return nil
	}
	target := managedhost.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	supervisor := managedhost.RuntimeSupervisor{Home: home, SourceRoot: roots.RepoRoot}
	facts := installedHostFacts(roots, home)
	support := managedhost.SupportFor(context.Background(), target, facts, supervisor)
	principal, _ := config.CurrentPrivatePrincipal()
	stateDir, err := managedhost.StateDir(home)
	if err != nil {
		return nil
	}
	return managedhost.New(managedhost.Config{
		Target: target, Principal: principal, StateDir: stateDir, Support: support,
		Host:       managedhost.NewLocalHost(roots.RepoRoot, home),
		Supervisor: supervisor,
	})
}

// installedHostFacts reads the installation's own concrete facts rather than
// trusting the OS, the presence of a CLI alone or a single Boolean.
func installedHostFacts(roots installation.Roots, home string) managedhost.InstalledHost {
	facts := managedhost.InstalledHost{
		SourceRoot:  strings.TrimSpace(roots.RepoRoot),
		CatalogRoot: strings.TrimSpace(roots.CatalogRoot),
	}
	if facts.SourceRoot != "" {
		facts.Profile = managedhost.ProfileFull
	}
	if receipt, found, err := repocontract.ReadReleaseReceipt(home); err == nil && found {
		facts.ReleaseProfile = strings.TrimSpace(receipt.SetupProfile)
		if receipt.Runtime != nil || receipt.SetupProfile == managedhost.ProfileMinimal {
			facts.ReleaseProfile = managedhost.ProfileMinimal
		}
	}
	if facts.CatalogRoot != "" {
		facts.ScenarioManifests = countScenarioManifests(filepath.Join(facts.CatalogRoot, "scenarios"))
	}
	if executable, canonical, err := runtimesupervisor.ExecutablePath(home, ""); err == nil && canonical {
		facts.CanonicalExecutable = executable
	}
	return facts
}

func countScenarioManifests(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, entry.Name(), ".vrooli", "service.json"))
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			count++
		}
	}
	return count
}
