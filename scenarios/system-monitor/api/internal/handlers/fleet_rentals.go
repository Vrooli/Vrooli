package handlers

import (
	"context"
	"net/http"
	"os"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	registry "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

type fleetRental struct {
	Provider     string     `json:"provider"`
	Region       string     `json:"region,omitempty"`
	MonthlyMinor int64      `json:"monthly_minor"`
	Currency     string     `json:"currency"`
	TaxBasis     string     `json:"tax_basis"`
	ObservedAt   time.Time  `json:"price_observed_at"`
	CleanupDue   *time.Time `json:"cleanup_due_at,omitempty"`
}

type fleetRentalReader struct {
	auth    authn.Config
	resolve func(context.Context, string) (string, error)
}

func newFleetRentalReader() *fleetRentalReader {
	cfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil || !cfg.Enabled() {
		return nil
	}
	return &fleetRentalReader{auth: cfg, resolve: discovery.ResolveScenarioURLDefaultNoCLI}
}

// A failed lookup cannot suppress monitoring. The operator's own session
// must be verified at both ends, independently of Bridge's inventory access.
func (reader *fleetRentalReader) read(r *http.Request, nodes []*registry.Node) map[string]*fleetRental {
	if reader == nil {
		return nil
	}
	eligible := map[string]int64{}
	for _, n := range nodes {
		if comparisonBinding(n) != "" {
			eligible[n.Id] = n.EnrollmentGeneration
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	local, err := reader.auth.LocalReadClient(r.WithContext(ctx), "compute-manager", instanceconnect.InstanceServiceListFleetRentalsProcedure, reader.resolve)
	if err != nil {
		return nil
	}
	client := instanceconnect.NewInstanceServiceClient(local, local.BaseURL())
	req := connect.NewRequest(&instance.ListFleetRentalsRequest{})
	resp, err := client.ListFleetRentals(ctx, req)
	if err != nil {
		return nil
	}
	out := map[string]*fleetRental{}
	for _, row := range resp.Msg.GetRentals() {
		if row.GetEnrollmentGeneration() <= 0 || eligible[row.GetNodeId()] != row.GetEnrollmentGeneration() || !row.PriceObservedAt.IsValid() || row.MonthlyMinor <= 0 {
			continue
		}
		if _, dup := out[row.NodeId]; dup {
			out[row.NodeId] = nil
			continue
		}
		term := &fleetRental{Provider: row.Provider, Region: row.Region, MonthlyMinor: row.MonthlyMinor, Currency: row.Currency, TaxBasis: row.TaxBasis, ObservedAt: row.PriceObservedAt.AsTime()}
		if row.CleanupDueAt.IsValid() {
			due := row.CleanupDueAt.AsTime()
			term.CleanupDue = &due
		}
		out[row.NodeId] = term
	}
	return out
}
