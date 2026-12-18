package sidecar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/supervisor"
)

func TestLoadRetainedDriverRequiresOwnerBinding(t *testing.T) {
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "")
	t.Setenv(lifecycle.RetainedSidecarsEnv, "{broken")
	launch, err := LoadRetainedDriver()
	require.NoError(t, err)
	require.Nil(t, launch)

	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "release")
	t.Setenv("VROOLI_START_OPERATION_ID", "start")
	_, err = LoadRetainedDriver()
	require.ErrorContains(t, err, "decode retained sidecar")

	t.Setenv(lifecycle.RetainedSidecarsEnv, "{}")
	_, err = LoadRetainedDriver()
	require.ErrorContains(t, err, "missing its launch binding")

	t.Setenv(lifecycle.RetainedSidecarsEnv, `{"playwright-driver":{"argv":["node","server.js"],"cwd":"driver"}}`)
	_, err = LoadRetainedDriver()
	require.ErrorContains(t, err, "invalid Node launch binding")
}

func TestRetainedDriverRequiresAllocatedLoopbackAndSupervision(t *testing.T) {
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "release")
	t.Setenv("VROOLI_START_OPERATION_ID", "start")
	t.Setenv("NODE_OPTIONS", "")
	t.Setenv("NODE_PATH", "")
	t.Setenv(lifecycle.RetainedSidecarsEnv, `{"playwright-driver":{"argv":["/retained/bin/node","--no-global-search-paths","/retained/driver/server.js"],"cwd":"/retained/driver"}}`)
	launch, err := LoadRetainedDriver()
	require.NoError(t, err)
	require.Equal(t, "release", launch.releaseID)
	require.Equal(t, "start", launch.startOperationID)
	cfg := supervisor.DefaultConfig()
	cfg.DriverPort = 18002
	require.NoError(t, launch.validateConfig(cfg, "http://127.0.0.1:18002"))
	require.ErrorContains(t, launch.validateConfig(cfg, "http://127.0.0.1:39400"), "supervised loopback")
	cfg.Enabled = false
	require.ErrorContains(t, launch.validateConfig(cfg, "http://127.0.0.1:18002"), "requires API supervision")

	t.Setenv("NODE_PATH", filepath.Join(os.TempDir(), "unexpected loader path"))
	_, err = LoadRetainedDriver()
	require.ErrorContains(t, err, "cannot use NODE_PATH")
}
