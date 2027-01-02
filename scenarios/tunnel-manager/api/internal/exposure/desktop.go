package exposure

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/api-core/schedule"
	"tunnel-manager/internal/scenarioroot"

	"tunnel-manager/internal/manifest"
)

// NewDesktopService uses only the desktop runtime for scenario targets. An
// embedded manager cannot assign ports or start development processes.
func NewDesktopService(repo Repository, routes Manifest, ingress Ingress, clk schedule.Clock) Service {
	return &service{
		repo: repo, manifest: routes, ingress: ingress, clock: clk,
		desktop: scenarioroot.NewDesktop(),
	}
}

// The consumer reviewed this exact saved target. Even a new valid port for
// the same app needs a fresh review before it can receive remote traffic.
func (s *service) verifyDesktopTarget(ctx context.Context, route manifest.Route) error {
	if s.desktop == nil || route.Source == manifest.SourceExternal {
		return nil
	}
	invalid := func(reason string) error { return ErrPortUnresolved{Scenario: route.Scenario, Reason: reason} }
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" || strings.TrimSpace(route.ServiceTarget) != "" {
		return invalid("expected a desktop scenario UI")
	}
	port, err := s.desktop.UIPort(ctx, route.Scenario)
	if err != nil || port != route.LocalPort {
		return invalid("the current desktop UI port does not match the saved address")
	}
	if !dialPort(ctx, port) {
		return invalid("the desktop UI is not accepting connections")
	}
	return nil
}

// A stopped UI or reassigned port ends the grant. Never silently move a
// session to another listener, including after a desktop restart.
func (s *service) desktopLeaseTarget(ctx context.Context, lease Lease) error {
	routes, err := s.manifest.List(ctx, manifest.TierLeased)
	if err != nil {
		return err
	}
	for _, route := range routes {
		if route.Scenario == lease.Scenario && route.LeaseID == lease.ID && route.Enabled {
			return s.verifyDesktopTarget(ctx, route)
		}
	}
	return fmt.Errorf("no enabled address for the desktop session")
}
