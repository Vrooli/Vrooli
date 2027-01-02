package exposure

import (
	"context"
	"errors"
	"strings"

	"tunnel-manager/internal/manifest"
)

func (s *service) RevokeLease(ctx context.Context, leaseID string) (bool, error) {
	if strings.TrimSpace(leaseID) == "" {
		return false, ErrInvalidExposure{Field: "lease_id", Reason: "required"}
	}
	lease, err := s.repo.Get(ctx, leaseID)
	if err != nil {
		return false, err
	}
	defer s.lock(lease.Scenario)()
	current, err := s.repo.Get(ctx, lease.ID)
	if err != nil {
		return false, err
	}
	return s.close(ctx, current)
}

// close requires the app lock. A crash at any step after the first save
// leaves a durable work item, including after the local switch is off.
func (s *service) close(ctx context.Context, lease Lease) (bool, error) {
	if lease.Status == LeaseExpired || lease.Status == LeaseRevoked {
		return false, nil
	}
	if lease.Status != LeaseClosing {
		expected := lease
		lease.Status = LeaseClosing
		if _, err := s.repo.Save(ctx, lease, expected); err != nil {
			return false, err
		}
	}
	retracted, err := s.withdrawRoutes(ctx, lease)
	if err != nil {
		return false, err
	}
	s.localOwners.Delete(lease.ID)
	if retracted {
		s.releaseAssignedPort(ctx, lease.Scenario)
	}
	expected := lease
	lease.Status = LeaseRevoked
	if lease.expired(s.clock.Now()) {
		lease.Status = LeaseExpired
	}
	_, err = s.repo.Save(ctx, lease, expected)
	return retracted, err
}

func (s *service) withdrawRoutes(ctx context.Context, lease Lease) (bool, error) {
	routes, err := s.manifest.List(ctx, "")
	if err != nil {
		return false, err
	}
	retracted := false
	for _, r := range routes {
		if r.Scenario != lease.Scenario || r.Tier == manifest.TierCore {
			continue
		}
		if r.LeaseID != "" && r.LeaseID != lease.ID {
			continue
		}
		if err := s.withdrawRoute(ctx, r, lease.ID); err != nil {
			return false, err
		}
		retracted = true
	}
	return retracted, nil
}

// Keep the lease attached until the provider confirms withdrawal. A failed
// attempt leaves a disabled route that reconciliation can safely retry.
func (s *service) withdrawRoute(ctx context.Context, r manifest.Route, leaseID string) error {
	if r.Enabled {
		off := false
		if _, err := s.manifest.Update(ctx, r.ID, manifest.UpdateInput{Enabled: &off, LeaseID: &leaseID}); err != nil {
			return err
		}
	}
	if err := s.ingress.ApplyGrant(ctx, hostname(r), r.Scenario, false); err != nil {
		return err
	}
	clear := ""
	_, err := s.manifest.Update(ctx, r.ID, manifest.UpdateInput{LeaseID: &clear})
	return err
}

// Unexpose revokes a scenario's active lease by name — the thin primitive
// behind the `unexpose` CLI alias. It reuses RevokeLease so ingress + DNS
// retraction and the guard for permanent addresses stay in one place. ErrLeaseNotFound surfaces
// when the scenario has no active lease.
func (s *service) Unexpose(ctx context.Context, scenario string) (bool, string, error) {
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return false, "", ErrInvalidExposure{Field: "scenario", Reason: "required"}
	}
	lease, err := s.repo.ActiveForScenario(ctx, scenario)
	if err != nil {
		return false, "", err
	}
	retracted, err := s.RevokeLease(ctx, lease.ID)
	if err != nil {
		return false, "", err
	}
	return retracted, lease.ID, nil
}

// Reconcile retries interrupted stops and ends grants past their deadline.
// A failing address must never prevent cleanup of a different address.
func (s *service) Reconcile(ctx context.Context) (int, error) {
	pending, err := s.repo.List(ctx, LeaseClosing)
	if err != nil {
		return 0, err
	}
	active, err := s.repo.List(ctx, LeaseActive)
	if err != nil {
		return 0, err
	}
	local := map[string]string{}
	if len(active) > 0 {
		routes, err := s.manifest.List(ctx, "")
		if err != nil {
			return 0, err
		}
		for _, r := range routes {
			if r.Source == manifest.SourceExternal {
				local[r.Scenario] = r.ServiceTarget
			}
		}
	}
	for _, l := range active {
		if _, ok := local[l.Scenario]; ok || s.desktop != nil || l.expired(s.clock.Now()) {
			pending = append(pending, l)
		}
	}
	return s.reconcilePending(ctx, pending, local)
}

func (s *service) reconcilePending(ctx context.Context, pending []Lease, local map[string]string) (int, error) {
	count := 0
	var failures error
	for _, lease := range pending {
		closed, err := s.reconcileLease(ctx, lease, local)
		if closed {
			count++
		}
		failures = errors.Join(failures, err)
	}
	return count, failures
}

// Re-read after taking the lock. An extension or an explicit stop may have
// completed since the scan selected this lease.
func (s *service) reconcileLease(ctx context.Context, lease Lease, local map[string]string) (bool, error) {
	defer s.lock(lease.Scenario)()
	current, err := s.repo.Get(ctx, lease.ID)
	if err != nil {
		return false, err
	}
	if !s.needsWithdrawal(ctx, current, local) {
		return false, nil
	}
	_, err = s.close(ctx, current)
	return err == nil, err
}

func (s *service) needsWithdrawal(ctx context.Context, lease Lease, local map[string]string) bool {
	if lease.Status != LeaseActive {
		return lease.Status == LeaseClosing
	}
	if lease.expired(s.clock.Now()) {
		return true
	}
	target, ok := local[lease.Scenario]
	if !ok {
		return s.desktop != nil && s.desktopLeaseTarget(ctx, lease) != nil
	}
	owner, present := s.localOwners.Load(lease.ID)
	if !present {
		return true
	}
	expected, ok := owner.(string)
	return !ok || checkTarget(ctx, target, expected) != nil
}
