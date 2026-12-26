package reconcile

import (
	"context"
	"fmt"
	"time"

	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Recorded lists the invoice lines entered for servers, by provider, as costs.
// It is how a provider without a billing API still gets its true figures. A
// line that was declined or replaced by a correction no longer counts.
func (s *Service) Recorded(ctx context.Context, from, to time.Time) (map[string][]provider.Charge, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT provider,provider_instance_id,amount_minor,currency,range_from,range_to FROM invoice_reconciliation_receipts
 WHERE state NOT IN ('declined','reversed') AND range_from<>'' AND julianday(range_from)<julianday(?) AND julianday(range_to)>julianday(?) ORDER BY range_from`, stamp(to), stamp(from))
	if err != nil {
		return nil, fmt.Errorf("read recorded invoice lines: %w", err)
	}
	defer rows.Close()
	out := map[string][]provider.Charge{}
	for rows.Next() {
		var id, begin, end string
		var minor int64
		c := provider.Charge{Resource: provider.Resource{Kind: provider.ResourceServer}, Amount: &sharedv1.Money{}, Basis: sharedv1.Basis_BASIS_INVOICE}
		if err := rows.Scan(&id, &c.ID, &minor, &c.Amount.Currency, &begin, &end); err != nil {
			return nil, err
		}
		// The ledger holds an expense below zero. Here it is a cost.
		c.Amount.Micros = -minor * 10_000
		c.From, c.To = parse(begin), parse(end)
		out[id] = append(out[id], c)
	}
	return out, rows.Err()
}
