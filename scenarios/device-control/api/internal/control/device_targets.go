package control

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
)

const (
	deviceTargetActorPrefix = "web-console:device-target-human:"
	deviceTargetTTL         = 2 * time.Minute
	deviceTargetIOTimeout   = 5 * time.Second
	deviceTargetFrameLimit  = 24 << 20
	deviceTargetPixelLimit  = 24 * 1024 * 1024
)

var (
	ErrDeviceTargetUnknown        = errors.New("device target not found")
	ErrDeviceTargetUnavailable    = errors.New("device screen is unavailable")
	ErrDeviceTargetBusy           = errors.New("device input is already held or draining")
	ErrDeviceTargetLease          = errors.New("device input lease is missing, expired or no longer current")
	ErrDeviceTargetInput          = errors.New("invalid device input")
	ErrDeviceTargetInputUncertain = errors.New("input may have been applied; check the device before repeating it")
	ErrDeviceTargetFrame          = errors.New("the display geometry changed. Refresh the live screen before sending input")
	ErrDeviceTargetHandoff        = errors.New("invalid device target handoff")
)

// DeviceTarget is the workspace projection of a Device Control inventory row.
// Routing details, identity claims and transport diagnostics stay with the owner.
type DeviceTarget struct {
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	Kind          string                  `json:"kind"`
	DeviceClass   string                  `json:"device_class,omitempty"`
	Controller    *DeviceTargetController `json:"controller,omitempty"`
	Availability  string                  `json:"availability"`
	Driver        string                  `json:"driver"`
	ControlID     string                  `json:"control_id,omitempty"`
	AgentRunID    string                  `json:"agent_run_id,omitempty"`
	ReturnToRunID string                  `json:"return_to_run_id,omitempty"`
	LeaseExpires  *time.Time              `json:"lease_expires_at,omitempty"`
	DesktopPortal bool                    `json:"desktop_portal,omitempty"`
	CanObserve    bool                    `json:"can_observe"`
	CanControl    bool                    `json:"can_control"`
	CanPrepare    bool                    `json:"can_prepare,omitempty"`
	// CanLock offers turning the screen off. Relock says the device was found
	// locked, so it is locked again once this workspace stops using it.
	CanLock         bool   `json:"can_lock,omitempty"`
	Relock          bool   `json:"relock,omitempty"`
	ScreenState     string `json:"screen_state,omitempty"`
	LockState       string `json:"lock_state,omitempty"`
	ConnectionIssue string `json:"connection_issue,omitempty"`
}

type DeviceTargetClaim struct {
	DeviceTarget
	LeaseToken string `json:"lease_id"`
}

func isDeviceTargetActor(actor string) bool {
	return strings.HasPrefix(actor, deviceTargetActorPrefix) ||
		strings.HasPrefix(actor, deviceTargetAgentActorPrefix) ||
		strings.HasPrefix(actor, deviceTargetPrepareActorPrefix)
}

func localDeviceRoute(record devicedomain.Record) bool {
	if record.HostNodeID == "" && record.BridgeID == "" {
		return true
	}
	return record.BridgeID != "" && record.HostNodeID != "" && strings.EqualFold(record.BridgeKind, "android") && record.ADBSerialClaim() != "" && len(record.Transports) > 0
}

func localAndroidTarget(record devicedomain.Record) bool {
	// A Bridge descriptor alone never supplies a local route. A matched
	// ADB observation can use the regular workspace under the same trust fence.
	if !localDeviceRoute(record) || strings.HasPrefix(record.ID, "unreachable:") {
		return false
	}
	return recordHasTransportKind(record, strategy.TransportKindADB)
}

func (s *Service) ListDeviceTargets(ctx context.Context, owner string) []DeviceTarget {
	// This is the discovery entry point. Retained Android identities remain
	// selectable when offline, using the same canonical ID as existing flows.
	_, _ = s.DiscoverDevices(ctx, "android", "")
	return s.listDeviceTargets(ctx, owner, false)
}

