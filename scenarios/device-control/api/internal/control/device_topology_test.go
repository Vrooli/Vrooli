package control

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// Declared topology is authoritative over a model-label heuristic: a retained
// class persists even when the model name would fall back to TV, and the kind
// drives remote-layout and ADB-route decisions instead of a strategy id.
func TestDeclaredDeviceClassAndTransportKindDriveControlPlane(t *testing.T) {
	service := New(registry.New())
	record := devices.Record{
		ID: "declared", Name: "SmartTV 4K", Model: "SmartTV_4K", StrategyID: "android-adb",
		Kind: "physical", DeviceClass: strategy.ClassSpeaker, TransportKind: strategy.TransportKindTVRemote,
	}
	target := service.nativeSurface(t.Context(), record, "fixture")
	require.Equal(t, strategy.ClassSpeaker, target.DeviceClass)
	require.Equal(t, strategy.ClassSpeaker, target.Kind)
	require.True(t, hasTVRemoteRoute(record))
	require.Equal(t, strategy.ClassSpeaker, mediaClass(record))

	phone := devices.Record{
		ID: "phone", Name: "Office phone", Model: "SmartTV_4K", StrategyID: "android-adb",
		Kind: "physical", DeviceClass: strategy.ClassPhone,
	}
	require.Equal(t, strategy.ClassPhone, mediaClass(phone), "a declared phone class is not reclassified by its model label")
	require.Equal(t, strategy.TransportKindADB, recordTransportKind(phone), "retained rows without the field keep the legacy kind")
}

func TestLegacyTransportKindCoversEveryShippedAdapter(t *testing.T) {
	service := New(registry.Default())
	for _, id := range []string{"android-adb", "android-tv-remote", "google-cast", "host-desktop", "ios-simctl", "ios-xcuitest", "ios-mirror", "home-assistant-rest"} {
		profile, ok := service.strategyProfile(id)
		require.True(t, ok, id)
		require.NotEmpty(t, profile.TransportKind, "%s declares no transport kind", id)
		require.Equal(t, profile.TransportKind, strategy.LegacyTransportKind(id), "legacy fallback for %s drifted from its declared profile", id)
		require.NotEmpty(t, profile.TransportRoles, "%s declares no transport roles", id)
	}
}

func TestDeviceProjectionCarriesDeclaredTransportKind(t *testing.T) {
	record := devices.Record{ID: "phone-1", Kind: "physical", StrategyID: "android-adb", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable}
	device := deviceFromRecord(record)
	require.Equal(t, strategy.TransportKindADB, device.TransportKind)
	record.TransportKind = strategy.TransportKindTVRemote
	require.Equal(t, strategy.TransportKindTVRemote, deviceFromRecord(record).TransportKind)
}
