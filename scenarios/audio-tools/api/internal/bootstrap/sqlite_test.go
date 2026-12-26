package bootstrap_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"audio-tools/internal/bootstrap"
	"audio-tools/internal/modules"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
)

func TestOpenDB_MigratesRetainedEvidenceColumnsBeforeSchemaDriftCheck(t *testing.T) {
	// Storage is isolated by redirecting the class-root tree rather than by
	// naming a database file, so the legacy fixture must be seeded at exactly
	// the path this scenario's own identity resolves to.
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	path, err := storage.SQLitePath(storage.SQLiteConfig{Scenario: "audio-tools"})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(`CREATE TABLE qualification_evidence (
		id TEXT PRIMARY KEY,
		engine_id TEXT NOT NULL,
		strategy TEXT NOT NULL,
		policy_profile TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL,
		fault_profile TEXT NOT NULL DEFAULT '',
		passed INTEGER NOT NULL,
		artifact_ref TEXT NOT NULL,
		notes TEXT NOT NULL DEFAULT '',
		machine_json TEXT NOT NULL DEFAULT '{}',
		observed_at TEXT NOT NULL
	)`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	db, _, err := bootstrap.OpenDB(context.Background(), bootstrap.Env{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	row := db.QueryRowContext(context.Background(), `SELECT model_id, provider_tier FROM qualification_evidence LIMIT 1`)
	var model, providerTier string
	require.ErrorIs(t, row.Scan(&model, &providerTier), sql.ErrNoRows, "the migrated columns must be queryable even with no rows")
}

func TestOpenDB_UsesSingleProductSchema(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	db, _, err := bootstrap.OpenDB(context.Background(), bootstrap.Env{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	for _, table := range []string{"corpus_clips", "experiments", "experiment_runs"} {
		var found bool
		err := db.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)`, table).Scan(&found)
		require.NoError(t, err)
		require.Falsef(t, found, "retired lab table %s must not be created by the product schema", table)
	}
}

func TestOpenDB_PreservesExistingLegacyTables(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	path, err := storage.SQLitePath(storage.SQLiteConfig{Scenario: "audio-tools"})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(`CREATE TABLE corpus_clips (id TEXT PRIMARY KEY, blob_key TEXT, created_at TEXT)`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	productDB, _, err := bootstrap.OpenDB(context.Background(), bootstrap.Env{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, productDB.Close()) })
	var found bool
	err = productDB.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='corpus_clips')`).Scan(&found)
	require.NoError(t, err)
	require.True(t, found, "opening existing data must not drop formerly lab-owned tables")
	require.NotEmpty(t, modules.AllSchemas())
}