func (s *Service) listDeviceTargets(ctx context.Context, owner string, physicalOnly bool) []DeviceTarget {
	targets := make([]DeviceTarget, 0)
	for _, record := range s.devices.List() {
		if localAndroidTarget(record) && !retiredObservation(record) && (!physicalOnly || deviceFromRecord(record).Kind == "physical") {
			targets = append(targets, s.deviceTargetView(ctx, record, owner))
		}
	}
	return targets
}

func (s *Service) deviceTarget(id string) (devicedomain.Record, error) {
	record, found := s.devices.Get(id)
	if !found || id != record.ID || !localAndroidTarget(record) {
		return devicedomain.Record{}, ErrDeviceTargetUnknown
	}
	return record, nil
}

// workspaceTarget resolves a local Android target or a remote-only device that
// belongs to this workspace. Local-only operations still use deviceTarget; the
// turn and handoff owner admits remote-only surfaces through this helper.
func (s *Service) workspaceTarget(id string) (devicedomain.Record, error) {
	record, found := s.devices.Get(id)
	if !found || id != record.ID || (!localAndroidTarget(record) && !s.remoteOperationTarget(id)) {
		return devicedomain.Record{}, ErrDeviceTargetUnknown
	}
	return record, nil
}

func (s *Service) workspaceTargetView(ctx context.Context, record devicedomain.Record, owner string) DeviceTarget {
	if s.remoteOperationTarget(record.ID) {
		if remote, ok := s.remoteNativeSurface(ctx, record, owner); ok {
			return remote.DeviceTarget
		}
	}
	return s.deviceTargetView(ctx, record, owner)
}

func (s *Service) deviceTargetView(ctx context.Context, record devicedomain.Record, owner string) DeviceTarget {
	target := DeviceTarget{ID: record.ID, Kind: "device", Availability: "offline", Driver: "idle"}
	fallback := "Android device"
	if deviceFromRecord(record).Kind == "emulator" {
		target.Kind, fallback = "emulator", "Android emulator"
	} else if record.Status == "unauthorized" {
		target.ConnectionIssue = "authorization_required"
	}
	if class := mediaClass(record); class == strategy.ClassTV && (target.Kind != "emulator" || record.DeviceClass == strategy.ClassTV) {
		target.DeviceClass, fallback = "tv", "Android TV"
	}
	target.Name = targetName(record, fallback)
	if target.ConnectionIssue == "" {
		captureAdapter, _ := s.deviceTargetAdapter(record, false)
		if captureAdapter != nil {
			target.CanObserve, target.Availability = true, "ready"
			controlAdapter, _ := s.deviceTargetAdapter(record, true)
			target.CanControl = controlAdapter != nil
		} else if screenAdapter, _ := s.deviceTargetRoute(record, false, false); screenAdapter != nil {
			target.Availability = "ready"
		}
	}
	target.Controller = s.defaultDeviceTargetController(record, target)
	return s.targetDriver(ctx, owner, target)
}

func (s *Service) targetDriver(ctx context.Context, owner string, target DeviceTarget) DeviceTarget {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	now := time.Now()
	turn := s.deviceTargetTurns[target.ID]
	if turn != nil && turn.transferring {
		target.Driver = "releasing"
		return target
	}
	session, found := s.controllingSessionLocked(target.ID, now)
	switch {
	case !found:
		if target.CanControl {
			target.ControlID = s.deviceTargetTurnLocked(target.ID).idleControlID(owner)
		}
	case !s.sessionVisible(ctx, session):
		target.Driver = "busy"
		target.CanControl = false
	case session.State != "held" || !now.Before(session.ExpiresAt) || strings.HasPrefix(session.Actor, deviceTargetPrepareActorPrefix):
		target.Driver = "releasing"
	case turn != nil && turn.sessionID == session.ID && turn.agent != nil:
		target.Driver = "agent"
		if turn.agent.Owner == owner {
			target.ControlID, target.AgentRunID = session.ID, turn.agent.RunID.String()
		}
	default:
		target.Driver = "human"
		if session.Actor == deviceTargetActorPrefix+owner {
			target.ControlID = session.ID
			target.LeaseExpires = &session.ExpiresAt
			if turn != nil && turn.sessionID == session.ID && turn.returnTo != nil && now.Before(turn.returnTo.ExpiresAt) {
				target.ReturnToRunID = turn.returnTo.RunID.String()
			}
		}
	}
	return target
}

