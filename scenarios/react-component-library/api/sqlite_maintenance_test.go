package main

import (
	"context"
	"database/sql"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

func TestSQLiteMaintenanceReturnsFreedPagesOnSchedule(t *testing.T) {
	ctx := t.Context()
	dsn, err := sqliteDSN(filerouting.New(storage.Paths{DataDir: t.TempDir()}))
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	require.NoError(t, sqlitemaintenance.Initialize(ctx, db))
	_, err = db.ExecContext(ctx, `
CREATE TABLE evidence (id INTEGER PRIMARY KEY, payload BLOB NOT NULL);
INSERT INTO evidence VALUES (1, 'preserved evidence');
WITH RECURSIVE samples(n) AS (VALUES (2) UNION ALL SELECT n+1 FROM samples WHERE n < 145)
INSERT INTO evidence SELECT n, zeroblob(524288) FROM samples;
DELETE FROM evidence WHERE id > 1;
`)
	require.NoError(t, err)
	var busy, frames, checkpointed int
	require.NoError(t, db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &frames, &checkpointed))
	require.Zero(t, busy)
	before, err := sqlitemaintenance.Measure(ctx, db)
	require.NoError(t, err)
	require.Equal(t, "incremental", before.AutoVacuum)
	policy := sqlitemaintenance.DefaultPolicy()
	require.Greater(t, before.FreeBytes, policy.FreeTriggerBytes)

	clock := schedule.NewFake(time.Now())
	worker, cancel := context.WithCancel(ctx)
	logger := slog.New(slog.NewTextHandler(t.Output(), nil))
	done := startSQLiteMaintenance(worker, db, clock, logger)
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SQLite maintenance did not stop after cancellation")
		}
	})
	clock.Advance(retention.DefaultInterval)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		after, err := sqlitemaintenance.Measure(ctx, db)
		// A bounded pass may finish with committed page moves still in WAL.
		// Drive subsequent cycles so the scheduler can retry its checkpoint.
		clock.Advance(retention.DefaultInterval)
		require.NoError(c, err)
		require.Less(c, after.DatabaseBytes, before.DatabaseBytes)
		require.GreaterOrEqual(c, after.FreeBytes, policy.FreeFloorBytes)
	}, 15*time.Second, 100*time.Millisecond)
	var payload string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT payload FROM evidence WHERE id = 1`).Scan(&payload))
	require.Equal(t, "preserved evidence", payload)
}
