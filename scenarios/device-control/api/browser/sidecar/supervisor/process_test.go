package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/chromesandbox"
)

func TestRetainedNodeProcessUsesVerifiedLaunchAfterCrash(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "retained driver")
	require.NoError(t, os.Mkdir(cwd, 0700))
	node := filepath.Join(root, "verified node")
	entry := filepath.Join(cwd, "server.js")
	receipt := filepath.Join(cwd, "launch")
	require.NoError(t, os.WriteFile(entry, nil, 0600))
	require.NoError(t, os.WriteFile(node, []byte(`#!/bin/sh
printf '%s\n' "$0" "$PWD" "$@" "$PLAYWRIGHT_DRIVER_PORT" "$HISTORY_CALLBACK_URL" "$METRICS_PORT" "$VROOLI_RUNTIME_RELEASE_ID" "$VROOLI_START_OPERATION_ID" "${VROOLI_RETAINED_SIDECARS-unset}" "${CHROME_DEVEL_SANDBOX-}" "${NODE_OPTIONS-unset}" "${NODE_PATH-unset}" "launch complete" >> launch
exec /bin/sleep 60
`), 0700))
	t.Setenv("API_PORT", "18001")
	t.Setenv("PLAYWRIGHT_DRIVER_METRICS_PORT", "18003")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CHROME_DEVEL_SANDBOX", "/untrusted")
	t.Setenv("NODE_OPTIONS", "untrusted")
	t.Setenv("NODE_PATH", "/untrusted")
	t.Setenv("PLAYWRIGHT_DRIVER_SCRIPT", "mutable.js")
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "release")
	t.Setenv("VROOLI_START_OPERATION_ID", "start")
	t.Setenv(lifecycle.RetainedSidecarsEnv, "owner-only binding")

	argv := []string{node, "--no-global-search-paths", entry}
	process := NewRetainedNodeProcess(argv, cwd, 18002, testLogger())
	// The launch is fixed before the first spawn.
	argv[0], argv[2] = "node", "changed.js"
	sup := NewProcessSupervisor(testConfig(), process, func(context.Context) error { return nil }, testLogger())
	require.NoError(t, sup.Start(context.Background()))
	group, err := platform.ProcessGroupID(process.Pid())
	require.NoError(t, err)
	require.Equal(t, process.Pid(), group, "runtime shutdown must not race the owner checkpoint")
	t.Cleanup(func() { require.NoError(t, sup.Stop(context.Background())) })
	expected := node + "\n" + cwd + "\n--no-global-search-paths\n" + entry +
		"\n18002\nhttp://127.0.0.1:18001/api/v1/browser/internal/history-callback\n18003\nrelease\nstart\nunset\n" + chromesandbox.Helper() + "\nunset\nunset\nlaunch complete\n"
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(receipt)
		return err == nil && string(data) == expected
	}, 2*time.Second, 10*time.Millisecond)

	originalPID := process.Pid()
	running, err := os.FindProcess(originalPID)
	require.NoError(t, err)
	require.NoError(t, running.Kill())
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(receipt)
		return err == nil && string(data) == expected+expected &&
			process.Pid() != originalPID && sup.State() == StateRunning
	}, 2*time.Second, 10*time.Millisecond)
}

func TestDesktopDriverUsesOnlyPrivateNodeEnvironment(t *testing.T) {
	root := t.TempDir()
	node := filepath.Join(root, "node")
	require.NoError(t, os.WriteFile(filepath.Join(root, "server.js"), nil, 0600))
	require.NoError(t, os.WriteFile(node, []byte(`#!/bin/sh
printf '%s\n' "$ELECTRON_RUN_AS_NODE" "$PLAYWRIGHT_DRIVER_PORT" "${BROWSERBASE_API_KEY-unset}" > launch
`), 0700))
	t.Setenv("ELECTRON_RUN_AS_NODE", "")
	t.Setenv("PLAYWRIGHT_NODE_PATH", node)
	t.Setenv("PLAYWRIGHT_DRIVER_DIR", root)
	t.Setenv("PLAYWRIGHT_DRIVER_PORT", "18003")
	t.Setenv("PLAYWRIGHT_DRIVER_SCRIPT", "server.js")
	t.Setenv("BROWSERBASE_API_KEY", "never-inherit")
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	cfg := LoadConfig(nil)
	process := NewNodeProcess(cfg.NodePath, cfg.DriverDir, cfg.DriverScript, cfg.DriverPort, testLogger())
	require.NoError(t, process.Start())
	require.NoError(t, process.Wait())
	data, err := os.ReadFile(filepath.Join(root, "launch"))
	require.NoError(t, err)
	require.Equal(t, "\n18003\nunset\n", string(data))
	require.Empty(t, os.Getenv("ELECTRON_RUN_AS_NODE"))
}
