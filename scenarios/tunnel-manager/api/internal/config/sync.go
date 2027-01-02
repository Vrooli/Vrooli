package config

import (
	"context"
	"fmt"
	"sort"
)

func (s *service) Sync(ctx context.Context, dryRun, prune bool) (SyncResult, error) {
	s.tunnel.Lock()
	defer s.tunnel.Unlock()
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return SyncResult{}, fmt.Errorf("read config: %w", err)
	}
	// Operate against the real tunnel: when CF credentials are complete the live
	// ingress lives on Cloudflare regardless of the persisted (default-local)
	// mode. Apply stays additive, so this never drops pre-existing ingress.
	cfg.Mode = s.effectiveMode(ctx, cfg)

	wanted, err := s.desiredEntries(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	if dryRun {
		if report, handled, err := s.remoteSetupReport(ctx, cfg); handled || err != nil {
			return report, err
		}
	}

	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return SyncResult{}, err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	rep := reconcile(cfg.Mode, wanted, live, ledger)
	wouldAdd, unmanaged, orphaned := partitionDrift(rep)

	refused, err := s.refuse(ctx, cfg, wanted, wouldAdd, dryRun, true)
	if err != nil {
		return SyncResult{}, err
	}
	desired := except(wanted, refused)
	wouldAdd = exceptHosts(wouldAdd, refused)

	// A batch prune removes orphaned entries only — entries TM created whose
	// routes are gone. Genuinely unmanaged drift is NEVER batch-removed; it
	// requires an explicit per-entry decision (adopt / ignore / prune).
	var pruneSet []string
	if prune {
		pruneSet = orphaned
	}

	result := SyncResult{
		Mode:           cfg.Mode,
		Added:          wouldAdd,
		DriftUnmanaged: unmanaged,
		Orphaned:       orphaned,
		Pruned:         pruneSet,
		Removed:        pruneSet,
		Refused:        refused,
		NoChanges:      len(wouldAdd) == 0 && len(pruneSet) == 0,
	}
	result.Message = syncMessage(cfg.Mode, dryRun, result) + refusedMessage(refused)

	if dryRun {
		return result, nil
	}
	if s.guard != nil {
		defer s.guard.Changed()
	}

	if !result.NoChanges {
		if err := s.applyAdditive(ctx, cfg, wanted, desired, live, ledger, pruneSet); err != nil {
			return SyncResult{}, err
		}
		if err := s.confirm(ctx, wouldAdd, refused, true); err != nil {
			return SyncResult{}, err
		}
		result.Added = exceptHosts(wouldAdd, refused)
		result.Message = syncMessage(cfg.Mode, dryRun, result) + refusedMessage(refused)
		return result, nil
	}

	// NoChanges means the ingress manifest already matches — but DNS is a
	// separate surface from ingress. A hostname whose ingress rule was pushed
	// before DNS automation existed (or whose CNAME was deleted out of band)
	// still resolves to NXDOMAIN, and the ingress-diff short-circuit would skip
	// it forever. Run an independent, additive DNS pass on the remote path so an
	// already-published host still gets its proxied CNAME. reconcileDNS is
	// idempotent and ledger-guarded, so this never clobbers an out-of-band record.
	if cfg.Mode != ModeLocal {
		ignored := make(map[string]bool)
		for _, l := range ledger {
			if l.Owner == OwnerIgnored {
				ignored[l.Hostname] = true
			}
		}
		if err := s.reconcileDNS(ctx, wanted, ignored, nil); err != nil {
			return SyncResult{}, err
		}
		// Independent Access pass too: a host published before the capability
		// was enabled (or whose bypass app was deleted out of band) still needs
		// its <host>/public bypass, and the ingress-diff short-circuit would
		// skip it forever. Idempotent + ledger-guarded, so this never clobbers.
		if err := s.reconcileAccess(ctx, wanted, ignored, nil, cfg.PublicExposureEnabled); err != nil {
			return SyncResult{}, err
		}
	}
	return result, nil
}

