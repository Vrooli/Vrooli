// Package sqlite provides SQLite-specific operations for API Core database
// users. Importing this package registers the SQLite driver. Applications
// that only use other databases need not link it.
package sqlite

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/retry"
	"github.com/vrooli/api-core/storage"
	"modernc.org/sqlite"
)

// MustRegisterDeterministicScalar installs an application-owned pure function
// in all future SQLite connections, including routed readers and test pools.
// Call once during package initialization, before opening any database.
func MustRegisterDeterministicScalar(name string, arity int32, fn func([]driver.Value) (driver.Value, error)) {
	sqlite.MustRegisterDeterministicScalarFunction(name, arity, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return fn(args)
	})
}

// Snapshot publishes a private, consistent copy of an existing SQLite file
// including committed WAL pages. Callers supply both resolved storage paths.
// A missing source stays missing and an existing destination is never replaced.
func Snapshot(ctx context.Context, source, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return &os.PathError{Op: "snapshot", Path: destination, Err: os.ErrExist}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dsn, err := storage.SQLiteLiveReadOnlyDSNAt(source)
	if err != nil {
		return err
	}
	db, err := database.Connect(ctx, database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
		// This is a single-file migration. A missing file must fail promptly.
		Retry: &retry.Config{MaxAttempts: 1},
	})
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	dir := filepath.Dir(destination)
	if err := storage.EnsureDirectory(dir, 0700); err != nil {
		return err
	}
	f, err := storage.CreateTempFile(dir, ".snapshot-*.db")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer storage.RemoveFile(tmp)
	if err := f.Close(); err != nil {
		return err
	}
	dst, err := storage.SQLiteSnapshotDSNAt(tmp)
	if err != nil {
		return err
	}
	if err = conn.Raw(func(raw any) error {
		db, ok := raw.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite connection does not support online backup")
		}
		job, err := db.NewBackup(dst)
		if err != nil {
			return err
		}
		for more := true; more && err == nil; {
			if err = ctx.Err(); err == nil {
				more, err = job.Step(2048)
			}
		}
		return errors.Join(err, job.Finish())
	}); err != nil {
		return fmt.Errorf("snapshot SQLite source: %w", err)
	}

	f, err = storage.OpenFile(tmp, os.O_RDWR, storage.SecretFilePerm)
	if err != nil {
		return err
	}
	if err = errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// A hard link is atomic and refuses to clobber a destination created
	// after the initial check, including another concurrent migration.
	if err = os.Link(tmp, destination); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}
