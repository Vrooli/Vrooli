package registry

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Every shipped adapter must declare a valid, non-empty topology profile. This
// is what lets discovery scope and device class be read without describing a
// device, so a new adapter cannot be invisible to a scan.
func TestEveryDefaultAdapterDeclaresATopologyProfile(t *testing.T) {
	r := DefaultWithEnvironment(environment.MapReader{})
	require.NotEmpty(t, r.Strategies())
	for _, adapter := range r.Strategies() {
		profiler, ok := adapter.(strategy.Profiler)
		require.Truef(t, ok, "adapter %q does not declare a topology profile", adapter.ID())
		profile := profiler.Profile()
		require.Falsef(t, profile.Zero(), "adapter %q declares no topology", adapter.ID())
		require.Emptyf(t, strategy.ValidateProfile(profile), "adapter %q profile is invalid", adapter.ID())
		require.NotEmptyf(t, profile.TransportKind, "adapter %q declares no transport kind", adapter.ID())
		require.NotEmptyf(t, profile.TransportRoles, "adapter %q declares no transport roles", adapter.ID())
		require.NotEmptyf(t, profile.Guidance, "adapter %q declares no guidance for a caller", adapter.ID())
		for _, reference := range profile.Guidance {
			info, err := os.Stat(filepath.Join("..", "..", "..", filepath.FromSlash(reference.Path)))
			require.NoErrorf(t, err, "adapter %q guidance path %q does not exist", adapter.ID(), reference.Path)
			require.Truef(t, info.Mode().IsRegular(), "adapter %q guidance path %q is not a file", adapter.ID(), reference.Path)
		}
		// The registry index must agree with the adapter's own declaration.
		indexed, ok := r.Profile(adapter.ID())
		require.Truef(t, ok, "adapter %q is missing from the profile index", adapter.ID())
		require.Equal(t, profile, indexed)
	}
}

// Every declared discovery scope must be answered by at least one adapter, so a
// scope an operator can select is never empty.
func TestEveryDiscoveryScopeHasAtLeastOneAdapter(t *testing.T) {
	r := DefaultWithEnvironment(environment.MapReader{})
	for _, scope := range strategy.DiscoveryScopes() {
		found := false
		for _, adapter := range r.Strategies() {
			if r.DeclaresScope(adapter.ID(), scope) {
				found = true
				break
			}
		}
		require.Truef(t, found, "discovery scope %q has no adapter", scope)
	}
}
