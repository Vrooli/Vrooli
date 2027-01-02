package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Querier is the SQL surface shared by a pool, connection and transaction.
type Querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const DefaultBatchPages = 1024

// ErrBusy means another SQLite connection prevented the work from finishing.
var ErrBusy = errors.New("SQLite is busy")

// IsBusy handles both a checkpoint's status row and driver result codes.
// SQLite's primary result code is the low byte of an extended result code.
func IsBusy(err error) bool {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return true
		}
	}
	return errors.Is(err, ErrBusy)
}

// Checkpoint truncates main's WAL. SQLite reports a blocked checkpoint in the
// first column of its result even when execution itself succeeds.
func Checkpoint(ctx context.Context, db Querier) error {
	var busy, logFrames, checkpointed int64
	if err := db.QueryRowContext(ctx, "PRAGMA main.wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		if IsBusy(err) {
			err = errors.Join(ErrBusy, err)
		}
		return fmt.Errorf("truncate WAL: %w", err)
	}
	if busy != 0 {
		return fmt.Errorf("truncate WAL (%d of %d frames checkpointed): %w", checkpointed, logFrames, ErrBusy)
	}
	return nil
}

// VacuumPages steps every result row. Each step can perform a page move, and
// abandoning the cursor early can cut reclamation short.
func VacuumPages(ctx context.Context, db Querier, pages int64) error {
	if pages <= 0 || pages > math.MaxInt32 {
		return fmt.Errorf("incremental vacuum batch must be between 1 and %d pages", math.MaxInt32)
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA main.incremental_vacuum(%d)", pages))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return rows.Err()
}
