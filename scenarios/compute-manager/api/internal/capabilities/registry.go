// Package capabilities says which other apps this one uses, whether each runs
// and what is lost without it. `.vrooli/service.json` is the only list.
package capabilities

import (
	"log/slog"

	"github.com/vrooli/api-core/discovery"
	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
	"github.com/vrooli/vrooli/packages/capability-registry-go/defaults"
)

type Registry = capabilityregistry.Registry

// NewRegistry reads the manifest. Without one there is no list, and the address
// that shows it says so. Rentals still have to end, so that never stops the
// start.
func NewRegistry() *Registry {
	path, err := capabilityregistry.FindServiceManifest()
	if err == nil {
		var registry *Registry
		if registry, err = defaults.NewManifestRegistry(path, discovery.ResolveScenarioURLDefaultNoCLI, nil); err == nil {
			return registry
		}
	}
	slog.Warn("the list of apps this one uses cannot be shown", "error", err)
	return nil
}