// remoteSetupReport returns a setup-required SyncResult when a remote-mode
// dry-run cannot reach Cloudflare (credentials absent). handled is true when
// the caller should return the report instead of proceeding.
func (s *service) remoteSetupReport(ctx context.Context, cfg TunnelConfig) (SyncResult, bool, error) {
	if cfg.Mode != ModeRemote {
		return SyncResult{}, false, nil
	}
	credsMissing := s.deps.Ingress == nil && s.deps.CredentialStore == nil
	if !credsMissing {
		if _, err := s.remoteIngress(ctx); err != nil {
			if _, ok := err.(ErrRemoteUnavailable); !ok {
				return SyncResult{}, false, err
			}
			credsMissing = true
		}
	}
	if !credsMissing {
		return SyncResult{}, false, nil
	}
	readiness, err := s.readiness(ctx, cfg)
	if err != nil {
		return SyncResult{}, false, err
	}
	return SyncResult{
		Mode:          cfg.Mode,
		SetupRequired: true,
		MissingFields: readiness.MissingFields,
		Message:       readiness.ModeReason,
	}, true, nil
}

// partitionDrift splits a reconcile report into the add/unmanaged/orphaned
// hostname lists a sync reports, each sorted for deterministic output.
func partitionDrift(rep DriftReport) (wouldAdd, unmanaged, orphaned []string) {
	for _, e := range rep.Entries {
		switch e.State {
		case StateMissing:
			wouldAdd = append(wouldAdd, e.Hostname)
		case StateUnmanaged:
			unmanaged = append(unmanaged, e.Hostname)
		case StateOrphaned:
			orphaned = append(orphaned, e.Hostname)
		}
	}
	sort.Strings(wouldAdd)
	sort.Strings(unmanaged)
	sort.Strings(orphaned)
	return wouldAdd, unmanaged, orphaned
}

// syncMessage builds the operator-facing explanation for a sync result.
func syncMessage(mode Mode, dryRun bool, r SyncResult) string {
	switch {
	case r.NoChanges:
		return fmt.Sprintf("Ingress already matches the desired manifest in %s mode (%d unmanaged, %d orphaned).", mode, len(r.DriftUnmanaged), len(r.Orphaned))
	case dryRun:
		return fmt.Sprintf("Dry-run in %s mode: %d to add, %d to prune, %d unmanaged drift, %d orphaned.", mode, len(r.Added), len(r.Pruned), len(r.DriftUnmanaged), len(r.Orphaned))
	default:
		return fmt.Sprintf("Ingress reconciled additively in %s mode: %d added, %d pruned (%d unmanaged left intact).", mode, len(r.Added), len(r.Pruned), len(r.DriftUnmanaged))
	}
}

func (s *service) SwitchMode(ctx context.Context, target Mode) (Mode, Mode, error) {
	if target != ModeRemote && target != ModeLocal {
		return ModeUnspecified, ModeUnspecified, ErrInvalidConfig{Field: "target_mode", Reason: fmt.Sprintf("unknown mode %q (use remote or local)", target)}
	}

	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return ModeUnspecified, ModeUnspecified, fmt.Errorf("read config: %w", err)
	}
	prev := cfg.Mode
	if prev == target {
		// Idempotent: no-op when already in the target mode.
		return prev, target, nil
	}

	// SwitchMode is PURE — it never writes ingress (that footgun is gone).
	// Switching to remote requires the remote read path be available so the
	// operator is never stranded in a mode they cannot reconcile. This is a
	// read-only credential resolve that constructs (but never calls) the
	// Cloudflare client; it pushes nothing.
	if target == ModeRemote {
		if _, err := s.remoteIngress(ctx); err != nil {
			return ModeUnspecified, ModeUnspecified, err
		}
	}

	cfg.Mode = target
	if _, err := s.deps.Repo.Upsert(ctx, cfg); err != nil {
		return ModeUnspecified, ModeUnspecified, fmt.Errorf("persist mode: %w", err)
	}
	return prev, target, nil
}
