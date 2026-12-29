package config

import (
	"context"
	"fmt"

	"tunnel-manager/internal/manifest"

	"github.com/vrooli/api-core/database"
)

// GetDrift reconciles desired ∪ live ∪ ledger into a classified read model.
// It performs reads only — never an apply. In remote mode the live read goes
// through the Cloudflare API (ErrRemoteUnavailable when creds are absent); in
// local mode it parses ~/.cloudflared/config.yml best-effort.
func (s *service) GetDrift(ctx context.Context) (DriftReport, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return DriftReport{}, fmt.Errorf("read config: %w", err)
	}
	// Read live ingress from the real tunnel (Cloudflare) whenever credentials
	// are complete, even if the persisted mode is still the local default — see
	// effectiveMode. This is what makes the drift view show pre-existing remote
	// ingress instead of an empty local config.yml.
	cfg.Mode = s.effectiveMode(ctx, cfg)
	desired, err := s.desiredEntries(ctx)
	if err != nil {
		return DriftReport{}, err
	}
	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return DriftReport{}, err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return DriftReport{}, err
	}
	return reconcile(cfg.Mode, desired, live, ledger), nil
}

// ledgerEntries reads the ownership ledger, tolerating an unwired ledger
// (returns no records ⇒ everything live-but-undesired is UNMANAGED, the safe
// default).
func (s *service) ledgerEntries(ctx context.Context) ([]LedgerEntry, error) {
	if s.deps.Ledger == nil {
		return nil, nil
	}
	return s.deps.Ledger.List(ctx)
}

// desiredEntries computes the desired ingress set with provenance — one entry
// per enabled route, tagged scenario vs external so reconcile can classify
// EXTERNAL_OK distinctly from MANAGED. The catch-all is added only by the
// apply boundary, never here.
func (s *service) desiredEntries(ctx context.Context) ([]DesiredEntry, error) {
	routes, err := s.deps.Routes.List(ctx, manifest.Tier(""))
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	out := make([]DesiredEntry, 0, len(routes))
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		if !s.currentTarget(ctx, r) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		out = append(out, DesiredEntry{
			Hostname:       extractHostname(r.PublicURL()),
			Service:        routeServiceTarget(r),
			Source:         routeSource(r),
			Scenario:       r.Scenario,
			LeaseID:        r.LeaseID,
			PublicExposure: manifest.NormalizePublicExposure(r.PublicExposure),
		})
	}
	return out, nil
}

// Scenario routes forward to the UI. External routes carry an explicit target.
func routeServiceTarget(r manifest.Route) string {
	if t := routeExternalTarget(r); t != "" {
		return t
	}
	return fmt.Sprintf("http://localhost:%d", r.LocalPort)
}

func routeSource(r manifest.Route) RouteSource {
	if r.Source == manifest.SourceExternal {
		return SourceExternal
	}
	return SourceScenario
}

// routeExternalTarget returns the explicit service target for an external
// route, or "" for scenario routes (which derive http://localhost:<port>).
func routeExternalTarget(r manifest.Route) string {
	if r.Source == manifest.SourceExternal {
		return r.ServiceTarget
	}
	return ""
}

// effectiveMode resolves the mode whose ingress is the real source of truth for
// reads, reconcile, and per-entry drift actions. When Cloudflare credentials
// are complete the live tunnel IS Cloudflare, so TM operates against the real
// remote tunnel even while the persisted mode is still the local default.
//
// This is the fix for the drift view showing only manifest-derived state: a
// user who configured CF credentials but never flipped the mode toggle (local
// is the default) was previously shown drift computed against the local
// ~/.cloudflared/config.yml — which is empty for a dashboard/remote-managed
// tunnel — so every desired route looked MISSING and the real pre-existing
// remote ingress was invisible. With complete credentials the tunnel is
// remote-managed by definition, so we read and reconcile against Cloudflare.
//
// This never silently writes: apply is always additive and only runs on an
// explicit Sync/Prune. It falls back to the persisted/default mode when remote
// is unavailable (no or partial credentials), where ingress is the local
// cloudflared config.yml.
func (s *service) effectiveMode(ctx context.Context, cfg TunnelConfig) Mode {
	if database.IsTestMode(ctx) {
		return ModeLocal
	}
	if s.deps.Env.Getenv("VROOLI_DESKTOP_MODE") == "true" || defaultedMode(cfg.Mode) == ModeRemote {
		return ModeRemote
	}
	if _, err := s.remoteIngress(ctx); err == nil {
		return ModeRemote
	}
	return ModeLocal
}

// liveIngress reads the currently-applied ingress for the active mode.
func (s *service) liveIngress(ctx context.Context, mode Mode) ([]IngressRule, error) {
	if mode == ModeLocal {
		return s.readLocalIngress(ctx)
	}
	ingress, err := s.remoteIngress(ctx)
	if err != nil {
		return nil, err
	}
	return ingress.ReadIngress(ctx)
}

