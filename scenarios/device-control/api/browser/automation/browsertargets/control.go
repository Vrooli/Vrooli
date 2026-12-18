package browsertargets

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/url"
	"time"

	"github.com/google/uuid"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

var ErrOriginChanged = errors.New("browser origin changed; return to the shared origin before handing off")

// RunBinding is a server-verified Agent Manager decision for one owned target.
// Only trusted adapters may construct it. It confers no browser action scope
// without the adapter's separate permission check.
type RunBinding struct {
	Owner               string
	TargetID            uuid.UUID
	RunID               uuid.UUID
	GrantReceipt        string
	InvocationStartedAt time.Time
	ExpiresAt           time.Time
	// NativeOrigin pins both the exact origin and the mode of a native decision.
	NativeOrigin string
}

func (binding RunBinding) valid() bool {
	return binding.Owner != "" && binding.TargetID != uuid.Nil && binding.RunID != uuid.Nil &&
		binding.GrantReceipt != "" && !binding.ExpiresAt.IsZero() &&
		!binding.InvocationStartedAt.IsZero() && binding.InvocationStartedAt.Before(binding.ExpiresAt) &&
		(binding.NativeOrigin == "" || IsWorkspaceOrigin(binding.NativeOrigin))
}

// SameInvocation compares the invocation, target and grant of two decisions.
func (binding *RunBinding) SameInvocation(current RunBinding) bool {
	return binding != nil && binding.Owner == current.Owner && binding.TargetID == current.TargetID &&
		binding.RunID == current.RunID && binding.InvocationStartedAt.Equal(current.InvocationStartedAt) &&
		binding.NativeOrigin == current.NativeOrigin &&
		subtle.ConstantTimeCompare([]byte(binding.GrantReceipt), []byte(current.GrantReceipt)) == 1
}

// IsWorkspaceOrigin accepts the exact scheme and authority of a browser URL.
func IsWorkspaceOrigin(origin string) bool {
	return origin != "" && workspaceOrigin(origin) == origin
}

