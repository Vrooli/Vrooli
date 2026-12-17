package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrRenewalNotFound = errors.New("renewal operation not found")

type Renewal struct {
	Key, Owner, InstanceID, Provider, ProviderInstanceID string
	PriorExpiresAt, RequestedUntil                       time.Time
	SpendKey, QuoteFingerprint, State, Reason            string
	CreatedAt, UpdatedAt                                 time.Time
}

func (r Repository) BeginRenewal(ctx context.Context, want Renewal) (Renewal, bool, error) {
	stamp := format(want.CreatedAt)
	res, err := r.DB.ExecContext(ctx, `INSERT INTO renewal_operations(idempotency_key,owner,instance_id,provider,provider_instance_id,prior_expires_at,requested_until,spend_idempotency_key,quote_fingerprint,state,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,'refused',?,?,?) ON CONFLICT(idempotency_key) DO NOTHING`, want.Key, want.Owner, want.InstanceID, want.Provider, want.ProviderInstanceID, format(want.PriorExpiresAt), format(want.RequestedUntil), want.SpendKey, want.QuoteFingerprint, want.Reason, stamp, stamp)
	if err != nil {
		return Renewal{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Renewal{}, false, err
	}
	got, err := r.GetRenewal(ctx, want.Key)
	if err != nil {
		return Renewal{}, false, err
	}
	if got.Owner != want.Owner || got.InstanceID != want.InstanceID || got.Provider != want.Provider || got.ProviderInstanceID != want.ProviderInstanceID || !got.PriorExpiresAt.Equal(want.PriorExpiresAt) || !got.RequestedUntil.Equal(want.RequestedUntil) || got.SpendKey != want.SpendKey || got.QuoteFingerprint != want.QuoteFingerprint {
		return Renewal{}, false, errors.New("renewal idempotency key is already bound to different immutable facts")
	}
	return got, n == 1, nil
}

func (r Repository) GetRenewal(ctx context.Context, key string) (Renewal, error) {
	var v Renewal
	var prior, requested, created, updated string
	err := r.DB.QueryRowContext(ctx, `SELECT idempotency_key,owner,instance_id,provider,provider_instance_id,prior_expires_at,requested_until,spend_idempotency_key,quote_fingerprint,state,reason,created_at,updated_at FROM renewal_operations WHERE idempotency_key=?`, key).Scan(&v.Key, &v.Owner, &v.InstanceID, &v.Provider, &v.ProviderInstanceID, &prior, &requested, &v.SpendKey, &v.QuoteFingerprint, &v.State, &v.Reason, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Renewal{}, ErrRenewalNotFound
	}
	if err != nil {
		return Renewal{}, fmt.Errorf("read renewal receipt: %w", err)
	}
	var parseErr error
	if v.PriorExpiresAt, parseErr = time.Parse(time.RFC3339Nano, prior); parseErr != nil {
		return Renewal{}, parseErr
	}
	if v.RequestedUntil, parseErr = time.Parse(time.RFC3339Nano, requested); parseErr != nil {
		return Renewal{}, parseErr
	}
	if v.CreatedAt, parseErr = time.Parse(time.RFC3339Nano, created); parseErr != nil {
		return Renewal{}, parseErr
	}
	if v.UpdatedAt, parseErr = time.Parse(time.RFC3339Nano, updated); parseErr != nil {
		return Renewal{}, parseErr
	}
	return v, nil
}
