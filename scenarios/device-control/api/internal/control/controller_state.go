package control

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	maxControllerHold        = 10 * time.Second
	maxControllerDeadline    = 30 * time.Second
	controllerReleaseTimeout = 2 * time.Second
)

// ControllerStateResult describes the bounded hold and whether the full
// neutral state was acknowledged. It never implies target-side verification.
type ControllerStateResult struct {
	State       strategy.ControllerState `json:"-"`
	Termination string                   `json:"termination"`
	StartedAt   time.Time                `json:"started_at"`
	ReleasedAt  time.Time                `json:"released_at"`
	HoldMS      int64                    `json:"hold_ms"`
	ReleaseOK   bool                     `json:"release_ok"`
	AuditID     string                   `json:"audit_id,omitempty"`
}

// ControllerClearResult reports transport acknowledgement separately from
// any target-side proof, which this operation does not produce.
type ControllerClearResult struct {
	ReleaseAcknowledged bool   `json:"release_acknowledged"`
	Verified            bool   `json:"verified"`
	AuditID             string `json:"audit_id,omitempty"`
}

// HoldControllerState applies a complete simultaneous button/axis state and
// guarantees a best-effort neutral-state write on every exit after actuation
// begins. The operation is fenced by the caller's exclusive lease.
func (s *Service) HoldControllerState(ctx context.Context, deviceID, actor, leaseToken, transport string, state strategy.ControllerState, hold, deadline time.Duration) (ControllerStateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lease, err := s.sessionToken(ctx, deviceID, leaseToken, false)
	if err != nil {
		return ControllerStateResult{}, err
	}
	if lease.Actor != actor {
		return ControllerStateResult{}, fmt.Errorf("lease is owned by another actor")
	}
	return s.holdControllerState(ctx, lease, transport, state, hold, deadline)
}

func (s *Service) holdControllerState(ctx context.Context, lease Session, transport string, state strategy.ControllerState, hold, deadline time.Duration) (ControllerStateResult, error) {
	deviceID := lease.DeviceID
	if err := validateControllerState(state, false); err != nil {
		return ControllerStateResult{}, err
	}
	if hold <= 0 || hold > maxControllerHold {
		return ControllerStateResult{}, fmt.Errorf("controller hold must be between 1ms and %s", maxControllerHold)
	}
	if deadline <= 0 {
		deadline = hold + 2*time.Second
	}
	if deadline < time.Millisecond || deadline > maxControllerDeadline {
		return ControllerStateResult{}, fmt.Errorf("controller deadline must be between 1ms and %s", maxControllerDeadline)
	}

	opCtx, finish, err := s.registerSessionOperation(ctx, lease, deviceID, deadline)
	if err != nil {
		return ControllerStateResult{}, err
	}
	defer finish()
	return s.applyControllerHold(opCtx, lease, transport, state, hold)
}

// Both a live command and a flow hold a registered operation here. A second
// registration would either deadlock or bypass the original drain fence.
func (s *Service) applyControllerHold(opCtx context.Context, lease Session, transport string, state strategy.ControllerState, hold time.Duration) (ControllerStateResult, error) {
	deviceID := lease.DeviceID
	resolved, err := s.requireCurrentEffectRoute(deviceID, transport)
	if err != nil {
		return ControllerStateResult{}, err
	}
	if !controllerCapabilityAvailable(s, deviceID, resolved) {
		return ControllerStateResult{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "timed controller state"}
	}
	strat, ok, err := s.leasedEffectStrategy(opCtx, lease, deviceID, resolved)
	if err != nil {
		return ControllerStateResult{}, err
	}
	if !ok {
		return ControllerStateResult{}, fmt.Errorf("controller transport %q is unavailable", resolved)
	}
	controller, ok := strat.(strategy.StatefulController)
	if !ok {
		return ControllerStateResult{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "transport has no stateful controller adapter"}
	}
	if profileProvider, ok := strat.(strategy.ControllerProfileProvider); ok {
		normalized, err := normalizeControllerStateForProfile(state, profileProvider.ControllerProfile())
		if err != nil {
			return ControllerStateResult{Termination: "unsupported", HoldMS: hold.Milliseconds()}, err
		}
		state = normalized
	}
	result := ControllerStateResult{State: state, StartedAt: time.Now().UTC(), HoldMS: hold.Milliseconds(), Termination: "completed"}
	actuationErr := controller.SetControllerState(opCtx, cloneControllerState(state))
	if actuationErr != nil {
		result.Termination = "actuation_failed"
	} else {
		result.Termination, err = waitControllerHold(opCtx, hold, strat)
		if err != nil {
			actuationErr = err
		}
	}
	// Detach cleanup from caller/deadline cancellation but bound it independently.
	releaseCtx, cancelRelease := context.WithTimeout(context.WithoutCancel(opCtx), controllerReleaseTimeout)
	releaseErr := controller.SetControllerState(releaseCtx, strategy.ControllerState{})
	cancelRelease()
	result.ReleasedAt = time.Now().UTC()
	result.ReleaseOK = releaseErr == nil
	if releaseErr != nil {
		result.Termination = "release_failed"
	}
	result.AuditID = s.auditControllerState(opCtx, lease, deviceID, resolved, "controller-hold", result.Termination, len(state.Buttons), len(state.Axes), result.HoldMS, result.ReleaseOK)
	if releaseErr != nil {
		return result, fmt.Errorf("controller state release failed (%s): %w", result.Termination, releaseErr)
	}
	if actuationErr != nil {
		return result, fmt.Errorf("controller operation %s: %w", result.Termination, actuationErr)
	}
	return result, nil
}