func (s *Service) GetDeviceTarget(ctx context.Context, id, owner string) (DeviceTarget, error) {
	if s.remoteOperationTarget(id) {
		return s.remoteWorkspaceTargetState(ctx, id, owner)
	}
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTarget{}, err
	}
	target := s.deviceTargetView(ctx, record, owner)
	if target.Driver == "agent" && target.ControlID != "" {
		defer func() {
			if ctx.Err() == nil {
				s.setActivityDisplay(id, target.ControlID, target.CanObserve && target.CanControl && target.ScreenState == "on" && target.LockState == "unlocked")
			}
		}()
	}
	adapter, route := s.deviceTargetAdapter(record, false)
	if adapter == nil {
		adapter, route = s.deviceTargetRoute(record, false, false)
	}
	if adapter == nil || target.ConnectionIssue != "" {
		return target, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	state, readErr := observeAttached(probeCtx, s, record, func() (strategy.DeviceState, error) {
		return readDeviceTargetScreen(probeCtx, adapter)
	})
	if record.BridgeID != "" && readErr != nil {
		return DeviceTarget{}, ErrDeviceTargetUnavailable
	}
	if readErr != nil || !hasObservedDeviceState(state) {
		target.Availability, target.CanObserve, target.CanControl = "offline", false, false
		if target.Driver == "idle" {
			target.ControlID = ""
		}
		return target, nil
	}
	if state.ScreenState == "on" || state.ScreenState == "off" {
		target.ScreenState = state.ScreenState
	}
	if state.LockState == "locked" || state.LockState == "unlocked" {
		target.LockState = state.LockState
	}
	target.Relock = s.lockOwed(id, state)
	if deviceTargetScreenReady(state) {
		target.CanLock = (target.Driver == "idle" || target.ControlID != "") && s.canPrepareDeviceTarget(probeCtx, record, owner) &&
			s.deviceTargetPrepareRoute(record, route, adapter)
	}
	if !deviceTargetScreenReady(state) {
		target.CanObserve, target.CanControl = false, false
		if target.Driver == "idle" {
			target.ControlID = ""
			target.CanPrepare = knownDeviceTargetScreen(state) && s.canPrepareDeviceTarget(probeCtx, record, owner) &&
				s.deviceTargetPrepareRoute(record, route, adapter)
		}
	}
	return target, nil
}

// remoteWorkspaceTargetState projects a remote-only workspace target and
// refreshes its state from the host node. A screen/lock observation that is
// known to be unready withdraws the same capabilities as a local target; a
// screenless companion keeps its declared control surface.
func (s *Service) remoteWorkspaceTargetState(ctx context.Context, id, owner string) (DeviceTarget, error) {
	record, found := s.devices.Get(id)
	if !found || id != record.ID {
		return DeviceTarget{}, ErrDeviceTargetUnknown
	}
	surface, ok := s.remoteNativeSurface(ctx, record, owner)
	if !ok {
		return DeviceTarget{}, ErrDeviceTargetUnknown
	}
	target := surface.DeviceTarget
	state, readErr := s.ReadDeviceState(ctx, id)
	if readErr != nil || !hasObservedDeviceState(state) {
		target.Availability, target.CanObserve, target.CanControl = "offline", false, false
		if target.Driver == "idle" {
			target.ControlID = ""
		}
		return target, nil
	}
	if state.ScreenState == "on" || state.ScreenState == "off" {
		target.ScreenState = state.ScreenState
	}
	if state.LockState == "locked" || state.LockState == "unlocked" {
		target.LockState = state.LockState
	}
	known := (target.ScreenState != "" && target.ScreenState != "unknown") || (target.LockState != "" && target.LockState != "unknown")
	if known && !deviceTargetScreenReady(state) {
		target.CanObserve, target.CanControl = false, false
		if target.Driver == "idle" {
			target.ControlID = ""
		}
	}
	return s.targetDriver(ctx, owner, target), nil
}

