package rental

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/meter"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Vrooli credit is held in minutes before a computer starts and settled once
// it is gone. It counts minutes used, however the provider rounds its own bill.
// A rental on the person's own account never comes here.

// creditWindow is how long one hold lasts before it is refreshed.
func (e *Engine) creditWindow() time.Duration {
	if e.CreditWindow > 0 {
		return e.CreditWindow
	}
	return 24 * time.Hour
}

// creditMinutes is what a rental may use of the credit. A computer that is
// kept is held one day at a time.
func (r *Rental) creditMinutes() int64 {
	if r.Kept {
		return int64(24 * time.Hour / time.Minute)
	}
	return int64(math.Ceil(r.EndsAt.Sub(r.from()).Minutes()))
}

func creditHeld(ctx context.Context, db limit.Querier, owner, except string) (minutes int64, err error) {
	err = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(json_extract(detail_json,'$.credit_minutes')),0) FROM rentals WHERE payer=? AND owner=? AND id<>? AND state<>'never_started'`, int32(sharedv1.Payer_PAYER_VROOLI_CREDIT), owner, except).Scan(&minutes)
	return minutes, err
}

// CreditHeld is how many minutes of Vrooli credit one person's rentals hold,
// and how many they may hold at once. No ceiling is -1.
func (e *Engine) CreditHeld(ctx context.Context, owner string) (held, ceiling int64, err error) {
	held, err = creditHeld(ctx, e.DB, owner, "")
	if ceiling = e.CreditCeiling; ceiling <= 0 {
		ceiling = -1
	}
	return held, ceiling, err
}

// roomInCredit keeps all holds together under one ceiling. It runs in the
// transaction that records the rental.
func (e *Engine) roomInCredit(ctx context.Context, tx txn, r *Rental) error {
	if r.Payer != sharedv1.Payer_PAYER_VROOLI_CREDIT || r.State != Held && r.State != Starting && r.State != Returning {
		return nil
	}
	r.CreditMinutes = r.creditMinutes()
	if e.CreditCeiling <= 0 {
		return nil
	}
	held, err := creditHeld(ctx, tx, r.Owner, r.ID)
	if err != nil {
		return err
	}
	if held+r.CreditMinutes > e.CreditCeiling {
		return &Refusal{rentalv1.Gate_GATE_NO_CREDIT, whyCreditTooSmall}
	}
	return nil
}

func (e *Engine) reserveCredit(ctx context.Context, r *Rental) error {
	if r.Payer != sharedv1.Payer_PAYER_VROOLI_CREDIT || r.ReservationID != "" {
		return nil
	}
	if e.Credits == nil {
		return &Refusal{rentalv1.Gate_GATE_NO_CREDIT, whyCreditNotSetUp}
	}
	held, err := e.Credits.ReserveComputeMinutes(ctx, r.Owner, r.runID(), r.CreditMinutes, e.creditWindow())
	if errors.Is(err, meter.ErrInsufficientCredits) {
		return &Refusal{rentalv1.Gate_GATE_NO_CREDIT, whyCreditTooLow}
	}
	if err != nil {
		return fmt.Errorf("hold Vrooli credit: %w", err)
	}
	r.ReservationID = held.ID
	_, err = e.DB.ExecContext(ctx, `INSERT INTO reservations (id,intent_id,instance_id,meter_key,state,held_at,expires_at,quantity) VALUES (?,?,?,'compute_minutes','held',?,?,?) ON CONFLICT(id) DO NOTHING`,
		held.ID, r.runID(), r.ID, stamp(e.now()), stamp(held.ExpiresAt), r.CreditMinutes)
	return err
}

func (e *Engine) hold(ctx context.Context, id string) (state string, expires time.Time, quantity int64, err error) {
	var at string
	err = e.DB.QueryRowContext(ctx, `SELECT state,expires_at,quantity FROM reservations WHERE id=?`, id).Scan(&state, &at, &quantity)
	return state, parse(at), quantity, err
}

// refreshCredit keeps the same hold alive while the computer is on. It never
// buys more time.
func (e *Engine) refreshCredit(ctx context.Context, r *Rental) error {
	if r.ReservationID == "" {
		return nil
	}
	state, expires, quantity, err := e.hold(ctx, r.ReservationID)
	if err != nil || state != "held" || expires.After(e.now().Add(e.creditWindow()/2)) {
		return err
	}
	if e.Credits == nil {
		return errors.New("Vrooli credit does not answer")
	}
	next, err := (meter.Service{Credits: e.Credits}).Refresh(ctx, r.Owner, meter.Reservation{ID: r.ReservationID, ExpiresAt: expires}, quantity, e.creditWindow())
	if err != nil {
		return err
	}
	_, err = e.DB.ExecContext(ctx, `UPDATE reservations SET expires_at=? WHERE id=? AND expires_at=? AND state='held'`, stamp(next.ExpiresAt), r.ReservationID, stamp(expires))
	return err
}

// settleCredit charges what was used, once. The recorded end fixes the amount,
// so a retry after a lost reply asks for the same.
func (e *Engine) settleCredit(ctx context.Context, r *Rental) error {
	if r.ReservationID == "" || r.CreditMinutes == 0 {
		return nil
	}
	state, _, quantity, err := e.hold(ctx, r.ReservationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var minutes int64
	end := r.serverGoneAt()
	if !end.IsZero() {
		used := end.Sub(r.from())
		if !r.EndsAt.IsZero() && end.After(r.EndsAt) {
			// A slow end at the provider is not the person's to pay for.
			used = r.EndsAt.Sub(r.from())
		}
		minutes = min(quantity, int64(math.Ceil(max(used, time.Minute).Minutes())))
	}
	settled := "finalized"
	if minutes == 0 {
		settled = "released"
	}
	if state == "held" {
		if e.Credits == nil {
			return errors.New("Vrooli credit does not answer")
		}
		if minutes == 0 {
			err = e.Credits.ReleaseReservation(ctx, r.ReservationID)
		} else {
			err = e.Credits.FinalizeReservation(ctx, r.ReservationID, float64(minutes))
		}
		if err != nil {
			return err
		}
	}
	reservation := r.ReservationID
	r.CreditMinutes = 0
	return e.write(ctx, func(tx txn) error {
		now := stamp(e.now())
		if _, err := tx.ExecContext(ctx, `UPDATE reservations SET state=?,settled_at=? WHERE id=? AND state='held'`, settled, now, reservation); err != nil {
			return err
		}
		if minutes > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO usage_records (id,instance_id,tenant,quantity,started_at,ended_at) VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
				"settlement:"+reservation, r.ID, r.Owner, minutes, stamp(r.from()), stamp(end)); err != nil {
				return err
			}
		}
		return e.save(ctx, tx, r)
	})
}