func normalizeControllerStateForProfile(state strategy.ControllerState, profile strategy.ControllerProfile) (strategy.ControllerState, error) {
	buttons := make(map[string]string, len(profile.Buttons)*2)
	canonicalButtons := make(map[string]struct{}, len(profile.Buttons))
	for _, button := range profile.Buttons {
		canonical := strings.TrimSpace(button.Name)
		key := strings.ToUpper(canonical)
		if key == "" || len(canonical) > 64 {
			return strategy.ControllerState{}, fmt.Errorf("controller profile contains an invalid canonical button")
		}
		if _, exists := buttons[key]; exists {
			return strategy.ControllerState{}, fmt.Errorf("controller profile contains duplicate button mapping %q", canonical)
		}
		buttons[key] = canonical
		canonicalButtons[key] = struct{}{}
		for _, alias := range button.Aliases {
			alias = strings.TrimSpace(alias)
			aliasKey := strings.ToUpper(alias)
			if aliasKey == "" || len(alias) > 64 {
				return strategy.ControllerState{}, fmt.Errorf("controller profile contains an invalid alias for button %q", canonical)
			}
			if _, exists := buttons[aliasKey]; exists {
				return strategy.ControllerState{}, fmt.Errorf("controller profile contains ambiguous button mapping %q", alias)
			}
			buttons[aliasKey] = canonical
		}
	}
	if profile.MaxSimultaneousButtons < 0 || profile.MaxSimultaneousButtons > len(canonicalButtons) {
		return strategy.ControllerState{}, fmt.Errorf("controller profile has an invalid simultaneous-button limit")
	}
	if !profile.SimultaneousButtons && profile.MaxSimultaneousButtons > 1 {
		return strategy.ControllerState{}, fmt.Errorf("controller profile has a simultaneous-button limit but disables simultaneous buttons")
	}
	normalized := strategy.ControllerState{Buttons: make([]string, 0, len(state.Buttons)), Axes: make([]strategy.ControllerAxis, 0, len(state.Axes))}
	selected := make(map[string]struct{}, len(state.Buttons))
	for _, button := range state.Buttons {
		canonical, ok := buttons[strings.ToUpper(strings.TrimSpace(button))]
		if !ok {
			return strategy.ControllerState{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: fmt.Sprintf("controller button %q is unsupported by the selected transport", button)}
		}
		key := strings.ToUpper(canonical)
		if _, duplicate := selected[key]; duplicate {
			return strategy.ControllerState{}, fmt.Errorf("controller buttons contain duplicate transport control %q", canonical)
		}
		selected[key] = struct{}{}
		normalized.Buttons = append(normalized.Buttons, canonical)
	}
	if len(selected) > 1 && !profile.SimultaneousButtons {
		return strategy.ControllerState{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "selected transport does not support simultaneous buttons"}
	}
	if profile.MaxSimultaneousButtons > 0 && len(selected) > profile.MaxSimultaneousButtons {
		return strategy.ControllerState{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "controller button state exceeds selected transport limit"}
	}
	axes := make(map[string]strategy.ControllerAxisProfile, len(profile.Axes))
	for _, axis := range profile.Axes {
		canonical := strings.TrimSpace(axis.Name)
		key := strings.ToLower(canonical)
		if key == "" || len(canonical) > 64 || math.IsNaN(axis.Minimum) || math.IsNaN(axis.Maximum) || math.IsInf(axis.Minimum, 0) || math.IsInf(axis.Maximum, 0) || axis.Minimum < -1 || axis.Maximum > 1 || axis.Minimum > axis.Maximum {
			return strategy.ControllerState{}, fmt.Errorf("controller profile contains an invalid axis range")
		}
		if _, exists := axes[key]; exists {
			return strategy.ControllerState{}, fmt.Errorf("controller profile contains duplicate axis mapping %q", canonical)
		}
		axes[key] = strategy.ControllerAxisProfile{Name: canonical, Minimum: axis.Minimum, Maximum: axis.Maximum}
	}
	seenAxes := make(map[string]struct{}, len(state.Axes))
	for _, axis := range state.Axes {
		name := strings.ToLower(strings.TrimSpace(axis.Name))
		profileAxis, ok := axes[name]
		if !ok {
			return strategy.ControllerState{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: fmt.Sprintf("analog axis %q is unsupported by the selected transport", axis.Name)}
		}
		if _, duplicate := seenAxes[name]; duplicate {
			return strategy.ControllerState{}, fmt.Errorf("controller axes contain duplicate transport control %q", axis.Name)
		}
		seenAxes[name] = struct{}{}
		if axis.Value < profileAxis.Minimum || axis.Value > profileAxis.Maximum {
			return strategy.ControllerState{}, fmt.Errorf("controller axis %q value is outside the selected transport range", axis.Name)
		}
		normalized.Axes = append(normalized.Axes, strategy.ControllerAxis{Name: profileAxis.Name, Value: axis.Value})
	}
	return normalized, nil
}

