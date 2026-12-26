package provision

import (
	"context"
	"errors"
	"time"
)

// RecoverRefusedHolds retries only the original credit hold of a definitively
// refused order. A lost provider response leaves an open intent for reconciliation.
func (s Service) RecoverRefusedHolds(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id FROM instance_intents i
 JOIN reservations r ON r.id=i.reservation_id AND r.intent_id=i.id
 WHERE i.state='refused' AND i.instance_id='' AND i.requested_by<>''
 AND r.meter_key='compute_minutes' AND r.state='held' AND r.instance_id='' AND r.supersedes=''
 AND julianday(i.resolved_at)<julianday(?)
 AND NOT EXISTS (SELECT 1 FROM instances WHERE reservation_id=r.id)`, s.now().Add(-time.Minute).Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.ReleaseReservation(ctx, id); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
