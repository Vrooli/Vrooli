package expiry

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/instance"
	"compute-manager/internal/provider"
)

type Sweeper struct {
	DB       *sql.DB
	Provider provider.AbsenceVerifier
	Finalize func(context.Context, string, float64) error
	Now      func() time.Time
}

type candidate struct{ id, remote, tenant, reservation, created, expiry string }

// Run is scoped to one configured rental provider. Other providers and
// external hosts never inherit its authority, even for identical remote IDs.
func (s Sweeper) Run(ctx context.Context) error {
	if s.DB == nil || s.Provider == nil || s.Provider.Name() == "" {
		return errors.New("expiry dependencies unavailable")
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	now := s.Now().UTC()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,provider_instance_id,tenant,reservation_id,created_at,expires_at FROM instances WHERE provider=? AND state IN ('running','INSTANCE_STATE_RUNNING') AND expires_at<>'' ORDER BY id`, s.Provider.Name())
	if err != nil {
		return err
	}
	defer rows.Close()
	var items []candidate
	var failures []error
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.remote, &c.tenant, &c.reservation, &c.created, &c.expiry); err != nil {
			return err
		}
		expiry, err := time.Parse(time.RFC3339Nano, c.expiry)
		if err != nil {
			failures = append(failures, fmt.Errorf("invalid expiry for %s", c.id))
			continue
		}
		if !expiry.IsZero() && !expiry.After(now) {
			items = append(items, c)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, c := range items {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		if err := s.release(ctx, c); err != nil {
			failures = append(failures, fmt.Errorf("expire %s: %w", c.id, err))
		}
	}
	repo := instance.Repository{DB: s.DB}
	if err := repo.RetrySettlements(ctx, s.Provider.Name(), now, s.Finalize); err != nil {
		failures = append(failures, err)
	}
	if err := repo.RecheckReleases(ctx, s.Provider, s.Now, s.Finalize); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (s Sweeper) release(ctx context.Context, c candidate) error {
	created, err := time.Parse(time.RFC3339Nano, c.created)
	now := s.Now().UTC()
	if err != nil || created.IsZero() || created.After(now) || c.remote == "" {
		return errors.New("invalid rental identity or creation time")
	}
	repo := instance.Repository{DB: s.DB}
	key := fmt.Sprintf("expiry-%x", sha256.Sum256([]byte(c.id)))
	claim, first, err := repo.BeginExpiry(ctx, instance.Release{Key: key, Owner: c.tenant, InstanceID: c.id, Provider: s.Provider.Name(), ProviderInstanceID: c.remote, Action: "expire", CreatedAt: now}, c.expiry, c.reservation)
	if err != nil {
		return err
	}
	// A crash between the durable claim and the sole dispatch write leaves
	// an untouched pending receipt. ReleaseRental consumes it atomically.
	// Once dispatched, only the readback loop can confirm the outcome.
	if !first && (claim.State != "pending" || claim.Reason != "") {
		return nil
	}
	receipt, err := repo.ReleaseRental(ctx, claim, s.Provider, c.reservation, created, s.Now, s.Finalize)
	if err != nil {
		return err
	}
	if receipt.State != "released" {
		return errors.New(receipt.Reason)
	}
	return nil
}
