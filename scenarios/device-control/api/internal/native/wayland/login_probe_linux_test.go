//go:build linux

package wayland

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func installProbeFixture(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "vrooli"), []byte("#!/bin/sh\n"+script+"\n"), 0700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestWaylandProbeReusesProcessAndReadsFreshEvidence(t *testing.T) {
	installProbeFixture(t, `i=0
while IFS= read -r request; do
  i=$((i+1))
  printf '{"sessionId":"86","peerPid":"%s"}\n' "$i"
done`)
	var probe SessionProbe
	defer probe.Close()
	first, err := probe.Check(context.Background())
	require.NoError(t, err)
	pid := probe.cmd.Process.Pid
	second, err := probe.Check(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(1), first.PeerPid)
	require.Equal(t, int64(2), second.PeerPid)
	require.Equal(t, pid, probe.cmd.Process.Pid)
}

func TestWaylandProbeCancellationStopsBlockedProcess(t *testing.T) {
	installProbeFixture(t, "read request\nexec sleep 30")
	var probe SessionProbe
	defer probe.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := probe.Check(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, probe.cmd)
}

func TestLiveWaylandHelperLoginBinding(t *testing.T) {
	id := os.Getenv("DEVICE_CONTROL_TEST_WAYLAND_SESSION")
	if id == "" {
		t.Skip("requires an exact local Wayland login ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	compositor := os.Getenv("DEVICE_CONTROL_TEST_WAYLAND_BACKEND")
	other, err := NewForSession(ctx, compositor, id+"-other")
	require.ErrorIs(t, err, ErrUnavailable)
	require.Nil(t, other)
	backend, err := NewForSession(ctx, compositor, id)
	require.NoError(t, err)
	t.Cleanup(func() { _ = backend.Close() })
	require.NoError(t, backend.CheckSession(ctx))
	require.NoError(t, backend.Close())
	require.Nil(t, backend.login.cmd)
	require.ErrorIs(t, backend.CheckSession(ctx), ErrUnavailable)
}
