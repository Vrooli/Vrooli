package rental

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"compute-manager/internal/limit"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

const (
	// spendCostsAtOnce is the most Treasury asks about in one call.
	spendCostsAtOnce = 200
	// microsInMinor is how many millionths make one cent.
	microsInMinor = 10_000
)

// SpendCosts says what agents' paid changes really cost, each named by the
// review it was made from. Everything that is not certain is open, because
// Treasury gives an allowance money back for the rest.
func (e *Engine) SpendCosts(ctx context.Context, actor Actor, digests []string, currency string) ([]*rentalv1.SpendCost, error) {
	if len(digests) > spendCostsAtOnce || len(currency) != 3 {
		return nil, invalid("name at most %d reviews, and one currency", spendCostsAtOnce)
	}
	unused, err := e.unused(ctx, digests)
	if err != nil {
		return nil, err
	}
	out := make([]*rentalv1.SpendCost, 0, len(digests))
	for _, digest := range digests {
		said := &rentalv1.SpendCost{ReviewDigest: digest, State: rentalv1.SpendCostState_SPEND_COST_STATE_OPEN}
		out = append(out, said)
		if unused[digest] {
			said.State = rentalv1.SpendCostState_SPEND_COST_STATE_UNUSED
			continue
		}
		op, err := e.operation(ctx, e.DB, `WHERE digest=? AND substr(digest,1,3)='r2-'`, digest)
		if errors.Is(err, ErrNotFound) || err == nil && !actor.may(op.Owner) {
			continue
		}
		if err != nil {
			return nil, err
		}
		cost, final, err := e.shareOf(ctx, op, currency)
		if errors.Is(err, limit.ErrNoRate) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if final {
			said.State, said.CostMinor = rentalv1.SpendCostState_SPEND_COST_STATE_FINAL, cost
		}
	}
	return out, nil
}

// unused finds the reviews nobody pressed and nobody can press any more. A
// review that expired is let go here, in the transaction that says so, and its
// digest is never given out again. A press that is on its way at this moment
// looks for it in its own transaction and is told to look again.
func (e *Engine) unused(ctx context.Context, digests []string) (map[string]bool, error) {
	out := map[string]bool{}
	return out, e.write(ctx, func(tx txn) error {
		if err := e.forgetReviews(ctx, tx); err != nil {
			return err
		}
		for _, digest := range digests {
			var known bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rental_reviews WHERE digest=?1) OR EXISTS(SELECT 1 FROM rental_operations WHERE digest=?1)`, digest).Scan(&known); err != nil {
				return err
			}
			if !known {
				out[digest] = true
			}
		}
		return nil
	})
}

// tookNothing reports a change that ended before it cost anything. One that
// something newer replaced had counted until then.
func (o *Operation) tookNothing() bool {
	switch o.State {
	case rentalv1.OperationState_OPERATION_STATE_REFUSED:
		return true
	case rentalv1.OperationState_OPERATION_STATE_CANCELLED:
		return o.Code != whyReplaced.Code
	}
	return false
}

// shareOf is one change's part of what its computer cost, in cents, and whether
// that is final. The paid changes of a computer take its cost in the order they
// were made, each up to its own "at most". So they never add up to more than it
// cost, and time a person added is not taken for an agent's.
func (e *Engine) shareOf(ctx context.Context, op *Operation, currency string) (cents int64, final bool, err error) {
	if op.tookNothing() {
		return 0, true, nil
	}
	if op.RentalID == "" || op.State == rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
		return 0, false, nil
	}
	group, err := e.oneAfterAnother(ctx, op.RentalID)
	if err != nil {
		return 0, false, err
	}
	in := func(currency, from string, micros int64) (int64, error) {
		got, err := e.Limit.Convert(ctx, limit.Money(from, micros), currency)
		return got.GetMicros(), err
	}
	var cost int64
	var paid []*Operation
	for _, r := range group {
		if !r.State.Over() || r.Pending != nil {
			return 0, false, nil
		}
		rows, err := e.Limit.Of(ctx, e.DB, r.ID)
		if err != nil {
			return 0, false, err
		}
		if slices.ContainsFunc(rows, func(c limit.Commitment) bool { return c.Open }) {
			return 0, false, nil
		}
		whole, err := e.settled(ctx, e.DB, r)
		if err != nil {
			return 0, false, err
		}
		micros, err := in(currency, whole.GetCurrency(), whole.GetMicros())
		if err != nil {
			return 0, false, err
		}
		cost += micros
		ops, err := e.operations(ctx, e.DB, `WHERE rental_id=?`, r.ID)
		if err != nil {
			return 0, false, err
		}
		paid = append(paid, ops...)
	}
	slices.SortStableFunc(paid, func(a, b *Operation) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	var taken int64
	for _, one := range paid {
		if one.tookNothing() || one.AtMost.GetMicros() <= 0 {
			continue
		}
		most, err := in(currency, one.AtMost.GetCurrency(), one.AtMost.GetMicros())
		if err != nil {
			return 0, false, err
		}
		before := taken
		taken = min(cost, taken+most)
		if one.ID == op.ID {
			// Rounded so that the parts add up to the rounded whole.
			return inCents(taken) - inCents(before), true, nil
		}
	}
	return 0, true, nil
}

// inCents rounds up, so that a part of a cent is never left out.
func inCents(micros int64) int64 { return (micros + microsInMinor - 1) / microsInMinor }

// oneAfterAnother is a rental with those it took over from, and those that took
// over from it.
func (e *Engine) oneAfterAnother(ctx context.Context, id string) ([]*Rental, error) {
	return e.rentals(ctx, e.DB, `WHERE id IN (
 WITH RECURSIVE links(a,b) AS (SELECT id, COALESCE(NULLIF(json_extract(detail_json,'$.moved_to'),''),json_extract(detail_json,'$.move_to')) FROM rentals),
 line(id) AS (SELECT ?1 UNION SELECT CASE WHEN links.a=line.id THEN links.b ELSE links.a END FROM line JOIN links ON (links.a=line.id OR links.b=line.id) WHERE links.b IS NOT NULL AND links.b<>'')
 SELECT id FROM line)`, id)
}
