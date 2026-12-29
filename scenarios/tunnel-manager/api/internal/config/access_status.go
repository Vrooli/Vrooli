package config

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"tunnel-manager/internal/manifest"
)

// SetPublicExposure flips the global /public Access-bypass switch and persists
// it. Pure: the next Sync reconciles the live Access apps.
func (s *service) SetPublicExposure(ctx context.Context, enabled bool) (TunnelConfig, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return TunnelConfig{}, fmt.Errorf("read config: %w", err)
	}
	cfg.PublicExposureEnabled = enabled
	updated, err := s.deps.Repo.Upsert(ctx, cfg)
	if err != nil {
		return TunnelConfig{}, fmt.Errorf("persist public exposure: %w", err)
	}
	return updated, nil
}

// GetAccessStatus computes the /public Access-bypass read model + dry-run plan
// from (config, desired routes, access ledger) with no mutation and no live
// Cloudflare calls, so the preview matches what the next Sync would apply.
func (s *service) GetAccessStatus(ctx context.Context) (AccessStatus, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return AccessStatus{}, fmt.Errorf("read config: %w", err)
	}
	desired, err := s.desiredEntries(ctx)
	if err != nil {
		return AccessStatus{}, err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return AccessStatus{}, fmt.Errorf("list ownership ledger: %w", err)
	}
	ignored := make(map[string]bool)
	for _, l := range ledger {
		if l.Owner == OwnerIgnored {
			ignored[l.Hostname] = true
		}
	}
	managed, ledgerHosts, err := s.managedAccessHosts(ctx)
	if err != nil {
		return AccessStatus{}, err
	}
	plan := planAccess(desired, ignored, nil, ledgerHosts, cfg.PublicExposureEnabled)

	var toCreate []string
	for _, h := range plan.Ensure {
		if _, ok := managed[h]; !ok {
			toCreate = append(toCreate, h)
		}
	}

	return AccessStatus{
		Enabled:    cfg.PublicExposureEnabled,
		Configured: s.deps.Access != nil,
		Hosts:      accessHostStates(desired, ignored, managed, cfg.PublicExposureEnabled),
		ToCreate:   toCreate,
		ToRemove:   plan.Remove,
	}, nil
}

func (s *service) managedAccessHosts(ctx context.Context) (map[string]AccessAppEntry, []string, error) {
	var ledgerHosts []string
	managed := make(map[string]AccessAppEntry)
	if s.deps.AccessLedger != nil {
		entries, err := s.deps.AccessLedger.List(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list access ledger: %w", err)
		}
		for _, e := range entries {
			ledgerHosts = append(ledgerHosts, e.Host)
			managed[e.Host] = e
		}
	}

	return managed, ledgerHosts, nil
}

func accessHostStates(desired []DesiredEntry, ignored map[string]bool, managed map[string]AccessAppEntry, enabled bool) []AccessHostState {
	seen := make(map[string]bool)
	var hosts []AccessHostState
	for _, d := range desired {
		if d.Hostname == "" || seen[d.Hostname] {
			continue
		}
		seen[d.Hostname] = true
		entry, isManaged := managed[d.Hostname]
		hosts = append(hosts, AccessHostState{
			Host:            d.Hostname,
			Override:        manifest.NormalizePublicExposure(d.PublicExposure),
			EffectiveBypass: !ignored[d.Hostname] && effectiveExposure(d.PublicExposure, enabled),
			Managed:         isManaged,
			AppID:           entry.AppID,
		})
	}
	// Orphaned ledger hosts (TM created a bypass, the route is gone): surface
	// them so the operator sees a prune candidate.
	for h := range managed {
		if seen[h] {
			continue
		}
		seen[h] = true
		hosts = append(hosts, AccessHostState{
			Host:            h,
			Override:        manifest.PublicExposureInherit,
			EffectiveBypass: false,
			Managed:         true,
			AppID:           managed[h].AppID,
		})
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Host < hosts[j].Host })

	return hosts
}

