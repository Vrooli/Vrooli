package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// BootStartLimit bounds how long an unfinished start after a boot is believed
// to be under way. After it whoever restores apps no longer waits.
const BootStartLimit = 30 * time.Minute

// BootStart is the one ordered start after the computer came up.
type BootStart struct {
	HostBootID string
	StartedAt  time.Time
	FinishedAt *time.Time
}

// UnderWay reports whether things are still being started in order.
func (b BootStart) UnderWay(now time.Time) bool {
	return b.HostBootID != "" && b.FinishedAt == nil && now.Sub(b.StartedAt) < BootStartLimit
}

// BeginBootStart records that the start for this boot began, or returns the
// record of the one that already did.
func (s *SQLiteStore) BeginBootStart(ctx context.Context, bootID string) (BootStart, error) {
	if bootID == "" {
		return BootStart{}, errors.New("begin boot start: the boot id is required")
	}
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM runtime_boot_starts WHERE host_boot_id <> ?`, bootID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO runtime_boot_starts (host_boot_id, started_at) VALUES (?, ?)
ON CONFLICT(host_boot_id) DO NOTHING`, bootID, formatTime(s.now()))
		return err
	})
	if err != nil {
		return BootStart{}, err
	}
	return s.LatestBootStart(ctx)
}

// FinishBootStart records that everything had its turn.
func (s *SQLiteStore) FinishBootStart(ctx context.Context, bootID string) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runtime_boot_starts SET finished_at = ? WHERE host_boot_id = ? AND finished_at IS NULL`, formatTime(s.now()), bootID)
		return err
	})
}

// LatestBootStart is the newest record, or the zero value when there is none.
func (s *SQLiteStore) LatestBootStart(ctx context.Context) (BootStart, error) {
	var out BootStart
	var started string
	var finished sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT host_boot_id, started_at, finished_at FROM runtime_boot_starts ORDER BY started_at DESC LIMIT 1`).Scan(&out.HostBootID, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return BootStart{}, nil
	}
	if err != nil {
		return BootStart{}, err
	}
	if out.StartedAt, err = sqliteutil.ParseRequiredTime(started); err != nil {
		return BootStart{}, err
	}
	out.FinishedAt, err = sqliteutil.ParseOptionalTime(finished)
	return out, err
}
