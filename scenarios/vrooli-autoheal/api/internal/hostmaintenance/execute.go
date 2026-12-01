package hostmaintenance

import (
	"context"
	"fmt"
	"time"
)

// Rebooter performs the authorised host reboot. It is a narrow seam so this
// package never imports the privilege broker: production supplies a closure that
// calls privilegebroker.ActionSystemReboot, and tests supply a recorder. The
// delay is the maintenance-window offset in minutes. The grant ID identifies
// the scheduling operation, and its expiry bounds eventual dispatch.
type Rebooter func(ctx context.Context, delayMinutes int, grantID string, expiresAt time.Time) error

// Execution states reported beside a verdict. They exist so an operator can tell
// "authorised but waiting for the window" from "nothing happened".
const (
	ExecutionNeedsLifecycle = "needs_lifecycle_coordinator"
	ExecutionDisabled       = "disabled"
	ExecutionNeedsSetup     = "needs_setup"
	ExecutionUnsupported    = "unsupported"
	ExecutionNoGrant        = "no_grant"
	ExecutionNotAuthorised  = "not_authorised_for_level"
	ExecutionGrantNotUsable = "grant_not_usable"
	ExecutionScheduled      = "scheduled"
	ExecutionFailed         = "failed"
)

// ExecutionPolicy reports whether an approved grant may be executed on this
// build and host. It is the one place the platform, the installed privilege
// broker and the operator's settings meet: state names the gate that refused,
// in the same vocabulary as autoheal's elevation seam, and reason is shown to
// the operator beside the reading.
type ExecutionPolicy func(context.Context) (allowed bool, state, reason string)

// DefaultRebootWindow returns the time until the next 03:00 local, which is the
// maintenance window a "schedule a reboot" answer implies. A reboot at 03:00
// interrupts the fewest sessions; the operator approved a window, not "now".
func DefaultRebootWindow(now time.Time) time.Duration {
	return rebootWindowIn(now.Local())
}

func rebootWindowIn(local time.Time) time.Duration {
	next := time.Date(local.Year(), local.Month(), local.Day(), 3, 0, 0, 0, local.Location())
	if next.Before(local.Add(RebootLead)) {
		next = time.Date(local.Year(), local.Month(), local.Day()+1, 3, 0, 0, 0, local.Location())
	}
	return next.Sub(local)
}

// ExecutionOutcome is what one attempt did. It is always returned, including for
// the no-op cases, so the caller can report a reason instead of silence.
type ExecutionOutcome struct {
	State        string
	GrantID      string
	DelayMinutes int
	Reason       string
}

// SetRebooter installs the privileged action seam. Without it the service can
// observe and ask but never executes, which is the safe default.
func (s *Service) SetRebooter(rebooter Rebooter) {
	if s == nil {
		return
	}
	s.rebooter = rebooter
}

// SetExecutionPolicy installs the gate that decides whether this host may act
// on an approval. A nil policy leaves execution off, which is the safe default
// for a build that has not wired settings.
func (s *Service) SetExecutionPolicy(policy ExecutionPolicy) {
	if s == nil {
		return
	}
	s.executionPolicy = policy
}

// SetRebootWindow replaces the maintenance-window policy. Tests pin it; the
// default is the next 03:00 local.
func (s *Service) SetRebootWindow(window func(time.Time) time.Duration) {
	if s == nil {
		return
	}
	if window == nil {
		window = DefaultRebootWindow
	}
	s.rebootWindow = window
}

