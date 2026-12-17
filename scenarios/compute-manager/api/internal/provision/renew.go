package provision

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// A credit refresh protects the existing lease. It never extends the rental.
// Check the same eligibility again when switching the instance pointer since
// a manual release, expiry, or another worker can win during the credit call.
const renewable = ` FROM instances i JOIN reservations r ON r.id=i.reservation_id
 WHERE i.state IN ('running','INSTANCE_STATE_RUNNING') AND r.state='held'
 AND r.quantity>0 AND r.meter_key='compute_minutes'
 AND julianday(i.expires_at)>julianday(?)
 AND julianday(r.held_at)<=julianday(?)
 AND NOT EXISTS (SELECT 1 FROM release_operations op WHERE op.instance_id=i.id
 AND op.provider=i.provider AND op.provider_instance_id=i.provider_instance_id AND op.state<>'refused')
 AND NOT EXISTS (SELECT 1 FROM reservations prior WHERE prior.id=r.supersedes AND prior.state='held')`

type renewalCandidate struct {
	instance, tenant, previous, intent string
	amount                             int64
}

func (s Service) RenewReservations(ctx context.Context) error {
	if s.DB == nil || s.Window <= 0 {
		return nil
	}
	now := s.now()
	rows, err := s.DB.QueryContext(ctx, `SELECT i.id,i.tenant,r.id,r.intent_id,r.quantity`+renewable, now.Format(time.RFC3339Nano), now.Add(-s.Window/2).Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	defer rows.Close()
	var candidates []renewalCandidate
	for rows.Next() {
		var c renewalCandidate
		if err := rows.Scan(&c.instance, &c.tenant, &c.previous, &c.intent, &c.amount); err != nil {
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
	// Refresh the original purchase only. The subscription adapter also
	// checks the session and binds the reservation to this configured payer.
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
 AND q.state='approved' AND json_extract(q.quote_json,'$.payer_binding')=?)`, c.intent, c.tenant, c.instance, c.previous, binding).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return errors.New("cannot verify original subscription for renewal")
		}
	}
	next, err := s.Meter.Reserve(ctx, c.tenant, float64(c.amount), s.Window)
	if err != nil {
		return err
	}
	if next.ID == "" || next.ID == c.previous {
		return errors.New("credit service did not issue a distinct reservation")
	}
	linked, err := s.linkSuccessor(ctx, c, next.ID)
	if !linked {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(err, s.Meter.Release(cleanup, next.ID))
	}
	if err != nil {
		return err
	}
	return s.ReleaseReservation(ctx, c.previous)
}

func (s Service) linkSuccessor(ctx context.Context, c renewalCandidate, id string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := s.now()
	result, err := tx.ExecContext(ctx, `UPDATE instances SET reservation_id=? WHERE id IN (SELECT i.id`+renewable+`
 AND i.id=? AND i.tenant=? AND r.id=? AND r.intent_id=? AND r.quantity=?)`, id, now.Format(time.RFC3339Nano), now.Add(-s.Window/2).Format(time.RFC3339Nano), c.instance, c.tenant, c.previous, c.intent, c.amount)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reservations (id,intent_id,instance_id,supersedes,meter_key,state,held_at,quantity) VALUES (?,?,?,?,'compute_minutes','held',?,?)`, id, c.intent, c.instance, c.previous, now.Format(time.RFC3339Nano), c.amount)
	if err != nil {
		return false, err
	}
	// A commit error can be ambiguous. Keep both external holds for reconciliation.
	return true, tx.Commit()
}
