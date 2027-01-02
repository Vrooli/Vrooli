package config

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"tunnel-manager/internal/manifest"

	"github.com/vrooli/api-core/discovery"
)

// ApplyGrant changes exactly one address. The ownership claim precedes the
// provider write so cleanup is safe even if the reply is lost. A successful
// write alone is insufficient evidence that the tunnel changed.
func (s *service) ApplyGrant(ctx context.Context, host, scenario string, on bool) error {
	s.tunnel.Lock()
	defer s.tunnel.Unlock()
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return err
	}
	cfg.Mode = s.effectiveMode(ctx, cfg)
	if s.deps.Ledger == nil {
		return errors.New("missing ingress ownership ledger")
	}
	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return err
	}
	owned, err := grantOwnership(host, scenario, ledger, live)
	if err != nil {
		return err
	}
	if s.guard != nil {
		defer s.guard.Changed()
	}
	if !on {
		return s.withdrawGrant(ctx, cfg, live, host, owned)
	}
	entry, err := s.grantTarget(ctx, host, scenario)
	if err != nil {
		return err
	}
	return s.publishGrant(ctx, cfg, live, entry)
}

func grantOwnership(host, scenario string, ledger []LedgerEntry, live []IngressRule) (bool, error) {
	owned := false
	for _, l := range ledger {
		if strings.EqualFold(l.Hostname, host) {
			if l.Owner == OwnerIgnored || l.Scenario != scenario {
				return false, fmt.Errorf("%s belongs to a different route", host)
			}
			owned = true
		}
	}
	for _, r := range live {
		if strings.EqualFold(r.Hostname, host) && !owned {
			return false, fmt.Errorf("%s is not managed by this app", host)
		}
	}
	return owned, nil
}

func (s *service) grantTarget(ctx context.Context, host, scenario string) (DesiredEntry, error) {
	if s.guard == nil {
		return DesiredEntry{}, errors.New("sign-in verification is unavailable")
	}
	wanted, err := s.desiredEntries(ctx)
	if err != nil {
		return DesiredEntry{}, err
	}
	desired := only(wanted, []string{host})
	if len(desired) != 1 || desired[0].Scenario != scenario {
		return DesiredEntry{}, errors.New("saved address changed during activation")
	}
	return desired[0], nil
}

func (s *service) publishGrant(ctx context.Context, cfg TunnelConfig, live []IngressRule, d DesiredEntry) error {
	host := d.Hostname
	desired := []DesiredEntry{d}
	refused, err := s.refuse(ctx, cfg, desired, []string{host}, false, false)
	if err != nil {
		return err
	}
	if reason, ok := refused[host]; ok {
		return fmt.Errorf("%s: %s", host, reason)
	}
	if err := s.ensureDesktopConnector(ctx, live); err != nil {
		return err
	}
	owner := OwnerManaged
	if d.Source == SourceExternal {
		owner = OwnerExternal
	}
	if err = s.deps.Ledger.Put(ctx, LedgerEntry{Hostname: host, Scenario: d.Scenario, Owner: owner}); err != nil {
		return err
	}
	if err = s.writeIngress(ctx, cfg, mergeIngress(desired, live, nil, nil)); err != nil {
		return err
	}
	if err = s.confirm(ctx, []string{host}, refused, false); err != nil {
		return err
	}
	if reason, ok := refused[host]; ok {
		return fmt.Errorf("%s: %s", host, reason)
	}
	return s.verifyGrant(ctx, cfg.Mode, host, d.Service)
}

func (s *service) withdrawGrant(ctx context.Context, cfg TunnelConfig, live []IngressRule, host string, owned bool) error {
	prune := map[string]bool{host: true}
	if owned {
		if err := s.writeIngress(ctx, cfg, mergeIngress(nil, live, nil, prune)); err != nil {
			return err
		}
	}
	if cfg.Mode != ModeLocal {
		if err := errors.Join(s.removeManagedDNS(ctx, host), s.removeManagedAccess(ctx, host)); err != nil {
			return err
		}
	}
	if err := s.verifyGrant(ctx, cfg.Mode, host, ""); err != nil {
		return err
	}
	if !owned {
		return nil
	}
	_, err := s.deps.Ledger.Delete(ctx, host)
	return err
}

// An empty target requires absence, even when an earlier write lost its reply.
func (s *service) verifyGrant(ctx context.Context, mode Mode, host, target string) error {
	verified, err := s.liveIngress(ctx, mode)
	if err != nil {
		return err
	}
	found := false
	for _, r := range verified {
		if !strings.EqualFold(r.Hostname, host) {
			continue
		}
		if target == "" || r.Service != target {
			return fmt.Errorf("tunnel still serves an unexpected target for %s", host)
		}
		found = true
	}
	if target != "" && !found {
		return fmt.Errorf("tunnel did not publish %s", host)
	}
	return nil
}

// IsPublished checks the actual destination. A switch or an ownership row
// alone cannot establish that a request would reach the intended app.
func (s *service) IsPublished(ctx context.Context, r manifest.Route) (bool, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return false, err
	}
	live, err := s.liveIngress(ctx, s.effectiveMode(ctx, cfg))
	if err != nil {
		return false, err
	}
	for _, rule := range live {
		if strings.EqualFold(rule.Hostname, extractHostname(r.PublicURL())) {
			return rule.Service == routeServiceTarget(r), nil
		}
	}
	return false, nil
}

// Starting a fresh connector would also serve every pre-existing provider
// rule. Require a dedicated empty tunnel on first use. An already running
// connector can keep serving its other addresses during a new grant.
func (s *service) ensureDesktopConnector(ctx context.Context, live []IngressRule) error {
	if s.deps.Env.Getenv("VROOLI_DESKTOP_MODE") != "true" {
		return nil
	}
	endpoint, err := discovery.DesktopConnectorEndpoint(ctx)
	if err != nil || endpoint != "" {
		return err
	}
	for _, rule := range live {
		if rule.Hostname != "" || rule.Service != "http_status:404" {
			return errors.New("choose a dedicated empty tunnel before connecting this desktop")
		}
	}
	_, err = discovery.StartDesktopConnector(ctx)
	return err
}
