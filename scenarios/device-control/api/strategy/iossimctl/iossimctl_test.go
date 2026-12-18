package iossimctl

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/placement"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Describe must declare the macOS host substrate even when the local host is
// not macOS, so placement can resolve the simulator onto a trusted macOS node
// instead of treating the requirement as a dead end.
func TestDescribeDeclaresMacOSHostSubstrate(t *testing.T) {
	previous := strategy.HostOS
	strategy.HostOS = "linux"
	t.Cleanup(func() { strategy.HostOS = previous })

	declaration, err := NewWithUDID("simulator-123").Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{string(placement.MacOSHost)}, declaration.Substrates)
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
