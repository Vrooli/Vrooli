package recall

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScopedSnapshotRechecksVisibilityBeforeReturning(t *testing.T) {
	for _, budget := range []int64{0, 100} {
		var cache scopedSnapshot[int, string]
		revision, loads := 1, 0
		read := func() (int, error) { return revision, nil }
		load := func() (string, error) {
			loads++
			if loads == 1 {
				revision++ // withdrawal committed during projection
				return "withdrawn", nil
			}
			return "current", nil
		}
		got, stats, err := cache.getObserved(t.Context(), "team", read, load, func(string) int64 { return 1 }, budget)
		require.NoError(t, err)
		require.Equal(t, "current", got)
		require.Equal(t, 2, loads)
		require.True(t, stats.versionStable)
		require.Equal(t, revision, stats.versionBefore)
		if budget == 0 {
			require.Empty(t, cache.recent)
			require.Equal(t, "miss_over_budget", stats.cache)
		} else {
			require.Equal(t, "current", cache.recent[0].value)
		}
	}
}

func TestScopedSnapshotFailsClosedOnChurnOrLostVersion(t *testing.T) {
	for _, lost := range []bool{true, false} {
		var cache scopedSnapshot[int, string]
		sentinel := errors.New("revision unavailable")
		loads := 0
		read := func() (int, error) {
			if lost && loads > 0 {
				return 0, sentinel
			}
			return loads, nil
		}
		load := func() (string, error) { loads++; require.LessOrEqual(t, loads, 2); return "obsolete", nil }
		got, stats, err := cache.getObserved(t.Context(), "team", read, load, func(string) int64 { return 1 }, 100)
		require.Error(t, err)
		require.Empty(t, got)
		require.Empty(t, cache.loading)
		require.Empty(t, cache.recent)
		if lost {
			require.ErrorIs(t, err, sentinel)
			require.Equal(t, "miss_version_error", stats.cache)
		} else {
			require.Equal(t, 2, loads)
			require.Equal(t, "miss_version_changed", stats.cache)
		}
	}
}
