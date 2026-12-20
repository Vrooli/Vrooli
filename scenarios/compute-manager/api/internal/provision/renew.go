package provision

import (
	"context"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/meter"
)

// A refresh only protects the original reservation. It never buys more
// minutes, extends the rental, or changes the release target.
const renewable = ` FROM instances i JOIN reservations r ON r.id=i.reservation_id
 WHERE i.state IN ('running','INSTANCE_STATE_RUNNING') AND r.state='held'
 AND r.quantity>0 AND r.meter_key='compute_minutes'
 AND julianday(i.expires_at)>julianday(?)
 AND COALESCE(julianday(r.expires_at),0)<=julianday(?)
 AND NOT EXISTS (SELECT 1 FROM release_operations op WHERE op.instance_id=i.id
 AND op.provider=i.provider AND op.provider_instance_id=i.provider_instance_id AND op.state<>'refused')`

type renewalCandidate struct {
	instance, tenant, id, intent, expires string
	amount                                int64
}

func (s Service) RenewReservations(ctx context.Context) error {
	if s.DB == nil || s.Window <= 0 {
		return nil
	}
	now := s.now()
	rows, err := s.DB.QueryContext(ctx, `SELECT i.id,i.tenant,r.id,r.intent_id,r.quantity,r.expires_at`+renewable, now.Format(time.RFC3339Nano), now.Add(s.Window/2).Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	defer rows.Close()
	var candidates []renewalCandidate
	for rows.Next() {
		var c renewalCandidate
		if err := rows.Scan(&c.instance, &c.tenant, &c.id, &c.intent, &c.amount, &c.expires); err != nil {
			return err
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var failures []error
	for _, c := range candidates {
		if err := s.renew(ctx, c); err != nil {
			failures = append(failures, fmt.Errorf("refresh reservation for %s: %w", c.instance, err))
		}
	}
	return errors.Join(failures...)
}

func (s Service) renew(ctx context.Context, c renewalCandidate) error {
	// Another worker may have refreshed, released or expired the rental
	// since selection. Recheck eligibility before and after the remote call.
	const current = renewable + ` AND i.id=? AND i.tenant=? AND r.id=? AND r.intent_id=? AND r.quantity=? AND r.expires_at=?`
	args := func(now time.Time) []any {
		return []any{now.Format(time.RFC3339Nano), now.Add(s.Window / 2).Format(time.RFC3339Nano), c.instance, c.tenant, c.id, c.intent, c.amount, c.expires}
	}
	var active bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+current+`)`, args(s.now())...).Scan(&active); err != nil || !active {
		return err
	}
	expiry, err := time.Parse(time.RFC3339Nano, c.expires)
	if err != nil {
		return errors.New("cannot verify the original reservation deadline")
	}
	if s.Billing != nil {
		payer, err := s.Billing.Payer(c.tenant)
		binding := payerBinding(c.tenant, payer)
		if err != nil || binding == "" {
			return errors.New("original subscription unavailable")
		}
		var matches bool
		err = s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM instance_intents t
 JOIN spend_quotes q ON q.idempotency_key=t.idempotency_key AND q.provider=t.provider
 JOIN instances i ON i.provider=t.provider AND i.provider_instance_id=t.instance_id AND i.tenant=t.requested_by
 WHERE t.id=? AND t.state='fulfilled' AND t.requested_by=? AND i.id=? AND i.reservation_id=?
 AND q.state='approved' AND json_extract(q.quote_json,'$.payer_binding')=?)`, c.intent, c.tenant, c.instance, c.id, binding).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return errors.New("cannot verify original subscription for renewal")
		}
	}
	next, err := s.Meter.Refresh(ctx, c.tenant, meter.Reservation{ID: c.id, ExpiresAt: expiry}, c.amount, s.Window)
	if err != nil {
		return err
	}
	now := s.now()
	if !next.ExpiresAt.After(now) {
		return errors.New("refreshed compute reservation expired")
	}
	// If the local write fails, the same previous expiry is a replay key
	// at LPBS. No successor holds or compensation calls are needed.
	_, err = s.DB.ExecContext(ctx, `UPDATE reservations SET expires_at=? WHERE id IN (SELECT r.id`+current+`)`, append([]any{next.ExpiresAt.UTC().Format(time.RFC3339Nano)}, args(now)...)...)
	return err
}
