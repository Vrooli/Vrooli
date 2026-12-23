package control

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// discoveryOnlyAdapter implements the strategy discovery contract without
// being a Cast or Android TV Remote concrete type.
type discoveryOnlyAdapter struct {
	*fakes.Strategy
}

func (a *discoveryOnlyAdapter) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassTV},
		DiscoveryScopes: []string{strategy.ScopeGoogleTV},
		TransportKind:   strategy.TransportKindTVRemote,
		TransportRoles:  []string{strategy.TransportRoleInput},
	}
}

func (a *discoveryOnlyAdapter) DiscoveredServiceTypes() []string {
	return []string{"_future-tv._tcp"}
}

func (a *discoveryOnlyAdapter) DiscoverTargets(context.Context) ([]strategy.DiscoveredTarget, error) {
	return []strategy.DiscoveredTarget{{
		ID: "future-tv:living-room", Serial: "future-serial", Name: "Future TV",
		Model: "Future Model", Endpoint: "192.0.2.90:7000", Service: "_future-tv._tcp",
		IdentityKey: "future-serial", IdentityKind: "future", Transport: "future-tv",
		PairingAvailable: true,
	}}, nil
}

func TestLANDiscoveryUsesDeclaredServiceContract(t *testing.T) {
	adapter := &discoveryOnlyAdapter{Strategy: fakes.New("future-tv", strategy.StatusAvailable)}
	service := New(strategyregistry.New(adapter))
	found, err := service.DiscoverLAN(t.Context())
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "future-tv", found[0].StrategyID)
	require.Equal(t, strategy.TransportKindTVRemote, found[0].TransportKind)
	require.Equal(t, "future-tv:living-room", found[0].ID)
	require.True(t, found[0].PairingAvailable)

	filtered, err := service.DiscoverLAN(t.Context(), "_future-tv._tcp.local")
	require.NoError(t, err)
	require.Len(t, filtered, 1)

	_, err = service.DiscoverLAN(t.Context(), "_not-declared._tcp")
	require.ErrorIs(t, err, ErrDiscoveryScope)
}

type failingDiscoveryAdapter struct{ *discoveryOnlyAdapter }

func (a *failingDiscoveryAdapter) DiscoverTargets(context.Context) ([]strategy.DiscoveredTarget, error) {
	return nil, &os.PathError{Op: "listen", Path: "udp4", Err: os.ErrPermission}
}

func TestLANDiscoveryIncludesActionableMulticastDiagnostic(t *testing.T) {
	base := &discoveryOnlyAdapter{Strategy: fakes.New("future-tv", strategy.StatusAvailable)}
	service := New(strategyregistry.New(&failingDiscoveryAdapter{base}))
	_, err := service.DiscoverLAN(t.Context())
	require.Error(t, err)
	require.Contains(t, err.Error(), "future-tv")
	require.Contains(t, err.Error(), discovery.Diagnose(&os.PathError{Op: "listen", Path: "udp4", Err: os.ErrPermission}).NextAction)

	noInterface := discovery.Diagnose(errors.New("mDNS browse has no usable multicast interface"))
	require.Contains(t, noInterface.NextAction, "endpoint manually")
}