// ClearControllerState performs an idempotent release under the same exclusive
// lease fencing used for timed holds.
func (s *Service) ClearControllerState(ctx context.Context, deviceID, actor, leaseToken, transport string, deadline time.Duration) (ControllerClearResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lease, err := s.sessionToken(ctx, deviceID, leaseToken, false)
	if err != nil {
		return ControllerClearResult{}, err
	}
	if lease.Actor != actor {
		return ControllerClearResult{}, fmt.Errorf("lease is owned by another actor")
	}
	return s.clearControllerState(ctx, lease, transport, deadline)
}

func (s *Service) clearControllerState(ctx context.Context, lease Session, transport string, deadline time.Duration) (ControllerClearResult, error) {
	deviceID := lease.DeviceID
	if deadline <= 0 {
		deadline = 3 * time.Second
	}
	if deadline > maxControllerDeadline {
		return ControllerClearResult{}, fmt.Errorf("controller deadline exceeds %s", maxControllerDeadline)
	}
	opCtx, finish, err := s.registerSessionOperation(ctx, lease, deviceID, deadline)
	if err != nil {
		return ControllerClearResult{}, err
	}
	defer finish()
	return s.applyControllerClear(opCtx, lease, transport)
}

func (s *Service) applyControllerClear(opCtx context.Context, lease Session, transport string) (ControllerClearResult, error) {
	deviceID := lease.DeviceID
	resolved, err := s.requireCurrentEffectRoute(deviceID, transport)
	if err != nil {
		return ControllerClearResult{}, err
	}
	if !controllerCapabilityAvailable(s, deviceID, resolved) {
		return ControllerClearResult{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "clear controller state"}
	}
	strat, ok, err := s.leasedEffectStrategy(opCtx, lease, deviceID, resolved)
	if err != nil {
		return ControllerClearResult{}, err
	}
	if !ok {
		return ControllerClearResult{}, fmt.Errorf("controller transport %q is unavailable", resolved)
	}
	controller, ok := strat.(strategy.StatefulController)
	if !ok {
		return ControllerClearResult{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "transport has no stateful controller adapter"}
	}
	err = controller.SetControllerState(opCtx, strategy.ControllerState{})
	outcome := "released"
	if err != nil {
		outcome = "release_failed"
	}
	result := ControllerClearResult{ReleaseAcknowledged: err == nil, Verified: false}
	result.AuditID = s.auditControllerState(opCtx, lease, deviceID, resolved, "controller-clear", outcome, 0, 0, 0, err == nil)
	return result, err
}

