package main

import (
	"testing"
	"time"

	"brand-manager/internal/brands"
	"brand-manager/internal/candidates"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

func TestPickCommitsBrandHistoryAndSelectionTogether(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	for _, schema := range []string{brands.Schema(), candidates.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clk := scheduletest.New(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	repo := brands.NewSQLiteRepository(db, clk)
	brand, err := repo.Create(ctx, brands.Brand{Name: "River"})
	require.NoError(t, err)
	store := candidates.NewSQLiteStore(db, clk.Now, brands.RecordPickedMark(clk))
	for _, id := range []string{"old", "new"} {
		_, err = store.Create(ctx, candidates.Candidate{ID: id, BrandID: brand.ID, AssetID: "mark-" + id})
		require.NoError(t, err)
	}
	_, err = store.Pick(ctx, "old")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE TRIGGER reject_history BEFORE INSERT ON brand_versions BEGIN SELECT RAISE(ABORT, 'history unavailable'); END")
	require.NoError(t, err)
	_, err = store.Pick(ctx, "new")
	require.ErrorContains(t, err, "history unavailable")
	assertSelection := func(id string, version int) {
		t.Helper()
		picked, err := store.List(ctx, brand.ID, candidates.StatusPicked, 0, 0)
		require.NoError(t, err)
		require.Len(t, picked, 1)
		require.Equal(t, id, picked[0].ID)
		got, err := repo.Get(ctx, brand.ID)
		require.NoError(t, err)
		require.Equal(t, "mark-"+id, got.MarkAssetID)
		require.EqualValues(t, version, got.Version)
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM brand_versions WHERE brand_id=?", brand.ID).Scan(&count))
		require.Equal(t, version-1, count)
	}
	assertSelection("old", 2)
	_, err = db.ExecContext(ctx, "DROP TRIGGER reject_history")
	require.NoError(t, err)
	for range 2 {
		_, err = store.Pick(ctx, "new")
		require.NoError(t, err)
		assertSelection("new", 3)
	}
}
