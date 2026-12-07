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
	"unicode"
	"unicode/utf8"

	"device-control/internal/androidinput"
	devicedomain "device-control/internal/devices"
	"device-control/strategy"
	"device-control/strategy/androidadb"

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
	ErrDeviceTargetUnknown        = errors.New("Android target not found")
	ErrDeviceTargetUnavailable    = errors.New("Android screen is unavailable")
	ErrDeviceTargetBusy           = errors.New("device input is already held or draining")
	ErrDeviceTargetLease          = errors.New("device input lease is missing, expired or no longer current")
	ErrDeviceTargetTap            = errors.New("tap coordinates must be inside the displayed frame")
	ErrDeviceTargetInput          = errors.New("invalid Android input")
	ErrDeviceTargetInputUncertain = errors.New("input may have been applied; check the device before repeating it")
	ErrDeviceTargetFrame          = errors.New("the display geometry changed. Refresh the live screen before sending input")
	ErrDeviceTargetHandoff        = errors.New("invalid device target handoff")
)

// DeviceTarget is the workspace projection of a Device Control inventory row.
// Routing details, identity claims and transport diagnostics stay with the owner.
type DeviceTarget struct {
	ID              string                  `json:"id"`
	Name            string                  `json:"name"`
	Kind            string                  `json:"kind"`
	DeviceClass     string                  `json:"device_class,omitempty"`
	Controller      *DeviceTargetController `json:"controller,omitempty"`
	Availability    string                  `json:"availability"`
	Driver          string                  `json:"driver"`
	ControlID       string                  `json:"control_id,omitempty"`
	AgentRunID      string                  `json:"agent_run_id,omitempty"`
	ReturnToRunID   string                  `json:"return_to_run_id,omitempty"`
	LeaseExpires    *time.Time              `json:"lease_expires_at,omitempty"`
	CanObserve      bool                    `json:"can_observe"`
	CanControl      bool                    `json:"can_control"`
	CanPrepare      bool                    `json:"can_prepare,omitempty"`
	ScreenState     string                  `json:"screen_state,omitempty"`
	LockState       string                  `json:"lock_state,omitempty"`
	ConnectionIssue string                  `json:"connection_issue,omitempty"`
}

type DeviceTargetClaim struct {
	DeviceTarget
	LeaseToken string `json:"lease_id"`
}

