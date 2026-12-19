package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// A phone that rebooted can be invisible to a stale local adb server even while
// the USB bus shows it. Device Control must restart the server so the phone
// reappears over USB and can then be unlocked.
func TestRecoverStaleADBServerRestartsWhenUSBPhoneIsInvisible(t *testing.T) {
	oldLookPath, oldUSBCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldUSBCommand })
	execLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	usbBusCommand = func() ([]byte, error) {
		return []byte("Bus 009 Device 024: ID 04e8:6860 Samsung Electronics\n"), nil
	}
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))

	svc.recoverStaleADBServer(context.Background())

	require.Contains(t, runner.calls, "adb kill-server")
	require.Contains(t, runner.calls, "adb start-server")
}

func TestRecoverStaleADBServerSkipsWhenADBAlreadySeesUSB(t *testing.T) {
	oldLookPath, oldUSBCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldUSBCommand })
	execLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	usbBusCommand = func() ([]byte, error) {
		return []byte("Bus 009 Device 024: ID 04e8:6860 Samsung Electronics\n"), nil
	}
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\nR9TT608Q6MH\tdevice usb:9-2\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}

func TestRecoverStaleADBServerSkipsWithoutAndroidOnTheBus(t *testing.T) {
	oldLookPath, oldUSBCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldUSBCommand })
	execLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	usbBusCommand = func() ([]byte, error) {
		return []byte("Bus 001 Device 001: ID 1d6b:0002 Linux Foundation\n"), nil
	}
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}

func TestRecoverStaleADBServerIsRateLimited(t *testing.T) {
	oldLookPath, oldUSBCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldUSBCommand })
	execLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	usbBusCommand = func() ([]byte, error) {
		return []byte("Bus 009 Device 024: ID 04e8:6860 Samsung Electronics\n"), nil
	}
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.168.1.179:5555\tdevice\n"),
	}}
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	svc.adbServer.next = time.Now().Add(time.Minute)

	svc.recoverStaleADBServer(context.Background())

	require.NotContains(t, runner.calls, "adb kill-server")
}
