package control

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

// NativeSurface is one canonical inventory row and the live actions its
// observed routes can actually perform. Companion-only desktops and remote
// Bridge targets keep their own admission requirements.
type NativeSurface struct {
	DeviceTarget
	Device              Device
	Actions             []string
	Transports          map[string][]string
	Android             bool
	ControllerProfile   *strategy.ControllerProfile
	controllerTransport string
}

func (s *Service) NativeSurfaces(ctx context.Context, owner string) ([]NativeSurface, bool) {
	pending := s.targetDiscovery.active()
	rows := s.devices.List()
	result := make([]NativeSurface, 0, len(rows))
	for _, row := range rows {
		if row.Kind != "physical" && row.Kind != "emulator" && row.Kind != "desktop" {
			continue
		}
		if strings.HasPrefix(row.ID, "unreachable:") || retiredObservation(row) {
			continue
		}
		result = append(result, s.nativeSurface(ctx, row, owner))
	}
	return result, pending
}

func (s *Service) nativeRecord(id string) (devices.Record, bool) {
	row, ok := s.devices.Get(id)
	return row, ok && row.ID == id && !legacyEmulatorRecord(row) && !strings.HasPrefix(row.ID, "unreachable:")
}

// HasNativeSurface resolves inventory membership without reading a control turn.
func (s *Service) HasNativeSurface(id string) bool {
	_, ok := s.nativeRecord(id)
	return ok
}

func (s *Service) NativeSurface(ctx context.Context, id, owner string) (NativeSurface, error) {
	row, ok := s.nativeRecord(id)
	if !ok {
		return NativeSurface{}, ErrDeviceTargetUnknown
	}
	return s.nativeSurface(ctx, row, owner), nil
}

func (s *Service) nativeSurface(ctx context.Context, row devices.Record, owner string) NativeSurface {
	d := deviceFromRecord(row)
	target := DeviceTarget{ID: row.ID, Name: targetName(row, "Device"), Kind: "device", Driver: "idle", Availability: "offline"}
	if row.StrategyID == "ios-simctl" {
		target.Kind, target.DeviceClass = "emulator", "ios-simulator"
	} else if d.Kind == "desktop" || d.Kind == "emulator" {
		target.Kind = d.Kind
	} else if class := mediaClass(row); class != "" {
		target.DeviceClass = class
		fallback := "Android TV"
		if class == "speaker" {
			fallback = "Cast speaker"
		} else if row.StrategyID == "google-cast" {
			fallback = "Cast receiver"
		}
		target.Name = targetName(row, fallback)
	}
	android := localAndroidTarget(row)
	var controller *strategy.ControllerProfile
	var controllerTransport string
	actions := make([]string, 0, 8)
	transports := make(map[string][]string)
	if android {
		target = s.deviceTargetView(ctx, row, owner)
		if target.CanObserve {
			actions = append(actions, "frame")
			if adapter, _ := s.deviceTargetAdapter(row, false); adapter != nil {
				if _, ok := adapter.(*androidadb.Adapter); ok {
					actions = append(actions, "frame-stream", "h264-stream")
				}
			}
		}
		if target.CanControl {
			actions = append(actions, "tap", "swipe", "key", "text")
		}
	}
	if _, found, err := s.requireCurrentDeviceObservation(row.ID); err == nil && found && localDeviceRoute(row) {
		// The same profile may supply several controls. Do not promote
		// methods of inactive or unobserved secondary transports.
		for _, profile := range row.Transports {
			observed := row.ObservedAt
			if profile.ObservedAt != nil {
				observed = *profile.ObservedAt
			}
			if !profileAvailable(profile) || !recentRouteObservation(observed, time.Now().UTC()) {
				continue
			}
			if profile.StrategyID == "android-adb" && !target.CanControl {
				continue
			}
			adapter, ok := s.strategyForTransportProfile(row, profile)
			if !ok {
				continue
			}
			if profile.StrategyID == "ios-simctl" && row.StrategyID == "ios-simctl" {
				if _, ok := adapter.(strategy.Observer); ok && profile.Capabilities[strategy.CapScreenshot].Status == strategy.StatusAvailable {
					actions = append(actions, "frame")
					target.CanObserve = true
				}
				if _, ok := adapter.(strategy.InputActuator); ok && profile.Capabilities[strategy.CapInput].Status == strategy.StatusAvailable && slices.Contains(profile.Capabilities[strategy.CapInput].InputSteps, "navigate") {
					actions = append(actions, "navigate")
				}
			}
			if profile.StrategyID == "android-tv-remote" && android && !target.CanObserve {
				// A retained but disconnected ADB transport cannot disable the
				// active TV remote or authorize touch input on its behalf.
				android = false
			}
			available := func(name string) bool { return profile.Capabilities[name].Status == strategy.StatusAvailable }
			if cap := profile.Capabilities[strategy.CapControllerState]; controller == nil && cap.Status == strategy.StatusAvailable && cap.ControllerProfile != nil {
				if _, ok := adapter.(strategy.StatefulController); ok {
					controller, controllerTransport = cap.ControllerProfile, profile.Name
					actions = append(actions, "controller")
				}
			}
			if _, ok := adapter.(strategy.InputActuator); ok && available(strategy.CapInput) && (profile.StrategyID == "android-adb" || profile.StrategyID == "android-tv-remote") {
				if profile.StrategyID == "android-tv-remote" {
					actions = append(actions, "key", "text")
				}
				transports[strategy.CapInput] = append(transports[strategy.CapInput], profile.Name)
			}
			if _, ok := adapter.(strategy.MediaController); ok && available(strategy.CapMedia) && len(profile.Operations) > 0 {
				actions = append(actions, strategy.CapMedia)
				transports[strategy.CapMedia] = append(transports[strategy.CapMedia], profile.Name)
			}
			if _, ok := adapter.(strategy.PropertyActuator); ok && available(strategy.CapProperty) && slices.ContainsFunc(profile.Properties, func(d strategy.PropertyDescriptor) bool { return d.Writable }) {
				actions = append(actions, strategy.CapProperty)
				transports[strategy.CapProperty] = append(transports[strategy.CapProperty], profile.Name)
			}
		}
	}
	if !android {
		if len(actions) > 0 {
			target.Availability = "ready"
		}
		target.CanControl = slices.ContainsFunc(actions, func(action string) bool { return action != "frame" })
		target = s.targetDriver(ctx, owner, target)
	}
	if target.DeviceClass == "tv" || target.DeviceClass == "speaker" {
		target.Kind = target.DeviceClass
	}
	slices.Sort(actions)
	return NativeSurface{DeviceTarget: target, Device: d, Actions: slices.Compact(actions), Android: android, Transports: transports,
		ControllerProfile: controller, controllerTransport: controllerTransport}
}