// probeRoutedWorkspaceTarget verifies a workspace turn's current screen on the
// host node (or the local adapter), without holding a route to a sleeping or
// locked device. A screenless remote companion has no screen/lock observation
// to gate and keeps its declared control surface.
func (s *Service) probeRoutedWorkspaceTarget(ctx context.Context, record devicedomain.Record) error {
	if s.remoteOperationTarget(record.ID) {
		state, err := s.ReadDeviceState(ctx, record.ID)
		if err != nil {
			return ErrDeviceTargetUnavailable
		}
		if state.ScreenState == "" && state.LockState == "" {
			return nil
		}
		if !deviceTargetScreenReady(state) {
			return ErrDeviceTargetUnavailable
		}
		return nil
	}
	adapter, route := s.deviceTargetAdapter(record, true)
	if adapter == nil {
		return ErrDeviceTargetUnavailable
	}
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	return requireDeviceTargetScreen(probeCtx, adapter, wirelessTVTarget(record, route))
}

func readDeviceTargetScreen(ctx context.Context, adapter strategy.Strategy) (strategy.DeviceState, error) {
	read, ok := screenStateReader(adapter)
	if !ok {
		return strategy.DeviceState{}, ErrDeviceTargetUnavailable
	}
	return read(ctx)
}

// screenStateReader prefers a transport's narrow display/lock state probe over
// full diagnostics so screen transitions and active turns stay fast.
func screenStateReader(adapter strategy.Strategy) (func(context.Context) (strategy.DeviceState, error), bool) {
	if reader, ok := adapter.(strategy.ScreenStateReader); ok {
		return reader.ReadScreenState, true
	}
	if reader, ok := adapter.(strategy.StateReader); ok {
		return reader.ReadState, true
	}
	return nil, false
}

func deviceTargetScreenReady(state strategy.DeviceState) bool {
	return state.ScreenState == "on" && state.LockState == "unlocked"
}

var errDeviceTargetDisplayReaderUnsupported = errors.New("device target display reader is unsupported")

// readNativeDeviceTargetDisplay uses the optional display-reader contracts, so
// a future transport with verified geometry works without a concrete type.
func readNativeDeviceTargetDisplay(ctx context.Context, adapter strategy.Strategy, tv bool) (strategy.WorkspaceDisplay, error) {
	if tv {
		if reader, ok := adapter.(strategy.TVDisplayReader); ok {
			return reader.ReadWorkspaceTVDisplay(ctx)
		}
	}
	if reader, ok := adapter.(strategy.DisplayReader); ok {
		return reader.ReadWorkspaceDisplay(ctx)
	}
	return strategy.WorkspaceDisplay{}, errDeviceTargetDisplayReaderUnsupported
}

// Private target turns may only drive a ready display. The same last-mile
// check applies to an agent's reviewed flow and a direct key press.
func (s *Service) requireTargetInputScreen(ctx context.Context, session Session) error {
	record, err := s.deviceTarget(session.DeviceID)
	if err != nil {
		return err
	}
	adapter, route := s.deviceTargetAdapter(record, true)
	if adapter == nil {
		return ErrDeviceTargetUnavailable
	}
	probe, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	err = requireDeviceTargetScreen(probe, adapter, wirelessTVTarget(record, route))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.setActivityDisplay(session.DeviceID, session.ID, false)
	}
	return err
}

func requireDeviceTargetScreen(ctx context.Context, adapter strategy.Strategy, tv bool) error {
	if _, err := readNativeDeviceTargetDisplay(ctx, adapter, tv); !errors.Is(err, errDeviceTargetDisplayReaderUnsupported) {
		if err == nil {
			return nil
		}
		if errors.Is(err, strategy.ErrWorkspaceDisplayUnready) {
			return ErrDeviceTargetUnavailable
		}
	}
	state, err := readDeviceTargetScreen(ctx, adapter)
	if err != nil || !deviceTargetScreenReady(state) {
		return ErrDeviceTargetUnavailable
	}
	return nil
}

