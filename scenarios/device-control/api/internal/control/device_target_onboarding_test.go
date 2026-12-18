package control

import (
	"context"
	"errors"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

type physicalDiscoveryFixture struct {
	*enumeratingFake
	enumErr error
}

func (f *physicalDiscoveryFixture) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	if f.enumErr != nil {
		return nil, f.enumErr
	}
	return f.enumeratingFake.Enumerate(ctx)
}

func (*physicalDiscoveryFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "locked"}, nil
}

func TestPhysicalDeviceDiscoveryRetainsStableIdentityAndReportsProbeRecovery(t *testing.T) {
	adapter := &physicalDiscoveryFixture{enumeratingFake: &enumeratingFake{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput),
	}}
	ctx := t.Context()
	service := New(strategyregistry.New(adapter))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	service.devices.Upsert(devicedomain.Record{ID: "other-host-phone", StrategyID: "android-adb", Kind: "physical", HostNodeID: "bridge-host"})

	targets, err := service.DiscoverPhysicalDeviceTargets(ctx, "owner")
	require.NoError(t, err)
	require.Empty(t, targets)

	adapter.devices = []strategy.Device{
		{ID: "android-stable", Serial: "private-serial", Model: "Desk phone", StrategyID: adapter.ID(), Transport: "usb", Health: "unauthorized"},
		{ID: "virtual", Serial: "emulator-avd-durable", StrategyID: adapter.ID(), Transport: "emulator", Health: strategy.StatusAvailable},
	}
	targets, err = service.DiscoverPhysicalDeviceTargets(ctx, "owner")
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, "android-stable", targets[0].ID)
	require.Equal(t, "authorization_required", targets[0].ConnectionIssue)
	require.Equal(t, "offline", targets[0].Availability)
	require.False(t, targets[0].CanObserve)

	adapter.devices[0].Health = strategy.StatusAvailable
	adapter.devices[0].ObservedAt = time.Now().UTC()
	current, err := service.ReconnectPhysicalDeviceTarget(ctx, "android-stable", "owner")
	require.NoError(t, err)
	require.Equal(t, targets[0].ID, current.ID)
	require.Empty(t, current.ConnectionIssue)
	require.Equal(t, "ready", current.Availability, "transport recovery and screen readiness are independent")
	require.Equal(t, "locked", current.LockState)
	require.False(t, current.CanObserve)
	require.False(t, current.CanControl)
	require.Empty(t, service.ListLiveSessions())
	require.Empty(t, adapter.Calls())

	adapter.enumErr = errors.New("private diagnostic")
	targets, err = service.DiscoverPhysicalDeviceTargets(ctx, "owner")
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Len(t, targets, 1)
	require.Equal(t, current.ID, targets[0].ID)
	require.Equal(t, "offline", targets[0].Availability)

	adapter.enumErr = nil
	targets, err = service.DiscoverPhysicalDeviceTargets(ctx, "owner")
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, current.ID, targets[0].ID)
	for _, invalid := range []string{"virtual", "other-host-phone", "unreachable:android-adb", "missing"} {
		_, err := service.ReconnectPhysicalDeviceTarget(ctx, invalid, "owner")
		require.ErrorIs(t, err, ErrDeviceTargetUnknown)
	}
}

func TestPhysicalDeviceRecoveryUsesEnrolledWirelessRoute(t *testing.T) {
	adapter := &recoveringWirelessStateFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput),
	}
	service := New(strategyregistry.New(adapter))
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "wireless-device", Kind: "physical", Serial: "private-serial",
		StrategyID: adapter.ID(), Transport: "wireless", ObservedAt: time.Now().UTC().Add(-time.Hour),
	})
	service.transportStrategies["wireless-device"] = adapter
	adapter.fail = true
	_, err := service.ReconnectPhysicalDeviceTarget(t.Context(), "wireless-device", "owner")
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	adapter.fail = false
	current, err := service.ReconnectPhysicalDeviceTarget(t.Context(), "wireless-device", "owner")
	require.NoError(t, err)
	require.Equal(t, "wireless-device", current.ID)
	require.Equal(t, "ready", current.Availability)
	require.Equal(t, 2, adapter.reconnects)
	require.Empty(t, service.ListLiveSessions())
	require.Empty(t, adapter.Calls())
}
