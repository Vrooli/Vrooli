package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestAlternateADBEndpointsDeriveFromOtherTransports(t *testing.T) {
	record := devicedomain.Record{
		ID:       "cast-tv",
		Endpoint: "192.0.2.99:5555",
		Transports: []strategy.DeviceTransport{
			{Name: "cast", StrategyID: "google-cast", Endpoint: "192.0.2.12:8009"},
			{Name: "wireless", StrategyID: "android-adb", Endpoint: "192.0.2.99:5555"},
		},
	}
	require.Equal(t, []string{"192.0.2.12:5555"}, alternateADBEndpoints(record))
	require.Empty(t, alternateADBEndpoints(devicedomain.Record{Endpoint: "192.0.2.12:5555"}),
		"an unchanged endpoint yields no candidate")
	require.Empty(t, alternateADBEndpoints(devicedomain.Record{Transports: []strategy.DeviceTransport{{Name: "cast", Endpoint: "not-an-address"}}}),
		"a non host:port endpoint is skipped")
}

func TestReconnectDeviceHealsChangedAddressFromCastTransport(t *testing.T) {
	const serial = "fixture-tv-serial"
	const castEndpoint = "192.0.2.12:8009"
	const staleADB = "192.0.2.99:5555"
	const newADB = "192.0.2.12:5555"
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb connect " + newADB: []byte("connected to " + newADB),
		"adb devices -l":        []byte("List of devices attached\n" + newADB + "\tdevice model:SmartTV_4K\n"),
		"adb -s " + newADB + " shell getprop ro.serialno": []byte(serial + "\n"),
	}}
	cast := networkTVCastFixture{fakes.New("google-cast", strategy.StatusAvailable)}
	adb := androidadb.NewWithRunner(runner, "")
	failing := &failedWirelessReconnectFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput)}
	svc := New(strategyregistry.New(adb, cast))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })

	serialClaim, err := identity.NewClaim(string(identity.ADBSerial), serial, "android-adb", "owner-asserted")
	require.NoError(t, err)
	castClaim, err := identity.NewClaim(string(identity.CastID), "fixture-cast", cast.ID(), "observed")
	require.NoError(t, err)
	now := time.Now().UTC()
	svc.devices.UpsertIdentity(devicedomain.Record{
		ID: "cast-tv", Claims: []identity.IdentityClaim{serialClaim, castClaim}, Kind: "physical", Serial: "cast-serial",
		StrategyID: "google-cast", Transport: "cast", Model: "SmartTV 4K", Endpoint: castEndpoint,
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{
			{Name: "cast", StrategyID: "google-cast", Endpoint: castEndpoint, Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now)},
			{Name: "wireless", StrategyID: "android-adb", Endpoint: staleADB, Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now)},
		},
	})
	svc.transportStrategies["cast-tv"] = failing

	device, err := svc.ReconnectDevice(context.Background(), "cast-tv")
	require.NoError(t, err, "a moved TV must heal from its Cast transport instead of failing")
	require.Equal(t, "cast-tv", device.ID)
	require.Equal(t, newADB, device.Endpoint)
}
