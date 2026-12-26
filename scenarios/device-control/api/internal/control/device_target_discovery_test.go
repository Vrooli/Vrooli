package control

import (
	"context"
	"testing"
	"time"

	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestDeviceTargetSnapshotLeavesRestoredTargetOfflineUntilDiscovery(t *testing.T) {
	_, db := testService(t)
	_, adapter := newNativeWorkspaceFixture(t)
	registry := strategyregistry.New(adapter)
	service, err := NewWithDB(registry, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	initial := service.ListDeviceTargets(t.Context(), "owner")
	require.Len(t, initial, 1)
	require.NoError(t, service.QuiesceObservers(t.Context()))

	restarted, err := NewWithDB(registry, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = restarted.QuiesceObservers(context.Background()) })
	// Block the inventory gate until the first snapshot has
	// returned. The general service lock also remains held during this read.
	unlockInventory, err := restarted.lockInventory(t.Context())
	require.NoError(t, err)
	restarted.mu.Lock()
	type inventorySnapshot struct {
		targets []DeviceTarget
		pending bool
	}
	snapshot := make(chan inventorySnapshot, 1)
	go func() {
		targets, pending := restarted.DeviceTargetSnapshot(t.Context(), "owner")
		snapshot <- inventorySnapshot{targets, pending}
	}()
	var retained inventorySnapshot
	select {
	case retained = <-snapshot:
		restarted.mu.Unlock()
		unlockInventory()
	case <-time.After(time.Second):
		restarted.mu.Unlock()
		unlockInventory()
		t.Fatal("snapshot waited for the service lock or inventory gate")
	}
	require.False(t, retained.pending)
	require.Len(t, retained.targets, 1)
	require.Equal(t, initial[0].ID, retained.targets[0].ID)
	require.Equal(t, "offline", retained.targets[0].Availability)
	require.False(t, retained.targets[0].CanControl)

	require.False(t, restarted.targetDiscovery.active())
	_, err = restarted.DiscoverPhysicalDeviceTargets(t.Context(), "owner")
	require.NoError(t, err)
	targets, pending := restarted.DeviceTargetSnapshot(t.Context(), "owner")
	require.False(t, pending)
	require.Len(t, targets, 1)
	require.Equal(t, initial[0].ID, targets[0].ID)
	require.Equal(t, initial[0].Name, targets[0].Name)
	require.Equal(t, "ready", targets[0].Availability)
	require.True(t, targets[0].CanControl)
}

func TestRestoredDeviceStateRequiresExplicitReconnect(t *testing.T) {
	_, db := testService(t)
	_, adapter := newNativeWorkspaceFixture(t)
	registry := strategyregistry.New(adapter)
	service, err := NewWithDB(registry, db)
	require.NoError(t, err)
	initial := service.ListDeviceTargets(t.Context(), "owner")
	require.Len(t, initial, 1)
	require.NoError(t, service.QuiesceObservers(t.Context()))

	restarted, err := NewWithDB(registry, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = restarted.QuiesceObservers(context.Background()) })
	first, err := restarted.GetDeviceTarget(t.Context(), initial[0].ID, "owner")
	require.NoError(t, err)
	require.Equal(t, "offline", first.Availability)
	require.False(t, restarted.targetDiscovery.active())
	target, err := restarted.ReconnectDeviceTarget(t.Context(), initial[0].ID, "owner")
	require.NoError(t, err)
	require.Equal(t, "ready", target.Availability)
}
