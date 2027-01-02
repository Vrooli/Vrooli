package control

import (
	"context"
	"regexp"
	"strings"

	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// SubscribeDeviceTargetActivity binds a spectator to one verified agent turn.
// The stream owns neither an input lease nor a frame reader. The active viewer
// already handles display state and the device's lock screen.
func (s *Service) SubscribeDeviceTargetActivity(ctx context.Context, id, owner string, check func(context.Context, DeviceTargetRunBinding) (bool, error)) (*surfaceactivity.Subscription, error) {
	binding, session, err := s.DeviceTargetAgentSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if owner == "" || binding.Owner != owner || check == nil {
		return nil, ErrDeviceTargetLease
	}
	record, err := s.workspaceTarget(id)
	if err != nil {
		return nil, err
	}
	view := s.workspaceTargetView(ctx, record, owner)
	if !view.CanObserve || !view.CanControl || view.ControlID != session.ID {
		return nil, ErrDeviceTargetUnavailable
	}
	// Verify the run outside the turn lock. Recheck the exact assignment
	// under the lock before subscribing, even if the same run was returned.
	active, err := check(ctx, binding)
	if err != nil {
		return nil, ErrDeviceTargetUnavailable
	}
	if !active {
		s.setActivityDisplay(id, session.ID, false)
		return nil, ErrDeviceTargetLease
	}
	if err := s.checkAttachment(ctx, id, session.Bridge); err != nil {
		if ctx.Err() == nil {
			s.setActivityDisplay(id, session.ID, false)
		}
		return nil, ErrDeviceTargetUnavailable
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	current, err := s.deviceTargetAgentLeaseLocked(ctx, binding, session.ID)
	if err != nil || ctx.Err() != nil || current.Bridge != s.attachmentFor(id) || current.Bridge != session.Bridge {
		return nil, ErrDeviceTargetLease
	}
	turn := s.deviceTargetTurns[id]
	if turn.displayBlocked || turn.transferring {
		return nil, ErrDeviceTargetUnavailable
	}
	if !turn.activity.Watching() {
		turn.typing = false
	}
	sub := turn.activity.Subscribe()
	if sub == nil {
		return nil, ErrDeviceTargetBusy
	}
	watch, cancel := context.WithDeadline(ctx, current.ExpiresAt)
	go func() {
		defer cancel()
		select {
		case <-watch.Done():
			sub.Close()
		case <-sub.Done():
		}
	}()
	return sub, nil
}

// Reuse the live viewer's screen checks. A delayed probe from an old
// controller must never change the replacement turn's display state.
func (s *Service) setActivityDisplay(id, sessionID string, ready bool) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.sessionID != sessionID || turn.agent == nil {
		return
	}
	turn.displayBlocked = !ready
	if !ready {
		turn.typing = false
		turn.activity.Reset()
	}
}

// Recheck the turn after confirmed delivery. A late completion cannot
// publish into a replacement agent or human turn.
func (s *Service) presentDeviceActivity(ctx context.Context, session Session, event surfaceactivity.Event) {
	if event.Kind == "" {
		return
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[session.DeviceID]
	if turn == nil || turn.agent == nil || turn.sessionID != session.ID || turn.displayBlocked || !turn.activity.Watching() {
		return
	}
	current, err := s.deviceTargetAgentLeaseLocked(ctx, *turn.agent, session.ID)
	if err != nil || ctx.Err() != nil || current.Bridge != s.attachmentFor(session.DeviceID) || current.Bridge != session.Bridge {
		return
	}
	// Consecutive printable key actions present a single typing cue. Never
	// project keystroke values or a per-character trace to spectators.
	if turn.typing && event.Kind == surfaceactivity.Typing {
		return
	}
	turn.typing = event.Kind == surfaceactivity.Typing
	turn.activity.Emit(event)
}

// The workspace accepts only validated contacts and a bounded key vocabulary.
func (action DeviceTargetInput) activity() surfaceactivity.Event {
	if action.keyCode() != "" {
		return surfaceactivity.Event{Kind: surfaceactivity.Key}
	}
	if action.Kind == "text" {
		return surfaceactivity.Event{Kind: surfaceactivity.Typing}
	}
	// Volume can use a screenless receiver without a display check.
	if action.Kind != "tap" && action.Kind != "swipe" {
		return surfaceactivity.Event{}
	}
	event := surfaceactivity.Event{
		Kind: surfaceactivity.Tap,
		At:   &surfaceactivity.Point{X: *action.X, Y: *action.Y},
		Size: &surfaceactivity.Size{Width: action.Width, Height: action.Height},
	}
	if action.Kind == "swipe" {
		event.Kind = surfaceactivity.Swipe
		event.To = &surfaceactivity.Point{X: *action.EndX, Y: *action.EndY}
	}
	return event
}

// Some Android controls expose only a resource ID, even on a credential
// screen. Keep the extra presentation exclusions independent of permissions.
var privateActivityControl = regexp.MustCompile(`(?i)(^|[^a-z0-9])(pin|otp|passcode|password|secret|unlock|login|sign[ _-]?in|oauth|biometric|verification|security[ _-]?code|pay|payment|credit[ _-]?card)([^a-z0-9]|$)`)

// A reviewed semantic target may have multiple labels. A harmless resource
// ID must not disguise an account or permission prompt, even when approved.
func safeActivityTarget(snapshot *strategy.SemanticSnapshot, target string) bool {
	if snapshot == nil || snapshot.Truncated || (target != "" && validateAgentSemanticTarget(snapshot, target) != nil) {
		return false
	}
	for _, item := range snapshot.Elements {
		if !item.Focused && (target == "" || (item.Text != target && item.Description != target && item.ResourceID != target)) {
			continue
		}
		if item.Editable || item.TextRedacted {
			return false
		}
		for _, label := range []string{item.Text, item.Description, item.ResourceID} {
			if privateActivityControl.MatchString(label) || flows.AgentStepRisk("semantic-target", label) != "" ||
				!directAgentSemanticGoalSafe(normalizeAgentMatchText(label)) {
				return false
			}
		}
	}
	return true
}

func (t *agentIteration) presentInput(ctx context.Context, lease Session) {
	if !strings.HasPrefix(lease.Actor, deviceTargetAgentActorPrefix) || (t.plan.StepKind != "scroll-to" && t.plan.StepKind != "key") {
		return
	}
	snapshot := t.worldModel.Semantics
	if snapshot != nil && !safeActivityTarget(snapshot, "") {
		return
	}
	var kind surfaceactivity.Kind
	switch t.plan.StepKind {
	case "scroll-to":
		kind = surfaceactivity.Scroll
	case "key":
		value, _ := t.plan.Value.(string)
		key := strings.TrimPrefix(strings.ToUpper(value), "KEYCODE_")
		switch key {
		case "HOME", "BACK", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER", "TAB", "ENTER", "ESCAPE", "MENU", "APP_SWITCH":
			kind = surfaceactivity.Key
		default:
			// A plain numeric ADB key code can identify any key. Require an
			// explicit printable key and complete, non-private semantics.
			if snapshot == nil || len(snapshot.Elements) == 0 || len(key) != 1 || key[0] < 'A' || key[0] > 'Z' {
				return
			}
			kind = surfaceactivity.Typing
		}
	}
	t.service.presentDeviceActivity(ctx, lease, surfaceactivity.Event{Kind: kind})
}
