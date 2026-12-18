package operator

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalWorkspaceOwnerAgreesOnlyOnPersonalPeer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("paired lifecycle workspaces use Linux IPC")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("VROOLI_DESKTOP_MODE", "")
	t.Setenv("VROOLI_LIFECYCLE_MANAGED", "true")
	t.Setenv("VROOLI_SCENARIO", "device-control")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	path := filepath.Join(dir, "vrooli", "web-console", "browser-access.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.Equal(t, key("local-workspace"), resolveLocalOwner())
	for _, invalid := range []string{`{"requireSignIn":true,"owner":"account"}`, `{"owner":""}`, `{"owner":`} {
		require.NoError(t, os.WriteFile(path, []byte(invalid), 0600))
		require.Equal(t, key("device-control:local-owner"), resolveLocalOwner())
	}
	require.NoError(t, os.WriteFile(path, []byte(`{"owner":"account"}`), 0600))
	require.Equal(t, key("account"), resolveLocalOwner())
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	require.Equal(t, key("device-control:local-owner"), resolveLocalOwner())
	t.Setenv("VROOLI_DESKTOP_MODE", "")
	t.Setenv("VROOLI_AUTH_MODE", "remote_vrooli")
	require.Equal(t, key("device-control:local-owner"), resolveLocalOwner())
}
