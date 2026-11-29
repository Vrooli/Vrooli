package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lifecycle"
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
printf '%s\n' "$0" "$PWD" "$@" "$PLAYWRIGHT_DRIVER_PORT" "$HISTORY_CALLBACK_URL" "$METRICS_PORT" "$VROOLI_RUNTIME_RELEASE_ID" "$VROOLI_START_OPERATION_ID" "${VROOLI_RETAINED_SIDECARS-unset}" "launch complete" >> launch
exec /bin/sleep 60
`), 0700))
	t.Setenv("API_PORT", "18001")
	t.Setenv("PLAYWRIGHT_DRIVER_METRICS_PORT", "18003")
	t.Setenv("PATH", t.TempDir())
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
	t.Cleanup(func() { require.NoError(t, sup.Stop(context.Background())) })
	expected := node + "\n" + cwd + "\n--no-global-search-paths\n" + entry +
		"\n18002\nhttp://127.0.0.1:18001/internal/history-callback\n18003\nrelease\nstart\nunset\nlaunch complete\n"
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
