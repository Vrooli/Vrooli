package metrics

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

func TestInsightSnapshotKeepsLateProviderRowsOut(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(2)
	_, err := db.ExecContext(ctx, Schema())
	require.NoError(t, err)
	store := NewSQLiteStore(db, scheduletest.New(time.Now()))
	sample := Sample{RoutingMode: "explicit_all", ResultCount: 1, SelectedProviderCount: 1, ProviderResults: map[string]ProviderResult{"one": {HitCount: 1}}}
	require.NoError(t, store.Record(ctx, sample))
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	require.NoError(t, err)
	defer tx.Rollback()
	reader := insightReader{db: tx}
	window := telemetryFilter{}
	totals, err := reader.queryUsage(ctx, window)
	require.NoError(t, err)
	require.EqualValues(t, 1, totals.TotalQueries)

	// A writer commits on the other WAL connection between report stages.
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	require.NoError(t, store.Record(writeCtx, sample))
	usage, err := reader.providerUsage(ctx, window)
	require.NoError(t, err)
	require.Len(t, usage, 1)
	require.Equal(t, totals.TotalQueries, usage[0].TimesRouted)
	require.NoError(t, tx.Rollback())
	next, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, next.TotalQueries)
	require.EqualValues(t, 2, next.ProviderUsage[0].TimesRouted)
}

func TestRoutingFanoutBandsAreNumericallyOrdered(t *testing.T) {
	db := databasetest.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	store := NewSQLiteStore(db, scheduletest.New(time.Now()))
	for _, n := range []int{25, 24, 13, 12, 7, 6, 2, 1, 0, -1} {
		require.NoError(t, store.Record(t.Context(), Sample{RoutingMode: "automatic", SelectedProviderCount: n}))
	}
	got, err := store.Insights(t.Context(), 0)
	require.NoError(t, err)
	var labels []string
	var counts []int64
	for _, b := range got.RoutingBuckets {
		labels = append(labels, b.FanoutBucket)
		counts = append(counts, b.Queries)
	}
	require.Equal(t, []string{"0", "1", "2-6", "7-12", "13-24", "25+", "unknown"}, labels)
	require.Equal(t, []int64{1, 1, 2, 2, 2, 1, 1}, counts)
}
