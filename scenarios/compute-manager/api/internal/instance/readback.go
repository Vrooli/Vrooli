package instance

import (
	"context"
	"errors"
	"time"

	"compute-manager/internal/provider"
)

// RecheckReleases completes dispatched operations after an inconclusive
// read or a crash. Never infer deletion from a failed request or an inventory
// listing. Only an exact provider read can close an open rental.
func (r Repository) RecheckReleases(ctx context.Context, p provider.AbsenceVerifier, clock func() time.Time, finalize func(context.Context, string, float64) error) error {
	now := clock().UTC()
	const eligible = ownedRental + `
 AND i.state IN ('unknown','running','INSTANCE_STATE_UNKNOWN','INSTANCE_STATE_RUNNING')
 AND op.action IN ('expire','release') AND op.provider_instance_id<>''
 AND (op.state='ambiguous' OR (op.state='pending' AND op.reason='awaiting provider readback'))
 AND r.state='held' AND t.state='fulfilled'`
	// Advance the oldest receipts first. A still-visible machine goes to the
	// back of the queue, so it cannot starve other providers' responses.
	rows, err := r.DB.QueryContext(ctx, `UPDATE release_operations SET updated_at=? WHERE idempotency_key IN (
 SELECT op.idempotency_key`+eligible+` AND julianday(op.updated_at)<=julianday(?)
 ORDER BY op.updated_at,op.idempotency_key LIMIT 8)
 RETURNING idempotency_key,instance_id,provider_instance_id`, format(now), p.Name(), format(now.Add(-time.Minute)))
	if err != nil {
		return err
	}
	defer rows.Close()
	type read struct{ key, id, remote string }
	var batch []read
	for rows.Next() {
		var item read
		if err := rows.Scan(&item.key, &item.id, &item.remote); err != nil {
			return err
		}
		batch = append(batch, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var failures []error
	for _, item := range batch {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		check, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, err := p.Describe(check, item.remote)
		cancel()
		if !errors.Is(err, provider.ErrInstanceNotFound) {
			if err != nil {
				failures = append(failures, errors.New("rental release readback unavailable"))
			} else {
				failures = append(failures, errors.New("provider still reports the rental as present. Check the release receipt and ongoing charges"))
			}
			continue
		}
		// Ownership or the receipt may have changed during the remote read.
		target, err := r.Get(ctx, item.id)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		var current bool
		err = r.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+eligible+` AND op.idempotency_key=? AND op.updated_at=? AND i.id=? AND i.provider_instance_id=? AND i.tenant=? AND i.reservation_id=?)`, p.Name(), item.key, format(now), target.ID, item.remote, target.Tenant, target.ReservationID).Scan(&current)
		if err != nil {
			return err
		}
		if !current || target.Provider != p.Name() || target.ProviderInstanceID != item.remote {
			continue
		}
		claim := Release{Key: item.key, InstanceID: item.id, Provider: p.Name(), ProviderInstanceID: item.remote, Owner: target.Tenant}
		receipt, err := r.recordOutcome(ctx, claim, target.ReservationID, target.CreatedAt, clock().UTC(), finalize, nil)
		if err == nil && receipt.State != "released" {
			err = errors.New(receipt.Reason)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
