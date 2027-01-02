package sqliteutil

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
)

// Inspect reads an existing store in one SQLite snapshot without opening a
// writer, applying migrations or creating sidecars. A missing database returns
// the zero value. A missing or unreadable part of a transaction is an error.
func Inspect[T any](ctx context.Context, path string, read func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	before, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, linkErr := os.Lstat(path); !errors.Is(linkErr, os.ErrNotExist) {
			return zero, err
		}
		for _, suffix := range []string{"-wal", "-journal", "-shm"} {
			if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
				return zero, fmt.Errorf("database missing with possible %s sidecar", suffix)
			}
		}
		return zero, nil
	}
	if err != nil {
		return zero, err
	}
	if !before.Mode().IsRegular() {
		return zero, fmt.Errorf("expected a regular database file at %s", path)
	}
	dsn := "file:" + url.PathEscape(path) + "?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(5000)"
	// A live WAL must be included. For a closed database immutable mode
	// prevents SQLite from creating a WAL just to inspect the file.
	_, err = os.Stat(path + "-wal")
	closed := errors.Is(err, os.ErrNotExist)
	if closed {
		if _, err := os.Stat(path + "-journal"); !errors.Is(err, os.ErrNotExist) {
			return zero, errors.New("cannot rule out an unfinished SQLite transaction")
		}
		dsn += "&immutable=1"
	} else if err != nil {
		return zero, err
	} else if _, err := os.Stat(path + "-shm"); err != nil {
		return zero, fmt.Errorf("cannot inspect a WAL without its shared-memory file: %w", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return zero, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	data, err := read(tx)
	if err != nil {
		return zero, err
	}
	after, err := os.Stat(path)
	if err != nil {
		return zero, err
	}
	if !os.SameFile(before, after) {
		return zero, errors.New("database replaced during inspection")
	}
	if closed {
		if _, err := os.Stat(path + "-wal"); !errors.Is(err, os.ErrNotExist) || before.ModTime() != after.ModTime() || before.Size() != after.Size() {
			return zero, errors.New("database changed during inspection")
		}
	}
	return data, nil
}
