package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativeServiceManager_KnownForBuildTarget(t *testing.T) {
	got := NativeServiceManager()
	switch runtime.GOOS {
	case "linux":
		require.Equal(t, ServiceManagerSystemd, got)
	case "darwin":
		require.Equal(t, ServiceManagerLaunchd, got)
	case "windows":
		require.Equal(t, ServiceManagerWindows, got)
	default:
		require.Equal(t, ServiceManagerUnknown, got)
	}
}

func TestStateDir_OverrideIsCreated(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "nested", "agent")
	t.Setenv("BRIDGE_AGENT_STATE_DIR", target)

	got, err := StateDir()
	require.NoError(t, err)
	require.Equal(t, target, got)

	info, err := os.Stat(got)
	require.NoError(t, err)
	require.True(t, info.IsDir())
}

func TestStateDir_DefaultUnderUserConfigDir(t *testing.T) {
	// Force a clean override-free resolution by pointing the shared per-user
	// state root at a temp location via the platform-appropriate env var.
	t.Setenv("BRIDGE_AGENT_STATE_DIR", "")
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", base)
		t.Setenv("HOME", base)
	case "darwin":
		t.Setenv("XDG_STATE_HOME", base)
	default:
		t.Setenv("XDG_STATE_HOME", base)
	}

	got, err := StateDir()
	require.NoError(t, err)
	if runtime.GOOS == "windows" {
		require.Contains(t, filepath.ToSlash(got), "Vrooli/Bridge/agent")
	} else {
		require.Equal(t, filepath.Join(base, "vrooli-bridge-agent"), got)
	}

	info, err := os.Stat(got)
	require.NoError(t, err)
	require.True(t, info.IsDir())
}
