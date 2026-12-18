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
	terms, _ := reader.readTerms(r, nodes)
	if len(terms) == 0 {
		return nil
	}
	return terms
}

// readTerms distinguishes a complete successful lookup from an unavailable
// service or caller proof. A missing Compute Manager must not label every
// linked machine as having unverified billing evidence.
func (reader *fleetRentalReader) readTerms(r *http.Request, nodes []*registry.Node) (map[string]*fleetRental, bool) {
	if reader == nil || r == nil {
		return nil, false
	}
	eligible := map[string]int64{}
	out := map[string]*fleetRental{}
	seen := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		id := n.GetId()
		if id == "" {
			continue
		}
		if seen[id] {
			delete(eligible, id)
			out[id] = nil
			continue
		}
		seen[id] = true
		if comparisonBinding(n) != "" {
			eligible[n.Id] = n.EnrollmentGeneration
		}
	}
	if len(eligible) == 0 {
		return out, true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	local, err := reader.auth.LocalReadClient(r.WithContext(ctx), "compute-manager", instanceconnect.InstanceServiceListFleetRentalsProcedure, reader.resolve)
	if err != nil {
		return nil, false
	}
	client := instanceconnect.NewInstanceServiceClient(local, local.BaseURL())
	req := connect.NewRequest(&instance.ListFleetRentalsRequest{})
	resp, err := client.ListFleetRentals(ctx, req)
	if err != nil {
		return nil, false
	}
	for _, row := range resp.Msg.GetRentals() {
		if row.GetEnrollmentGeneration() <= 0 || eligible[row.GetNodeId()] != row.GetEnrollmentGeneration() {
			continue
		}
		if _, dup := out[row.NodeId]; dup || !row.PriceObservedAt.IsValid() || row.MonthlyMinor <= 0 {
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
	return out, true
}

// A successful lookup can return no terms for a privately owned machine.
// Report incomplete evidence separately so it cannot imply zero cost.
func rentalView(rentals map[string]*fleetRental, id, binding string, fleet bool) (*fleetRental, bool) {
	if !fleet || id == "" || binding == "" {
		return nil, false
	}
	term, found := rentals[id]
	return term, rentals == nil || (found && term == nil)
}
