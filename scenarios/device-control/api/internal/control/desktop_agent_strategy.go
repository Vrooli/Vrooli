package control

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const desktopAgentStrategyID = "desktop-agent"

// SetDesktopAgentAuthorizer installs the Agent Manager grant verifier used
// before a live session may drive an approved host-desktop turn. The verifier
// receives the request context (with verified run provenance) and the active
// desktop binding; a nil verifier fails closed.
func (s *Service) SetDesktopAgentAuthorizer(authorizer func(context.Context, DeviceTargetRunBinding) error) {
	s.mu.Lock()
	s.desktopAgentAuthorizer = authorizer
	s.mu.Unlock()
}

// desktopAgentStrategy exposes one approved DesktopAgentTurn as a live Device
// Control strategy. The signed helper still owns every capture and effect:
// each observation requests one fresh frame revision from the turn, and each
// actuation consumes that exact revision. No authority is cached here.
type desktopAgentStrategy struct {
	turn *DesktopAgentTurn

	mu            sync.Mutex
	revision      string
	width, height int
}

func newDesktopAgentStrategy(turn *DesktopAgentTurn) *desktopAgentStrategy {
	return &desktopAgentStrategy{turn: turn}
}

func (a *desktopAgentStrategy) ID() string { return desktopAgentStrategyID }

func (a *desktopAgentStrategy) Describe(context.Context) (strategy.Declaration, error) {
	if a == nil || a.turn == nil || a.turn.ctx.Err() != nil {
		return strategy.Declaration{
			StrategyID: desktopAgentStrategyID, Description: "Approved local desktop turn",
			Status: strategy.StatusUnavailable, Reason: "no approved local desktop turn is active",
			NextActions: []string{"Start an eligible Web Console run, request host-desktop access, and approve the desktop share on this computer."},
		}, nil
	}
	d := strategy.Declaration{
		StrategyID:       desktopAgentStrategyID,
		Description:      "Approved local desktop turn through the signed desktop helper",
		Status:           strategy.StatusAvailable,
		Promotable:       false,
		EvidenceClass:    "signed-desktop-helper",
		MinimumUsefulFPS: 5,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot: {
				Name: strategy.CapScreenshot, Status: strategy.StatusAvailable,
				StateClass: strategy.StateBearing, ProbeEvidence: "approved desktop helper frame",
			},
			strategy.CapInput: {
				Name: strategy.CapInput, Status: strategy.StatusAvailable,
				StateClass:    strategy.EventBearing,
				InputSteps:    []string{"tap", "key"},
				KeySupport:    &strategy.KeySupport{Mode: "exact", Keys: []string{"ARROWUP", "ARROWDOWN", "ARROWLEFT", "ARROWRIGHT", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "ENTER", "RETURN", "SELECT", "DPAD_CENTER", "ESCAPE", "BACK"}},
				ProbeEvidence: "approved desktop turn single-use frame revision",
			},
		},
	}
	d.Tiers = strategy.Tiers(d)
	return d, nil
}

func (a *desktopAgentStrategy) Observe(ctx context.Context) (strategy.Frame, error) {
	if a == nil || a.turn == nil {
		return strategy.Frame{}, fmt.Errorf("approved desktop turn is unavailable")
	}
	revision := uuid.NewString()
	frame, err := a.turn.Observe(ctx, revision)
	if err != nil {
		return strategy.Frame{}, fmt.Errorf("observe approved desktop turn: %w", err)
	}
	a.mu.Lock()
	a.revision, a.width, a.height = revision, frame.Width, frame.Height
	a.mu.Unlock()
	return frame, nil
}

func (a *desktopAgentStrategy) ReadState(context.Context) (strategy.DeviceState, error) {
	a.mu.Lock()
	width, height := a.width, a.height
	a.mu.Unlock()
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", DisplayWidth: width, DisplayHeight: height}, nil
}

func (a *desktopAgentStrategy) Actuate(ctx context.Context, action strategy.Actuation) error {
	if a == nil || a.turn == nil {
		return fmt.Errorf("approved desktop turn is unavailable")
	}
	a.mu.Lock()
	revision, width, height := a.revision, a.width, a.height
	a.mu.Unlock()
	if revision == "" || width <= 0 || height <= 0 {
		return fmt.Errorf("desktop action requires a fresh observed frame")
	}
	var input DeviceTargetInput
	switch {
	case action.Pointer != nil:
		if strings.ToLower(strings.TrimSpace(action.Pointer.Kind)) != "tap" {
			return fmt.Errorf("approved desktop turn supports tap only, not %q", action.Pointer.Kind)
		}
		x, y := action.Pointer.X, action.Pointer.Y
		if action.Pointer.Normalized {
			x *= float64(width)
			y *= float64(height)
		}
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) || x < 0 || y < 0 || x >= float64(width) || y >= float64(height) {
			return fmt.Errorf("desktop tap coordinates are outside the observed %dx%d frame", width, height)
		}
		xi, yi := int(x), int(y)
		input = DeviceTargetInput{Kind: "tap", X: &xi, Y: &yi, Width: width, Height: height}
	case action.Key != nil:
		kind, ok := desktopAgentKeyKind(action.Key.Key)
		if !ok {
			return fmt.Errorf("approved desktop turn does not support key %q", action.Key.Key)
		}
		input = DeviceTargetInput{Kind: kind}
	default:
		return fmt.Errorf("approved desktop turn supports tap and navigation keys only")
	}
	if err := a.turn.Input(ctx, revision, input); err != nil {
		return fmt.Errorf("actuate approved desktop turn: %w", err)
	}
	a.mu.Lock()
	a.revision = ""
	a.mu.Unlock()
	return nil
}

func desktopAgentKeyKind(key string) (string, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(key))
	normalized = strings.TrimPrefix(normalized, "KEYCODE_")
	switch normalized {
	case "ARROWUP", "DPAD_UP", "UP":
		return "up", true
	case "ARROWDOWN", "DPAD_DOWN", "DOWN":
		return "down", true
	case "ARROWLEFT", "DPAD_LEFT", "LEFT":
		return "left", true
	case "ARROWRIGHT", "DPAD_RIGHT", "RIGHT":
		return "right", true
	case "ENTER", "RETURN", "SELECT", "DPAD_CENTER":
		return "select", true
	case "ESCAPE", "BACK":
		return "back", true
	}
	return "", false
}
