package provision

import (
	"compute-manager/internal/meter"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Resolve the same owner before submitting usage and when recording the
// receipt. A lost reply reuses the reservation and exact minute count.
const settlementOwner = ` FROM reservations r
 JOIN instances i ON i.id=r.instance_id AND i.reservation_id=r.id AND i.tenant<>'' AND r.meter_key='compute_minutes'
 JOIN instance_intents t ON t.id=r.intent_id AND t.requested_by=i.tenant AND t.provider=i.provider
 AND t.instance_id=i.provider_instance_id AND t.state='fulfilled'`

func (s Service) ReleaseReservation(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	if err := s.Meter.Release(ctx, id); err != nil {
		return err
	}
	return s.markSettled(ctx, id, "released", 0)
}

func (s Service) FinalizeReservation(ctx context.Context, id string, amount float64) error {
	if id == "" {
		return nil
	}
	// Preserve the subscription ledger's whole-minute settlement policy.
	if _, err := meter.Minutes(amount); err != nil || amount < 1 {
		return errors.New("invalid settlement duration")
	}
	minutes := int64(amount)
	if s.DB == nil {
		return errors.New("compute settlement requires a durable reservation")
	}
	var state, created, expiry, destroyed, instanceState, source string
	var reserved int64
	var settled sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, `SELECT r.state,r.quantity,u.quantity,i.created_at,i.expires_at,i.destroyed_at,i.state,i.provider`+settlementOwner+`
 LEFT JOIN usage_records u ON u.id='settlement:'||r.id AND u.instance_id=i.id AND u.tenant=i.tenant
 WHERE r.id=?`, id).Scan(&state, &reserved, &settled, &created, &expiry, &destroyed, &instanceState, &source); err != nil {
		return fmt.Errorf("verify compute settlement owner: %w", err)
	}
	// Preserve the full provider interval for reconciliation. Subscription
	// usage ends at the accepted deadline if cleanup or readback ran late.
	// A client cannot reduce or increase the interval via a retry.
	if DirectCloud(source) || expiry != "" && destroyed != "" {
		// A committed rental is now linked at creation. Only an authoritative
		// end can turn that live reservation into settled usage.
		if destroyed == "" || destroyed == "1970-01-01T00:00:00Z" {
			return errors.New("provider release has not been confirmed")
		}
		start, e1 := time.Parse(time.RFC3339Nano, created)
		until, e2 := time.Parse(time.RFC3339Nano, expiry)
		end, e3 := time.Parse(time.RFC3339Nano, destroyed)
		if e1 != nil || e2 != nil || e3 != nil || start.IsZero() || until.IsZero() || end.Before(start) || (instanceState != "destroyed" && instanceState != "INSTANCE_STATE_DESTROYED") || amount != max(1, end.Sub(start).Minutes()) {
			return errors.New("settlement does not match the recorded provider interval")
		}
		if until.Before(end) {
			minutes = min(reserved, max(1, int64(until.Sub(start).Minutes())))
		}
	}
	if state == "finalized" && settled.Valid && settled.Int64 == minutes {
		return nil
	}
	if state != "held" || settled.Valid || minutes > reserved {
		return errors.New("settlement conflicts with authorized compute minutes")
	}
	if err := s.Meter.Finalize(ctx, id, float64(minutes)); err != nil {
		return err
	}
	return s.markSettled(ctx, id, "finalized", minutes)
}

func (s Service) markSettled(ctx context.Context, id, state string, minutes int64) error {
	if s.DB == nil {
		return nil
	}
	// A confirmed settlement and its owner-visible usage must survive a
	// disconnect together. Retrying the same hold cannot append a second row.
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := s.DB.BeginTx(persist, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(persist, `UPDATE reservations SET state=?,settled_at=? WHERE id=? AND state='held'`, state, stamp, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		var prior string
		if err := tx.QueryRowContext(persist, "SELECT state FROM reservations WHERE id=?", id).Scan(&prior); err != nil {
			return err
		}
		if prior != state {
			return errors.New("compute reservation already closed differently")
		}
		if state == "finalized" {
			var amount int64
			if err := tx.QueryRowContext(persist, "SELECT quantity FROM usage_records WHERE id=?", "settlement:"+id).Scan(&amount); err != nil || amount != minutes {
				return errors.New("compute usage receipt conflicts with settlement")
			}
		}
		return nil
	}
	if state == "finalized" {
		used, err := tx.ExecContext(persist, `INSERT INTO usage_records(id,instance_id,tenant,quantity,started_at,ended_at)
 SELECT 'settlement:'||r.id,i.id,i.tenant,?,i.created_at,
 CASE WHEN i.destroyed_at IN ('','1970-01-01T00:00:00Z') THEN ? ELSE i.destroyed_at END
`+settlementOwner+` WHERE r.id=? AND r.quantity>=?`, minutes, stamp, id, minutes)
		if err != nil {
			return err
		}
		if n, err := used.RowsAffected(); err != nil || n != 1 {
			return errors.New("compute settlement owner changed during confirmation")
		}
	}
	return tx.Commit()
}
