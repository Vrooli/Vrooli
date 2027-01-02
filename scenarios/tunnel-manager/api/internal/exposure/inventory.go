package exposure

import (
	"context"
	"errors"
	"strings"

	"tunnel-manager/internal/manifest"
)

func (s *service) ListLeases(ctx context.Context, status LeaseStatus) ([]Lease, error) {
	return s.repo.List(ctx, status)
}

func (s *service) ListExposures(ctx context.Context) ([]Exposure, error) {
	routes, err := s.manifest.List(ctx, "")
	if err != nil {
		return nil, err
	}
	grants := map[string]Lease{}
	for _, status := range []LeaseStatus{LeaseActive, LeaseClosing} {
		leases, err := s.repo.List(ctx, status)
		if err != nil {
			return nil, err
		}
		for _, l := range leases {
			grants[l.Scenario] = l
		}
	}
	out := make([]Exposure, 0, len(routes))
	for _, r := range routes {
		e := Exposure{
			Scenario:  r.Scenario,
			Subdomain: r.Subdomain,
			PublicURL: r.PublicURL(),
			LocalPort: r.LocalPort,
			Tier:      string(r.Tier),
			Enabled:   r.Enabled,
		}
		if r.Tier == manifest.TierLeased {
			if lease, ok := grants[r.Scenario]; ok && (r.LeaseID == "" || r.LeaseID == lease.ID) {
				e.Lease = &lease
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *service) IsExposed(ctx context.Context, scenario string) (bool, string, error) {
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return false, "", ErrInvalidExposure{Field: "scenario", Reason: "required"}
	}
	routes, err := s.manifest.List(ctx, "")
	if err != nil {
		return false, "", err
	}
	for _, r := range routes {
		if r.Scenario != scenario || !r.Enabled {
			continue
		}
		live, err := s.routeLive(ctx, r)
		if err != nil {
			return false, "", err
		}
		if live {
			return true, r.PublicURL(), nil
		}
	}
	return false, "", nil
}

// A published address alone cannot establish access for a leased route.
func (s *service) routeLive(ctx context.Context, r manifest.Route) (bool, error) {
	if r.Tier != manifest.TierCore {
		l, err := s.repo.ActiveForScenario(ctx, r.Scenario)
		if errors.As(err, &ErrLeaseNotFound{}) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if l.expired(s.clock.Now()) || r.LeaseID != "" && r.LeaseID != l.ID {
			return false, nil
		}
	}
	return s.ingress.IsPublished(ctx, r)
}
