package main

import (
	"context"
	"path/filepath"
	"testing"

	factsH "code-facts/handlers/facts"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/storage"
)

func TestCacheSweepRetriesReclaimAfterWALReaderFinishes(t *testing.T) {
	ctx := context.Background()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "code-facts.db"), storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 8, MaxIdleConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	primary := db.Primary()
	if err := prepareDatabase(ctx, primary); err != nil {
		t.Fatal(err)
	}
	if _, err := primary.ExecContext(ctx, `
INSERT INTO code_facts_cache_entries (
  cache_key, scope, target_root, analyzer, provider, provider_version, schema_version,
  graph_hash, source_hash, config_hash, family_key, payload_bytes, payload_json,
  created_at_unix, last_used_at_unix
) VALUES ('old', 'graph', '', '', '', '', 'stale', '', '', '', '', ?, zeroblob(?), 0, 0)`, 70<<20, 70<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := primary.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	before, err := sqlitemaintenance.Measure(ctx, primary)
	if err != nil || before.AutoVacuum != "incremental" {
		t.Fatalf("fresh SQLite stats = %+v, error = %v", before, err)
	}

	reader, err := primary.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	var rows int
	if err := reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM code_facts_cache_entries`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("read snapshot count = %d, error = %v", rows, err)
	}

	blocked, err := factsH.SweepCache(ctx, primary, factsH.DefaultCacheMaxBytes())
	if err != nil || blocked.StaleRows != 1 || blocked.MaintenanceDeferred == "" {
		t.Fatalf("cache sweep with active reader = %+v, error = %v", blocked, err)
	}
	if err := reader.Rollback(); err != nil {
		t.Fatal(err)
	}

	// A sweep has a bounded vacuum budget. On a busy host the 70 MiB fixture
	// can require multiple passes even after the reader releases its snapshot.
	var reclaimed int64
	for pass := 1; ; pass++ {
		sweep, err := factsH.SweepCache(ctx, primary, factsH.DefaultCacheMaxBytes())
		if err != nil || sweep.StaleRows+sweep.ExpiredRows+sweep.EvictedRows != 0 {
			t.Fatalf("cache sweep after reader finished = %+v, error = %v", sweep, err)
		}
		reclaimed += sweep.DiskBytesReclaimed
		if sweep.MaintenanceDeferred == "" {
			break
		}
		if pass >= 5 || sweep.DiskBytesReclaimed <= 0 {
			t.Fatalf("cache reclaim stalled after %d passes: %+v", pass, sweep)
		}
	}
	if reclaimed <= 0 {
		t.Fatal("cache sweep did not reclaim disk space after reader finished")
	}
	after, err := sqlitemaintenance.Measure(ctx, primary)
	if err != nil || after.DatabaseBytes >= before.DatabaseBytes {
		t.Fatalf("after sweep = %+v, before = %+v, error = %v", after, before, err)
	}
}
