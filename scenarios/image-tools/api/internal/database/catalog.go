package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/database/sqlite"
	"github.com/vrooli/api-core/storage"
)

// CatalogConfig derives both pools from the same variant-aware data root as
// managed originals. Keep one writer and use the routed WAL read pool for
// interactive browsing while imports and local indexing are in progress.
func CatalogConfig(ctx context.Context, roots storage.Paths) (database.Config, error) {
	cfg := database.Config{Driver: database.DriverSQLite, Scenario: "image-tools", MaxOpenConns: 1, MaxIdleConns: 1}
	legacy, err := storage.SQLitePath(storage.SQLiteConfig{Scenario: cfg.Scenario})
	if err != nil {
		return cfg, err
	}
	dst := filepath.Join(roots.DataDir, "image-tools.db")
	if err = adoptCatalog(ctx, legacy, dst); err != nil {
		return cfg, err
	}
	cfg.DSN, err = storage.SQLiteDSNAt(dst, storage.SQLiteTuning{Synchronous: "FULL", SecureDelete: true})
	if err != nil {
		return cfg, err
	}
	cfg.ReadDSN, err = storage.SQLiteReadPoolDSNAt(dst, storage.SQLiteTuning{})
	return cfg, err
}

// Preserve the old file as a recovery point. SQLite online backup captures a consistent
// snapshot including committed WAL pages. A failed or interrupted migration
// never publishes a partial database or replaces an existing destination.
func adoptCatalog(ctx context.Context, legacy, destination string) error {
	if filepath.Clean(legacy) == filepath.Clean(destination) {
		return nil
	}
	if _, err := os.Lstat(destination); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(legacy); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return sqlite.Snapshot(ctx, legacy, destination)
}
