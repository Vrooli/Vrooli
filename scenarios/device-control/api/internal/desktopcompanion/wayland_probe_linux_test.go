//go:build linux

package desktopcompanion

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
	var probe waylandSessionProbe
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
	var probe waylandSessionProbe
	defer probe.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := probe.Check(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, probe.cmd)
}