// GetAuthenticationBinding resolves the primary Access application's public
// verifier metadata for an enabled scenario route. Route ownership stays in
// Tunnel Manager, so lifecycle callers identify a scenario rather than
// carrying a hostname/audience configuration for every application.
func (s *service) GetAuthenticationBinding(ctx context.Context, scenario, hostname string) (AccessRuntimeBinding, error) {
	return s.authenticationBinding(ctx, scenario, hostname, false)
}

// PreviewLeaseBinding verifies a prospective hostname without granting a lease.
// Expose selects by scenario, so an ambiguous route must never pass this check.
func (s *service) PreviewLeaseBinding(ctx context.Context, scenario string) (AccessRuntimeBinding, error) {
	return s.authenticationBinding(ctx, scenario, "", true)
}

func (s *service) authenticationBinding(ctx context.Context, scenario, hostname string, preview bool) (AccessRuntimeBinding, error) {
	scenario = strings.TrimSpace(scenario)
	hostname = strings.TrimSpace(strings.ToLower(hostname))
	if scenario == "" && hostname == "" {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "scenario", Reason: "scenario or hostname is required"}
	}
	if s.deps.Routes == nil {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "routes", Reason: "route management is not configured"}
	}
	if s.deps.AccessMetadata == nil {
		return AccessRuntimeBinding{}, ErrRemoteUnavailable{Reason: "Cloudflare Access metadata is not configured"}
	}
	routes, err := s.deps.Routes.List(ctx, manifest.Tier(""))
	if err != nil {
		return AccessRuntimeBinding{}, fmt.Errorf("list routes for authentication binding: %w", err)
	}
	matched, err := bindingHostname(routes, scenario, hostname, preview)
	if err != nil {
		return AccessRuntimeBinding{}, err
	}
	return s.resolveAccessBinding(ctx, matched)
}

func bindingHostname(routes []manifest.Route, scenario, hostname string, preview bool) (string, error) {
	var matched string
	count := 0
	for _, route := range routes {
		if scenario != "" && route.Scenario != scenario {
			continue
		}
		if preview {
			if !previewableRoute(route) {
				return "", ErrInvalidConfig{Field: "route", Reason: "only managed leased routes can be previewed before activation"}
			}
		} else if !route.Enabled || route.Source == manifest.SourceExternal {
			continue
		}
		routeHost := strings.ToLower(extractHostname(route.PublicURL()))
		if hostname != "" && routeHost != hostname {
			continue
		}
		matched = routeHost
		count++
	}
	return uniqueBindingHost(scenario, matched, count)
}

func previewableRoute(route manifest.Route) bool {
	return route.Source != manifest.SourceExternal && (route.Enabled || route.Tier == manifest.TierLeased)
}

func uniqueBindingHost(scenario, matched string, count int) (string, error) {
	if count == 0 {
		return "", ErrInvalidConfig{Field: "route", Reason: fmt.Sprintf("no enabled scenario route found for %q", scenario)}
	}
	if count > 1 {
		return "", ErrInvalidConfig{Field: "route", Reason: fmt.Sprintf("multiple enabled routes found for %q; declare hostname", scenario)}
	}
	return matched, nil
}

func (s *service) resolveAccessBinding(ctx context.Context, matched string) (AccessRuntimeBinding, error) {
	binding, err := s.deps.AccessMetadata.ResolveRuntimeBinding(ctx, matched)
	if err != nil {
		return AccessRuntimeBinding{}, fmt.Errorf("resolve Cloudflare Access binding for %q: %w", matched, err)
	}
	if strings.TrimSpace(binding.TeamDomain) == "" || strings.TrimSpace(binding.Audience) == "" {
		return AccessRuntimeBinding{}, fmt.Errorf("resolve Cloudflare Access binding for %q: incomplete metadata", matched)
	}
	return binding, nil
}