// ClaimNativeSurface shares the workspace lease and drain fence. A remote-only
// TV can accept commands even when it has no display capture route.
func (s *Service) ClaimNativeSurface(ctx context.Context, id, owner, token string) (DeviceTargetClaim, error) {
	target, err := s.NativeSurface(ctx, id, owner)
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	if target.Android && target.CanControl {
		return s.ClaimDeviceTarget(ctx, id, owner, token)
	}
	if target.Availability != "ready" || !target.CanControl || target.Android {
		return DeviceTargetClaim{}, ErrDeviceTargetUnavailable
	}
	var session Session
	if token == "" {
		session, err = s.acquireSession(ctx, id, deviceTargetActorPrefix+owner, deviceTargetTTL, false)
	} else {
		session, err = s.renewDeviceTarget(ctx, id, deviceTargetActorPrefix+owner, token)
	}
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	view := s.targetDriver(ctx, owner, target.DeviceTarget)
	if view.ControlID != session.ID {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	return DeviceTargetClaim{DeviceTarget: view, LeaseToken: session.LeaseToken}, nil
}

func (s *Service) nativeSession(ctx context.Context, id, owner, token string) (Session, error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	return s.targetLeaseLocked(ctx, id, deviceTargetActorPrefix+owner, token)
}

func (s *Service) NativeHumanTurn(ctx context.Context, id, owner, token string) (string, time.Time, error) {
	session, err := s.nativeSession(ctx, id, owner, token)
	return session.ID, session.ExpiresAt, err
}

// ActuateNativeSurface is owner-scoped. Generic flow/actuation entry points
// continue to reject workspace tokens. Physical Android input is fenced by
// a just-in-time screen and lock check.
func (s *Service) ActuateNativeSurface(ctx context.Context, id, owner, token string, command DirectActuation) (Audit, error) {
	session, err := s.nativeSession(ctx, id, owner, token)
	if err != nil {
		return Audit{}, err
	}
	target, err := s.NativeSurface(ctx, id, owner)
	if err != nil {
		return Audit{}, err
	}
	capability := directActuationCapability(command)
	if command.Transport != "" && !slices.Contains(target.Transports[capability], command.Transport) {
		return Audit{}, ErrDeviceTargetInput
	}
	if capability == strategy.CapInput {
		capability = "key"
		if command.Text != "" {
			capability = "text"
		}
	}
	if !target.CanControl || !slices.Contains(target.Actions, capability) {
		return Audit{}, ErrDeviceTargetUnavailable
	}
	receipt, err := s.actuate(ctx, session, session.Actor, command)
	if err != nil && !errors.Is(err, ErrDeviceTargetLease) {
		return Audit{}, ErrDeviceTargetUnavailable
	}
	return receipt, err
}

// SetNativeController selects only the transport whose observed profile was
// advertised. A zero hold is an explicit neutral write. All other changes use
// the same cancellation, release and audit path as direct controller calls.
func (s *Service) SetNativeController(ctx context.Context, id, owner, token string, state strategy.ControllerState, hold time.Duration) (any, error) {
	lease, err := s.nativeSession(ctx, id, owner, token)
	if err != nil {
		return nil, err
	}
	target, err := s.NativeSurface(ctx, id, owner)
	if err != nil || !target.CanControl || target.ControllerProfile == nil || target.controllerTransport == "" {
		return nil, ErrDeviceTargetUnavailable
	}
	if hold == 0 && len(state.Buttons) == 0 && len(state.Axes) == 0 {
		return s.clearControllerState(ctx, lease, target.controllerTransport, 0)
	}
	if hold < time.Millisecond || hold > maxControllerHold || validateControllerState(state, false) != nil {
		return nil, ErrDeviceTargetInput
	}
	normalized, err := normalizeControllerStateForProfile(state, *target.ControllerProfile)
	if err != nil {
		return nil, ErrDeviceTargetInput
	}
	return s.holdControllerState(ctx, lease, target.controllerTransport, normalized, hold, 0)
}
