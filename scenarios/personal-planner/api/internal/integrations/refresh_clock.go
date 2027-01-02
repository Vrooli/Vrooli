package integrations

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

type refreshLease struct {
	token          string
	retryAfter     time.Duration
	previousStatus string
	previousFresh  bool
}

func (r *SQLiteRepository) claimProviderRefresh(ctx context.Context, automatic bool, now, revision int64) (refreshLease, error) {
	if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO provider_refresh_clock(id) VALUES ('google-calendar')`); err != nil {
		return refreshLease{}, err
	}
	token := uuid.NewString()
	var acquired string
	err := r.db.QueryRowContext(ctx, `UPDATE provider_refresh_clock
		SET lease_until=?,lease_token=?
		WHERE id='google-calendar' AND lease_until<=?
		  AND COALESCE((SELECT revision FROM provider_connections WHERE id='google-calendar'),1)=?
		  AND (NOT ? OR (due_at<=? AND NOT EXISTS (
		    SELECT 1 FROM provider_connections WHERE id='google-calendar' AND status IN ('disconnected','reauth_required')
		  )))
		RETURNING lease_token`, now+45, token, now, revision, automatic, now).Scan(&acquired)
	if errors.Is(err, sql.ErrNoRows) {
		return refreshLease{}, nil
	}
	return refreshLease{token: acquired}, err
}

func (r *SQLiteRepository) releaseProviderRefresh(ctx context.Context, token string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE provider_refresh_clock SET lease_until=0,lease_token='' WHERE id='google-calendar' AND lease_token=?`, token)
	return err
}

// Advance the durable clock in the same transaction as the projection and
// connection revision. A replaced or expired lease cannot publish a batch.
func (r *SQLiteRepository) finishProviderRefresh(ctx context.Context, tx *sql.Tx, lease refreshLease, successful bool) error {
	now := r.clock.Now()
	if successful {
		result, err := tx.ExecContext(ctx, `UPDATE provider_refresh_clock
			SET due_at=?,failures=0,lease_until=0,lease_token=''
			WHERE id='google-calendar' AND lease_token=? AND lease_until>?`,
			now.Add(refreshInterval).Unix(), lease.token, now.Unix())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return ErrConflict{googleConnectionID}
		}
		return err
	}
	// Use connection-local backoff, capped at 15 minutes for ordinary
	// outages. A provider Retry-After can defer polling for up to a day.
	cooldown := max(time.Minute, min(lease.retryAfter, 24*time.Hour))
	result, err := tx.ExecContext(ctx, `UPDATE provider_refresh_clock
		SET due_at=?+MAX(?,MIN(900,(60 << MIN(failures,4)))),
		    failures=MIN(failures+1,5),lease_until=0,lease_token=''
		WHERE id='google-calendar' AND lease_token=? AND lease_until>?`,
		now.Unix(), int64(cooldown/time.Second), lease.token, now.Unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrConflict{googleConnectionID}
	}
	return err
}