func workspaceOrigin(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

func (t *runtimeTarget) confirmAgentOrigin(ctx context.Context, binding RunBinding) error {
	if binding.NativeOrigin == "" {
		return nil
	}
	nav, err := t.readNavigation(ctx)
	if err != nil {
		return err
	}
	if workspaceOrigin(nav.URL) != binding.NativeOrigin {
		return ErrOriginChanged
	}
	return nil
}

// Share assigns an idle target or the caller's human turn to a verified run.
// The epoch is required in both cases so a request prepared for one turn cannot
// assign a later idle target or follow a human lease across another handoff.
func (s *Service) Share(ctx context.Context, binding RunBinding, humanLease, expectedControlID string) (Target, error) {
	return s.assignAgent(ctx, binding, humanLease, expectedControlID, false)
}

// ReturnToAgent restores control only to the invocation and grant that were interrupted
// by the current human turn, using a fresh decision from Agent Manager.
func (s *Service) ReturnToAgent(ctx context.Context, binding RunBinding, humanLease, expectedControlID string) (Target, error) {
	return s.assignAgent(ctx, binding, humanLease, expectedControlID, true)
}

func (s *Service) assignAgent(ctx context.Context, binding RunBinding, humanLease, expectedControlID string, returning bool) (Target, error) {
	if !binding.valid() {
		return Target{}, ErrInvalid
	}
	return s.changeControl(ctx, binding.Owner, binding.TargetID, false, func(state *runtimeTarget) error {
		now := s.now()
		if expectedControlID != state.controlID || !now.Before(binding.ExpiresAt) {
			return ErrLease
		}
		if returning && (!state.returnTo.SameInvocation(binding) || !now.Before(state.returnTo.ExpiresAt)) {
			return ErrLease
		}
		if state.claim == nil {
			if humanLease != "" || returning {
				return ErrLease
			}
		} else {
			if !state.claim.matches(humanLease) || !now.Before(state.claim.expires) {
				return ErrLease
			}
		}
		if err := state.confirmAgentOrigin(ctx, binding); err != nil {
			return err
		}
		if state.claim != nil {
			if err := state.release(ctx); err != nil {
				return err
			}
		}
		now = s.now()
		if err := ctx.Err(); err != nil {
			return err
		}
		if !now.Before(binding.ExpiresAt) {
			return ErrLease
		}
		state.controlID = uuid.NewString()
		state.claim = &lease{run: &binding, expires: binding.ExpiresAt, commands: make(chan struct{}, 1)}
		state.lastUse = now
		return nil
	})
}

// TakeControl interrupts exactly the agent turn seen by the human. The old
// claim is fenced before held input is cleared. The new human lease is sent
// only after the provider has confirmed cleanup.
func (s *Service) TakeControl(ctx context.Context, owner string, id uuid.UUID, expectedControlID string) (Target, error) {
	return s.changeControl(ctx, owner, id, true, func(state *runtimeTarget) error {
		if expectedControlID != state.controlID || state.claim == nil || state.claim.run == nil {
			return ErrLease
		}
		previous := state.claim.run
		if err := state.release(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		state.assignHuman(s.now(), previous)
		return nil
	})
}

// RevokeAgent releases the exact agent turn or removes the corresponding
// suspended grant from a human turn. The trusted caller can revoke an expired
// grant. A delayed revocation for an earlier turn cannot interrupt a new one.
func (s *Service) RevokeAgent(ctx context.Context, binding RunBinding, expectedControlID string) error {
	if !binding.valid() {
		return ErrInvalid
	}
	return s.withReady(ctx, binding.Owner, binding.TargetID, func(state *runtimeTarget) error {
		if expectedControlID != state.controlID || state.claim == nil {
			return ErrLease
		}
		if state.claim.run.SameInvocation(binding) {
			return state.release(ctx)
		}
		if !state.returnTo.SameInvocation(binding) {
			return ErrLease
		}
		state.returnTo = nil
		return nil
	})
}

// withAgentControl validates one side of a provider call under the owner lock. The
// binding must be revalidated by the trusted agent adapter for each operation,
// including action authorization before it is allowed to touch the browser.
func (s *Service) withAgentControl(ctx context.Context, binding RunBinding, expectedControlID string, operation func(*runtimeTarget) error) error {
	if !binding.valid() {
		return ErrInvalid
	}
	return s.withReady(ctx, binding.Owner, binding.TargetID, func(state *runtimeTarget) error {
		now := s.now()
		if !state.matchesAgent(now, binding, expectedControlID) {
			return ErrLease
		}
		state.lastUse = now
		return operation(state)
	})
}

func (t *runtimeTarget) matchesAgent(now time.Time, binding RunBinding, expectedControlID string) bool {
	return binding.valid() && expectedControlID == t.controlID && t.claim.active(now) &&
		t.claim.run.SameInvocation(binding) && now.Before(binding.ExpiresAt)
}

func (s *Service) changeControl(ctx context.Context, owner string, id uuid.UUID, revealHumanLease bool, operation func(*runtimeTarget) error) (Target, error) {
	profile, err := s.repository(owner).Get(profiles.ProfileID(id.String()))
	if err != nil {
		return Target{}, err
	}
	if profile == nil {
		return Target{}, ErrNotFound
	}
	var result Target
	err = s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		if err := operation(state); err != nil {
			return err
		}
		result = state.describe(profileTarget(owner, id, profile), s.now())
		if revealHumanLease {
			result.LeaseID = state.claim.token
			expires := state.claim.expires.UTC()
			result.LeaseExpires = &expires
		}
		return nil
	})
	return result, err
}

func (t *runtimeTarget) assignHuman(now time.Time, previous *RunBinding) {
	t.controlID = uuid.NewString()
	t.claim = &lease{token: uuid.NewString(), expires: now.Add(claimTTL)}
	t.returnTo = previous
	t.lastUse = now
}

// ResumeNative rechecks the suspended grant with Agent Manager. No client
// receipt or browser-origin override can replace the original invocation.
func (s *Service) ResumeNative(ctx context.Context, owner string, id uuid.UUID, token, epoch, runID string) (Target, error) {
	var prior RunBinding
	err := s.withControl(ctx, owner, id, token, func(t *runtimeTarget) error {
		if t.controlID != epoch || t.returnTo == nil || t.returnTo.NativeOrigin == "" || t.returnTo.RunID.String() != runID || !s.now().Before(t.returnTo.ExpiresAt) {
			return ErrLease
		}
		prior = *t.returnTo
		return nil
	})
	if err != nil {
		return Target{}, err
	}
	s.mu.Lock()
	check := s.nativeAssignmentActive
	s.mu.Unlock()
	if check == nil {
		return Target{}, ErrUnavailable
	}
	verify, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	active, err := check(verify, prior)
	if err != nil {
		return Target{}, ErrUnavailable
	}
	if !active {
		return Target{}, ErrLease
	}
	return s.ReturnToAgent(ctx, prior, token, epoch)
}
