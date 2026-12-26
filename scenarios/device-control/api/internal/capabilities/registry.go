// Package capabilities exposes the service-manifest-backed capability registry.
package capabilities

import (
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/discovery"
	repocontract "github.com/vrooli/repo-contract-go"
	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
	capabilitydefaults "github.com/vrooli/vrooli/packages/capability-registry-go/defaults"
)

type Registry = capabilityregistry.Registry

func NewRegistry() (*Registry, error) {
	path, err := ManifestPath()
	if err != nil {
		return nil, err
	}
	return capabilitydefaults.NewManifestRegistry(path, discovery.ResolveScenarioURLDefaultNoCLI, nil)
}

// ManifestPath supplies the same service definition to discovery and retention.
// A lifecycle command may run from the repository root, whose own manifest
// describes the development environment instead of this scenario.
func ManifestPath() (string, error) {
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" || os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return capabilityregistry.FindServiceManifest()
	}
	if dir := os.Getenv("SCENARIO_ROOT"); filepath.IsAbs(dir) {
		return filepath.Join(dir, ".vrooli", "service.json"), nil
	}
	path, err := capabilityregistry.FindServiceManifest()
	root, repoErr := repocontract.FindRepoRootFromEnvOrCWD()
	if repoErr != nil || (err == nil && path != filepath.Join(root, ".vrooli", "service.json")) {
		return path, err
	}
	dir, err := repocontract.ResolveScenarioPath(root, "device-control")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".vrooli", "service.json"), nil
}
