package exposure

import (
	"context"
	"strings"

	"tunnel-manager/internal/manifest"
)

// ensureFixedPort asks the assigner to give a ranged scenario a free in-band
// fixed port and records TM ownership when it does. It is best-effort: a failure
// (assigner down, structure-health unreachable) is swallowed so an
// already-fixed scenario still exposes; a genuinely-ranged scenario then fails
// downstream at the port resolver with a clear ErrPortUnresolved.
//
// Returns true if a port was newly assigned by TM on this call.
func (s *service) ensureFixedPort(ctx context.Context, scenario string) bool {
	if s.assigner == nil {
		return false
	}
	assignedByTM, err := s.assigner.EnsureFixed(ctx, scenario)
	if err != nil || !assignedByTM {
		return false
	}
	if s.portOwner != nil {
		_ = s.portOwner.Record(ctx, scenario)
	}
	return true
}

// releaseAssignedPort reverts a fixed port back to a range, but only for
// scenarios TM assigned (the ownership store gates this so a hand-pinned fixed
// port is never reverted). Best-effort: a release failure leaves the ownership
// row so a later revoke/reap retries.
func (s *service) releaseAssignedPort(ctx context.Context, scenario string) {
	if s.assigner == nil || s.portOwner == nil {
		return
	}
	owned, err := s.portOwner.Owned(ctx, scenario)
	if err != nil || !owned {
		return
	}
	if err := s.assigner.Release(ctx, scenario); err != nil {
		return
	}
	_ = s.portOwner.Clear(ctx, scenario)
}

// ensureRoute returns the existing route for a scenario, with its present port,
// or creates a LEASED one. The local port comes from the PortResolver.
func (s *service) ensureRoute(ctx context.Context, scenario string, saved *manifest.Route) (manifest.Route, error) {
	if saved != nil {
		r := *saved
		if r.Enabled {
			return r, nil
		}
		// The port of a saved address may have been given back meanwhile.
		port, err := s.ports.UIPort(ctx, scenario)
		if err != nil {
			return manifest.Route{}, err
		}
		if port == r.LocalPort {
			return r, nil
		}
		return s.manifest.Update(ctx, r.ID, manifest.UpdateInput{LocalPort: port})
	}
	port, err := s.ports.UIPort(ctx, scenario)
	if err != nil {
		return manifest.Route{}, err
	}
	off := false
	return s.manifest.Create(ctx, manifest.CreateInput{
		Subdomain:  scenario,
		Scenario:   scenario,
		LocalPort:  port,
		Tier:       manifest.TierLeased,
		HealthPath: s.healthPath(ctx, scenario),
		Enabled:    &off,
	})
}

func (s *service) healthPath(ctx context.Context, scenario string) string {
	path := manifest.DefaultHealthPath
	resolver, ok := s.ports.(ReadinessResolver)
	if !ok {
		return path
	}
	if resolved, err := resolver.HealthPath(ctx, scenario); err == nil && strings.TrimSpace(resolved) != "" {
		return resolved
	}
	return path
}
