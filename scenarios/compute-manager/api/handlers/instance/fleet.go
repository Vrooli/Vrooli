package instance

import (
	"context"
	"errors"

	"compute-manager/internal/ownership"
	"connectrpc.com/connect"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fleetReader interface {
	FleetMachines(context.Context) ([]*machinesv1.Machine, error)
}

func currentLinks(machines []*machinesv1.Machine) map[string]*machinesv1.NodeLineage {
	links := make(map[string]*machinesv1.NodeLineage)
	counts := make(map[string]int)
	for _, m := range machines {
		if m.GetLifecycle() != "active" || m.GetId() == "" {
			continue
		}
		for _, l := range m.NodeLineage {
			if !l.GetCurrent() {
				continue
			}
			counts[l.NodeId]++
			if _, duplicate := links[m.Id]; duplicate || l.SupersededAt != nil || l.NodeId == "" || l.EnrollmentGeneration <= 0 || l.EnrollmentGeneration != m.EnrollmentGeneration {
				links[m.Id] = nil
				continue
			}
			links[m.Id] = l
		}
	}
	for key, l := range links {
		if l == nil || counts[l.NodeId] != 1 {
			delete(links, key)
		}
	}
	return links
}

func (s *service) ListFleetRentals(ctx context.Context, _ *connect.Request[instancev1.ListFleetRentalsRequest]) (*connect.Response[instancev1.ListFleetRentalsResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("a verified rental owner is required"))
	}
	unavailable := connect.NewError(connect.CodeUnavailable, errors.New("linked rental terms unavailable"))
	if s.provisioner == nil || s.provisioner.DB == nil {
		return nil, unavailable
	}
	terms, err := s.provisioner.FleetRentals(ctx, owner)
	if err != nil {
		return nil, unavailable
	}
	out := connect.NewResponse(&instancev1.ListFleetRentalsResponse{})
	out.Header().Set("Cache-Control", "private, no-store")
	if len(terms) == 0 {
		return out, nil
	}
	reader, ok := s.enroller.(fleetReader)
	if !ok {
		return nil, unavailable
	}
	machines, err := reader.FleetMachines(ctx)
	if err != nil {
		return nil, unavailable
	}
	links := currentLinks(machines)
	for _, m := range terms {
		link := links[m.Machine]
		if link == nil {
			continue
		}
		q := m.Quote
		rental := &instancev1.FleetRental{NodeId: link.NodeId, EnrollmentGeneration: link.EnrollmentGeneration, Provider: q.Provider, MonthlyMinor: q.MonthlyMinor, Currency: q.Currency, TaxBasis: q.TaxBasis, PriceObservedAt: timestamppb.New(q.ObservedAt)}
		if !m.Cleanup.IsZero() {
			rental.CleanupDueAt = timestamppb.New(m.Cleanup)
			rental.Region = q.Region
		}
		out.Msg.Rentals = append(out.Msg.Rentals, rental)
	}
	return out, nil
}
