package control

import (
	"context"
	"fmt"

	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

const desktopLocalStrategyID = "desktop-local"

// desktopLocalStrategy exposes the local machine's signed desktop helper as a
// live Device Control strategy. The helper still owns the OS session and
// admission; a local operator is already authorized to use the desktop they
// are logged into, so no Agent Manager run or interactive share prompt is
// required. Structural checks (OS peer identity, verified login, signed helper
// grant, exclusive device lease, fresh frame revision) remain in force.
type desktopLocalStrategy struct {
	viewer *DesktopViewer

	mu     sync.Mutex
	token  string
	width  int
	height int
}

func newDesktopLocalStrategy(viewer *DesktopViewer) *desktopLocalStrategy {
	return &desktopLocalStrategy{viewer: viewer}
}

func (a *desktopLocalStrategy) ID() string { return desktopLocalStrategyID }

func (a *desktopLocalStrategy) Describe(context.Context) (strategy.Declaration, error) {
	if a == nil || a.viewer == nil || a.viewer.rpc == nil {
		return strategy.Declaration{
			StrategyID: desktopLocalStrategyID, Description: "Local signed desktop helper",
			Status: strategy.StatusUnavailable, Reason: "local signed desktop helper is unavailable",
			NextActions: []string{"Enable the local desktop helper from Device Control on this computer."},
		}, nil
	}
	d := strategy.Declaration{
		StrategyID:       desktopLocalStrategyID,
		Description:      "Local desktop through the signed desktop helper",
		Status:           strategy.StatusAvailable,
		Promotable:       false,
		EvidenceClass:    "signed-desktop-helper",
		MinimumUsefulFPS: 5,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot: {
				Name: strategy.CapScreenshot, Status: strategy.StatusAvailable,
				StateClass: strategy.StateBearing, ProbeEvidence: "signed local desktop helper frame",
			},
			strategy.CapInput: {
				Name: strategy.CapInput, Status: strategy.StatusAvailable,
				StateClass:    strategy.EventBearing,
				InputSteps:    []string{"tap", "key"},
				KeySupport:    &strategy.KeySupport{Mode: "exact", Keys: []string{"ARROWUP", "ARROWDOWN", "ARROWLEFT", "ARROWRIGHT", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "ENTER", "RETURN", "SELECT", "DPAD_CENTER", "ESCAPE", "BACK"}},
				ProbeEvidence: "signed local desktop helper control lease + fresh frame revision",
			},
		},
	}
	d.Tiers = strategy.Tiers(d)
	return d, nil
}

func (a *desktopLocalStrategy) ensureClaim(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" {
		return a.token, nil
	}
	claim, err := a.viewer.Claim(ctx, "")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(claim.LeaseToken) == "" {
		return "", ErrDeviceTargetLease
	}
	a.token = claim.LeaseToken
	return a.token, nil
}

func (a *desktopLocalStrategy) releaseClaim(ctx context.Context) {
	a.mu.Lock()
	token := a.token
	a.token = ""
	a.mu.Unlock()
	if token != "" {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = a.viewer.Release(cleanup, token)
	}
}

func (a *desktopLocalStrategy) Observe(ctx context.Context) (strategy.Frame, error) {
	if a == nil || a.viewer == nil {
		return strategy.Frame{}, fmt.Errorf("local signed desktop helper is unavailable")
	}
	if _, err := a.ensureClaim(ctx); err != nil {
		return strategy.Frame{}, fmt.Errorf("claim local desktop for observation: %w", err)
	}
	frame, err := a.viewer.Frame(ctx)
	if err != nil {
		if err == ErrDeviceTargetLease {
			a.releaseClaim(ctx)
		}
		return strategy.Frame{}, fmt.Errorf("observe local desktop: %w", err)
	}
	a.mu.Lock()
	a.width, a.height = frame.Width, frame.Height
	a.mu.Unlock()
	return frame, nil
}

func (a *desktopLocalStrategy) ReadState(context.Context) (strategy.DeviceState, error) {
	a.mu.Lock()
	width, height := a.width, a.height
	a.mu.Unlock()
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", DisplayWidth: width, DisplayHeight: height}, nil
}

