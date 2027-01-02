package costs

import (
	"context"
	"slices"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const (
	ourCount = sharedv1.Basis_BASIS_OUR_COUNT
	invoice  = sharedv1.Basis_BASIS_INVOICE
)

// readCharges replaces what the provider said about last month and this one.
// Last month is read again because its bill comes after it ends.
func (s *Service) readCharges(ctx context.Context, providerID string, source provider.ChargeSource) error {
	now := s.now()
	from := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	charges, err := source.Charges(ctx, from, now)
	if err != nil {
		_, noteErr := s.DB.ExecContext(ctx, `INSERT INTO provider_charge_reads(provider_id,problem) VALUES(?,?) ON CONFLICT(provider_id) DO UPDATE SET problem=excluded.problem`, providerID, reconcile.Plain(err))
		if noteErr != nil {
			return noteErr
		}
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_charges WHERE provider_id=? AND to_at>?`, providerID, stamp(from)); err != nil {
		return err
	}
	for _, c := range charges {
		if c.To.After(now) {
			c.To = now
		}
		if c.Amount == nil || !c.To.After(c.From) || !c.To.After(from) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO provider_charges(provider_id,kind,resource_id,name,from_at,to_at,currency,micros,basis) VALUES(?,?,?,?,?,?,?,?,?)`,
			providerID, c.Kind, c.ID, c.Name, stamp(c.From), stamp(c.To), c.Amount.Currency, c.Amount.Micros, c.Basis); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_charge_reads(provider_id,good_at,problem) VALUES(?,?,'') ON CONFLICT(provider_id) DO UPDATE SET good_at=excluded.good_at,problem=''`, providerID, stamp(now)); err != nil {
		return err
	}
	return tx.Commit()
}

// charges lists the provider figures that touch a stretch of time, by provider
// and resource. Where a bill and a usage figure speak about the same time, the
// bill wins.
func (s *Service) charges(ctx context.Context, from, to time.Time) (map[string]map[provider.Resource][]provider.Charge, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT provider_id,kind,resource_id,name,from_at,to_at,currency,micros,basis FROM provider_charges WHERE from_at<? AND to_at>? ORDER BY from_at`, stamp(to), stamp(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[provider.Resource][]provider.Charge{}
	add := func(id string, c provider.Charge) {
		if out[id] == nil {
			out[id] = map[provider.Resource][]provider.Charge{}
		}
		out[id][c.Resource] = append(out[id][c.Resource], c)
	}
	for rows.Next() {
		var id, begin, end string
		c := provider.Charge{Amount: &sharedv1.Money{}}
		if err := rows.Scan(&id, &c.Kind, &c.ID, &c.Name, &begin, &end, &c.Amount.Currency, &c.Amount.Micros, &c.Basis); err != nil {
			return nil, err
		}
		c.From, c.To = parse(begin), parse(end)
		add(id, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	recorded, err := s.Reconcile.Recorded(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for id, list := range recorded {
		for _, c := range list {
			add(id, c)
		}
	}
	for _, resources := range out {
		for r, list := range resources {
			resources[r] = best(list)
		}
	}
	return out, nil
}

func best(list []provider.Charge) []provider.Charge {
	bills := slices.DeleteFunc(slices.Clone(list), func(c provider.Charge) bool { return c.Basis != invoice })
	return slices.DeleteFunc(list, func(c provider.Charge) bool {
		return c.Basis != invoice && slices.ContainsFunc(bills, func(b provider.Charge) bool { return b.From.Before(c.To) && b.To.After(c.From) })
	})
}

// settle hands the limit the true cost of each server that has ended, once the
// provider's figures cover its whole life.
func (s *Service) settle(ctx context.Context) error {
	rentals, err := s.Rentals.Rented(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	known, err := s.charges(ctx, now.AddDate(0, -2, 0), now)
	if err != nil {
		return err
	}
	for _, r := range rentals {
		mine := chargesOf(r, known[r.Provider])
		for _, c := range r.Costs {
			if c.Open || c.Until.IsZero() {
				continue
			}
			// A rental that began before the figures we hold is left alone.
			var total int64
			first, last := now, time.Time{}
			same := true
			for _, m := range mine {
				if !m.From.Before(c.Until) && m.Kind == provider.ResourceServer || !m.To.After(c.From) {
					continue
				}
				total += m.Amount.Micros
				same = same && m.Amount.Currency == c.Price.Currency
				if m.Kind == provider.ResourceServer {
					if m.From.Before(first) {
						first = m.From
					}
					if m.To.After(last) {
						last = m.To
					}
				}
			}
			const slack = 10 * time.Minute
			if !same || last.Before(c.Until.Add(-slack)) || first.After(c.From.Add(slack)) || (c.Actual != nil && c.Actual.Micros == total) {
				continue
			}
			if err := s.Limit.SetActual(ctx, c.ID, &sharedv1.Money{Currency: c.Price.Currency, Micros: total}); err != nil {
				return err
			}
		}
	}
	return nil
}

func chargesOf(r reconcile.Rented, known map[provider.Resource][]provider.Charge) []provider.Charge {
	var out []provider.Charge
	for _, resource := range resourcesOf(r) {
		out = append(out, known[resource]...)
	}
	return out
}

func resourcesOf(r reconcile.Rented) []provider.Resource {
	out := slices.Clone(r.Resources)
	server := provider.Resource{Kind: provider.ResourceServer, ID: r.ServerID}
	if r.ServerID != "" && !slices.Contains(out, server) {
		out = append(out, server)
	}
	return out
}
