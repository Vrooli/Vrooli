package hub

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A local day can be 25 hours when clocks go back.
const maxScopedNotificationLifetime = 25 * time.Hour

// SendScopedFrom persists the notice, its initial state and its routing deadline
// in one transaction. Replays inherit the first acceptance and never route it twice.
func (s *Service) SendScopedFrom(ctx context.Context, source string, in SendInput, expires time.Time) (Notification, error) {
	now := s.clock.Now()
	if expires.IsZero() || expires.Sub(now) > maxScopedNotificationLifetime || strings.TrimSpace(in.Category) == "" {
		return Notification{}, fmt.Errorf("%w: a category and bounded expiry are required", ErrInvalidArgument)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Notification{}, err
	}
	defer tx.Rollback()
	// Acquire the writer before the lookup so concurrent retries see the winner.
	if err := s.ensureRecipientUsing(ctx, tx, in.RequestedBy); err != nil {
		return Notification{}, err
	}
	existing, err := s.findByIdempotencyUsing(ctx, tx, in.RequestedBy, in.IdempotencyKey)
	if err == nil {
		var expiry string
		err = tx.QueryRowContext(ctx, `SELECT expires_at FROM scoped_notifications WHERE notification_id=?`, existing.ID).Scan(&expiry)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Notification{}, err
		}
		if expiry != storedTime(expires) || existing.SourceScenario != in.SourceScenario ||
			existing.Category != in.Category || existing.Title != in.Title || existing.Body != in.Body ||
			existing.SensitivityLabel != in.SensitivityLabel || existing.ContextURL != in.ContextURL {
			return Notification{}, fmt.Errorf("%w: the key already identifies different terms", ErrInvalidArgument)
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Notification{}, err
	}
	if !now.Before(expires) {
		return Notification{}, fmt.Errorf("%w: the notice has expired", ErrInvalidArgument)
	}
	n, _, err := s.persistNotificationUsing(ctx, tx, in)
	if err != nil {
		return Notification{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO scoped_notifications(notification_id,expires_at) VALUES (?,?)`, n.ID, storedTime(expires)); err != nil {
		return Notification{}, err
	}
	if err := tx.Commit(); err != nil {
		return Notification{}, err
	}
	s.observeCatalog(ctx, n, n.CreatedAt)
	s.dispatchDirect(ctx, n.ID, source)
	return n, nil
}

func (s *Service) scopedExpiry(ctx context.Context, id string) (time.Time, error) {
	var expiry string
	err := s.db.QueryRowContext(ctx, `SELECT expires_at FROM scoped_notifications WHERE notification_id=?`, id).Scan(&expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, expiry)
}

// A provider can accept a notice and lose the response. Until it can confirm
// an idempotent send, the durable pre-send claim prevents an automatic repeat
// (or app fallback) even if the Hub stops before writing its receipt.
func (s *Service) claimScopedTarget(ctx context.Context, id string, target channelTarget) (bool, error) {
	sum := sha256.Sum256([]byte(strings.Join([]string{target.Channel, target.MachineID, target.Address, target.App}, "\x00")))
	endpointKey := hex.EncodeToString(sum[:])
	scopeKey := "scope:endpoint:" + endpointKey
	// A paired app and Chimesail are alternative routes to the same device.
	// Claim the group and the endpoint atomically, preserving existing exact
	// endpoint claims so a mixed-version restart cannot replay the same route.
	if target.PushGroup != "" {
		group := sha256.Sum256([]byte(target.PushGroup))
		scopeKey = "scope:device:" + hex.EncodeToString(group[:])
	}
	// An in-flight notice from an older build has only opaque endpoint hashes.
	// Their device cannot be reconstructed after its routing changes. Keep
	// any receipts and settle the unknown attempts without touching a provider.
	res, err := s.db.ExecContext(ctx, `WITH keys(target_key) AS (VALUES (?), (?)),
		previous AS MATERIALIZED (
			SELECT target_key FROM scoped_notification_attempts WHERE notification_id=?
		)
		INSERT OR IGNORE INTO scoped_notification_attempts(notification_id,target_key)
		SELECT ?,target_key FROM keys
		WHERE NOT EXISTS(SELECT 1 FROM previous WHERE target_key IN (SELECT target_key FROM keys))
		  AND (NOT EXISTS(SELECT 1 FROM previous) OR EXISTS(SELECT 1 FROM previous WHERE target_key GLOB 'scope:*'))`,
		scopeKey, endpointKey, id, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
