// Package ledgerdb wires the owner policy for Source Ledger's two SQLite files.
package ledgerdb

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

const Scenario = "source-ledger"

func LedgerConfig() storage.SQLiteConfig {
	return storage.SQLiteConfig{Scenario: Scenario}
}

func FilesIndexConfig() storage.SQLiteConfig {
	return storage.SQLiteConfig{Scenario: Scenario, Filename: "files-index.db", Class: storage.ClassCache}
}

// Open initializes a new file before its domain creates any schema. An existing
// ledger can still serve with its prior auto-vacuum mode.
func Open(ctx context.Context, cfg storage.SQLiteConfig) (*database.RoutedDB, error) {
	path, err := storage.SQLitePath(cfg)
	if err != nil {
		return nil, err
	}
	cfg.DirPerm = 0o700
	dsn, err := storage.SQLiteDSN(cfg)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		if err := restrictLedgerFiles(path); err != nil {
			return nil, err
		}
	}
	var readDSN string
	if cfg.Filename == "" {
		readDSN, err = storage.SQLiteReadPoolDSNAt(path, cfg.Tuning)
		if err != nil {
			return nil, err
		}
	}
	db, err := openWithReadPool(ctx, dsn, readDSN)
	if err != nil {
		return nil, err
	}
	if err := sqlitemaintenance.Initialize(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// Restrict both the journal and its derived cache. A SQLite sidecar can
// contain journal payloads, so it inherits the same ownership boundary.
func restrictLedgerFiles(path string) error {
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("ledger parent must be a direct directory: %s", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("protect ledger directory: %w", err)
	}
	for _, filename := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Lstat(filename)
		if os.IsNotExist(err) {
			if filename != path {
				continue
			}
			file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return fmt.Errorf("create private ledger file: %w", err)
			}
			if err := file.Close(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("ledger storage must be a regular file: %s", filename)
		}
		if err := os.Chmod(filename, 0o600); err != nil {
			return fmt.Errorf("protect ledger file: %w", err)
		}
	}
	return nil
}

func open(ctx context.Context, dsn string) (*database.RoutedDB, error) {
	return openWithReadPool(ctx, dsn, "")
}

func openWithReadPool(ctx context.Context, dsn, readDSN string) (*database.RoutedDB, error) {
	return database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, ReadDSN: readDSN, MaxOpenConns: 1, MaxIdleConns: 1})
}

// OpenExistingReadOnly participates in SQLite's normal locking and reads
// committed WAL frames. The source file must already exist.
func OpenExistingReadOnly(ctx context.Context, path string) (*database.RoutedDB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(absolute); err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(absolute)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath, RawQuery: "mode=ro"}).String()
	return open(ctx, uri)
}

// RunMaintenance services the two primary files serially. The worker can
// reclaim already-free pages and checkpoint WAL; domain records belong to
// their own retention policy. Legacy conversion is never part of this loop.
func RunMaintenance(ctx context.Context, clock schedule.Clock, log *slog.Logger, ledger, filesIndex sqlitemaintenance.Handle) {
	runMaintenance(ctx, clock, log, retention.DefaultInterval, sqlitemaintenance.DefaultPolicy(), ledger, filesIndex)
}

func runMaintenance(ctx context.Context, clock schedule.Clock, log *slog.Logger, interval time.Duration, policy sqlitemaintenance.Policy, ledger, filesIndex sqlitemaintenance.Handle) {
	stores := []struct {
		name string
		db   sqlitemaintenance.Handle
	}{{"ledger", ledger}, {"files-index", filesIndex}}
	timer := clock.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			for _, store := range stores {
				if ctx.Err() != nil {
					return
				}
				maintain(ctx, log.With("store", store.name), store.db, policy)
			}
			timer.Reset(interval)
		}
	}
}

func maintain(ctx context.Context, logger *slog.Logger, db sqlitemaintenance.Handle, policy sqlitemaintenance.Policy) {
	result, err := sqlitemaintenance.Maintain(ctx, db, sqlitemaintenance.Options{Policy: policy, Logger: logger})
	if err != nil {
		if ctx.Err() == nil {
			logger.WarnContext(ctx, "SQLite maintenance failed", "error", err)
		}
		return
	}
	level := slog.LevelDebug
	if result.ReturnedPages > 0 || result.ReclaimedBytes > 0 || result.Deferred != "" {
		level = slog.LevelInfo
	}
	logger.Log(ctx, level, "SQLite maintenance cycle", "auto_vacuum", result.After.AutoVacuum,
		"database_bytes_before", result.Before.DatabaseBytes, "database_bytes_after", result.After.DatabaseBytes,
		"wal_bytes_before", result.Before.WALBytes, "wal_bytes_after", result.After.WALBytes,
		"free_pages_before", result.Before.FreePages, "free_pages_after", result.After.FreePages,
		"returned_pages", result.ReturnedPages, "reclaimed_bytes", result.ReclaimedBytes, "deferred", result.Deferred)
}