func (s *Service) auditControllerState(ctx context.Context, lease Session, deviceID, transport, verb, outcome string, buttons, axes int, holdMS int64, releaseOK bool) string {

	audit := Audit{
		ID: uuid.NewString(), Actor: lease.Actor, DeviceID: deviceID, Transport: transport,
		CausationID: uuid.NewString(), LeaseID: lease.ID, Verb: verb, Outcome: outcome,
		CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true, EvidenceBacked: false,
		Details: map[string]string{"button_count": fmt.Sprint(buttons), "axis_count": fmt.Sprint(axes), "hold_ms": fmt.Sprint(holdMS), "release_ok": fmt.Sprint(releaseOK)},
	}
	s.journal.Append(ctx, audit)
	return audit.ID
}

func waitControllerHold(ctx context.Context, hold time.Duration, strat strategy.Strategy) (string, error) {
	timer := time.NewTimer(hold)
	defer timer.Stop()
	disconnected := make(chan error, 1)
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if watcher, ok := strat.(strategy.ControllerDisconnectWatcher); ok {
		go func() { disconnected <- watcher.WaitControllerDisconnect(watchCtx) }()
	}
	select {
	case <-timer.C:
		return "completed", nil
	case <-ctx.Done():
		if errorsIsDeadline(ctx.Err()) {
			return "deadline", ctx.Err()
		}
		return "cancelled", ctx.Err()
	case err := <-disconnected:
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "deadline", ctx.Err()
			}
			return "cancelled", ctx.Err()
		}
		if err == nil {
			err = fmt.Errorf("controller transport disconnected")
		}
		return "disconnected", err
	}
}

func errorsIsDeadline(err error) bool { return errors.Is(err, context.DeadlineExceeded) }

func controllerCapabilityAvailable(s *Service, deviceID, transport string) bool {
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return true
	}
	for _, profile := range record.Transports {
		if strings.EqualFold(profile.Name, transport) || strings.EqualFold(profile.StrategyID, transport) {
			capability, exists := profile.Capabilities[strategy.CapControllerState]
			return exists && capability.Status == strategy.StatusAvailable
		}
	}
	for _, capability := range record.Capabilities {
		if capability.Name == strategy.CapControllerState {
			return capability.Status == strategy.StatusAvailable
		}
	}
	return false
}

func validateControllerState(state strategy.ControllerState, allowEmpty bool) error {
	if !allowEmpty && len(state.Buttons) == 0 && len(state.Axes) == 0 {
		return fmt.Errorf("controller state must include a button or axis")
	}
	if len(state.Buttons) > 16 || len(state.Axes) > 8 {
		return fmt.Errorf("controller state exceeds button/axis limit")
	}
	seen := map[string]bool{}
	for _, button := range state.Buttons {
		button = strings.TrimSpace(button)
		if button == "" || len(button) > 64 {
			return fmt.Errorf("invalid controller button")
		}
		if seen[button] {
			return fmt.Errorf("duplicate controller button %q", button)
		}
		seen[button] = true
	}
	seen = map[string]bool{}
	for _, axis := range state.Axes {
		axis.Name = strings.TrimSpace(axis.Name)
		if axis.Name == "" || len(axis.Name) > 64 || math.IsNaN(axis.Value) || math.IsInf(axis.Value, 0) || axis.Value < -1 || axis.Value > 1 {
			return fmt.Errorf("invalid controller axis")
		}
		if seen[axis.Name] {
			return fmt.Errorf("duplicate controller axis %q", axis.Name)
		}
		seen[axis.Name] = true
	}
	return nil
}

func cloneControllerState(state strategy.ControllerState) strategy.ControllerState {
	return strategy.ControllerState{Buttons: append([]string(nil), state.Buttons...), Axes: append([]strategy.ControllerAxis(nil), state.Axes...)}
}
