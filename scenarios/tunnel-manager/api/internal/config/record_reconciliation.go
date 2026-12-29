package config

import (
	"context"
	"fmt"
	"sort"

	"tunnel-manager/internal/manifest"
)

// reconcileDNS ensures a proxied CNAME for every desired managed hostname and
// removes the CNAMEs for pruned hostnames TM created. It is additive and
// ownership-guarded: a record TM did not create is never deleted (the DNS
// ledger gates removal), and EnsureRecord never clobbers an out-of-band record.
// A nil DNS client makes this a no-op (DNS automation disabled). EnsureRecord
// failures propagate so a present-but-unscoped token surfaces as an error here
// (the regression guard) rather than silently producing a dead URL.
func (s *service) reconcileDNS(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool) error {
	if s.deps.DNS == nil {
		return nil
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		res, err := s.deps.DNS.EnsureRecord(ctx, d.Hostname)
		if err != nil {
			return fmt.Errorf("ensure DNS for %q: %w", d.Hostname, err)
		}
		if res.Created && s.deps.DNSLedger != nil {
			if err := s.deps.DNSLedger.Put(ctx, DNSRecordEntry{Hostname: d.Hostname, RecordID: res.RecordID}); err != nil {
				return fmt.Errorf("created DNS record for %q but could not record ownership: %w", d.Hostname, err)
			}
		}
	}
	for host := range prune {
		if err := s.removeManagedDNS(ctx, host); err != nil {
			return fmt.Errorf("remove managed DNS record for %q: %w", host, err)
		}
	}
	return nil
}

// removeManagedDNS never removes an untracked resource. Leave the
// ownership record in place until removal succeeds so a stop can retry.
func (s *service) removeManagedDNS(ctx context.Context, hostname string) error {
	if s.deps.DNSLedger == nil || s.deps.DNS == nil {
		return nil
	}
	_, found, err := s.deps.DNSLedger.Get(ctx, hostname)
	if err != nil || !found {
		return err
	}
	if _, err := s.deps.DNS.RemoveRecord(ctx, hostname); err != nil {
		return err
	}
	_, err = s.deps.DNSLedger.Delete(ctx, hostname)
	return err
}

// effectiveExposure resolves a route's per-route override against the global
// switch into a single decision: should this host have a /public Access bypass?
// enabled/disabled win outright; inherit defers to the global switch.
func effectiveExposure(routeOverride manifest.PublicExposure, globalEnabled bool) bool {
	switch manifest.NormalizePublicExposure(routeOverride) {
	case manifest.PublicExposureEnabled:
		return true
	case manifest.PublicExposureDisabled:
		return false
	default: // inherit
		return globalEnabled
	}
}

// accessPlan is the pure desired-state computation for the /public bypass:
// the hosts that should have a bypass app (Ensure) and the ledgered hosts whose
// bypass should be removed (Remove). It is the single source of truth shared by
// reconcileAccess (apply) and GetAccessStatus (preview), so dry-run shows
// exactly what apply would do.
type accessPlan struct {
	Ensure []string
	Remove []string
}

// planAccess computes the access plan from the desired routes, the ignore/prune
// sets, the hosts currently in the access ledger, and the global switch. A host
// is ensured when its effective decision is on and it is not ignored/pruned;
// every ledgered host NOT ensured is removed (covering off, disabled, ignored,
// pruned, and orphaned in one rule). Deterministic ordering for stable output.
func planAccess(desired []DesiredEntry, ignored, prune map[string]bool, ledgerHosts []string, globalEnabled bool) accessPlan {
	ensureSet := make(map[string]bool)
	var ensure []string
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		if !effectiveExposure(d.PublicExposure, globalEnabled) {
			continue
		}
		if !ensureSet[d.Hostname] {
			ensureSet[d.Hostname] = true
			ensure = append(ensure, d.Hostname)
		}
	}
	var remove []string
	seenRemove := make(map[string]bool)
	for _, h := range ledgerHosts {
		if h == "" || ensureSet[h] || seenRemove[h] {
			continue
		}
		seenRemove[h] = true
		remove = append(remove, h)
	}
	sort.Strings(ensure)
	sort.Strings(remove)
	return accessPlan{Ensure: ensure, Remove: remove}
}

// reconcileAccess ensures/removes the <host>/public Cloudflare Access Bypass
// apps that implement the public-asset convention. It is additive and
// ownership-guarded, mirroring reconcileDNS: an app TM did not create is never
// deleted (the access ledger gates removal), EnsurePublicBypass never modifies
// an existing TM app, and the AccessClient itself refuses any path other than
// /public or any non-bypass decision. A nil AccessClient makes this a no-op
// (capability disabled). EnsurePublicBypass failures propagate so an
// enabled-but-unscoped token surfaces here (the regression guard, mirroring
// DNS) rather than silently leaving assets gated.
func (s *service) reconcileAccess(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool, globalEnabled bool) error {
	if s.deps.Access == nil {
		return nil
	}
	var ledgerHosts []string
	if s.deps.AccessLedger != nil {
		entries, err := s.deps.AccessLedger.List(ctx)
		if err != nil {
			return fmt.Errorf("list access ledger: %w", err)
		}
		for _, e := range entries {
			ledgerHosts = append(ledgerHosts, e.Host)
		}
	}
	plan := planAccess(desired, ignored, prune, ledgerHosts, globalEnabled)
	for _, host := range plan.Ensure {
		res, err := s.deps.Access.EnsurePublicBypass(ctx, host)
		if err != nil {
			return fmt.Errorf("ensure public bypass for %q: %w", host, err)
		}
		if res.Created && s.deps.AccessLedger != nil {
			// Best-effort: tracking failure must not fail an applied bypass.
			if err := s.deps.AccessLedger.Put(ctx, AccessAppEntry{Host: host, AppID: res.AppID, PolicyID: res.PolicyID}); err != nil {
				return fmt.Errorf("created public bypass for %q but could not record ownership: %w", host, err)
			}
		}
	}
	for _, host := range plan.Remove {
		if err := s.removeManagedAccess(ctx, host); err != nil {
			return fmt.Errorf("remove managed public bypass for %q: %w", host, err)
		}
	}
	return nil
}

// removeManagedAccess never removes an untracked resource. Leave the
// ownership record in place until removal succeeds so a stop can retry.
func (s *service) removeManagedAccess(ctx context.Context, host string) error {
	if s.deps.AccessLedger == nil || s.deps.Access == nil {
		return nil
	}
	_, found, err := s.deps.AccessLedger.Get(ctx, host)
	if err != nil || !found {
		return err
	}
	if _, err := s.deps.Access.RemovePublicBypass(ctx, host); err != nil {
		return err
	}
	_, err = s.deps.AccessLedger.Delete(ctx, host)
	return err
}
