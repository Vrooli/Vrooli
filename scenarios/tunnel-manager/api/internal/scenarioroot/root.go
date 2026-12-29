package scenarioroot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/discovery"
	repocontract "github.com/vrooli/repo-contract-go"
)

// Resolver is the single Tunnel Manager seam for contract-owned scenario
// paths. It keeps repository resolution errors instead of silently falling
// back to a cwd-relative directory; callers receive the error at the
// operation that needs the path.
type Resolver struct {
	repoRoot      string
	contract      *repocontract.Contract
	scenariosRoot string
	initErr       error
	// override is true when VROOLI_SCENARIOS_ROOT supplies a validated,
	// standalone scenarios directory without a repository contract.
	override bool
	desktop  *discovery.Resolver
}

// New resolves the active scenario layout once. VROOLI_SCENARIOS_ROOT is a
// validated deployment override; ordinary lifecycle-managed processes use the
// repository contract and its canonical environment resolution.
func New() *Resolver {
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return NewDesktop()
	}
	if override := strings.TrimSpace(os.Getenv("VROOLI_SCENARIOS_ROOT")); override != "" {
		root, err := filepath.Abs(override)
		if err != nil {
			return &Resolver{initErr: fmt.Errorf("resolve VROOLI_SCENARIOS_ROOT %q: %w", override, err)}
		}
		info, err := os.Stat(root)
		if err != nil {
			return &Resolver{initErr: fmt.Errorf("stat VROOLI_SCENARIOS_ROOT %q: %w", root, err)}
		}
		if !info.IsDir() {
			return &Resolver{initErr: fmt.Errorf("VROOLI_SCENARIOS_ROOT %q is not a directory", root)}
		}
		return &Resolver{scenariosRoot: root, override: true}
	}

	contract, repoRoot, err := repocontract.LoadDefaultFromEnvOrCWD()
	if err != nil {
		return &Resolver{initErr: fmt.Errorf("resolve repository contract: %w", err)}
	}
	scenariosRoot, err := contract.TopLevelDir(repoRoot, "scenarios")
	if err != nil {
		return &Resolver{initErr: fmt.Errorf("resolve scenarios directory: %w", err)}
	}
	return &Resolver{repoRoot: repoRoot, contract: contract, scenariosRoot: scenariosRoot}
}

// ScenariosRoot returns the validated scenarios directory.
func (r *Resolver) ScenariosRoot() (string, error) {
	if r == nil {
		return "", fmt.Errorf("scenario path resolver is nil")
	}
	if r.initErr != nil {
		return "", r.initErr
	}
	return r.scenariosRoot, nil
}

// open pins the selected scenarios directory for one lookup or catalog scan.
// Each read stays relative to this handle, even when a symlink changes.
func (r *Resolver) open() (*os.Root, error) {
	dir, err := r.ScenariosRoot()
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

func (r *Resolver) servicePath(scenario string) (string, error) {
	if !filepath.IsLocal(scenario) || scenario == "." || filepath.Base(scenario) != scenario || strings.ContainsAny(scenario, `/\`) || strings.TrimSpace(scenario) != scenario {
		return "", fmt.Errorf("invalid scenario name %q", scenario)
	}
	if r.override {
		return filepath.Join(scenario, ".vrooli", "service.json"), nil
	}
	path, err := r.contract.ScenarioFile(r.repoRoot, scenario, "service")
	if err != nil {
		return "", err
	}
	return filepath.Rel(r.scenariosRoot, path)
}
