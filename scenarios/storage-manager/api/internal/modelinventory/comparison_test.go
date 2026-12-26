package modelinventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"storage-manager/internal/census"
)

func TestChangeRequiresMatchingPathsAndComparableMeasurements(t *testing.T) {
	now := time.Now()
	previousBytes, currentBytes := int64(100), int64(200)
	report := &Report{ObservedAt: now, Roots: []Root{
		{ID: "growth", Path: "/growth", CanonicalPath: "/growth", Status: "measured", AllocatedBytes: &currentBytes},
		{ID: "created", Path: "/created", CanonicalPath: "/created", Status: "measured", AllocatedBytes: &currentBytes},
		{ID: "removed", Path: "/removed", Status: "absent"},
		{ID: "repointed", Path: "/alias", CanonicalPath: "/new-target", Status: "measured", AllocatedBytes: &currentBytes},
		{ID: "incomplete", Path: "/partial", Status: "partial", AllocatedBytes: &currentBytes},
		{ID: "new-scope", Path: "/new-scope", Status: "measured", AllocatedBytes: &currentBytes},
	}}
	prior := &census.ModelStorageSample{ObservedAt: now.Add(-time.Minute), Roots: []census.ModelRootSample{
		{ID: "growth", Path: "/growth", CanonicalPath: "/growth", Status: "measured", AllocatedBytes: &previousBytes},
		{ID: "created", Path: "/created", Status: "absent"},
		{ID: "removed", Path: "/removed", CanonicalPath: "/removed", Status: "measured", AllocatedBytes: &previousBytes},
		{ID: "repointed", Path: "/alias", CanonicalPath: "/old-target", Status: "measured", AllocatedBytes: &previousBytes},
		{ID: "incomplete", Path: "/partial", Status: "measured", AllocatedBytes: &previousBytes},
	}}

	first := Compare(report, nil)
	require.Equal(t, "unknown", first.Status)
	require.Nil(t, first.PriorObservedAt)
	require.NotEmpty(t, first.Evidence)

	change := Compare(report, prior)
	require.Equal(t, "observed", change.Status)
	require.Equal(t, prior.ObservedAt, *change.PriorObservedAt)
	require.Equal(t, int64(100), *change.Roots[0].AllocatedDeltaBytes)
	require.Equal(t, int64(200), *change.Roots[1].AllocatedDeltaBytes)
	require.Equal(t, int64(-100), *change.Roots[2].AllocatedDeltaBytes)
	for _, item := range change.Roots[3:] {
		require.Nil(t, item.AllocatedDeltaBytes)
		require.NotEmpty(t, item.Evidence)
	}
}