func (a *desktopLocalStrategy) Actuate(ctx context.Context, action strategy.Actuation) error {
	if a == nil || a.viewer == nil {
		return fmt.Errorf("local signed desktop helper is unavailable")
	}
	token, err := a.ensureClaim(ctx)
	if err != nil {
		return fmt.Errorf("claim local desktop for input: %w", err)
	}
	frame, err := a.viewer.Frame(ctx)
	if err != nil {
		if err == ErrDeviceTargetLease {
			a.releaseClaim(ctx)
		}
		return fmt.Errorf("capture fresh local desktop frame: %w", err)
	}
	var input DesktopInput
	switch {
	case action.Pointer != nil:
		input, err = desktopTapInput(*action.Pointer, frame.Width, frame.Height)
		if err != nil {
			return err
		}
	case action.Key != nil:
		key, ok := desktopLocalKeyName(action.Key.Key)
		if !ok {
			return fmt.Errorf("local desktop does not support key %q", action.Key.Key)
		}
		input = DesktopInput{Key: key}
	default:
		return fmt.Errorf("local desktop supports tap and navigation keys only")
	}
	if err := a.viewer.Event(ctx, token, frame.Revision, input); err != nil {
		return fmt.Errorf("actuate local desktop: %w", err)
	}
	return nil
}

func desktopLocalKeyName(key string) (string, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(key))
	normalized = strings.TrimPrefix(normalized, "KEYCODE_")
	switch normalized {
	case "ARROWUP", "DPAD_UP", "UP":
		return "ArrowUp", true
	case "ARROWDOWN", "DPAD_DOWN", "DOWN":
		return "ArrowDown", true
	case "ARROWLEFT", "DPAD_LEFT", "LEFT":
		return "ArrowLeft", true
	case "ARROWRIGHT", "DPAD_RIGHT", "RIGHT":
		return "ArrowRight", true
	case "ENTER", "RETURN", "SELECT", "DPAD_CENTER":
		return "Enter", true
	case "ESCAPE", "BACK":
		return "Escape", true
	}
	return "", false
}

// AgentLease returns the exact service lease created by the helper claim so
// the flow owner and agent loop share one exclusive device lease.
func (a *desktopLocalStrategy) AgentLease(ctx context.Context) (Session, error) {
	if _, err := a.ensureClaim(ctx); err != nil {
		return Session{}, fmt.Errorf("%w: claim local desktop: %v", ErrDeviceTargetLease, err)
	}
	actor := desktopOwnerActorPrefix + a.viewer.owner.principal.String()
	now := time.Now()
	s := a.viewer.owner.service
	s.sessionMu.Lock()
	var match Session
	for _, session := range s.sessions {
		if session.DeviceID != a.viewer.ID() || session.State != "held" || !now.Before(session.ExpiresAt) ||
			session.ObservationOnly || session.Actor != actor {
			continue
		}
		if match.ID == "" || session.ExpiresAt.After(match.ExpiresAt) {
			match = session
		}
	}
	s.sessionMu.Unlock()
	if match.ID == "" {
		return Session{}, fmt.Errorf("%w: local desktop helper has no held control lease", ErrDeviceTargetLease)
	}
	token, err := a.viewer.owner.HeldLeaseToken(ctx, match.ID)
	if err != nil {
		return Session{}, fmt.Errorf("%w: local desktop helper claim token is unavailable", ErrDeviceTargetLease)
	}
	// Stored sessions strip bearer material. Restore the exact owner-issued
	// token for this held lease so the flow reuses the helper's claim instead of
	// minting a competing lease or invalidating the signed grant.
	match.LeaseToken = token
	return match, nil
}

func (s *Service) releaseDesktopLocalClaim(ctx context.Context, deviceID string) {
	if strings.TrimSpace(deviceID) != hostdesktop.ID {
		return
	}
	if raw, ok := s.deviceStrategy(deviceID); ok {
		if adapter, ok := raw.(*desktopLocalStrategy); ok {
			adapter.releaseClaim(ctx)
		}
	}
}

func (s *Service) localDesktopStrategy(deviceID string) (*desktopLocalStrategy, bool) {
	raw, ok := s.deviceStrategy(deviceID)
	if !ok {
		return nil, false
	}
	adapter, ok := raw.(*desktopLocalStrategy)
	return adapter, ok
}

// A semantic target arrives with its bounds already resolved by the flow.
// Preserve that provenance upstream and translate to a physical tap here.
func desktopTapInput(p strategy.PointerEvent, width, height int) (DesktopInput, error) {
	switch strings.ToLower(strings.TrimSpace(p.Kind)) {
	case "tap", "semantic-target":
	default:
		return DesktopInput{}, fmt.Errorf("local desktop supports tap only, not %q", p.Kind)
	}
	x, y := p.X, p.Y
	if p.Normalized {
		x *= float64(width)
		y *= float64(height)
	}
	if !(x >= 0 && y >= 0 && x < float64(width) && y < float64(height)) {
		return DesktopInput{}, fmt.Errorf("desktop tap coordinates are outside the observed %dx%d frame", width, height)
	}
	xi, yi := int(x), int(y)
	return DesktopInput{Kind: "tap", X: &xi, Y: &yi, Width: width, Height: height}, nil
}