// deviceTargetAdapter selects one current, scoped Android route. Both screen
// and input come from that route when an action needs a fresh geometry check.
func (s *Service) deviceTargetAdapter(record devicedomain.Record, touch bool) (strategy.Strategy, string) {
	return s.deviceTargetRoute(record, true, touch)
}

// A sleeping display may have no screenshot while its Android route still
// reports screen and keyguard state and accepts a separate wake operation.
func (s *Service) deviceTargetRoute(record devicedomain.Record, capture, touch bool) (strategy.Strategy, string) {
	current, found, err := s.requireCurrentDeviceObservation(record.ID)
	if err != nil || !found {
		return nil, ""
	}
	record = current
	profiles := record.Transports
	if len(profiles) == 0 {
		capabilities := make(map[string]strategy.Capability, len(record.Capabilities))
		for _, capability := range record.Capabilities {
			capabilities[capability.Name] = capability
		}
		profiles = []strategy.DeviceTransport{{Name: record.Transport, StrategyID: record.StrategyID, Capabilities: capabilities}}
	}
	selected := firstNonEmpty(record.Transport, record.StrategyID)
	var captureFallback strategy.Strategy
	var fallbackTransport string
	for _, preferred := range []bool{true, false} {
		for _, profile := range profiles {
			transport := firstNonEmpty(profile.Name, profile.StrategyID)
			if preferred != (transport == selected) || s.transportKindForProfile(profile) != strategy.TransportKindADB ||
				(touch && profile.Capabilities[strategy.CapInput].Status != strategy.StatusAvailable) {
				continue
			}
			observedAt := record.ObservedAt
			if profile.ObservedAt != nil {
				observedAt = *profile.ObservedAt
			}
			if !profileAvailable(profile) || !recentRouteObservation(observedAt, time.Now().UTC()) {
				continue
			}
			adapter, found := s.strategyForTransportProfile(record, profile)
			if !found || s.transportKindForID(adapter.ID()) != strategy.TransportKindADB {
				continue
			}
			if !capture {
				if _, readsState := adapter.(strategy.StateReader); readsState {
					return adapter, transport
				}
				continue
			}
			_, observes := adapter.(strategy.Observer)
			_, acceptsInput := adapter.(strategy.InputActuator)
			if observes && (!touch || acceptsInput) {
				if profile.Capabilities[strategy.CapScreenshot].Status == strategy.StatusAvailable {
					return adapter, transport
				}
				// Passive discovery never reads pixels. An installed capture
				// route can be tried on demand, subject to current display
				// readiness and frame validation before publishing.
				if _, displayCapable := adapter.(strategy.DisplayReader); displayCapable && captureFallback == nil &&
					(profile.Capabilities[strategy.CapScreenshot].Status == strategy.StatusUnverified ||
						profile.Capabilities[strategy.CapNativeRecording].Status == strategy.StatusAvailable) {
					captureFallback, fallbackTransport = adapter, transport
				}
			}
		}
	}
	return captureFallback, fallbackTransport
}

