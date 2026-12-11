package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// SnapshotDatabase writes a consistent copy of the SQLite database at dbPath to
// dest. SQLite's VACUUM INTO reads through one transaction, so a live writer
// cannot tear the copy; copying the file with the OS would.
//
// dest must not exist. The parent directory must already exist.
func SnapshotDatabase(ctx context.Context, dbPath, dest string) error {
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("snapshot source %s: %w", dbPath, err)
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("snapshot destination %s already exists", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("snapshot destination %s: %w", dest, err)
	}
	if _, err := os.Stat(filepath.Dir(dest)); err != nil {
		return fmt.Errorf("snapshot destination directory: %w", err)
	}
	db, err := sql.Open("sqlite", snapshotDSN(dbPath))
	if err != nil {
		return fmt.Errorf("open %s for snapshot: %w", dbPath, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("snapshot %s: %w", dbPath, err)
	}
	return nil
}

// snapshotDSN opens the database for the one read VACUUM INTO performs.
//
// busy_timeout is load-bearing. A forced transition snapshots the live serving
// database before it pauses anything, so the supervisor or a companion can be
// mid-commit or mid-checkpoint. Without the pragma SQLite returns SQLITE_BUSY
// at once and the transition refuses for a reason that has nothing to do with
// the transition. The wait is bounded so a genuinely wedged writer still ends
// in a clear refusal.
func snapshotDSN(path string) string {
	return "file:" + url.PathEscape(path) + "?_pragma=busy_timeout(10000)&_pragma=temp_store(MEMORY)"
}
