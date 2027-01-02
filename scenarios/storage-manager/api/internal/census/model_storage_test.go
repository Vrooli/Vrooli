package census

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
)

func TestPreviousModelStorageSkipsSameObservationAndLegacyReports(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	ctx := t.Context()
	_, err := database.ExecContext(ctx, Schema())
	require.NoError(t, err)
	store := NewSnapshotStore(database)
	root := t.TempDir()
	now := time.Now().UTC()
	before := now.Add(-6 * time.Hour)
	bytes := int64(120)
	sample := ModelStorageSample{ObservedAt: before, Roots: []ModelRootSample{
		{ID: "known/cache", Status: "measured", AllocatedBytes: &bytes},
	}}
	_, err = store.Save(ctx, Report{Root: root, ModelStorage: &sample})
	require.NoError(t, err)
	_, err = store.Save(ctx, Report{Root: root, ModelStorage: &ModelStorageSample{ObservedAt: now}})
	require.NoError(t, err)
	_, err = store.Save(ctx, Report{Root: root})
	require.NoError(t, err)
	found, err := store.PreviousModelStorage(ctx, root, now)
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, sample, *found)

	found, err = store.PreviousModelStorage(ctx, root, before)
	require.NoError(t, err)
	require.Nil(t, found)
	found, err = store.PreviousModelStorage(ctx, t.TempDir(), now)
	require.NoError(t, err)
	require.Nil(t, found)
}
