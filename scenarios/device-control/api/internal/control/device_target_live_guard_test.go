package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCachedDisplayGuardBoundsProbesAndNeverCachesFailure(t *testing.T) {
	now := time.Unix(1000, 0)
	checks := 0
	failing := false
	guard := cachedDisplayGuard(time.Second, func() time.Time { return now }, func() bool {
		checks++
		return !failing
	})

	require.True(t, guard())
	require.True(t, guard())
	require.Equal(t, 1, checks, "repeated frames inside the interval reuse one display probe")
	now = now.Add(time.Second)
	require.True(t, guard())
	require.Equal(t, 2, checks, "the next interval probes again")

	failing = true
	now = now.Add(time.Second)
	require.False(t, guard(), "a failed probe ends the stream")
	require.Equal(t, 3, checks)
	failing = false
	require.True(t, guard())
	require.Equal(t, 4, checks, "failure is not cached, so the next guard re-probes")
}
