package instance

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Both recovery paths require the same current ownership chain.
const ownedRental = ` FROM release_operations op
 JOIN instances i ON i.id=op.instance_id AND i.provider=op.provider
 AND i.provider_instance_id=op.provider_instance_id AND i.tenant=op.owner
 JOIN reservations r ON r.id=i.reservation_id AND r.instance_id=i.id AND r.meter_key='compute_minutes'
 JOIN instance_intents t ON t.id=r.intent_id AND t.requested_by=op.owner AND t.provider=i.provider AND t.instance_id=i.provider_instance_id
 WHERE op.provider=? AND op.owner<>''`

// RetrySettlements only revisits verified, closed rentals. The durable end
// time fixes the amount across sign-out, process restarts and lost replies.
// Claim one batch after expiry work so billing outages cannot block deletion.
func (r Repository) RetrySettlements(ctx context.Context, provider string, now time.Time, finalize func(context.Context, string, float64) error) error {
	if finalize == nil {
		return nil
	}
	// Match the whole ownership chain. Renewals point at a successor hold for
	// the same intent, so the current instance pointer owns the reservation.
	rows, err := r.DB.QueryContext(ctx, `SELECT op.idempotency_key,op.updated_at,i.created_at,i.destroyed_at,r.id,r.state
`+ownedRental+` AND i.state='destroyed' AND i.destroyed_at<>''
 AND op.state IN ('failed','pending','ambiguous') AND r.state IN ('held','finalized') AND t.state='fulfilled'
 AND julianday(op.updated_at)<julianday(?) ORDER BY op.updated_at,op.idempotency_key LIMIT 16`, provider, format(now.Add(-time.Minute)))
	if err != nil {
		return err
	}
	defer rows.Close()
	type item struct{ key, version, start, end, id, state string }
	var batch []item
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.key, &v.version, &v.start, &v.end, &v.id, &v.state); err != nil {
			return err
		}
		batch = append(batch, v)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var failures []error
	for _, v := range batch {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		// Only one worker can advance this receipt version. A crash leaves the
		// next pass free to replay the same reservation and amount.
		result, err := r.DB.ExecContext(ctx, `UPDATE release_operations SET updated_at=? WHERE idempotency_key=? AND updated_at=? AND state IN ('failed','pending','ambiguous')`, format(now), v.key, v.version)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			continue
		}
		start, e1 := time.Parse(time.RFC3339Nano, v.start)
		end, e2 := time.Parse(time.RFC3339Nano, v.end)
		if e1 != nil || e2 != nil || start.IsZero() || start.After(end) || end.After(now) {
			failures = append(failures, errors.New("invalid closed rental interval"))
			continue
		}
		if v.state == "held" {
			if err := finalize(ctx, v.id, rentalMinutes(start, end)); err != nil {
				failures = append(failures, fmt.Errorf("rental settlement remains open: %w", err))
				continue
			}
		}
		result, err = r.DB.ExecContext(ctx, `UPDATE release_operations SET state='released',reason='provider absence verified and usage closed'
 WHERE idempotency_key=? AND updated_at=? AND state IN ('failed','pending','ambiguous')
 AND EXISTS(SELECT 1 FROM reservations WHERE id=? AND state='finalized')`, v.key, format(now), v.id)
		if err != nil {
			return err
		}
		n, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			failures = append(failures, errors.New("rental settlement receipt could not be confirmed"))
		}
	}
	return errors.Join(failures...)
}

func rentalMinutes(start, end time.Time) float64 { return max(1, end.Sub(start).Minutes()) }
