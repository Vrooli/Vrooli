package control

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ObserveSemantics returns a bounded, ephemeral accessibility snapshot under a
// device lease. The snapshot is not retained as evidence or an action authority.
func (s *Service) ObserveSemantics(ctx context.Context, deviceID, actor, leaseToken, transport string) (strategy.SemanticSnapshot, error) {
	return s.observeSemantics(ctx, deviceID, actor, leaseToken, transport, false)
}

// ObserveSemanticsFresh is reserved for post-action verification. Adapters
// with a request-correlated stream must return a sample requested after this
// call began; other adapters retain their existing bounded observation path.
func (s *Service) ObserveSemanticsFresh(ctx context.Context, deviceID, actor, leaseToken, transport string) (strategy.SemanticSnapshot, error) {
	return s.observeSemantics(ctx, deviceID, actor, leaseToken, transport, true)
}

func (s *Service) observeSemantics(ctx context.Context, deviceID, actor, leaseToken, transport string, requireFreshSample bool) (snapshot strategy.SemanticSnapshot, err error) {
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	var session Session
	if strings.TrimSpace(leaseToken) != "" {
		session, err = s.sessionToken(ctx, deviceID, leaseToken, true)
	} else {
		session, err = s.agentExecutionSession(ctx, deviceID)
		if err == nil && session.ID == "" {
			if strings.TrimSpace(actor) == "" {
				actor = "cli"
			}
			session, err = s.AcquireContext(ctx, deviceID, actor, time.Minute)
			if err == nil {
				defer s.ReleaseContext(ctx, session.ID)
			}
		}
	}
	if err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	probeCtx, cleanup, err := s.registerSessionOperation(ctx, session, deviceID, 15*time.Second)
	if err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	defer cleanup()
	if session.Bridge.ID != "" {
		defer func() {
			if err == nil {
				if err = s.checkLeaseAttachment(probeCtx, session); err != nil {
					snapshot = strategy.SemanticSnapshot{}
				}
			}
		}()
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return strategy.SemanticSnapshot{}, fmt.Errorf("device transport unavailable")
	}
	observer, ok := adapter.(strategy.SemanticObserver)
	if !ok {
		return strategy.SemanticSnapshot{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapSemanticTree, Operation: "observe"}
	}
	if requireFreshSample {
		return observeSemanticAfterAction(probeCtx, observer)
	}
	return observer.ObserveSemantics(probeCtx)
}

func (s *Service) ReadDeviceState(ctx context.Context, deviceID string) (strategy.DeviceState, error) {
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	return s.readDeviceState(ctx, resolved, true)
}

