package commerce

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Refresh advances a compute hold by half its window once it reaches the
// midpoint. The original deadline is a compare-and-swap token. Lost replies
// return that same extension, even when another worker won the race.
func (s *QuotaReservationService) Refresh(ctx context.Context, id string, previous time.Time, request QuotaRequest) (QuotaHold, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id || s.db == nil || request.LimitKey != "compute_minutes" ||
		request.Amount < 1 || previous.IsZero() || request.Window < 2*time.Second || request.Window > 24*time.Hour || request.Window%time.Second != 0 {
		return QuotaHold{}, ErrQuotaConflict
	}
	request.Actor = strings.ToLower(strings.TrimSpace(request.Actor))
	limits, err := s.countLimits(ctx, request.Tier, request.LimitKey)
	if err != nil {
		return QuotaHold{}, err
	}
	var result QuotaHold
	err = retryQuotaTransaction(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		query := `SELECT user_identity,app_bundle_key,limit_key,reserved_amount,status,expires_at,window_seconds,billing_period FROM credit_reservations WHERE id=$1`
		if s.dialect != "sqlite" {
			query += " FOR UPDATE"
		}
		var actor, scope, period string
		var seconds int64
		hold := QuotaHold{ID: id}
		if err := tx.QueryRowContext(ctx, query, id).Scan(&actor, &scope, &hold.LimitKey, &hold.Amount, &hold.Status, &hold.ExpiresAt, &seconds, &period); err != nil {
			return err
		}
		if actor != request.Actor || scope != s.bundleKey {
			return ErrReservationNotOwned
		}
		at := s.now()
		target := previous.UTC().Add(request.Window / 2)
		if seconds != int64(request.Window/time.Second) || hold.Status != "pending" || hold.LimitKey != request.LimitKey || hold.Amount != request.Amount || !hold.ExpiresAt.After(at) || target.After(at.Add(request.Window)) {
			return ErrQuotaConflict
		}
		if hold.ExpiresAt.Equal(target) {
			hold.ExpiresAt = target
			result = hold
			return nil
		}
		if !hold.ExpiresAt.Equal(previous) {
			return ErrQuotaConflict
		}
		// Recheck both caps without counting the same minutes twice. This
		// matters when the original reservation uses the full subscription.
		left, err := s.remaining(ctx, tx, actor, hold.LimitKey, period, limits, at, hold.Amount, id)
		if err != nil {
			return err
		}
		if left >= 0 && hold.Amount > left {
			return ErrQuotaConflict
		}
		changed, err := tx.ExecContext(ctx, `UPDATE credit_reservations SET expires_at=$1 WHERE id=$2 AND status='pending' AND expires_at=$3`, target, id, hold.ExpiresAt)
		if err != nil {
			return err
		}
		if n, err := changed.RowsAffected(); err != nil || n != 1 {
			return ErrQuotaConflict
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		hold.ExpiresAt = target
		result = hold
		return nil
	})
	return result, err
}
