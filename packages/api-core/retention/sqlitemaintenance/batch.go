package sqlitemaintenance

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/vrooli/api-core/retention/internal/sqlite"
)

// DefaultBatchPages reclaims at most 4 MiB of free pages per transaction at
// SQLite's default page size.
const DefaultBatchPages = sqlite.DefaultBatchPages

// BatchDatabase is the SQL surface used by owners that schedule and serialize
// individual incremental transactions themselves.
type BatchDatabase interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ErrBusy indicates a checkpoint could not complete due to SQLite contention.
var ErrBusy = sqlite.ErrBusy

// Checkpoint truncates the main database's WAL. It honors the connection's
// configured lock wait; Maintain uses fail-fast locking for scheduled passes.
func Checkpoint(ctx context.Context, db BatchDatabase) error {
	return sqlite.Checkpoint(ctx, db)
}

// ReleaseFreePagesBatch returns logical bytes released by one incremental
// vacuum transaction and whether the freelist can be drained further.
// A zero or negative batch size selects DefaultBatchPages. Database owners
// may serialize the call with other writers for accurate per-batch accounting.
// Physical space is measured after a WAL checkpoint by Maintain.
func ReleaseFreePagesBatch(ctx context.Context, db BatchDatabase, batchPages int64) (releasedBytes int64, more bool, err error) {
	if batchPages <= 0 {
		batchPages = DefaultBatchPages
	}
	var mode, pageSize, free int64
	err = db.QueryRowContext(ctx, `
		SELECT a.auto_vacuum, s.page_size, f.freelist_count
		FROM pragma_auto_vacuum() AS a
		CROSS JOIN pragma_page_size() AS s
		CROSS JOIN pragma_freelist_count() AS f`).Scan(&mode, &pageSize, &free)
	if err != nil {
		return 0, false, fmt.Errorf("read SQLite freelist: %w", err)
	}
	if mode != 2 || free == 0 {
		return 0, false, nil
	}
	after, err := vacuumBatch(ctx, db, min(free, batchPages))
	if err != nil {
		return 0, false, err
	}
	return max(free-after, 0) * pageSize, after > 0 && after < free, nil
}

func vacuumBatch(ctx context.Context, db BatchDatabase, pages int64) (remaining int64, err error) {
	if err := sqlite.VacuumPages(ctx, db, pages); err != nil {
		return 0, fmt.Errorf("incremental vacuum: %w", err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA main.freelist_count").Scan(&remaining); err != nil {
		return 0, fmt.Errorf("read freelist after incremental vacuum: %w", err)
	}
	return remaining, nil
}