// ReadDeviceStateOnTransport reads only the selected transport. It is for
// latency-sensitive agent turns whose declaration already pins an authorized
// route; broad diagnostic callers should continue to use ReadDeviceState.
func (s *Service) ReadDeviceStateOnTransport(ctx context.Context, deviceID, transport string) (strategy.DeviceState, error) {
	transport = strings.TrimSpace(transport)
	if transport == "" {
		return strategy.DeviceState{}, fmt.Errorf("an exact observed transport is required for hot-path state reads")
	}
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	deviceID = resolved
	record, found := s.devices.Get(deviceID)
	if !found {
		return strategy.DeviceState{}, fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	return observeAttached(ctx, s, record, func() (strategy.DeviceState, error) {
		adapter, ok := s.strategyForFlow(deviceID, transport)
		if !ok {
			return strategy.DeviceState{}, fmt.Errorf("device transport %q unavailable", transport)
		}
		return readTransportState(ctx, adapter, transport)
	})
}

func readTransportState(ctx context.Context, adapter strategy.Strategy, transport string) (strategy.DeviceState, error) {
	reader, ok := adapter.(strategy.StateReader)
	if !ok {
		return strategy.DeviceState{}, &strategy.AvailabilityError{
			Reason:     fmt.Sprintf("selected transport %q does not expose a state reader", transport),
			NextAction: "Use device-wide diagnostics when querying other transports is acceptable.",
		}
	}
	state, err := reader.ReadState(ctx)
	if err != nil {
		return strategy.DeviceState{}, fmt.Errorf("read device state on selected transport %q: %w", transport, err)
	}
	if !hasObservedDeviceState(state) {
		return state, &strategy.AvailabilityError{
			Reason:     fmt.Sprintf("selected transport %q returned no usable state observation", transport),
			NextAction: "Use device-wide diagnostics when querying other transports is acceptable.",
		}
	}
	return state, nil
}

// ReadAgentStateOnTransport uses an adapter's bounded agent snapshot when it
// is available. Other adapter types and entirely uninformative snapshots fall
// back to the existing selected-transport/full-state behavior.
func (s *Service) ReadAgentStateOnTransport(ctx context.Context, deviceID, transport string) (strategy.DeviceState, error) {
	return s.ReadAgentStateFieldsOnTransport(ctx, deviceID, transport, strategy.AllAgentStateFields())
}

// ReadAgentStateFieldsOnTransport requests only a selected, typed subset from
// the pinned route. If the adapter cannot satisfy the requested fields with
// its bounded reader, it may use the full StateReader on that same route; it
// never scans other device transports.
func (s *Service) ReadAgentStateFieldsOnTransport(ctx context.Context, deviceID, transport string, fields []string) (strategy.DeviceState, error) {
	state, _, err := s.readAgentStateFieldsOnTransport(ctx, deviceID, transport, fields)
	return state, err
}

func (s *Service) readAgentStateFieldsOnTransport(ctx context.Context, deviceID, transport string, fields []string) (state strategy.DeviceState, path string, err error) {
	transport = strings.TrimSpace(transport)
	if transport == "" {
		return strategy.DeviceState{}, "", fmt.Errorf("an exact observed transport is required for hot-path agent-state reads")
	}
	record, found := s.devices.Get(deviceID)
	if !found {
		return strategy.DeviceState{}, "", fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	state, err = observeAttached(ctx, s, record, func() (strategy.DeviceState, error) {
		var value strategy.DeviceState
		var readErr error
		value, path, readErr = s.readSelectedAgentState(ctx, deviceID, transport, fields)
		return value, readErr
	})
	return state, path, err
}

func (s *Service) readSelectedAgentState(ctx context.Context, deviceID, transport string, fields []string) (strategy.DeviceState, string, error) {
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return strategy.DeviceState{}, "", fmt.Errorf("device transport %q unavailable", transport)
	}
	if len(fields) == 0 {
		return strategy.DeviceState{}, "not_required", nil
	}
	if reader, ok := adapter.(strategy.AgentStateFieldsReader); ok {
		state, err := reader.ReadAgentStateFields(ctx, append([]string(nil), fields...))
		if err != nil {
			return strategy.DeviceState{}, "agent_fields", fmt.Errorf("read requested agent state fields on %q: %w", transport, err)
		}
		if hasObservedDeviceState(state) {
			return state, "agent_fields", nil
		}
	}
	reader, ok := adapter.(strategy.AgentStateReader)
	if ok {
		state, err := reader.ReadAgentState(ctx)
		if err != nil {
			return strategy.DeviceState{}, "agent_bounded", fmt.Errorf("read bounded agent state on selected transport %q: %w", transport, err)
		}
		if hasObservedDeviceState(state) {
			return state, "agent_bounded", nil
		}
	}
	// A terminal assertion that the bounded reader omitted can be checked with
	// the exact selected route's full StateReader. Cross-transport diagnostics
	// remain an explicit caller choice.
	state, err := readTransportState(ctx, adapter, transport)
	return state, "selected_transport_state", err
}

// readAgentOutcomeState keeps agent turns on the bounded state reader, paying
// for the broader selected-transport diagnostic only when a required typed
// terminal field is missing from that narrow observation.
func (s *Service) readAgentOutcomeState(ctx context.Context, deviceID, transport, foregroundPackage, screenState string) (strategy.DeviceState, error) {
	return s.readAgentOutcomeStateFields(ctx, deviceID, transport, foregroundPackage, screenState, strategy.AllAgentStateFields())
}

func (s *Service) readAgentOutcomeStateFields(ctx context.Context, deviceID, transport, foregroundPackage, screenState string, fields []string) (strategy.DeviceState, error) {
	state, _, err := s.readAgentOutcomeStateFieldsWithPath(ctx, deviceID, transport, foregroundPackage, screenState, fields)
	return state, err
}

func (s *Service) readAgentOutcomeStateFieldsWithPath(ctx context.Context, deviceID, transport, foregroundPackage, screenState string, fields []string) (strategy.DeviceState, string, error) {
	state, path, err := s.readAgentStateFieldsOnTransport(ctx, deviceID, transport, fields)
	if err != nil {
		return state, path, err
	}
	needsForeground := strings.TrimSpace(foregroundPackage) != ""
	needsScreen := strings.TrimSpace(screenState) != ""
	if (needsForeground && (strings.TrimSpace(state.ForegroundPackage) == "" || strings.TrimSpace(state.Unavailable["foreground_package"]) != "")) ||
		(needsScreen && (strings.TrimSpace(state.ScreenState) == "" || strings.TrimSpace(state.Unavailable["screen_state"]) != "")) {
		state, err := s.ReadDeviceStateOnTransport(ctx, deviceID, transport)
		return state, "selected_transport_terminal_readback", err
	}
	return state, path, nil
}

func (s *Service) readDeviceState(ctx context.Context, deviceID string, allowReconnect bool) (strategy.DeviceState, error) {
	record, found := s.devices.Get(deviceID)
	if !found {
		return strategy.DeviceState{}, fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	// A device reachable only through a trusted node is read there: acquire a
	// short observation lease, ask the host node for the state, and decode it.
	// This keeps `device-control device state <id>` working unchanged on a
	// remote device, exactly as capture routes (D-033). A local device, or one
	// without a stable cross-node identity, keeps the in-process path below.
	if node, ok := s.routableRemoteNode(deviceID); ok {
		return s.remoteStateRun(ctx, deviceID, node)
	}
	return observeAttached(ctx, s, record, func() (strategy.DeviceState, error) {
		return s.readDeviceProfiles(ctx, record, allowReconnect)
	})
}

func (s *Service) readDeviceProfiles(ctx context.Context, record devicedomain.Record, allowReconnect bool) (strategy.DeviceState, error) {
	deviceID := record.ID
	profiles := append([]strategy.DeviceTransport(nil), record.Transports...)
	if len(profiles) == 0 {
		name := record.Transport
		if name == "" {
			name = "usb"
		}
		profiles = append(profiles, strategy.DeviceTransport{StrategyID: record.StrategyID, Name: name, Endpoint: record.Endpoint, Health: record.Health, HealthReason: record.HealthReason, Properties: append([]strategy.PropertyDescriptor(nil), record.Properties...)})
	}
	combined := strategy.DeviceState{Properties: map[string]strategy.PropertyValue{}, Unavailable: map[string]string{}, Conflicts: map[string]string{}}
	var readErrors []string
	readCount := 0
	propertySources := map[string]strategy.PropertyDescriptor{}
	for _, profile := range profiles {
		transport := profile.Name
		if transport == "" {
			transport = profile.StrategyID
		}
		candidate, ok := s.strategyForFlow(deviceID, transport)
		if !ok {
			readErrors = append(readErrors, fmt.Sprintf("%s: strategy unavailable", transport))
			continue
		}
		reader, ok := candidate.(strategy.StateReader)
		if !ok {
			readErrors = append(readErrors, fmt.Sprintf("%s: state reader unavailable", transport))
			for _, descriptor := range profile.Properties {
				combined.Unavailable[descriptor.Name] = fmt.Sprintf("transport %s does not expose a state reader", transport)
			}
			continue
		}
		state, err := reader.ReadState(ctx)
		if err != nil {
			readErrors = append(readErrors, fmt.Sprintf("%s: %v", transport, err))
			for _, descriptor := range profile.Properties {
				combined.Unavailable[descriptor.Name] = fmt.Sprintf("transport %s failed: %v", transport, err)
			}
			continue
		}
		if len(state.Unavailable) > 0 && !hasObservedDeviceState(state) {
			readErrors = append(readErrors, fmt.Sprintf("%s: all state probes unavailable", transport))
			continue
		}
		readCount++
		if readCount == 1 {
			combined.AutoRotate = state.AutoRotate
			combined.BatteryLevel = state.BatteryLevel
			combined.Charging = state.Charging
			combined.ThermalStatus = state.ThermalStatus
			combined.DisplayWidth = state.DisplayWidth
			combined.DisplayHeight = state.DisplayHeight
			combined.DisplayDensity = state.DisplayDensity
		}
		// A reachable secondary transport may be the only one able to read a
		// field, for example after a promoted phone switches back to USB. Do
		// not let an empty first observation mask that state.
		mergeKnownString := func(name string, destination *string, value string) {
			if value == "" || value == "unknown" || state.Unavailable[name] != "" {
				return
			}
			if *destination == "" || *destination == "unknown" {
				*destination = value
			}
			delete(combined.Unavailable, name)
		}
		mergeKnownString("foreground_package", &combined.ForegroundPackage, state.ForegroundPackage)
		mergeKnownString("screen_state", &combined.ScreenState, state.ScreenState)
		mergeKnownString("lock_state", &combined.LockState, state.LockState)
		mergeKnownString("orientation", &combined.Orientation, state.Orientation)
		if observed := state.WirelessDebugging; observed != nil {
			delete(combined.Unavailable, "wireless_debugging")
			if combined.WirelessDebugging == nil {
				copy := *observed
				copy.Transport = transport
				combined.WirelessDebugging = &copy
			} else {
				current := combined.WirelessDebugging
				mixed := false
				if current.NativeSupported == nil && observed.NativeSupported != nil {
					current.NativeSupported = observed.NativeSupported
					mixed = true
				}
				if current.NativeEnabled == nil && observed.NativeEnabled != nil {
					current.NativeEnabled = observed.NativeEnabled
					mixed = true
				}
				if current.LegacyTCPEnabled == nil && observed.LegacyTCPEnabled != nil {
					current.LegacyTCPEnabled = observed.LegacyTCPEnabled
					current.LegacyTCPPort = observed.LegacyTCPPort
					mixed = true
				}
				if mixed && current.Transport != transport {
					current.Transport = ""
				}
			}
		}
		if state.DreamState != "" && (combined.DreamState == "" || combined.DreamState == "unknown" && state.DreamState != "unknown") {
			combined.DreamState = state.DreamState
			combined.DreamComponent = state.DreamComponent
			if state.DreamState != "unknown" {
				delete(combined.Unavailable, "dream_state")
			}
		}
		for name, value := range state.Properties {
			candidateDescriptor := descriptorFor(profile.Properties, name)
			currentDescriptor, already := propertySources[name]
			if already {
				if reason, conflict := statePropertyConflict(name, combined.Properties[name], value); conflict {
					combined.Conflicts[name] = reason
				}
			}
			if already && currentDescriptor.StateClass == strategy.StateBearing && candidateDescriptor.StateClass != strategy.StateBearing {
				continue
			}
			current := combined.Properties[name]
			replace := !already || current.Status != strategy.StatusAvailable || (value.Status == strategy.StatusAvailable && value.Confidence > current.Confidence)
			if replace {
				value.Transport = transport
				if value.SourceTransport == "" {
					value.SourceTransport = transport
				}
				if value.StateDomain == "" {
					value.StateDomain = stateDomainFor(transport, name)
				}
				if value.ObservedAt == nil {
					value.ObservedAt = strategy.TimePtr(time.Now().UTC())
				}
				combined.Properties[name] = value
				propertySources[name] = candidateDescriptor
			}
		}
		for name, reason := range state.Unavailable {
			if name == "wireless_debugging" && combined.WirelessDebugging != nil {
				continue
			}
			if (name == "foreground_package" && combined.ForegroundPackage != "") ||
				(name == "screen_state" && combined.ScreenState != "" && combined.ScreenState != "unknown") ||
				(name == "lock_state" && combined.LockState != "" && combined.LockState != "unknown") ||
				(name == "orientation" && combined.Orientation != "" && combined.Orientation != "unknown") {
				continue
			}
			if name == "dream_state" && combined.DreamState != "" && combined.DreamState != "unknown" {
				continue
			}
			if _, available := combined.Properties[name]; !available {
				combined.Unavailable[name] = reason
			}
		}
	}
	if readCount == 0 {
		// A previously verified wireless endpoint may have disconnected while
		// the network was temporarily unreachable. Re-establish identity once
		// before giving up; this retries observation only, never an action.
		if allowReconnect && s.recoverWirelessBeforeUse(ctx, deviceID) {
			return s.readDeviceState(ctx, deviceID, false)
		}
		return combined, &strategy.AvailabilityError{Reason: fmt.Sprintf("no transport could read state for %q: %s", deviceID, strings.Join(readErrors, "; ")), NextAction: "Use a reachable transport that declares state-bearing properties."}
	}
	// The aggregate state is read through every reachable profile, but its
	// transport field describes the identity's selected route. Otherwise a
	// USB-first profile list can report USB after wireless promotion succeeded.
	if combined.WirelessDebugging != nil && strings.TrimSpace(record.Transport) != "" {
		combined.WirelessDebugging.Transport = strings.TrimSpace(record.Transport)
	}
	if len(combined.Unavailable) == 0 {
		combined.Unavailable = nil
	}
	if len(combined.Conflicts) == 0 {
		combined.Conflicts = nil
	}
	return combined, nil
}

func hasObservedDeviceState(state strategy.DeviceState) bool {
	if state.ForegroundPackage != "" || (state.ScreenState != "" && state.ScreenState != "unknown") ||
		(state.LockState != "" && state.LockState != "unknown") || (state.DreamState != "" && state.DreamState != "unknown") ||
		state.Orientation != "" || state.AutoRotate != nil || state.Charging != nil || (state.BatteryLevel != nil && *state.BatteryLevel > 0) ||
		state.ThermalStatus != "" || state.DisplayWidth > 0 || state.DisplayHeight > 0 || state.DisplayDensity > 0 ||
		state.WirelessDebugging != nil {
		return true
	}
	for _, property := range state.Properties {
		if property.Status == strategy.StatusAvailable {
			return true
		}
	}
	return false
}

func statePropertyConflict(name string, current, candidate strategy.PropertyValue) (string, bool) {
	if current.Status != strategy.StatusAvailable || candidate.Status != strategy.StatusAvailable {
		return "", false
	}
	if name == "volume" {
		if current.StateDomain != "" && candidate.StateDomain != "" && current.StateDomain != candidate.StateDomain {
			return fmt.Sprintf("volume domains disagree: %s=%s, %s=%s", current.SourceTransport, current.StateDomain, candidate.SourceTransport, candidate.StateDomain), true
		}
		left, leftOK := stateNumber(current.Value)
		right, rightOK := stateNumber(candidate.Value)
		if leftOK && rightOK && math.Abs(left-right) > 0.05 {
			return fmt.Sprintf("volume observations disagree: %s=%.3f, %s=%.3f", current.SourceTransport, left, candidate.SourceTransport, right), true
		}
	}
	if name == "muted" {
		if current.StateDomain != "" && candidate.StateDomain != "" && current.StateDomain != candidate.StateDomain {
			return fmt.Sprintf("mute domains disagree: %s=%s, %s=%s", current.SourceTransport, current.StateDomain, candidate.SourceTransport, candidate.StateDomain), true
		}
		left, leftOK := current.Value.(bool)
		right, rightOK := candidate.Value.(bool)
		if leftOK && rightOK && left != right {
			return fmt.Sprintf("mute observations disagree: %s=%t, %s=%t", current.SourceTransport, left, candidate.SourceTransport, right), true
		}
	}
	return "", false
}

func stateNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint64:
		return float64(number), true
	default:
		return 0, false
	}
}

func stateDomainFor(transport, property string) string {
	transport = strings.ToLower(strings.TrimSpace(transport))
	property = strings.ToLower(strings.TrimSpace(property))
	if transport == "google-cast" || strings.Contains(transport, "cast") {
		switch property {
		case "volume":
			return "receiver_volume"
		case "muted":
			return "receiver_mute"
		default:
			return "receiver_media"
		}
	}
	return "unknown"
}

func descriptorFor(descriptors []strategy.PropertyDescriptor, name string) strategy.PropertyDescriptor {
	for _, descriptor := range descriptors {
		if descriptor.Name == name {
			return descriptor
		}
	}
	return strategy.PropertyDescriptor{Name: name, StateClass: strategy.StateBearing}
}
