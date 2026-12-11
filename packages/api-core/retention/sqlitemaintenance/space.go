package sqlitemaintenance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"

	"github.com/vrooli/api-core/retention"
)

// ErrInsufficientSpace refuses a legacy conversion without sufficient disk
// space for the rewrite.
var ErrInsufficientSpace = retention.ErrInsufficientSpace

// checkSpace budgets the compacted temporary copy plus SQLite's write-ahead
// log or rollback journal. Rollback mode can journal the old file's tail
// before truncation, so budget the allocated image in that mode.
func checkSpace(ctx context.Context, conn *sql.Conn, st Stats, opts Options) error {
	var journal string
	if err := conn.QueryRowContext(ctx, "PRAGMA main.journal_mode").Scan(&journal); err != nil {
		return fmt.Errorf("read journal mode: %w", err)
	}
	dbDir := filepath.Dir(st.Path)
	var tempDir string
	if opts.TempDir != nil {
		tempDir = opts.TempDir()
	} else {
		var configured string
		err := conn.QueryRowContext(ctx, "PRAGMA temp_store_directory").Scan(&configured)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read SQLite temporary directory: %w", err)
		}
		tempDir, err = sqliteTempDir(configured)
		if err != nil {
			return fmt.Errorf("%w: locate SQLite temporary directory: %w", ErrInsufficientSpace, err)
		}
	}
	freeSpace := opts.FreeSpace
	if freeSpace == nil {
		freeSpace = retention.FreeSpace
	}
	margin := opts.Policy.SpaceMarginBytes
	// Give the live-image estimate 15% for pointer maps and WAL frame
	// headers. Reserve at least a page for an empty database.
	copyBytes := max(st.LiveBytes, st.PageSize)
	copyBytes += copyBytes / 100 * 15
	dbWrite := copyBytes
	if journal != "wal" {
		dbWrite = max(copyBytes, st.PageCount*st.PageSize)
	}
	needDB := addMargin(dbWrite, margin)
	needTemp := addMargin(copyBytes, margin)
	switch same, known := sameFilesystem(dbDir, tempDir); {
	case !known:
		// Either path could be on the shared device. Require the combined
		// peak at both paths when we cannot distinguish their devices.
		needDB = addMargin(dbWrite+copyBytes, margin)
		needTemp = needDB
	case same:
		needDB = addMargin(dbWrite+copyBytes, margin)
		needTemp = 0
	}
	for _, check := range []struct {
		dir  string
		need int64
	}{{dbDir, needDB}, {tempDir, needTemp}} {
		if check.need == 0 {
			continue
		}
		free, err := freeSpace(check.dir)
		if err != nil {
			return fmt.Errorf("%w: measure %s: %w", ErrInsufficientSpace, check.dir, err)
		}
		if free < check.need {
			return fmt.Errorf("%w: %s has %d bytes free, conversion needs %d", ErrInsufficientSpace, check.dir, free, check.need)
		}
	}
	return nil
}

func addMargin(bytes, margin int64) int64 {
	if margin > math.MaxInt64-bytes {
		return math.MaxInt64
	}
	return bytes + margin
}
