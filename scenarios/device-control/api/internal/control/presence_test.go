package control

import (
	"context"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestSavedDeviceReturnsAfterRestartWithoutAScan(t *testing.T) { // [REQ:DVC-P0-033]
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
	before, _ := restarted.DeviceTargetSnapshot(t.Context(), "owner")
	require.Equal(t, "offline", before[0].Availability)

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		restarted.KeepConnected(ctx, Presence{Interval: 10 * time.Millisecond, MaxBackoff: time.Second, Attempt: 5 * time.Second})
	}()
	require.Eventually(t, func() bool {
		targets, _ := restarted.DeviceTargetSnapshot(t.Context(), "owner")
		return len(targets) == 1 && targets[0].ID == initial[0].ID && targets[0].Availability == "ready" && targets[0].Name == initial[0].Name
	}, 5*time.Second, 20*time.Millisecond)
	stop()
	<-done
}

func TestPresenceLeavesDevicesThatNeedTheirOwner(t *testing.T) { // [REQ:DVC-P0-033]
	phone := devicedomain.Record{ID: "android-1", Kind: "physical", StrategyID: "android-adb", Serial: "ZY1", Status: strategy.HealthUnreachable}
	require.True(t, presenceOwned(phone))
	for name, change := range map[string]func(*devicedomain.Record){
		"usb authorization": func(r *devicedomain.Record) { r.Status = "unauthorized" },
		"another node":      func(r *devicedomain.Record) { r.HostNodeID = "node-2" },
		"bridge":            func(r *devicedomain.Record) { r.BridgeID = "bridge-1" },
		"emulator":          func(r *devicedomain.Record) { r.Serial = "emulator-5554" },
		"no route":          func(r *devicedomain.Record) { r.Serial = "" },
		"unpaired tv":       func(r *devicedomain.Record) { r.StrategyID = "android-tv-remote" },
	} {
		record := phone
		change(&record)
		require.False(t, presenceOwned(record), name)
	}
	phone.Status = strategy.StatusAvailable
	require.True(t, reachable(phone))
}

func TestRetiredObservationsLeaveTheDeviceList(t *testing.T) { // [REQ:DVC-P0-033]
	claim := []identitydomain.IdentityClaim{{Kind: identitydomain.CastID, Value: "3bc0", StrategyID: "google-cast", Evidence: "observed"}}
	avd := "emulator-avd-08cf3250ce0f5ec2ed52006b28f4b29d"
	for name, c := range map[string]struct {
		record  devicedomain.Record
		retired bool
	}{
		"speaker zone saved as a tv":   {devicedomain.Record{ID: "android-tv:ddea._googlezone._tcp.local", Serial: "ddea._googlezone._tcp.local", StrategyID: "android-tv-remote"}, true},
		"music player saved as a tv":   {devicedomain.Record{ID: "android-tv:spotify desktop launcher._spotify-connect._tcp.local", StrategyID: "android-tv-remote"}, true},
		"tv found by its remote":       {devicedomain.Record{ID: "android-tv:living room._androidtvremote2._tcp.local", Serial: "living room._androidtvremote2._tcp.local", StrategyID: "android-tv-remote"}, false},
		"merged tv keeps its old id":   {devicedomain.Record{ID: "android-tv:smarttv._googlecast._tcp.local", Serial: "AE70", StrategyID: "android-adb", Claims: claim}, false},
		"claimed tv on a cast name":    {devicedomain.Record{ID: "android-tv:smarttv._googlecast._tcp.local", Serial: "smarttv._googlecast._tcp.local", StrategyID: "android-tv-remote", Claims: claim}, false},
		"wiped emulator install":       {devicedomain.Record{ID: avd, Serial: avd, StrategyID: "android-adb", Status: strategy.HealthUnreachable}, true},
		"stopped emulator, known name": {devicedomain.Record{ID: avd, Serial: avd, StrategyID: "android-adb", Model: "vrooli-api36", Status: strategy.HealthUnreachable}, false},
		"running emulator":             {devicedomain.Record{ID: avd, Serial: avd, StrategyID: "android-adb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable}, false},
		"offline phone":                {devicedomain.Record{ID: "android-1", Serial: "ZY1", StrategyID: "android-adb", Status: strategy.HealthUnreachable}, false},
	} {
		require.Equal(t, c.retired, retiredObservation(c.record), name)
	}

	service, _ := testService(t)
	service.devices.Upsert(devicedomain.Record{ID: "android-tv:ddea._googlezone._tcp.local", Kind: "physical", Serial: "ddea._googlezone._tcp.local", StrategyID: "android-tv-remote"})
	service.devices.Upsert(devicedomain.Record{ID: "android-1", Kind: "physical", Serial: "ZY1", StrategyID: "android-adb"})
	surfaces, _ := service.NativeSurfaces(t.Context(), "owner")
	require.Len(t, surfaces, 1)
	require.Equal(t, "android-1", surfaces[0].ID)
	// History and evidence of a retired row stay addressable by ID.
	require.True(t, service.HasNativeSurface("android-tv:ddea._googlezone._tcp.local"))
}
