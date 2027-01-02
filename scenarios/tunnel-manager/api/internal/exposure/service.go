package exposure

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"tunnel-manager/internal/manifest"

	"github.com/vrooli/api-core/schedule"
	"tunnel-manager/internal/scenarioroot"
)

// Manifest is the subset of the routes service this domain needs. Declared
// here (consumer-side) and satisfied by *routes.service; it lets exposure
// reconcile the manifest without owning it.
type Manifest interface {
	List(ctx context.Context, tier manifest.Tier) ([]manifest.Route, error)
	Create(ctx context.Context, in manifest.CreateInput) (manifest.Route, error)
	Update(ctx context.Context, id string, in manifest.UpdateInput) (manifest.Route, error)
	Delete(ctx context.Context, id string) (bool, error)
}

// Ingress applies one address and verifies the resulting tunnel state.
type Ingress interface {
	ApplyGrant(ctx context.Context, hostname, scenario string, on bool) error
	IsPublished(context.Context, manifest.Route) (bool, error)
}

// Runner ensures a scenario's process is running before it is exposed.
// Satisfied by a cmdrunner-backed adapter (vrooli scenario start) in
// production; faked in tests.
type Runner interface {
	EnsureRunning(ctx context.Context, scenario string) error
}

// PortResolver returns a scenario's fixed UI port (from its service.json).
// Expose needs the local port the tunnel forwards to. Returns ErrPortUnresolved when no fixed port is declared.
type PortResolver interface {
	UIPort(ctx context.Context, scenario string) (int, error)
}

// ReadinessResolver supplies the public UI health path declared by a
// scenario's service contract. It is optional so existing test doubles and
// external routes retain the /health default.
type ReadinessResolver interface {
	HealthPath(ctx context.Context, scenario string) (string, error)
}

// Service is the exposure broker surface the handlers depend on.
type Service interface {
	Expose(ctx context.Context, in ExposeInput) (Lease, string, int, bool, error)
	ExtendLease(ctx context.Context, leaseID string, duration Duration) (Lease, error)
	RevokeLease(ctx context.Context, leaseID string) (retracted bool, err error)
	Unexpose(ctx context.Context, scenario string) (retracted bool, leaseID string, err error)
	ListLeases(ctx context.Context, status LeaseStatus) ([]Lease, error)
	ListExposures(ctx context.Context) ([]Exposure, error)
	IsExposed(ctx context.Context, scenario string) (bool, string, error)
	Reconcile(ctx context.Context) (leasesReaped int, err error)
}

// PortAssigner makes a ranged scenario exposable by ensuring it has a fixed UI
// port (assigning a free in-band one via structure-health) and releasing
// TM-assigned ports on revoke. Optional: when nil, Expose only works for
// scenarios that already declare a fixed UI port.
type PortAssigner interface {
	// EnsureFixed ensures the scenario has a fixed UI port. assignedByTM is true
	// only when TM switched a previously-ranged scenario this call (so revoke
	// knows it is safe to release; a hand-pinned port returns false).
	EnsureFixed(ctx context.Context, scenario string) (assignedByTM bool, err error)
	// Release reverts a fixed port back to a range. The service calls it only for
	// scenarios its ownership store attributes to TM.
	Release(ctx context.Context, scenario string) error
}

// PortOwnership persists which scenarios TM assigned a fixed port to, so revoke
// releases only those (never a hand-pinned fixed port). Optional: nil disables
// release (ports are assigned but never auto-reverted — the safe direction).
type PortOwnership interface {
	Record(ctx context.Context, scenario string) error
	Owned(ctx context.Context, scenario string) (bool, error)
	Clear(ctx context.Context, scenario string) error
}

type service struct {
	desktop     *scenarioroot.Resolver
	localOwners sync.Map // lease ID to process witness. Restart requires a new local check.
	locks       sync.Map // serialize each app independently of other apps and their expiry
	repo        Repository
	manifest    Manifest
	ingress     Ingress
	runner      Runner
	ports       PortResolver
	clock       schedule.Clock
	assigner    PortAssigner
	portOwner   PortOwnership
}

