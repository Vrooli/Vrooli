package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/storage"
)

func TestPrepareDatabaseInitializesFreshFilesAndPreservesLegacyState(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{name: "fresh", mode: "incremental"},
		{name: "legacy", mode: "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "cartographer.db"), storage.SQLiteTuning{})
			if err != nil {
				t.Fatal(err)
			}
			db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			primary := db.Primary()
			if tc.name == "legacy" {
				if _, err := primary.ExecContext(ctx, `CREATE TABLE legacy_state (value TEXT); INSERT INTO legacy_state (value) VALUES ('retained')`); err != nil {
					t.Fatal(err)
				}
			}
			if err := prepareDatabase(ctx, primary); err != nil {
				t.Fatal(err)
			}
			stats, err := sqlitemaintenance.Measure(ctx, primary)
			if err != nil || stats.AutoVacuum != tc.mode {
				t.Fatalf("SQLite stats = %+v, error = %v, want mode %q", stats, err, tc.mode)
			}
			if tc.name == "legacy" {
				var value string
				if err := primary.QueryRowContext(ctx, `SELECT value FROM legacy_state`).Scan(&value); err != nil || value != "retained" {
					t.Fatalf("legacy value = %q, error = %v", value, err)
				}
			}
		})
	}
}
