package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/usbonboarding"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func usbPresent(substrate.HostOS) usbonboarding.Inspection {
	return usbonboarding.Inspection{Status: usbonboarding.Present, Reason: "Android hardware is visible on the USB bus."}
}

func usbAbsent(substrate.HostOS) usbonboarding.Inspection {
	return usbonboarding.Inspection{Status: usbonboarding.Absent, Reason: "No Android device is visible on the USB bus."}
}

// A phone that rebooted can be invisible to a stale local adb server even while
// the USB bus shows it. Device Control must restart the server so the phone
// reappears over USB and can then be unlocked.
func TestRecoverStaleADBServerRestartsWhenUSBPhoneIsInvisible(t *testing.T) {
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	svc.usbInspect = usbPresent

	svc.recoverStaleADBServer(context.Background())

	require.Contains(t, runner.calls, "adb kill-server")
	require.Contains(t, runner.calls, "adb start-server")
}

func TestRecoverStaleADBServerSkipsWhenADBAlreadySeesUSB(t *testing.T) {
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\nR9TT608Q6MH\tdevice usb:9-2\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	svc.usbInspect = usbPresent

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}

func TestRecoverStaleADBServerSkipsWithoutAndroidOnTheBus(t *testing.T) {
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	svc.usbInspect = usbAbsent

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}

func TestRecoverStaleADBServerIsRateLimited(t *testing.T) {
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	svc.usbInspect = usbPresent
	svc.adbServer.next = time.Now().Add(time.Minute)

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}
