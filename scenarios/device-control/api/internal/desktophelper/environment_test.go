package desktophelper

import (
	"os"
	"path/filepath"
	"testing"

	"device-control/internal/environment"
	"github.com/stretchr/testify/require"
)

func TestPortalRuntimeDiscovery(t *testing.T) {
	root, err := os.MkdirTemp("", "dc-")
	require.NoError(t, err)
	defer os.RemoveAll(root)
	require.NoError(t, os.Chmod(root, 0700))
	dir := filepath.Join(root, "vrooli-desktop-owner")
	env := environment.MapReader{"XDG_RUNTIME_DIR": root}
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	require.NoDirExists(t, dir)
	cfg, err := CreatePairablePortalOwner(dir, "node", "desktop", Config{SessionID: "86", WaylandBackend: "gnome"})
	require.NoError(t, err)
	got := WithRuntimeOwner(env)
	require.Equal(t, cfg.HelperConfigPath, environment.Value(got, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"))
	require.Equal(t, filepath.Join(dir, "owner.json"), environment.Value(got, "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	env["DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"] = "/another/helper.json"
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	delete(env, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG")
	require.NoError(t, os.Chmod(dir, 0755))
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
}