// Option configures optional service collaborators without breaking the
// positional constructor used across the codebase and tests.
type Option func(*service)

// WithPortAssigner wires the structure-health-backed fixed-port assigner +
// ownership store so Expose can auto-fix ranged scenarios and revoke can
// release TM-assigned ports.
func WithPortAssigner(assigner PortAssigner, owner PortOwnership) Option {
	return func(s *service) {
		s.assigner = assigner
		s.portOwner = owner
	}
}

// NewService constructs the production exposure broker.
func NewService(repo Repository, manifest Manifest, ingress Ingress, runner Runner, ports PortResolver, clk schedule.Clock, opts ...Option) Service {
	s := &service{
		repo:     repo,
		manifest: manifest,
		ingress:  ingress,
		runner:   runner,
		ports:    ports,
		clock:    clk,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

var _ Service = (*service)(nil)

func (s *service) lock(scenario string) func() {
	value, _ := s.locks.LoadOrStore(scenario, new(sync.Mutex))
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *service) Expose(ctx context.Context, in ExposeInput) (Lease, string, int, bool, error) {
	in.Scenario = strings.TrimSpace(in.Scenario)
	if in.Scenario == "" {
		return Lease{}, "", 0, false, ErrInvalidExposure{Field: "scenario", Reason: "required"}
	}
	if _, err := in.deadline(s.clock.Now()); err != nil {
		return Lease{}, "", 0, false, err
	}

	defer s.lock(in.Scenario)()
	route, assigned, err := s.prepareRoute(ctx, in)
	if err != nil {
		return Lease{}, "", 0, false, err
	}
	lease, err := s.saveGrant(ctx, in)
	if err != nil {
		return Lease{}, "", 0, false, err
	}
	if err := s.publish(ctx, route, lease, in.LocalOwnerID); err != nil {
		// Withdrawal must still run if the requester disconnected during publication.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, closeErr := s.close(cleanup, lease)
		return Lease{}, "", 0, false, errors.Join(err, closeErr)
	}
	return lease, route.PublicURL(), route.LocalPort, assigned, nil
}

// savedRoute rejects ambiguous addresses and unfinished withdrawals before
// the broker assigns any port or starts a process.
func (s *service) savedRoute(ctx context.Context, scenario string) (*manifest.Route, error) {
	pending, err := s.repo.List(ctx, LeaseClosing)
	if err != nil {
		return nil, err
	}
	for _, l := range pending {
		if l.Scenario == scenario {
			return nil, ErrInvalidExposure{Field: "scenario", Reason: "finish closing the previous access first"}
		}
	}
	routes, err := s.manifest.List(ctx, "")
	if err != nil {
		return nil, err
	}
	var saved *manifest.Route
	for i, r := range routes {
		if r.Scenario != scenario {
			continue
		}
		if saved != nil || r.Tier == manifest.TierCore {
			return nil, ErrInvalidExposure{Field: "scenario", Reason: "choose a single saved, leased address"}
		}
		saved = &routes[i]
	}
	return saved, nil
}

func (s *service) prepareRoute(ctx context.Context, in ExposeInput) (manifest.Route, bool, error) {
	saved, err := s.savedRoute(ctx, in.Scenario)
	if err != nil {
		return manifest.Route{}, false, err
	}
	if saved != nil && saved.Source == manifest.SourceExternal {
		return *saved, false, checkTarget(ctx, saved.ServiceTarget, in.LocalOwnerID)
	}
	if s.desktop != nil {
		if saved == nil {
			return manifest.Route{}, false, ErrInvalidExposure{Field: "scenario", Reason: "save and review the desktop address before enabling access"}
		}
		return *saved, false, s.verifyDesktopTarget(ctx, *saved)
	}
	assigned := s.ensureFixedPort(ctx, in.Scenario)
	route, err := s.ensureRoute(ctx, in.Scenario, saved)
	if err != nil {
		return manifest.Route{}, false, err
	}
	return route, assigned, s.runner.EnsureRunning(ctx, in.Scenario)
}

// Compute the effective deadline after startup and persist it before publishing.
func (s *service) saveGrant(ctx context.Context, in ExposeInput) (Lease, error) {
	expires, err := in.deadline(s.clock.Now().UTC())
	if err != nil {
		return Lease{}, err
	}
	lease, err := s.repo.ActiveForScenario(ctx, in.Scenario)
	if errors.As(err, &ErrLeaseNotFound{}) {
		return s.repo.Create(ctx, Lease{Scenario: in.Scenario, RequestedBy: in.RequestedBy, ExpiresAt: expires, Status: LeaseActive})
	}
	if err != nil {
		return Lease{}, err
	}
	if in.RequestedBy != lease.RequestedBy {
		return Lease{}, ErrInvalidExposure{Field: "requested_by", Reason: "another caller already has access, stop it before starting a new grant"}
	}
	expected := lease
	lease.ExpiresAt = expires
	lease.ExtendedCount++
	return s.saveExtension(ctx, lease, expected)
}

func (s *service) publish(ctx context.Context, route manifest.Route, lease Lease, owner string) error {
	local := route.Source == manifest.SourceExternal
	if local {
		s.localOwners.Store(lease.ID, owner)
	}
	if !route.Enabled || route.LeaseID != lease.ID {
		enabled := true
		if _, err := s.manifest.Update(ctx, route.ID, manifest.UpdateInput{Enabled: &enabled, LeaseID: &lease.ID}); err != nil {
			return err
		}
	}
	if err := s.verifyPublicationTarget(ctx, route, owner); err != nil {
		return err
	}
	host := hostname(route)
	if err := s.ingress.ApplyGrant(ctx, host, lease.Scenario, true); err != nil {
		return ErrNotPublished{Host: host, Reason: err.Error()}
	}
	if err := s.verifyPublicationTarget(ctx, route, owner); err != nil {
		return err
	}
	if lease.expired(s.clock.Now()) {
		return ErrInvalidExposure{Field: "duration", Reason: "time ran out during verification"}
	}
	return nil
}

func (s *service) verifyPublicationTarget(ctx context.Context, route manifest.Route, owner string) error {
	if route.Source == manifest.SourceExternal {
		return checkTarget(ctx, route.ServiceTarget, owner)
	}
	return s.verifyDesktopTarget(ctx, route)
}

func hostname(r manifest.Route) string {
	return strings.ToLower(strings.TrimPrefix(r.PublicURL(), "https://"))
}

func (s *service) ExtendLease(ctx context.Context, leaseID string, duration Duration) (Lease, error) {
	if strings.TrimSpace(leaseID) == "" {
		return Lease{}, ErrInvalidExposure{Field: "lease_id", Reason: "required"}
	}
	lease, err := s.repo.Get(ctx, leaseID)
	if err != nil {
		return Lease{}, err
	}
	defer s.lock(lease.Scenario)()
	lease, err = s.repo.Get(ctx, leaseID)
	if err != nil {
		return Lease{}, err
	}
	expected := lease
	now := s.clock.Now().UTC()
	if lease.expired(now) {
		return Lease{}, ErrInvalidLeaseTransition{From: LeaseExpired, To: LeaseActive}
	}
	lease.ExpiresAt, err = duration.deadline(now)
	if err != nil {
		return Lease{}, err
	}
	lease.ExtendedCount++
	if err := lease.TransitionStatus(LeaseActive); err != nil {
		return Lease{}, err
	}
	return s.saveExtension(ctx, lease, expected)
}

func (s *service) saveExtension(ctx context.Context, lease, expected Lease) (Lease, error) {
	if s.desktop != nil {
		if err := s.desktopLeaseTarget(ctx, lease); err != nil {
			_, closeErr := s.close(ctx, expected)
			return Lease{}, errors.Join(err, closeErr)
		}
	}
	return s.repo.Save(ctx, lease, expected)
}