type DeviceTargetTap struct {
	Kind   string `json:"kind"`
	X      *int   `json:"x"`
	Y      *int   `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func isDeviceTargetActor(actor string) bool {
	return strings.HasPrefix(actor, deviceTargetActorPrefix) ||
		strings.HasPrefix(actor, deviceTargetAgentActorPrefix) ||
		strings.HasPrefix(actor, deviceTargetPrepareActorPrefix)
}

func localAndroidTarget(record devicedomain.Record) bool {
	// Bridge-attached identities have their own reach and observation grants.
	// Device targets here are those directly inventoried by this instance.
	if record.HostNodeID != "" || strings.HasPrefix(record.ID, "unreachable:") {
		return false
	}
	if record.StrategyID == "android-adb" {
		return true
	}
	for _, profile := range record.Transports {
		if profile.StrategyID == "android-adb" {
			return true
		}
	}
	return false
}

func targetName(record devicedomain.Record, fallback string) string {
	// Use the Android model label, never the transport selector or raw identity.
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, record.Model))
	if name == "" || name == record.Serial || name == record.Endpoint || !utf8.ValidString(name) || len(name) > 128 {
		return fallback
	}
	return name
}

func (s *Service) ListDeviceTargets(ctx context.Context, owner string) []DeviceTarget {
	// This is the discovery entry point. Retained Android identities remain
	// selectable when offline, using the same canonical ID as existing flows.
	s.Devices(ctx)
	return s.listDeviceTargets(owner, false)
}

func (s *Service) listDeviceTargets(owner string, physicalOnly bool) []DeviceTarget {
	targets := make([]DeviceTarget, 0)
	for _, record := range s.devices.List() {
		if localAndroidTarget(record) && (!physicalOnly || deviceFromRecord(record).Kind == "physical") {
			targets = append(targets, s.deviceTargetView(record, owner))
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

func (s *Service) deviceTargetView(record devicedomain.Record, owner string) DeviceTarget {
	target := DeviceTarget{ID: record.ID, Kind: "device", Availability: "offline", Driver: "idle"}
	fallback := "Android device"
	if deviceFromRecord(record).Kind == "emulator" {
		target.Kind, fallback = "emulator", "Android emulator"
	} else if record.Status == "unauthorized" {
		target.ConnectionIssue = "authorization_required"
	}
	if deviceTargetIsTelevision(record) {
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
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	now := time.Now()
	turn := s.deviceTargetTurns[record.ID]
	if turn != nil && turn.transferring {
		target.Driver = "releasing"
		return target
	}
	session, found := s.controllingSessionLocked(record.ID, now)
	switch {
	case !found:
		if target.CanControl {
			target.ControlID = s.deviceTargetTurnLocked(record.ID).idleControlID(owner)
		}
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
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTarget{}, err
	}
	target := s.deviceTargetView(record, owner)
	adapter, route := s.deviceTargetAdapter(record, false)
	if adapter == nil {
		adapter, route = s.deviceTargetRoute(record, false, false)
	}
	if adapter == nil || target.ConnectionIssue != "" {
		// Restored workspaces poll this endpoint without necessarily listing
		// targets first. Reconcile stale inventory in the background so an
		// attached device can become available without an operator retry.
		s.startDeviceTargetDiscovery(ctx)
		return target, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	state, readErr := readDeviceTargetScreen(probeCtx, adapter)
	if readErr != nil || !hasObservedDeviceState(state) {
		s.startDeviceTargetDiscovery(ctx)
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
	if !deviceTargetScreenReady(state) {
		target.CanObserve, target.CanControl = false, false
		if target.Driver == "idle" {
			target.ControlID = ""
			target.CanPrepare = knownDeviceTargetScreen(state) && s.canPrepareDeviceTarget(probeCtx, record, owner) &&
				deviceTargetPrepareRoute(record, route, adapter) && (state.LockState == "unlocked" || s.deviceTargetPrepareProfile(probeCtx, id) != "")
		}
	}
	return target, nil
}

func readDeviceTargetScreen(ctx context.Context, adapter strategy.Strategy) (strategy.DeviceState, error) {
	if reader, ok := adapter.(interface {
		ReadScreenState(context.Context) (strategy.DeviceState, error)
	}); ok {
		return reader.ReadScreenState(ctx)
	}
	if reader, ok := adapter.(strategy.StateReader); ok {
		return reader.ReadState(ctx)
	}
	return strategy.DeviceState{}, ErrDeviceTargetUnavailable
}

func deviceTargetScreenReady(state strategy.DeviceState) bool {
	return state.ScreenState == "on" && state.LockState == "unlocked"
}

func readNativeDeviceTargetDisplay(ctx context.Context, adapter *androidadb.Adapter, tv bool) (androidadb.WorkspaceDisplay, error) {
	if tv {
		return adapter.ReadWorkspaceTVDisplay(ctx)
	}
	return adapter.ReadWorkspaceDisplay(ctx)
}

func requireDeviceTargetScreen(ctx context.Context, adapter strategy.Strategy, tv bool) error {
	if native, ok := adapter.(*androidadb.Adapter); ok {
		_, err := readNativeDeviceTargetDisplay(ctx, native, tv)
		if err == nil {
			return nil
		}
		if errors.Is(err, androidadb.ErrWorkspaceDisplayUnready) {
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
			if preferred != (transport == selected) || profile.StrategyID != "android-adb" ||
				(touch && profile.Capabilities[strategy.CapInput].Status != strategy.StatusAvailable) {
				continue
			}
			observedAt := profile.ObservedAt
			if observedAt.IsZero() {
				observedAt = record.ObservedAt
			}
			if !profileAvailable(profile) || !recentRouteObservation(observedAt, time.Now().UTC()) {
				continue
			}
			adapter, found := s.strategyForTransportProfile(record, profile)
			if !found || adapter.ID() != "android-adb" {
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
				// An inventory screenshot can fail in standby even while the
				// Android screen recorder and its exact route remain available.
				// Capture still requires fresh screen readiness before publishing.
				if _, native := adapter.(*androidadb.Adapter); native && captureFallback == nil &&
					profile.Capabilities[strategy.CapNativeRecording].Status == strategy.StatusAvailable {
					captureFallback, fallbackTransport = adapter, transport
				}
			}
		}
	}
	return captureFallback, fallbackTransport
}

func readTargetPNG(ctx context.Context, adapter strategy.Strategy, tv bool) (strategy.Frame, error) {
	if native, ok := adapter.(*androidadb.Adapter); ok {
		scoped, err := native.ForWorkspaceOperation(ctx)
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
	record, err := s.deviceTarget(id)
	if err != nil {
		return strategy.Frame{}, err
	}
	adapter, route := s.deviceTargetAdapter(record, false)
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	return readTargetPNG(probeCtx, adapter, wirelessTVTarget(record, route))
}

func (s *Service) ClaimDeviceTarget(ctx context.Context, id, owner, token string) (DeviceTargetClaim, error) {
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
		err = requireDeviceTargetScreen(probeCtx, adapter, wirelessTVTarget(record, route))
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
	target := s.deviceTargetView(record, owner)
	if target.ControlID != session.ID {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	return DeviceTargetClaim{DeviceTarget: target, LeaseToken: session.LeaseToken}, nil
}

// targetLeaseLocked requires exact actor and target binding. This lease
// deliberately cannot authorize the generic flow or actuation entry points.
func (s *Service) targetLeaseLocked(id, actor, token string) (Session, error) {
	session, found := s.controllingSessionLocked(id, time.Now())
	if !found || token == "" || session.Actor != actor || session.LeaseToken != token ||
		session.State != "held" || !time.Now().Before(session.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	return session, nil
}

func (s *Service) renewDeviceTarget(ctx context.Context, id, actor, token string) (Session, error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, err := s.targetLeaseLocked(id, actor, token)
	if err != nil {
		return Session{}, err
	}
	session.ExpiresAt = time.Now().UTC().Add(deviceTargetTTL)
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_sessions SET expires_at = ? WHERE id = ?`, session.ExpiresAt.Format(time.RFC3339Nano), session.ID); err != nil {
			return Session{}, err
		}
	}
	s.sessions[session.ID] = session
	return session, nil
}

