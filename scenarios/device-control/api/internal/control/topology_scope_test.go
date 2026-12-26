package control

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// The scan-scope topology is declared, not hardcoded. This locks the mapping a
// refactor once held in a switch: each scope selects exactly the adapters that
// declare it, and no others.
func TestScanScopeMembershipFollowsDeclaredProfiles(t *testing.T) {
	reg := strategyregistry.Default()
	want := map[string][]string{
		strategy.ScopeAndroid:       {"android-adb"},
		strategy.ScopeGoogleTV:      {"android-tv-remote", "google-cast"},
		strategy.ScopeDesktop:       {"host-desktop"},
		strategy.ScopeIOS:           {"ios-xcuitest", "ios-mirror"},
		strategy.ScopeIOSSimulator:  {"ios-simctl"},
		strategy.ScopeHomeAssistant: {"home-assistant-rest"},
	}
	for scope, ids := range want {
		for _, id := range ids {
			require.Truef(t, reg.DeclaresScope(id, scope), "adapter %q must declare scope %q", id, scope)
		}
		for _, adapter := range reg.Strategies() {
			if reg.DeclaresScope(adapter.ID(), scope) {
				require.Containsf(t, ids, adapter.ID(), "adapter %q is unexpectedly in scope %q", adapter.ID(), scope)
			}
		}
	}
	// A scan scope is validated against the declared vocabulary, not a literal
	// list, so an unknown scope fails closed.
	service := New(reg)
	_, err := service.DiscoverDevices(t.Context(), "not-a-scope", "")
	require.ErrorIs(t, err, ErrDiscoveryScope)
}
