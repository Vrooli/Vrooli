package usbonboarding

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
)

func TestProbeDistinguishesAndroidBusPresence(t *testing.T) {
	oldLookPath, oldUSBCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldUSBCommand })
	execLookPath = func(string) (string, error) { return "/usr/bin/tool", nil }
	usbBusCommand = func() ([]byte, error) {
		return []byte("Bus 001 Device 002: ID 04e8:6860 Samsung Electronics Co., Ltd\n"), nil
	}
	result := Inspect(substrate.Linux)
	require.Equal(t, Present, result.Status)
	require.Contains(t, result.Reason, "USB bus")

	usbBusCommand = func() ([]byte, error) { return []byte("Bus 001 Device 001: ID 1d6b:0002 Linux Foundation\n"), nil }
	result = Inspect(substrate.Linux)
	require.Equal(t, Absent, result.Status)
	require.Contains(t, result.Reason, "data-capable cable")
}

func TestCrossPlatformInspectorsUseHostCommands(t *testing.T) { // [REQ:DVC-P0-003]
	oldLookPath, oldProfiler, oldWindows := execLookPath, systemProfilerCommand, windowsUSBCommand
	t.Cleanup(func() {
		execLookPath, systemProfilerCommand, windowsUSBCommand = oldLookPath, oldProfiler, oldWindows
	})
	execLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	systemProfilerCommand = func() ([]byte, error) { return []byte("Vendor ID: 0x04e8\nProduct ID: 0x6860\n"), nil }
	darwin := Inspect(substrate.MacOS)
	require.Equal(t, Present, darwin.Status)
	require.NotContains(t, darwin.Reason, "usbutils")
	windowsUSBCommand = func() ([]byte, error) { return []byte("InstanceId : USB\\VID_04E8&PID_6860\nStatus : OK\n"), nil }
	windows := Inspect(substrate.Windows)
	require.Equal(t, Present, windows.Status)
	require.NotContains(t, windows.Reason, "usbutils")
	unknown := Inspect(substrate.HostOS("plan9"))
	require.Equal(t, CannotInspect, unknown.Status)
	require.Contains(t, unknown.Reason, "plan9")
}

func TestLinkStabilityReportsFlaps(t *testing.T) { // [REQ:DVC-P0-003]
	oldLookPath, oldCommand := execLookPath, usbBusCommand
	t.Cleanup(func() { execLookPath, usbBusCommand = oldLookPath, oldCommand })
	execLookPath = func(string) (string, error) { return "/usr/bin/lsusb", nil }
	outputs := [][]byte{
		[]byte("Bus 001 Device 002: ID 04e8:6860 Samsung\n"),
		[]byte("Bus 001 Device 001: ID 1d6b:0002 Linux Foundation\n"),
		[]byte("Bus 001 Device 002: ID 04e8:6860 Samsung\n"),
	}
	usbBusCommand = func() ([]byte, error) { out := outputs[0]; outputs = outputs[1:]; return out, nil }
	result := Sample(substrate.Linux)
	require.Equal(t, Present, result.Status)
	require.Equal(t, 2, result.FlapCount)
	require.Contains(t, result.Reason, "intermittent")
}
