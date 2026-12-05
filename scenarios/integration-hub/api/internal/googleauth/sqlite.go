package googleauth

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

type SQLDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SQLiteAttempts uses one conditional UPDATE as the claim transaction. It
// works across processes sharing the same database, unlike an in-memory lock.
type SQLiteAttempts struct{ db SQLDB }

func NewSQLiteAttempts(db SQLDB) *SQLiteAttempts { return &SQLiteAttempts{db: db} }

func (s *SQLiteAttempts) Create(ctx context.Context, a Attempt) error {
	if a.ID == "" || a.Owner == "" || a.ProfileID == "" || a.SecretRef == "" || a.ExpiresAt.IsZero() {
		return ErrAttemptUnavailable
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO google_authorization_attempts (id, owner, profile_id, secret_ref, state_digest, nonce_digest, profile_digest, expires_at_ns, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending')`, a.ID, a.Owner, a.ProfileID, a.SecretRef, a.StateDigest[:], a.NonceDigest[:], a.ProfileDigest[:], a.ExpiresAt.UnixNano())
	return err
}

func (s *SQLiteAttempts) Claim(ctx context.Context, state [32]byte, owner string, now time.Time) (Attempt, error) {
	var a Attempt
	var stateDigest, nonceDigest, profileDigest []byte
	var expires int64
	err := s.db.QueryRowContext(ctx, `UPDATE google_authorization_attempts SET status = 'claimed'
		WHERE state_digest = ? AND owner = ? AND status = 'pending' AND expires_at_ns > ?
		RETURNING id, owner, profile_id, secret_ref, state_digest, nonce_digest, profile_digest, expires_at_ns`, state[:], owner, now.UnixNano()).Scan(&a.ID, &a.Owner, &a.ProfileID, &a.SecretRef, &stateDigest, &nonceDigest, &profileDigest, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, ErrAttemptUnavailable
	}
	if err != nil {
		return Attempt{}, err
	}
	if len(stateDigest) != 32 || len(nonceDigest) != 32 || len(profileDigest) != 32 {
		return Attempt{}, ErrAttemptUnavailable
	}
	copy(a.StateDigest[:], stateDigest)
	copy(a.NonceDigest[:], nonceDigest)
	copy(a.ProfileDigest[:], profileDigest)
	a.ExpiresAt = time.Unix(0, expires).UTC()
	return a, nil
}

// ExpireOne atomically makes an expired pending attempt unclaimable, or
// returns an earlier cleanup that was interrupted. Claimed attempts receive a
// ten-minute grace after expiry so interrupted callbacks can be cleaned up.
// Concurrent cleaners may observe the same expired row; deletion is idempotent.
func (s *SQLiteAttempts) ExpireOne(ctx context.Context, now time.Time) (Attempt, error) {
	var a Attempt
	err := s.db.QueryRowContext(ctx, `UPDATE google_authorization_attempts SET status='expired'
		WHERE id=(SELECT id FROM google_authorization_attempts WHERE status='expired' OR (status='pending' AND expires_at_ns<=?) OR (status='claimed' AND expires_at_ns<=?) ORDER BY expires_at_ns,id LIMIT 1)
		RETURNING id, owner, profile_id, secret_ref`, now.UnixNano(), now.Add(-10*time.Minute).UnixNano()).Scan(&a.ID, &a.Owner, &a.ProfileID, &a.SecretRef)
	if errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, ErrAttemptUnavailable
	}
	if err != nil {
		return Attempt{}, err
	}
	return a, nil
}

// ForgetExpired is called only after version-bound verifier cleanup succeeds.
func (s *SQLiteAttempts) ForgetExpired(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM google_authorization_attempts WHERE id=? AND status='expired'`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAttemptUnavailable
	}
	return nil
}
