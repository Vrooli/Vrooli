package iossimctl

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Describe must declare the macOS host substrate even when the local host is
// not macOS, so placement can resolve the simulator onto a trusted macOS node
// instead of treating the requirement as a dead end.
func TestDescribeDeclaresMacOSHostSubstrate(t *testing.T) {
	declaration, err := NewWithConfig(Config{UDID: "simulator-123", HostOS: substrate.Linux}).Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{string(substrate.MacOSHost)}, declaration.Substrates)
}

// Enumerate is gated on the injected host operating system, not a package
// global: a macOS control plane enumerates, a non-macOS one does not.
func TestEnumerateIsGatedOnInjectedHostOS(t *testing.T) {
	adapter := NewWithConfig(Config{UDID: "simulator-123", HostOS: substrate.Linux})
	devices, err := adapter.Enumerate(context.Background())
	require.NoError(t, err)
	require.Empty(t, devices)

	// ForDevice fences the selected UDID while preserving the injected host OS.
	fenced, ok := adapter.ForDevice("other").(*Adapter)
	require.True(t, ok)
	require.Equal(t, substrate.Linux, fenced.hostOS)
}

func TestNewWithUDIDKeepsResolvedConfiguration(t *testing.T) {
	adapter := NewWithUDID(" simulator-123 ")
	require.Equal(t, "simulator-123", adapter.udid)
}

func TestObserveWithoutSelectedUDIDFailsClosed(t *testing.T) {
	frame, err := New().Observe(context.Background())
	require.Empty(t, frame)
	var unavailable *strategy.AvailabilityError
	require.ErrorAs(t, err, &unavailable)
	require.Contains(t, unavailable.Reason, "no iOS simulator UDID is selected")
}

func TestSelectBootedDeviceRequiresExactPresentBootedUDID(t *testing.T) {
	listed := simctlDeviceList{Devices: map[string][]simctlDeviceInfo{
		"iOS 18.0": {
			{UDID: "booted-1", Name: "iPhone Test", State: "Booted"},
			{UDID: "shutdown-1", Name: "iPhone Other", State: "Shutdown"},
		},
	}}

	selected, err := selectBootedDevice(listed, "booted-1")
	require.NoError(t, err)
	require.Equal(t, "booted-1", selected.UDID)
	require.Equal(t, "iPhone Test", selected.Name)

	_, err = selectBootedDevice(listed, "shutdown-1")
	var unavailable *strategy.AvailabilityError
	require.ErrorAs(t, err, &unavailable)
	require.Contains(t, unavailable.Reason, "not booted")

	_, err = selectBootedDevice(listed, "missing-1")
	require.ErrorAs(t, err, &unavailable)
	require.Contains(t, unavailable.Reason, "not present")
}

func TestSelectBootedDeviceRequiresIOSRuntime(t *testing.T) {
	for _, family := range []string{"iOS", "watchOS", "tvOS"} {
		listed := simctlDeviceList{Devices: map[string][]simctlDeviceInfo{"com.apple.CoreSimulator.SimRuntime." + family + "-18-0": {{UDID: "selected", State: "Booted"}}}}
		_, err := selectBootedDevice(listed, "selected")
		require.Equal(t, family == "iOS", err == nil)
	}
}