// applyAdditive publishes the desired ingress merged onto current live —
// never a full replace that drops unmanaged or ignored entries. It pushes the
// union (desired services win for matching hostnames), removing only the named
// pruneSet, then records ownership in the ledger so future reconciles can tell
// managed/external from drift.
func (s *service) applyAdditive(ctx context.Context, cfg TunnelConfig, wanted, desired []DesiredEntry, live []IngressRule, ledger []LedgerEntry, pruneSet []string) error {
	pruneByHost := make(map[string]bool, len(pruneSet))
	for _, h := range pruneSet {
		pruneByHost[h] = true
	}
	ignored := make(map[string]bool)
	for _, l := range ledger {
		if l.Owner == OwnerIgnored {
			ignored[l.Hostname] = true
		}
	}

	merged := mergeIngress(desired, live, ignored, pruneByHost)

	if err := s.writeIngress(ctx, cfg, merged); err != nil {
		return err
	}
	if cfg.Mode != ModeLocal {
		// DNS automation lives only on the remote/Cloudflare path: a pushed
		// ingress rule is reachable only once <host> CNAMEs to the tunnel.
		// Local mode manages its own resolver, so it is intentionally skipped.
		if err := s.reconcileDNS(ctx, wanted, ignored, pruneByHost); err != nil {
			return err
		}
		// Access bypass for the /public convention rides the same remote path:
		// a no-op unless the capability is enabled (global switch or a route
		// override), and ownership-guarded so it never touches a foreign app.
		if err := s.reconcileAccess(ctx, wanted, ignored, pruneByHost, cfg.PublicExposureEnabled); err != nil {
			return err
		}
	}

	return s.recordOwnership(ctx, desired, ignored, pruneByHost)
}

// writeIngress replaces the rules of the tunnel. It needs the tunnel's lock.
func (s *service) writeIngress(ctx context.Context, cfg TunnelConfig, rules []IngressRule) error {
	if cfg.Mode == ModeLocal {
		if !database.IsTestMode(ctx) && s.deps.Env.Getenv("VROOLI_DESKTOP_MODE") == "true" {
			return fmt.Errorf("desktop connector requires managed ingress")
		}
		if err := s.writeLocalIngress(ctx, cfg, rules); err != nil {
			return err
		}
		if database.IsTestMode(ctx) {
			return nil
		}
		if _, err := s.deps.Runner(ctx, "vrooli", "resource", "restart", "cloudflared"); err != nil {
			return fmt.Errorf("restart managed cloudflared resource: %w", err)
		}
		return nil
	}
	ingress, err := s.remoteIngress(ctx)
	if err != nil {
		return err
	}
	if err := ingress.PushIngress(ctx, rules); err != nil {
		return fmt.Errorf("push ingress: %w", err)
	}
	return nil
}

// mergeIngress computes the additive union to publish: start from current live
// (preserving every unmanaged/ignored/foreign entry), overlay desired
// scenario+external entries (their service wins), drop the named pruneSet, and
// append the catch-all. Ignored hostnames are never pushed from desired even
// if a route would otherwise publish them — the operator's "never touch this"
// decision is authoritative.
func mergeIngress(desired []DesiredEntry, live []IngressRule, ignored, prune map[string]bool) []IngressRule {
	byHost := make(map[string]IngressRule)
	var order []string
	put := func(r IngressRule) {
		if r.Hostname == "" {
			return // catch-all is appended once at the end
		}
		if _, seen := byHost[r.Hostname]; !seen {
			order = append(order, r.Hostname)
		}
		byHost[r.Hostname] = r
	}
	for _, r := range live {
		put(r)
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] {
			continue
		}
		put(IngressRule{Hostname: d.Hostname, Service: d.Service})
	}

	out := make([]IngressRule, 0, len(order)+1)
	for _, h := range order {
		if prune[h] {
			continue
		}
		out = append(out, byHost[h])
	}
	out = append(out, catchAll())
	return out
}

// recordOwnership upserts MANAGED/EXTERNAL ledger entries for what we just
// published and clears ledger records for pruned hostnames, so a route later
// removed from the manifest classifies as ORPHANED (a prune candidate) rather
// than reappearing as fresh UNMANAGED drift.
func (s *service) recordOwnership(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool) error {
	if s.deps.Ledger == nil {
		return nil
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		owner := OwnerManaged
		if d.Source == SourceExternal {
			owner = OwnerExternal
		}
		if err := s.deps.Ledger.Put(ctx, LedgerEntry{Hostname: d.Hostname, Owner: owner, Scenario: d.Scenario}); err != nil {
			return fmt.Errorf("record ingress owner for %q: %w", d.Hostname, err)
		}
	}
	for h := range prune {
		if _, err := s.deps.Ledger.Delete(ctx, h); err != nil {
			return fmt.Errorf("clear ingress owner for %q: %w", h, err)
		}
	}
	return nil
}

func (s *service) remoteIngress(ctx context.Context) (IngressClient, error) {
	if s.deps.CredentialStore == nil {
		if s.deps.Ingress == nil {
			return nil, ErrRemoteUnavailable{}
		}
		return s.deps.Ingress, nil
	}
	cfg, err := s.deps.CredentialStore.Resolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve Cloudflare credentials: %w", err)
	}
	if !cfConfigComplete(cfg) {
		return nil, ErrRemoteUnavailable{}
	}
	if s.deps.Ingress != nil {
		return s.deps.Ingress, nil
	}
	return NewCFClient(nil, cfg), nil
}

// A sync must never restore a saved port reassigned by the runtime.
func (s *service) currentTarget(ctx context.Context, r manifest.Route) bool {
	if s.deps.Env.Getenv("VROOLI_DESKTOP_MODE") != "true" || r.Source == manifest.SourceExternal {
		return true
	}
	if s.deps.Scenarios == nil || r.ServiceTarget != "" {
		return false
	}
	port, err := s.deps.Scenarios.UIPort(ctx, r.Scenario)
	return err == nil && port > 0 && port == r.LocalPort
}
