package phasecacheidentity

import (
	"github.com/vrooli/freshness-go/treedigest"
	workspacepkg "test-genie/internal/orchestrator/workspace"
)

// Keep cache identity on the same Go module resolver used to transmit inputs
// to provider-owned validation evidence.
func goModuleInputRoots(repoRoot, moduleDir, dependencyName string, tags []string) ([]treedigest.RootSpec, error) {
	return workspacepkg.GoModuleInputRoots(repoRoot, moduleDir, dependencyName, tags)
}
