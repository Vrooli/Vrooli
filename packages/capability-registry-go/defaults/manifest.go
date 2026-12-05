package defaults

import (
	"fmt"
	"time"

	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
)

// NewManifestRegistry builds definitions from the owning scenario's service
// manifest and wires deployment-safe health checks. Resources stay unknown
// unless the caller supplies a resource endpoint resolver.
func NewManifestRegistry(path string, resolveScenario, resolveResource capabilityregistry.URLResolver) (*capabilityregistry.Registry, error) {
	defs, err := capabilityregistry.ProjectManifest(path, nil)
	if err != nil {
		return nil, err
	}
	checkers := make(map[string]capabilityregistry.Checker, len(defs))
	for _, def := range defs {
		switch def.DependencyKind {
		case capabilityregistry.DependencyScenario:
			checkers[def.ID] = capabilityregistry.ScenarioStatusChecker{Scenario: def.DependencySlug, Resolve: resolveScenario}
		case capabilityregistry.DependencyResource:
			checkers[def.ID] = capabilityregistry.ResourceStatusChecker{Resource: def.DependencySlug, Resolve: resolveResource}
		default:
			return nil, fmt.Errorf("unsupported dependency kind %q for %q", def.DependencyKind, def.ID)
		}
	}
	return capabilityregistry.New(defs, checkers, 5*time.Second), nil
}

// MustNewManifestRegistry finds the owning service manifest and builds the
// registry with the supplied deployment URL resolver. It panics on a missing
// or invalid manifest so the API cannot silently publish an empty registry.
func MustNewManifestRegistry(resolveScenario capabilityregistry.URLResolver) *capabilityregistry.Registry {
	path, err := capabilityregistry.FindServiceManifest()
	if err != nil {
		panic(fmt.Errorf("find capability service manifest: %w", err))
	}
	registry, err := NewManifestRegistry(path, resolveScenario, nil)
	if err != nil {
		panic(fmt.Errorf("project capability service manifest: %w", err))
	}
	return registry
}
