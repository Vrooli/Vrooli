package desktophelper

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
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
	env["VROOLI_VARIANT"] = "convergence"
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"))
	env["VROOLI_VARIANT"] = "live"
	got := WithRuntimeOwner(env)
	require.Equal(t, cfg.HelperConfigPath, environment.Value(got, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"))
	require.Equal(t, filepath.Join(dir, "owner.json"), environment.Value(got, "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	env["DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"] = "/another/helper.json"
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
	delete(env, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG")
	require.NoError(t, os.Chmod(dir, 0755))
	require.Empty(t, environment.Value(WithRuntimeOwner(env), "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"))
}

func TestRuntimeOwnerSelectsOnePrivateDeployment(t *testing.T) {
	root, err := os.MkdirTemp("", "dc-")
	require.NoError(t, err)
	defer os.RemoveAll(root)
	require.NoError(t, os.Chmod(root, 0700))
	dir := filepath.Join(root, "vrooli-desktop-owner")
	owner := filepath.Join(dir, "owner.json")
	cfg, err := CreatePairablePortalOwner(dir, "node", "desktop", Config{SessionID: "86", WaylandBackend: "gnome"})
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		owner, helper, desktop string
		enabled                bool
	}{
		"discovered":             {enabled: true},
		"owner_only":             {owner: owner, enabled: true},
		"matching":               {owner: owner, helper: cfg.HelperConfigPath, enabled: true},
		"mixed":                  {owner: owner, helper: "/unrelated/helper.json"},
		"missing_explicit_owner": {owner: filepath.Join(root, "missing")},
		"unbundled_companion":    {owner: owner, desktop: "true"},
	} {
		t.Run(name, func(t *testing.T) {
			env := environment.MapReader{"XDG_RUNTIME_DIR": root, OwnerEnv: tc.owner, HelperEnv: tc.helper, "VROOLI_DESKTOP_MODE": tc.desktop}
			selected := WithRuntimeOwner(env)
			if tc.enabled {
				require.Equal(t, owner, environment.Value(selected, OwnerEnv))
				require.Equal(t, cfg.HelperConfigPath, environment.Value(selected, HelperEnv))
			} else {
				require.Empty(t, environment.Value(selected, OwnerEnv))
				require.Empty(t, environment.Value(selected, HelperEnv))
			}
		})
	}
}

func TestRuntimeOwnerEnrollmentAfterLaunch(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux login watcher")
	}
	root, err := os.MkdirTemp("", "dc-")
	require.NoError(t, err)
	defer os.RemoveAll(root)
	require.NoError(t, os.Chmod(root, 0700))
	env := environment.MapReader{"XDG_RUNTIME_DIR": root}
	dir := RuntimeOwnerDirectory(env)
	require.Equal(t, filepath.Join(root, "vrooli-desktop-owner"), dir)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ready := make(chan environment.Reader, 1)
	go func() {
		selected, err := WaitForOwner(ctx, env)
		if err != nil {
			t.Errorf("wait: %v", err)
		}
		ready <- selected
	}()
	// Give the watcher a chance to block in Read. Creation racing watch
	// installation must work equally well.
	select {
	case <-ready:
		t.Fatal("enabled without an enrollment")
	case <-time.After(20 * time.Millisecond):
	}
	require.NoDirExists(t, dir)
	cfg, err := CreatePairablePortalOwner(dir, "node", "desktop", Config{SessionID: "86", WaylandBackend: "gnome"})
	require.NoError(t, err)
	select {
	case got := <-ready:
		require.Equal(t, cfg.HelperConfigPath, environment.Value(got, HelperEnv))
	case <-ctx.Done():
		t.Fatal("missed login publication")
	}
}

func TestIdleDesktopEnrollmentStopsOnCancellation(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0700))
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := WaitForOwner(ctx, environment.MapReader{"XDG_RUNTIME_DIR": root}); done <- err }()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not interrupt dormant sidecar")
	}
}
