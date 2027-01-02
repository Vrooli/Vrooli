package rental

import (
	"context"
	"time"

	"compute-manager/internal/reconcile"
)

// Rented is every rental the provider ever made something for, as costs,
// accounts and the comparison with the provider's own list read it.
func (e *Engine) Rented(ctx context.Context) ([]reconcile.Rented, error) {
	all, err := e.rentals(ctx, e.DB, `WHERE server_id<>'' OR state NOT IN ('held','never_started') ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	out := make([]reconcile.Rented, 0, len(all))
	for _, r := range all {
		costs, err := e.Limit.Of(ctx, e.DB, r.ID)
		if err != nil {
			return nil, err
		}
		item := reconcile.Rented{ID: r.ID, Provider: r.Provider, Name: r.Name, Deployment: r.Purpose == ForDeployment, Payer: r.Payer, Live: !r.State.Over(), Kept: r.Kept && r.State != Parked, Parked: r.State == Parked, StillCharging: r.State == StillCharging, ServerID: r.ServerID, Mark: r.Mark, Offer: r.Offer, StartedAt: r.from(), EndedAt: r.EndedAt, Costs: costs}
		if !r.Kept && r.State != Parked {
			item.EndsAt = r.EndsAt
		}
		for _, o := range r.Resources {
			item.Resources = append(item.Resources, o.Resource)
		}
		out = append(out, item)
	}
	return out, nil
}

// EndedOutside looks at once at a rental whose server a provider's list no
// longer shows. Only the provider's exact answer ends it here.
func (e *Engine) EndedOutside(ctx context.Context, providerID, serverID string) error {
	r, err := e.one(ctx, e.DB, `WHERE provider=? AND server_id=?`, providerID, serverID)
	if err != nil {
		return err
	}
	unlock := e.lock(r.ID)
	if r, err = e.load(ctx, e.DB, r.ID); err == nil && r.State.Running() {
		r.SeenAt = time.Time{}
		err = e.commit(ctx, r, change{})
	}
	unlock()
	if err != nil {
		return err
	}
	return e.work(ctx, r.ID)
}
