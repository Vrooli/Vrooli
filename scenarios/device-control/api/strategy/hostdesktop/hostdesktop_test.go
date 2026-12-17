package hostdesktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/stretchr/testify/require"
)

func TestHostDesktopStrategyCapabilityTier(t *testing.T) { // [REQ:DVC-P1-004]
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	declaration, err := NewWithConfig(Config{}).Describe(context.Background())
	require.NoError(t, err)
	require.Contains(t, declaration.SupportedHostOS, "darwin")
	require.Contains(t, declaration.SupportedHostOS, "windows")
	require.NotEqual(t, strategy.StatusUnsupported, declaration.Status)
}

func TestHostDesktopInventoryHasNoUnsignedInputOrCapture(t *testing.T) {
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			strategy.HostOS = platform
			a := NewWithConfig(Config{Display: ":test", SessionType: "x11"})
			_, capture := any(a).(strategy.Observer)
			_, input := any(a).(strategy.InputActuator)
			require.False(t, capture)
			require.False(t, input)
			report := strategy.Verify(t.Context(), a)
			require.Empty(t, report.Failed)
			require.Equal(t, "structural-only", report.EvidenceClass)
			require.False(t, report.Promotable)
			devices, err := a.Enumerate(t.Context())
			require.NoError(t, err)
			if platform != "linux" {
				require.Empty(t, devices)
			}
		})
	}
}

func TestHostDesktopEnumeratesConfiguredTargetWithoutCapture(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-NAT-01]
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	a := NewWithConfig(Config{Display: ":test", HostNodeID: "node-1", SessionID: "session-1"})
	metadata, err := strategy.DescribeInventory(t.Context(), a)
	require.NoError(t, err)
	require.Equal(t, strategy.StatusUnverified, metadata.Capabilities[strategy.CapScreenshot].Status)
	devices, err := a.Enumerate(context.Background())
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Equal(t, "host-desktop", devices[0].ID)
	require.Equal(t, "Local desktop", devices[0].Name)
	require.Equal(t, "node-1:session-1", devices[0].Serial)
	require.Equal(t, "local", devices[0].Transport)
	require.Equal(t, strategy.StatusAvailable, devices[0].Health)
}

func TestHostDesktopUsesManagedHelperDisplayBinding(t *testing.T) {
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	configPath := filepath.Join(t.TempDir(), "helper.json")
	config := []byte(`{"display":0,"xauthority_file":"/run/user/1000/gdm/Xauthority"}`)
	require.NoError(t, os.WriteFile(configPath, config, 0o600))
	a := NewWithConfig(Config{HelperConfigPath: configPath})
	require.Equal(t, ":0", a.display)
	require.NoError(t, os.WriteFile(configPath, append(config, []byte(`{"display":7}`)...), 0600))
	require.Empty(t, NewWithConfig(Config{HelperConfigPath: configPath}).display)
}

func TestHostDesktopIgnoresHelperConfigWithoutDisplayBinding(t *testing.T) {
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	configPath := filepath.Join(t.TempDir(), "helper.json")
	require.NoError(t, os.WriteFile(configPath, []byte(`{"xauthority_file":"/run/user/1000/gdm/Xauthority"}`), 0o600))
	a := NewWithConfig(Config{HelperConfigPath: configPath})
	require.Empty(t, a.display)
}

func TestWaylandSessionDoesNotFallbackToX11(t *testing.T) {
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	a := NewWithConfig(Config{SessionType: "wayland", WaylandDisplay: "wayland-0", Display: ":99"})
	d, err := a.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusUnavailable, d.Capabilities[strategy.CapScreenshot].Status)
	require.Contains(t, d.Capabilities[strategy.CapScreenshot].Reason, "portal-backed")
	require.Equal(t, strategy.StatusUnavailable, d.Capabilities[strategy.CapSemanticTree].Status)
	devices, err := a.Enumerate(t.Context())
	require.NoError(t, err)
	require.Empty(t, devices)
}

func TestHostDesktopIgnoresPortalBindingDefaultDisplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"wayland_backend":"gnome","display":0}`), 0600))
	require.Empty(t, NewWithConfig(Config{HelperConfigPath: path}).display)
}