// ExecuteAuthorised performs the reboot a live grant authorises, if one exists
// and the world still matches it. It runs on the observation tick rather than in
// the resolution webhook: the documented model is retry-based resume, and a
// reboot must not fire inside an HTTP response before the Hub records the ack.
//
// Every precondition is re-checked here. A grant is authority to schedule, not
// authority to skip the check that the host has not already rebooted, that the
// episode is the one the operator answered, or that the window has arrived.
func (s *Service) ExecuteAuthorised(ctx context.Context, verdict Verdict) (ExecutionOutcome, error) {
	if s == nil || s.store == nil {
		return ExecutionOutcome{State: ExecutionDisabled, Reason: "host maintenance service is unavailable"}, nil
	}
	if s.executionPolicy == nil {
		return ExecutionOutcome{
			State: ExecutionDisabled, GrantID: verdict.GrantID,
			Reason: "host reboot execution is not configured on this build",
		}, nil
	}
	if allowed, state, reason := s.executionPolicy(ctx); !allowed {
		if state == "" {
			state = ExecutionDisabled
		}
		// A grant exists and the operator approved it: name the gate that
		// refused rather than pretending nothing was authorised.
		return ExecutionOutcome{State: state, GrantID: verdict.GrantID, Reason: reason}, nil
	}
	if s.rebooter == nil {
		return ExecutionOutcome{
			State: ExecutionDisabled, GrantID: verdict.GrantID,
			Reason: "no privileged reboot action is wired on this build",
		}, nil
	}
	if !breachLevel(verdict.Level) {
		// The condition no longer warrants a reboot. Leave the grant alone; the
		// observation path revokes it when the episode clears.
		return ExecutionOutcome{
			State: ExecutionNotAuthorised, GrantID: verdict.GrantID,
			Reason: "the condition is " + string(verdict.Level) + ", so a reboot is not warranted",
		}, nil
	}

	now := s.now()
	grant, err := s.store.ActiveMaintenanceGrant(ctx, verdict.Fingerprint, verdict.BootID, verdict.Generation, now)
	if err != nil {
		return ExecutionOutcome{State: ExecutionFailed}, fmt.Errorf("read host maintenance grant: %w", err)
	}
	if grant == nil {
		return ExecutionOutcome{State: ExecutionNoGrant}, nil
	}
	if err := grant.Validate(verdict.BootID, verdict.Fingerprint, verdict.Generation, now); err != nil {
		return ExecutionOutcome{State: ExecutionGrantNotUsable, GrantID: grant.GrantID, Reason: err.Error()}, nil
	}

	delay := int(s.rebootWindow(now).Round(time.Minute).Minutes())
	if delay < int(RebootLead.Minutes()) {
		delay = int(RebootLead.Minutes())
	}
	if deadline := now.Add(time.Duration(delay) * time.Minute); !deadline.Before(grant.ExpiresAt) {
		return ExecutionOutcome{
			State: ExecutionGrantNotUsable, GrantID: grant.GrantID, DelayMinutes: delay,
			Reason: "the scheduled window falls outside the grant lifetime",
		}, nil
	}
	if err := s.rebooter(ctx, delay, grant.GrantID, grant.ExpiresAt); err != nil {
		// The grant survives a transient failure so the next tick retries; the
		// error is surfaced because a broker that cannot schedule is actionable.
		return ExecutionOutcome{State: ExecutionFailed, GrantID: grant.GrantID, Reason: err.Error()}, err
	}
	if err := s.store.ConsumeMaintenanceGrant(ctx, grant.GrantID, now); err != nil {
		return ExecutionOutcome{
			State: ExecutionFailed, GrantID: grant.GrantID, DelayMinutes: delay,
			Reason: "the reboot was scheduled but the grant was not consumed: " + err.Error(),
		}, err
	}
	// A scheduled reboot is handled: suppress the ask until the machine goes
	// down so the still-present condition does not raise a second decision on the
	// next tick. The suppression is scoped to this boot, so a reboot that never
	// happens re-asks after the horizon.
	if err := s.store.RecordMaintenanceSuppression(ctx, Suppression{
		Fingerprint: verdict.Fingerprint,
		BootID:      verdict.BootID,
		Kind:        SuppressionIgnore,
		Until:       now.Add(GrantLifetime).UTC(),
		Reason:      "reboot scheduled by grant " + grant.GrantID,
		DecisionID:  grant.GrantID,
		CreatedAt:   now.UTC(),
	}); err != nil {
		// The reboot is already scheduled; a failed suppression only risks a
		// duplicate ask, so it must not turn a successful schedule into an error.
		return ExecutionOutcome{
			State: ExecutionScheduled, GrantID: grant.GrantID, DelayMinutes: delay,
			Reason: fmt.Sprintf("reboot scheduled in %d minutes; suppressing the follow-up ask failed: %v", delay, err),
		}, nil
	}
	return ExecutionOutcome{
		State: ExecutionScheduled, GrantID: grant.GrantID, DelayMinutes: delay,
		Reason: fmt.Sprintf("reboot scheduled in %d minutes", delay),
	}, nil
}
