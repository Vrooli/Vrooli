package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func seedUSBAndroid(t *testing.T, svc *Service, serial string, health string) {
	t.Helper()
	now := time.Now().UTC()
	svc.devices.UpsertIdentity(devicedomain.Record{
		ID: "android-" + serial, Kind: "physical", StrategyID: "android-adb", Serial: serial,
		IdentityKey: serial, Status: strategy.StatusAvailable, Health: health, ObservedAt: now,
		Transports: []strategy.DeviceTransport{{
			Name: "usb", StrategyID: "android-adb", Health: health, ObservedAt: strategy.TimePtr(now),
		}},
	})
}

// A phone that was reachable over USB but lost Wireless Debugging on reboot
// must re-enable it so it stays usable once unplugged.
func TestHealWirelessOnUSBEnablesNativeWireless(t *testing.T) {
	serial := "R9TT608Q6MH"
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb -s " + serial + " shell getprop ro.build.version.sdk":         []byte("33"),
		"adb -s " + serial + " shell settings get global adb_wifi_enabled": []byte("0"),
		"adb -s " + serial + " shell getprop service.adb.tcp.port":         []byte("-1"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	seedUSBAndroid(t, svc, serial, strategy.StatusAvailable)

	svc.healWirelessOnUSB(context.Background())

	require.Contains(t, runner.calls, "adb -s "+serial+" shell settings put global adb_wifi_enabled 1")
}

func TestHealWirelessOnUSBSkipsWithoutAFreshUSBTransport(t *testing.T) {
	serial := "R9TT608Q6MH"
	runner := &scriptedADBRunner{}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	seedUSBAndroid(t, svc, serial, strategy.HealthUnreachable)

	svc.healWirelessOnUSB(context.Background())

	require.Empty(t, runner.calls)
}

func TestHealWirelessOnUSBIsRateLimited(t *testing.T) {
	serial := "R9TT608Q6MH"
	runner := &scriptedADBRunner{}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	seedUSBAndroid(t, svc, serial, strategy.StatusAvailable)
	svc.wirelessHeal.record("android-"+serial, time.Now(), false)

	svc.healWirelessOnUSB(context.Background())

	require.Empty(t, runner.calls)
}
