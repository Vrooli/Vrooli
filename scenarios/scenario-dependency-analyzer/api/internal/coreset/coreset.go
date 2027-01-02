// Package coreset exposes the database-free supervision closure through the
// Scenario Dependency Analyzer's existing core-set surface.
package coreset

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	apicoreset "github.com/vrooli/api-core/coreset"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/app/supervision"
)

// Result is retained as a compatibility alias for the existing API and CLI.
type Result = apicoreset.Report

// Compute returns the live set rooted at scenariosDir. It never reads a
// database and always retains the operator seed.
func Compute(scenariosDir string) Result {
	authority := apicoreset.Authority{
		Seed:        apicoreset.CoreSeedScenarios(),
		TrustedBase: apicoreset.TrustedBaseScenarios(),
	}
	return compute(scenariosDir, authority)
}

func compute(scenariosDir string, authority apicoreset.Authority) Result {
	report := supervision.Compute(supervision.Input{Authority: authority, Load: supervision.FromFolder(scenariosDir)})
	if strings.TrimSpace(scenariosDir) == "" {
		// Without a folder of apps nobody could look at what they need.
		report.Source = "fallback"
	}
	return report
}

// ValidateTrustedBaseClosure rejects an operator grant whose must-start
// scenario closure escapes the trusted base or cannot be read.
func ValidateTrustedBaseClosure(repoRoot string) error {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return fmt.Errorf("repository root is required")
	}
	authority, err := apicoreset.Load(repoRoot)
	if err != nil {
		return fmt.Errorf("load what is kept up: %w", err)
	}
	result := compute(filepath.Join(repoRoot, "scenarios"), authority)
	if len(result.TrustedBaseViolations) > 0 {
		return fmt.Errorf("trusted-base required dependency closure is invalid: %v", result.TrustedBaseViolations)
	}
	for _, name := range authority.TrustedBase {
		if message, ok := result.LoadErrors[name]; ok {
			return fmt.Errorf("trusted-base member %q cannot be verified: %s", name, message)
		}
	}
	return nil
}

// ValidateConfiguredTrustedBaseClosure applies the strict check only when the
// repository has declared operator state.
func ValidateConfiguredTrustedBaseClosure(repoRoot string) error {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return fmt.Errorf("create operator-state storage resolver: %w", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		return fmt.Errorf("resolve operator-state storage: %w", err)
	}
	statePath := filepath.Join(paths.StateDir, "operator-state.json")
	if _, err := os.Stat(statePath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("inspect what is kept up: %w", err)
	}
	return ValidateTrustedBaseClosure(repoRoot)
}
