package instance

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func (h *handlers) fleetCall(_ cliapp.OperationContext) (*v1.ListFleetRentalsResponse, error) {
	r, err := h.client.ListFleetRentals(context.Background(), connect.NewRequest(&v1.ListFleetRentalsRequest{}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func (h *handlers) fleetReport(_ cliapp.OperationContext, r *v1.ListFleetRentalsResponse) cliapp.ListReport {
	var rows []string
	for _, m := range r.Rentals {
		source := m.Provider
		if m.Region != "" {
			source += " · " + m.Region
		}
		basis := m.TaxBasis
		if basis == "" {
			basis = "tax basis unknown"
		}
		text := fmt.Sprintf("%s · %s · %s/month (%s) · price recorded %s", m.NodeId, source, monthlyPrice(m.Currency, m.MonthlyMinor), basis, m.PriceObservedAt.AsTime().Format(time.RFC3339))
		if m.CleanupDueAt != nil {
			text += " · cleanup due " + m.CleanupDueAt.AsTime().Format(time.RFC3339)
		}
		rows = append(rows, text)
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d linked rentals. Estimates only. Missing links do not rule out charges. Verify release with the provider.", len(rows))}, ResultsHeading: "Rentals", Results: rows}
}
