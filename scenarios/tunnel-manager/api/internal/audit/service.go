package audit

import (
	"context"
	"errors"
	"fmt"

	"tunnel-manager/internal/manifest"
	"tunnel-manager/internal/scenarioroot"
)

// RoutesReader is the narrow seam the audit service depends on to read the
// exposure manifest. The production wiring satisfies it with
// manifest.Reader; service unit tests wire a fake. Locally declared
// (not imported from routes) so the audit domain depends only on the one
// method it actually uses.
type RoutesReader interface {
	// List returns manifest routes, optionally filtered by tier. The audit
	// service passes the empty Tier to read every route.
	List(ctx context.Context, tier manifest.Tier) ([]manifest.Route, error)
}

// Service is the application-layer surface the audit handlers depend on. It
// owns the compliance classification; the handler is intentionally thin around
// it: decode → call service → translate errors.
type Service interface {
	// RunAudit computes a port-compliance finding for every ENABLED manifest
	// route by comparing the route's expected local_port against the UI port
	// declared in the scenario's service.json. Returns one PortAuditResult per
	// enabled route. An error is returned only when the manifest itself cannot
	// be read; per-route problems (missing scenario, missing port) are
	// reported as findings, not errors.
	RunAudit(ctx context.Context) ([]PortAuditResult, error)
}

type service struct {
	routes        RoutesReader
	scenarioFiles *scenarioroot.Resolver
}

func NewService(routes RoutesReader, files *scenarioroot.Resolver) Service {
	return &service{routes: routes, scenarioFiles: files}
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) RunAudit(ctx context.Context) ([]PortAuditResult, error) {
	routes, err := s.routes.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("port audit: list routes: %w", err)
	}

	results := make([]PortAuditResult, 0, len(routes))
	for _, route := range routes {
		if !route.Enabled {
			continue
		}
		results = append(results, s.auditRoute(ctx, route))
	}
	return results, nil
}

// newResult builds a base PortAuditResult from a route with the common fields
// pre-filled.
func newResult(route manifest.Route, status AuditStatus, detail string) PortAuditResult {
	return PortAuditResult{
		Subdomain:    route.Subdomain,
		Scenario:     route.Scenario,
		ExpectedPort: route.LocalPort,
		Status:       status,
		Detail:       detail,
	}
}

func (s *service) auditRoute(ctx context.Context, route manifest.Route) PortAuditResult {
	svc, err := s.scenarioFiles.ServiceContext(ctx, route.Scenario)
	if errors.Is(err, scenarioroot.ErrInvalidManifest) {
		return newResult(route, StatusMissingPort, err.Error())
	}
	if err != nil {
		return newResult(route, StatusMissingScenario, fmt.Sprintf("service.json not found: %v", err))
	}
	port := int(svc.UIPort)
	if port == 0 {
		return newResult(route, StatusMissingPort, "no fixed UI port defined in service.json")
	}
	if port != route.LocalPort {
		r := newResult(route, StatusMismatch, fmt.Sprintf("manifest expects port %d but service.json has %d", route.LocalPort, port))
		r.ActualPort = port
		return r
	}

	r := newResult(route, StatusCompliant, "")
	r.ActualPort = port
	return r
}

// ViolationCount returns the number of results whose status is not compliant.
// Provided as a domain helper so both the handler and CLI compute the count
// the same way.
func ViolationCount(results []PortAuditResult) int {
	n := 0
	for _, r := range results {
		if r.Status != StatusCompliant {
			n++
		}
	}
	return n
}