func (s *Service) ReleaseDeviceTarget(ctx context.Context, id, owner, token string) error {
	// Permit release when the target went offline or was forgotten. The current
	// lease itself proves the target ID and owner for this non-actuating call.
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, err := s.targetLeaseLocked(id, deviceTargetActorPrefix+owner, token)
	if err != nil {
		return err
	}
	_, err = s.finishSessionLocked(ctx, session, "released", "")
	return err
}

func (s *Service) TapDeviceTarget(ctx context.Context, id, owner, token string, tap DeviceTargetTap) error {
	if tap.Kind != "tap" {
		return ErrDeviceTargetTap
	}
	err := s.InputDeviceTarget(ctx, id, owner, token, tap.input())
	if errors.Is(err, ErrDeviceTargetInput) {
		return ErrDeviceTargetTap
	}
	return err
}

func (s *Service) InputDeviceTarget(ctx context.Context, id, owner, token string, action DeviceTargetInput) error {
	if !action.valid() {
		return ErrDeviceTargetInput
	}
	s.sessionMu.Lock()
	session, err := s.targetLeaseLocked(id, deviceTargetActorPrefix+owner, token)
	s.sessionMu.Unlock()
	if err != nil {
		return err
	}
	return s.inputDeviceTarget(ctx, session, action)
}

func (tap DeviceTargetTap) valid() bool {
	return tap.Kind == "tap" && tap.input().valid()
}

func (tap DeviceTargetTap) input() DeviceTargetInput {
	return DeviceTargetInput{Kind: tap.Kind, X: tap.X, Y: tap.Y, Width: tap.Width, Height: tap.Height}
}

func (s *Service) TapDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string, tap DeviceTargetTap) error {
	if !tap.valid() {
		return ErrDeviceTargetTap
	}
	s.sessionMu.Lock()
	session, err := s.deviceTargetAgentLeaseLocked(binding, expectedControlID)
	s.sessionMu.Unlock()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, binding.ExpiresAt)
	defer cancel()
	return s.inputDeviceTarget(ctx, session, tap.input())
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
	}
	auditCtx, cancelAudit := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancelAudit()
	s.persistDirectAudit(auditCtx, Audit{ID: uuid.NewString(), Actor: session.Actor, DeviceID: id, Transport: route, CausationID: causationID, LeaseID: session.ID, Verb: "device-target-" + action.Kind, Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true})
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
	if native, ok := adapter.(*androidadb.Adapter); ok {
		scoped, err := native.ForWorkspaceOperation(opCtx)
		if err != nil {
			if opCtx.Err() != nil {
				return nil, nil, "", ErrDeviceTargetLease
			}
			return nil, nil, "", ErrDeviceTargetUnavailable
		}
		adapter = scoped
		// Swipes can remain down for up to a second. Keep the existing route
		// until the persistent helper can explicitly cancel an active gesture.
		if action.Kind != "swipe" {
			fastInput, release, err = scoped.AcquireWorkspaceInput(opCtx)
			if err != nil {
				return nil, nil, "", ErrDeviceTargetLease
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
	if fastInput != nil {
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