func readTargetPNG(ctx context.Context, adapter strategy.Strategy, tv bool) (strategy.Frame, error) {
	if scoper, ok := adapter.(strategy.WorkspaceScoper); ok {
		scoped, err := scoper.ScopeWorkspace(ctx)
		if err != nil {
			return strategy.Frame{}, ErrDeviceTargetUnavailable
		}
		adapter = scoped
	}
	observer, ok := adapter.(strategy.Observer)
	if !ok {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	if err := requireDeviceTargetScreen(ctx, adapter, tv); err != nil {
		return strategy.Frame{}, err
	}
	observe := observer.Observe
	if bounded, ok := adapter.(interface {
		ObserveBounded(context.Context, int, int) (strategy.Frame, error)
	}); ok {
		observe = func(ctx context.Context) (strategy.Frame, error) {
			return bounded.ObserveBounded(ctx, deviceTargetFrameLimit, deviceTargetPixelLimit)
		}
	}
	frame, err := observe(ctx)
	if err != nil || len(frame.Bytes) > deviceTargetFrameLimit {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	if err := requireDeviceTargetScreen(ctx, adapter, tv); err != nil {
		return strategy.Frame{}, err
	}
	return normalizeTargetPNG(frame)
}

func normalizeTargetPNG(frame strategy.Frame) (strategy.Frame, error) {
	if len(frame.Bytes) > deviceTargetFrameLimit {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	dimensions, format, err := image.DecodeConfig(bytes.NewReader(frame.Bytes))
	if err != nil || dimensions.Width <= 0 || dimensions.Height <= 0 ||
		dimensions.Width > deviceTargetPixelLimit/dimensions.Height {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	if format != "png" {
		if format != "jpeg" {
			return strategy.Frame{}, ErrDeviceTargetUnavailable
		}
		decoded, _, err := image.Decode(bytes.NewReader(frame.Bytes))
		if err != nil {
			return strategy.Frame{}, ErrDeviceTargetUnavailable
		}
		var normalized bytes.Buffer
		if err := png.Encode(&normalized, decoded); err != nil || normalized.Len() > deviceTargetFrameLimit {
			return strategy.Frame{}, ErrDeviceTargetUnavailable
		}
		frame.Bytes = normalized.Bytes()
	}
	frame.MediaType = "image/png"
	frame.Width, frame.Height = dimensions.Width, dimensions.Height
	return frame, nil
}

// ObserveDeviceTarget reads the native display without preparing the screen,
// touching the device, competing with its driver, or retaining its pixels.
func (s *Service) ObserveDeviceTarget(ctx context.Context, id string) (strategy.Frame, error) {
	if s.remoteOperationTarget(id) {
		return s.remoteObserveDeviceTarget(ctx, id)
	}
	record, err := s.deviceTarget(id)
	if err != nil {
		return strategy.Frame{}, err
	}
	s.locks.use(id, time.Now())
	adapter, route := s.deviceTargetAdapter(record, false)
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	return observeAttached(probeCtx, s, record, func() (strategy.Frame, error) {
		return readTargetPNG(probeCtx, adapter, wirelessTVTarget(record, route))
	})
}

func (s *Service) ClaimDeviceTarget(ctx context.Context, id, owner, token string) (DeviceTargetClaim, error) {
	if s.remoteOperationTarget(id) {
		record, err := s.workspaceTarget(id)
		if err != nil {
			return DeviceTargetClaim{}, err
		}
		actor := deviceTargetActorPrefix + owner
		var session Session
		if token == "" {
			if err := s.probeRoutedWorkspaceTarget(ctx, record); err != nil {
				return DeviceTargetClaim{}, err
			}
			session, err = s.acquireSession(ctx, id, actor, deviceTargetTTL, false)
		} else {
			session, err = s.renewDeviceTarget(ctx, id, actor, token)
		}
		if err != nil {
			return DeviceTargetClaim{}, err
		}
		target := s.workspaceTargetView(ctx, record, owner)
		if target.ControlID != session.ID {
			return DeviceTargetClaim{}, ErrDeviceTargetLease
		}
		return DeviceTargetClaim{DeviceTarget: target, LeaseToken: session.LeaseToken}, nil
	}
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	adapter, route := s.deviceTargetAdapter(record, true)
	if adapter == nil {
		return DeviceTargetClaim{}, ErrDeviceTargetUnavailable
	}
	actor := deviceTargetActorPrefix + owner
	var session Session
	if token == "" {
		probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
		if err = s.checkAttachment(probeCtx, id, attachmentOf(record)); err == nil {
			err = requireDeviceTargetScreen(probeCtx, adapter, wirelessTVTarget(record, route))
		}
		cancel()
		if err != nil {
			return DeviceTargetClaim{}, err
		}
		session, err = s.acquireSession(ctx, id, actor, deviceTargetTTL, false)
	} else {
		session, err = s.renewDeviceTarget(ctx, id, actor, token)
	}
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	target := s.deviceTargetView(ctx, record, owner)
	if target.ControlID != session.ID {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	return DeviceTargetClaim{DeviceTarget: target, LeaseToken: session.LeaseToken}, nil
}

// targetLeaseLocked requires exact actor and target binding. This lease
// deliberately cannot authorize the generic flow or actuation entry points.
func (s *Service) targetLeaseLocked(ctx context.Context, id, actor, token string) (Session, error) {
	session, found := s.controllingSessionLocked(id, time.Now())
	if !found || !s.sessionVisible(ctx, session) || session.Actor != actor || !session.Accepts(token) ||
		session.State != "held" || !time.Now().Before(session.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	session.LeaseToken = token
	return session, nil
}

func (s *Service) renewDeviceTarget(ctx context.Context, id, actor, token string) (Session, error) {
	if s.attachmentFor(id).ID != "" {
		s.sessionMu.Lock()
		prior, err := s.targetLeaseLocked(ctx, id, actor, token)
		s.sessionMu.Unlock()
		if err != nil {
			return Session{}, err
		}
		if err := s.checkLeaseAttachment(ctx, prior); err != nil {
			return Session{}, err
		}
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	ctx, valid := s.pinSessionRoute(ctx)
	if !valid {
		return Session{}, ErrDeviceTargetLease
	}
	session, err := s.targetLeaseLocked(ctx, id, actor, token)
	if err != nil {
		return Session{}, err
	}
	if session.Bridge != s.attachmentFor(id) {
		return Session{}, ErrDeviceTargetLease
	}
	session.ExpiresAt = time.Now().UTC().Add(deviceTargetTTL)
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_sessions SET expires_at = ? WHERE id = ?`, session.ExpiresAt.Format(time.RFC3339Nano), session.ID); err != nil {
			return Session{}, err
		}
	}
	s.sessions[session.ID] = session.WithoutToken()
	return session, nil
}

func (s *Service) ReleaseDeviceTarget(ctx context.Context, id, owner, token string) error {
	// Permit release when the target went offline or was forgotten. The current
	// lease itself proves the target ID and owner for this non-actuating call.
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, err := s.targetLeaseLocked(ctx, id, deviceTargetActorPrefix+owner, token)
	if err != nil {
		return err
	}
	_, err = s.finishSessionLocked(ctx, session, "released", "")
	return err
}

func (s *Service) InputDeviceTarget(ctx context.Context, id, owner, token string, action DeviceTargetInput) error {
	if !action.valid() {
		return ErrDeviceTargetInput
	}
	s.sessionMu.Lock()
	session, err := s.targetLeaseLocked(ctx, id, deviceTargetActorPrefix+owner, token)
	s.sessionMu.Unlock()
	if err != nil {
		return err
	}
	if s.remoteOperationTarget(id) {
		return s.remoteWorkspaceInput(ctx, session, owner, action)
	}
	return s.inputDeviceTarget(ctx, session, action)
}

func (s *Service) InputDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string, input DeviceTargetInput) error {
	if !input.valid() {
		return ErrDeviceTargetInput
	}
	s.sessionMu.Lock()
	session, err := s.deviceTargetAgentLeaseLocked(ctx, binding, expectedControlID)
	s.sessionMu.Unlock()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, binding.ExpiresAt)
	defer cancel()
	if s.remoteOperationTarget(binding.TargetID) {
		if err := s.remoteWorkspaceInput(ctx, session, binding.Owner, input); err != nil {
			return err
		}
		if event := input.activity(); event.Kind != "" {
			s.presentDeviceActivity(ctx, session, event)
		}
		return nil
	}
	return s.inputDeviceTarget(ctx, session, input)
}

func (s *Service) inputDeviceTarget(ctx context.Context, session Session, action DeviceTargetInput) error {
	id := session.DeviceID
	record, err := s.deviceTarget(id)
	if err != nil {
		return err
	}
	opCtx, finish, err := s.registerSessionOperation(ctx, session, id, deviceTargetIOTimeout)
	if err != nil {
		return ErrDeviceTargetLease
	}
	defer finish()

	var route string
	var actuate func(string) error
	var releaseInput func()
	if action.isVolume() {
		send, transport := s.deviceTargetVolumeRoute(record, action.Kind)
		if send == nil {
			return ErrDeviceTargetUnavailable
		}
		route = transport
		actuate = func(causationID string) error {
			return send(opCtx, causationID)
		}
	} else {
		actuate, releaseInput, route, err = s.deviceTargetScreenAction(opCtx, record, action)
		if err != nil {
			if opCtx.Err() == nil && errors.Is(err, ErrDeviceTargetUnavailable) {
				s.setActivityDisplay(id, session.ID, false)
			}
			return err
		}
		defer releaseInput()
	}
	if err := opCtx.Err(); err != nil {
		return ErrDeviceTargetLease
	}
	causationID := uuid.NewString()
	s.mu.Lock()
	s.actuationCauses[id] = actuationCause{id: causationID, createdAt: time.Now()}
	s.mu.Unlock()
	err = actuate(causationID)
	outcome := "success"
	if errors.Is(err, androidinput.ErrUncertainDelivery) {
		outcome = "failed_uncertain"
	} else if err != nil {
		outcome = "failed"
	} else if strings.HasPrefix(session.Actor, deviceTargetAgentActorPrefix) {
		s.presentDeviceActivity(opCtx, session, action.activity())
	}

	s.journal.Append(ctx, Audit{ID: uuid.NewString(), Actor: session.Actor, DeviceID: id, Transport: route, CausationID: causationID, LeaseID: session.ID, Verb: "device-target-" + action.Kind, Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true})
	if err != nil {
		if errors.Is(err, androidinput.ErrUncertainDelivery) {
			return ErrDeviceTargetInputUncertain
		}
		if opCtx.Err() != nil {
			return ErrDeviceTargetLease
		}
		return ErrDeviceTargetUnavailable
	}
	return nil
}

func (s *Service) deviceTargetScreenAction(opCtx context.Context, record devicedomain.Record, action DeviceTargetInput) (func(string) error, func(), string, error) {
	adapter, route := s.deviceTargetAdapter(record, true)
	if adapter == nil {
		return nil, nil, "", ErrDeviceTargetUnavailable
	}
	var fastInput func(androidinput.Command) error
	release := func() {}
	if scoper, ok := adapter.(strategy.WorkspaceScoper); ok {
		scoped, err := scoper.ScopeWorkspace(opCtx)
		if err != nil {
			if opCtx.Err() != nil {
				return nil, nil, "", ErrDeviceTargetLease
			}
			return nil, nil, "", ErrDeviceTargetUnavailable
		}
		adapter = scoped
		// Swipes can remain down for up to a second. Keep the existing route
		// until the persistent helper can explicitly cancel an active gesture.
		// Text lets the adapter apply its own escaping and bridge fallback.
		if action.Kind != "swipe" && action.Kind != "text" {
			if acquirer, ok := scoped.(interface {
				AcquireWorkspaceInput(context.Context) (func(androidinput.Command) error, func(), error)
			}); ok {
				fastInput, release, err = acquirer.AcquireWorkspaceInput(opCtx)
				if err != nil {
					return nil, nil, "", ErrDeviceTargetLease
				}
			}
		}
	}
	input, ok := adapter.(strategy.InputActuator)
	if !ok {
		release()
		return nil, nil, "", ErrDeviceTargetUnavailable
	}
	if err := action.checkScreen(opCtx, adapter, wirelessTVTarget(record, route)); err != nil {
		release()
		if opCtx.Err() != nil {
			return nil, nil, "", ErrDeviceTargetLease
		}
		return nil, nil, "", err
	}
	if fastInput != nil && action.Kind != "text" {
		command := androidinput.Command{Kind: action.Kind}
		if key := action.keyCode(); key != "" {
			command.Kind, command.Key = "key", key
		} else {
			command.X, command.Y = *action.X, *action.Y
			if action.Kind == "swipe" {
				command.EndX, command.EndY, command.DurationMS = *action.EndX, *action.EndY, action.DurationMS
			}
		}
		if _, err := androidinput.Encode(1, command); err == nil {
			return func(string) error { return fastInput(command) }, release, route, nil
		}
	}
	return func(causationID string) error {
		return input.Actuate(opCtx, action.actuation(causationID))
	}, release, route, nil
}
