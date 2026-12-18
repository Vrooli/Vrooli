package browsertargets

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

const managedProvider = "managed"

// HostedConsent is a one-session confirmation of the exact visible budget.
// The independently checked grant is server-side and never part of consent.
type HostedConsent struct {
	Approved   bool   `json:"approved"`
	ApprovalID string `json:"approval_id"`
	MaxSeconds int    `json:"max_seconds"`
}

type hostedProvider struct {
	generation string
	current    func(context.Context) bool
	purchase   func(context.Context) (*allocation, error)
}

// Only the provider and the session-admission request ever see a connection URL.
// It must not be checkpointed, presented as the current tab, or returned to callers.
type allocation struct {
	generation string
	current    func(context.Context) bool
	endpoint   string
	until      time.Time
	release    func(context.Context) error
}

func (a *allocation) close(ctx context.Context) error {
	if a == nil {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceTimeout)
	defer cancel()
	return a.release(cleanup)
}

func providerOf(profile *profiles.SessionProfile) string {
	if profile.Provider == "" {
		return managedProvider
	}
	return profile.Provider
}

// CreateBrowserbase is the only purchase path. It accepts one absolute
// time cap and a current configuration predicate from the owner surface.
func (s *Service) CreateBrowserbase(ctx context.Context, owner, name, requestID string, p *Browserbase, consent HostedConsent, current func(context.Context) bool) (Target, error) {
	if p == nil || !consent.Approved || consent.ApprovalID == "" || consent.MaxSeconds != p.seconds || current == nil || strings.TrimSpace(requestID) == "" || strings.TrimSpace(owner) == "" {
		return Target{}, ErrInvalid
	}
	return s.createTarget(ctx, owner, createRequest{Name: name}, requestID, &hostedProvider{generation: consent.ApprovalID, current: current, purchase: p.allocate})
}

// EndBrowserbase closes only the idle session reviewed by the operator.
// Taking control and even releasing it again changes controlID, invalidating
// an old confirmation. Other sessions and the project grant stay in place.
func (s *Service) EndBrowserbase(ctx context.Context, owner string, id uuid.UUID, generation, controlID string) error {
	return s.withReady(ctx, owner, id, func(t *runtimeTarget) error {
		if t.allocation == nil || generation == "" || t.allocation.generation != generation || controlID == "" || t.controlID != controlID {
			return ErrLease
		}
		if t.claim != nil || t.returnTo != nil {
			return ErrClaimed
		}
		return t.closeBrowser(ctx)
	})
}

// DisconnectBrowserbase ends only sessions bought under the revoked profile.
// Remove the grant before calling so a concurrent launch also fails closed.
func (s *Service) DisconnectBrowserbase(ctx context.Context, owner, generation string) error {
	s.mu.Lock()
	var targets []*runtimeTarget
	for _, state := range s.targets {
		if state.owner == owner {
			targets = append(targets, state)
		}
	}
	s.mu.Unlock()
	var err error
	for _, state := range targets {
		state.mu.Lock()
		if state.allocation != nil && state.allocation.generation == generation {
			err = errors.Join(err, state.closeBrowser(ctx))
		}
		state.mu.Unlock()
	}
	return err
}

// Called under the target lock before exposing even one live frame. A closed
// request must not be mistaken for a revoked grant when the phone goes to sleep.
func (s *Service) hostedCurrent(ctx context.Context, t *runtimeTarget) bool {
	a := t.allocation
	if a == nil {
		return true
	}
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceTimeout)
	defer cancel()
	if s.now().Before(a.until) && a.current(check) {
		return true
	}
	_ = t.closeBrowser(check)
	return false
}

// Commit the admission key before the single external POST. An interrupted
// response leaves a durable offline target, never permission to purchase again.
func (s *Service) allocate(ctx context.Context, owner string, id uuid.UUID, name string, admission *hostedProvider) (Target, error) {
	const provider = "browserbase"
	state := s.targetRuntime(owner, id)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.owner != owner {
		return Target{}, ErrNotFound
	}
	repo := s.repository(owner)
	now := s.now().UTC()
	profile := &profiles.SessionProfile{ID: profiles.ProfileID(id.String()), Name: name, Provider: provider, CreatedAt: now, UpdatedAt: now, LastUsedAt: now}
	if err := repo.Create(profile); err != nil {
		old, readErr := repo.Get(profile.ID)
		if readErr != nil || old == nil {
			return Target{}, err
		}
		if providerOf(old) != provider || old.Name != name || old.Source != nil {
			return Target{}, ErrCreateConflict
		}
		s.hostedCurrent(ctx, state)
		return state.describe(profileTarget(owner, id, old), now), nil
	}
	if !admission.current(ctx) {
		return Target{}, ErrUnavailable
	}
	lease, err := admission.purchase(ctx)
	if err != nil {
		return Target{}, errors.Join(ErrUnavailable, err)
	}
	lease.current, lease.generation = admission.current, admission.generation
	if !lease.current(ctx) {
		return Target{}, errors.Join(ErrUnavailable, lease.close(ctx))
	}
	runtime, err := s.start(ctx, session.Spec{
		ExecutionID: uuid.NewSHA1(id, []byte("hosted-browser-runtime")), WorkflowID: targetWorkflow, Mode: session.ModeHybrid,
		ReuseMode: "fresh", BrowserBackend: provider, HostedEndpoint: lease.endpoint,
		Labels: map[string]string{"purpose": "hosted-browser-target"},
	})
	lease.endpoint = ""
	if err != nil {
		return Target{}, errors.Join(ErrUnavailable, lease.close(ctx))
	}
	state.browser, state.allocation, state.lastUse = runtime, lease, s.now()
	if !s.hostedCurrent(ctx, state) {
		return Target{}, ErrUnavailable
	}
	if _, err := state.readNavigation(ctx); err != nil {
		return Target{}, errors.Join(ErrUnavailable, state.closeBrowser(ctx))
	}
	return state.describe(profileTarget(owner, id, profile), state.lastUse), nil
}

func (t *runtimeTarget) closeBrowser(ctx context.Context) error {
	if t.browser == nil {
		return nil
	}
	err := t.browser.Close(ctx)
	if t.allocation == nil && err != nil {
		return err
	}
	releaseErr := t.allocation.close(ctx)
	t.allocation = nil
	t.clearBrowser()
	return errors.Join(err, releaseErr)
}
