package lifecycle

import (
	"context"
	"maps"

	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/scenario"
)

// environmentBindings keeps a catalog default from becoming a connection
// to a service this computer never acquired. Only the environment projection
// changes. The original dependency and its failed start stay on the receipt.
func (r *Runner) environmentBindings(ctx context.Context, app scenario.Scenario, failed []string) scenario.Scenario {
	if len(failed) == 0 {
		return app
	}
	controller := resources.NewController(r.Root, r.Home)
	deps := maps.Clone(app.Manifest.Dependencies.Resources)
	for _, name := range failed {
		dep, exists := deps[name]
		if !exists || dep.Required || len(dep.Config) != 0 || dep.NormalizedStartupPolicy() != scenario.DependencyStartupPolicyTryStart {
			continue
		}
		if controller.UnconfiguredManagedService(ctx, name) {
			delete(deps, name)
		}
	}
	app.Manifest.Dependencies.Resources = deps
	return app
}
