package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
)

// routedActuationTTL bounds the node-local session the node mints to apply a
// dispatched actuation whose reach Bridge confirmed (D-034).
const routedActuationTTL = 30 * time.Second

// DirectActuation is the small, lease-owned command surface used by a remote
// control. It intentionally has no flow/evidence fields.
type DirectActuation struct {
	Key       string `json:"key,omitempty"`
	Text      string `json:"text,omitempty"`
	Media     string `json:"media,omitempty"`
	Action    string `json:"action,omitempty"`
	Property  string `json:"property,omitempty"`
	Value     any    `json:"value,omitempty"`
	Transport string `json:"transport,omitempty"`
	Repeat    int    `json:"repeat,omitempty"`
}

const maxDirectActuationRepeat = 10

// ScreenRequest describes explicit outcomes, never a power toggle. Ready means
// awake and unlocked; it does not navigate away from the current application.
type ScreenRequest struct {
	Device        string `json:"device"`
	Actor         string `json:"actor"`
	Operation     string `json:"operation"`
	AuthProfileID string `json:"auth_profile_id,omitempty"`
	Home          bool   `json:"home,omitempty"`
}

type ScreenResult struct {
	DeviceID  string                       `json:"device_id"`
	Transport string                       `json:"transport,omitempty"`
	Operation string                       `json:"operation"`
	Status    string                       `json:"status"`
	Outcomes  []execution.OperationOutcome `json:"outcomes,omitempty"`
	Before    strategy.DeviceState         `json:"before"`
	After     strategy.DeviceState         `json:"after"`
	Detail    string                       `json:"detail,omitempty"`
}

func (s *Service) resolveExactOrUniqueDevice(_ context.Context, selector string) (Device, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return Device{}, fmt.Errorf("device is required")
	}
	// A caller that already selected an inventory row must never fall back
	// to another device whose display name resembles a forgotten identity.
	if id, pinned := strings.CutPrefix(selector, "id:"); pinned {
		record, found := s.devices.Get(id)
		if !found || id == "" {
			return Device{}, fmt.Errorf("selected device identity is no longer known")
		}
		return deviceFromRecord(record), nil
	}
	var matches []Device
	if record, found := s.devices.Get(selector); found {
		// Exact durable identity is already unambiguous. The selected adapter is
		// probed below, so a stale record cannot establish availability.
		matches = append(matches, deviceFromRecord(record))
	} else if named := s.freshDevicesNamed(selector, time.Now().UTC()); len(named) == 1 {
		// A display name that one freshly observed, available identity carries
		// resolves without a full inventory sweep (seconds on a busy host). The
		// route and adapter probes the caller performs next still prove it.
		matches = named
	} else {
		for _, device := range s.StoredDevices() {
			if device.ID == selector {
				matches = []Device{device}
				break
			}
			if strings.EqualFold(device.Name, selector) {
				matches = append(matches, device)
			}
		}
		// A remote dispatch may name the device by its cross-node serial or
		// Bridge attachment id. Accept that only when it identifies exactly one
		// inventory row.
		if len(matches) == 0 && s.devices != nil {
			for _, record := range s.devices.List() {
				if crossNodeIdentityMatches(record, selector) {
					matches = append(matches, deviceFromRecord(record))
				}
			}
		}
	}
	if len(matches) != 1 {
		return Device{}, fmt.Errorf("device selector must identify exactly one available device")
	}
	return matches[0], nil
}

// Screen performs one semantic operation on an exact identity or unique name.
// It keeps the lease through verification, and does not interpret delivery as
// proof of the requested display or authentication state.
func (s *Service) Screen(ctx context.Context, req ScreenRequest) (result ScreenResult, err error) {
	op := strings.ToLower(strings.TrimSpace(req.Operation))
	if op != "wake" && op != "sleep" && op != "ready" {
		return result, fmt.Errorf("operation must be wake, sleep, or ready")
	}
	if req.Home && op != "ready" {
		return result, fmt.Errorf("home is available only with ready")
	}
	device, err := s.resolveExactOrUniqueDevice(ctx, req.Device)
	if err != nil {
		return result, err
	}
	result = ScreenResult{DeviceID: device.ID, Operation: op, Status: "unavailable"}
	actor := firstNonEmpty(strings.TrimSpace(req.Actor), "semantic-screen")
	lease, err := s.AcquireContext(ctx, device.ID, actor, 2*time.Minute)
	if err != nil {
		return result, err
	}
	defer func() {

		if _, releaseErr := s.ReleaseContext(ctx, lease.ID); releaseErr != nil {
			result.Status = "unavailable"
			if err == nil {
				err = fmt.Errorf("screen operation completed but lease release failed: %w", releaseErr)
			} else {
				err = errors.Join(err, fmt.Errorf("lease release failed: %w", releaseErr))
			}
		}
	}()
	opCtx, finish, err := s.registerSessionOperation(ctx, lease, device.ID, time.Until(lease.ExpiresAt))
	if err != nil {
		return result, err
	}
	defer finish()
	profiles := device.Transports
	if len(profiles) == 0 {
		profiles = []strategy.DeviceTransport{{Name: device.Transport}}
	}
	for _, profile := range profiles {
		currentTransport, routeErr := s.requireCurrentEffectRoute(device.ID, profile.Name)
		if routeErr != nil {
			continue
		}
		candidate, ok := s.strategyForFlow(device.ID, currentTransport)
		if !ok {
			continue
		}
		_, canControl := candidate.(strategy.ScreenController)
		_, canRead := candidate.(strategy.StateReader)
		if !canControl || !canRead {
			continue
		}
		decl, probeErr := candidate.Describe(opCtx)
		if probeErr != nil || decl.Capabilities[strategy.CapScreenControl].Status != strategy.StatusAvailable {
			continue
		}
		result.Transport = profile.Name
		return s.applyScreenOperation(opCtx, req, result, lease, candidate, false)
	}
	return result, fmt.Errorf("device has no available, state-readable screen-control transport")
}

// applyScreenOperation implements the same verified screen transition for
// local Screen callers and the workspace's exact, leased Android route.
func (s *Service) applyScreenOperation(ctx context.Context, req ScreenRequest, result ScreenResult, lease Session, selected strategy.Strategy, workspacePrepare bool) (out ScreenResult, err error) {
	deviceID, op, actor := lease.DeviceID, result.Operation, lease.Actor
	screenOutcome := execution.NewOperationOutcome("screen-" + op)
	var readyOutcome *execution.OperationOutcome
	if op == "ready" {
		readyOutcome = ptrOperationOutcome(execution.NewOperationOutcome("ready"))
	}
	var homeOutcome *execution.OperationOutcome
	defer func() {
		if screenOutcome.PostconditionStatus == "not_requested" {
			switch {
			case screenOutcome.ObservationStatus == "unavailable":
				screenOutcome.PostconditionStatus = "unavailable"
			case screenOutcome.ObservationStatus == "matching":
				screenOutcome.PostconditionStatus = "verified"
			case screenOutcome.ObservationStatus == "mismatching":
				screenOutcome.PostconditionStatus = "failed"
			}
		}
		out.Outcomes = append(out.Outcomes, screenOutcome)
		if readyOutcome != nil {
			readyOutcome.ObservationSource = "StateReader"
			readyOutcome.ObservedState = "screen=" + result.After.ScreenState + ";lock=" + result.After.LockState
			switch {
			case result.After.ScreenState == "" || result.After.LockState == "":
				readyOutcome.ObservationStatus = "unavailable"
				readyOutcome.PostconditionStatus = "unavailable"
			case result.After.ScreenState == "on" && result.After.LockState == "unlocked":
				readyOutcome.ObservationStatus = "matching"
				readyOutcome.PostconditionStatus = "verified"
			default:
				readyOutcome.ObservationStatus = "mismatching"
				readyOutcome.PostconditionStatus = "failed"
			}
			out.Outcomes = append(out.Outcomes, *readyOutcome)
		}
		if homeOutcome != nil {
			out.Outcomes = append(out.Outcomes, *homeOutcome)
		}
	}()
	controller := selected.(strategy.ScreenController)
	read, ok := screenStateReader(selected)
	if !ok {
		return result, fmt.Errorf("device has no screen-state reader")
	}
	validate := func() error { return s.ValidateLease(ctx, deviceID, lease.LeaseToken) }
	if workspacePrepare {
		read = func(ctx context.Context) (strategy.DeviceState, error) { return readDeviceTargetScreen(ctx, selected) }
		validate = func() error { return ctx.Err() } // The registered operation holds the exclusive device fence.
	}
	result.Before, err = read(ctx)
	if err != nil {
		return result, fmt.Errorf("read screen state before operation: %w", err)
	}
	if workspacePrepare && !knownDeviceTargetScreen(result.Before) {
		return result, ErrDeviceTargetUnavailable
	}
	want := "on"
	if op == "sleep" {
		want = "off"
	}
	var commandErr error
	if result.Before.ScreenState != want {
		if err = validate(); err != nil {
			return result, err
		}
		commandErr = controller.SetScreenState(ctx, want)
		if commandErr != nil {
			screenOutcome.DispatchStatus = "adapter_error"
		} else {
			screenOutcome.DispatchStatus = "acknowledged"
		}
		audit := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: result.Transport, LeaseID: lease.ID, Verb: "screen-" + op, Outcome: "success", CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true}
		if commandErr != nil {
			audit.Outcome = "failed"
		}
		s.journal.Append(ctx, audit)
	}
	var verifyErr error
	result.After, err, verifyErr = waitForScreenState(ctx, read, want)
	recordScreenObservation(&screenOutcome, result.After, want, err, "StateReader")
	if verifyErr != nil {
		if commandErr != nil {
			return result, fmt.Errorf("screen command failed and screen %s was not verified: %w", want, commandErr)
		}
		return result, verifyErr
	}
	if op == "ready" {
		if result.After.LockState == "locked" && req.AuthProfileID == "" {
			dismisser, supported := selected.(strategy.KeyguardDismisser)
			if supported {
				if err = validate(); err != nil {
					return result, err
				}
				err = dismisser.DismissKeyguard(ctx)
				audit := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: result.Transport, LeaseID: lease.ID, Verb: "dismiss-keyguard", Outcome: "success", CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true}
				if err != nil {
					audit.Outcome = "failed"
				}
				s.journal.Append(ctx, audit)
				if err != nil {
					return result, fmt.Errorf("keyguard dismissal failed: %w", err)
				}
				for attempt := 0; attempt < 5; attempt++ {
					result.After, err = read(ctx)
					if err != nil {
						return result, err
					}
					if result.After.LockState == "unlocked" {
						break
					}
					if attempt == 4 {
						break
					}
					select {
					case <-ctx.Done():
						return result, ctx.Err()
					case <-time.After(500 * time.Millisecond):
					}
				}
			}
		}
		profileID := req.AuthProfileID
		if result.After.LockState == "locked" && profileID == "" && !workspacePrepare && s.auth != nil {
			// A swipe did not unlock it: use the device's own active profile so
			// every one-call verb unlocks transparently. A profile whose last
			// attempt was wrong is never retried automatically.
			if candidate, reason := authdomain.UnlockCandidate(s.auth.List(ctx), deviceID); reason == "" {
				profileID = candidate.ID
			}
		}
		if result.After.LockState == "locked" && profileID != "" {
			var unlock authdomain.UnlockResponse
			var unlockErr error
			if workspacePrepare {
				if err := validate(); err != nil {
					return result, err
				}
				if s.deviceTargetPrepareProfile(ctx, deviceID) != profileID {
					return result, ErrDeviceTargetUnavailable
				}
				unlock, unlockErr = s.unlockDeviceOnAdapter(ctx, profileID, deviceID, actor, lease, result.After, selected, read)
			} else {
				unlock, unlockErr = s.UnlockDevice(ctx, profileID, deviceID, actor, lease.LeaseToken)
			}
			if unlockErr != nil {
				return result, unlockErr
			}
			if unlock.Outcome != authdomain.OutcomeUnlocked && unlock.Outcome != authdomain.OutcomeAlreadyUnlocked {
				return result, fmt.Errorf("unlock was not verified: %s", unlock.Outcome)
			}
			result.After, err = read(ctx)
			if err != nil {
				return result, err
			}
		}
		if result.After.ScreenState != "on" || result.After.LockState != "unlocked" {
			return result, fmt.Errorf("ready requires a verified awake and unlocked device; screen=%q lock=%q", result.After.ScreenState, result.After.LockState)
		}
		if req.Home {
			homeOutcome = ptrOperationOutcome(execution.NewOperationOutcome("home"))
			navigator, supported := selected.(strategy.HomeNavigator)
			if !supported {
				return result, fmt.Errorf("selected transport does not support the Home action")
			}
			expected := ""
			if inspector, ok := selected.(strategy.Inspector); ok {
				if info, inspectErr := inspector.Inspect(ctx); inspectErr == nil {
					expected, _, _ = strings.Cut(info.HomeComponent, "/")
				}
			}
			if err = validate(); err != nil {
				return result, err
			}
			err = navigator.GoHome(ctx)
			homeErr := err
			if homeErr != nil {
				homeOutcome.DispatchStatus = "adapter_error"
			} else {
				homeOutcome.DispatchStatus = "acknowledged"
			}
			homeOutcome.ObservationStatus = "unavailable"
			audit := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: result.Transport, LeaseID: lease.ID, Verb: "navigate-home", Outcome: "success", CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true}
			if homeErr != nil {
				audit.Outcome = "failed"
			}
			s.journal.Append(ctx, audit)
			for attempt := 0; attempt < 5; attempt++ {
				result.After, err = read(ctx)
				homeOutcome.ObservationSource = "StateReader"
				homeOutcome.ObservedState = result.After.ForegroundPackage
				if err != nil {
					homeOutcome.ObservationStatus = "unavailable"
					homeOutcome.PostconditionStatus = "unavailable"
					return result, err
				}
				homeOutcome.ObservationStatus = "mismatching"
				homeOutcome.PostconditionStatus = "failed"
				if expected != "" && result.After.ForegroundPackage == expected && result.After.ScreenState == "on" && result.After.LockState == "unlocked" {
					homeOutcome.ObservationStatus = "matching"
					homeOutcome.PostconditionStatus = "verified"
					if homeErr != nil {
						result.Status = "verified"
						result.Detail = fmt.Sprintf("Home foreground is currently verified, but command acceptance is uncertain because the adapter returned: %v", homeErr)
						return result, nil
					}
					break
				}
				if attempt == 4 {
					homeOutcome.ObservationStatus = "mismatching"
					if expected == "" {
						homeOutcome.ObservationStatus = "unavailable"
						homeOutcome.PostconditionStatus = "unavailable"
					} else {
						homeOutcome.PostconditionStatus = "failed"
					}
					result.Status = "unverified"
					result.Detail = "Home was requested, but the default Home foreground was not verified; an override may be active."
					if homeErr != nil {
						result.Detail = fmt.Sprintf("%s Adapter acceptance is uncertain: %v", result.Detail, homeErr)
					}
					return result, nil
				}
				select {
				case <-ctx.Done():
					return result, ctx.Err()
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
	}
	result.Status = "verified"
	result.Detail = "Device-reported screen state verified; physical panel output may require independent confirmation."
	if commandErr != nil {
		result.Detail = fmt.Sprintf("%s The adapter reported a command error, but a fresh device-state read verified the requested screen state: %v.", result.Detail, commandErr)
	}
	return result, nil
}

func ptrOperationOutcome(outcome execution.OperationOutcome) *execution.OperationOutcome {
	return &outcome
}

func screenReadbackOutcome(state, want string, readErr error) string {
	if readErr != nil || (state != "on" && state != "off") {
		return "unavailable"
	}
	if state == want {
		return "matching"
	}
	return "mismatching"
}

func (s *Service) ActuateDevice(ctx context.Context, deviceID, actor, leaseToken string, request DirectActuation) (Audit, error) {
	if strings.TrimSpace(leaseToken) == "" {
		return Audit{}, fmt.Errorf("direct actuation requires a lease")
	}
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return Audit{}, err
	}
	deviceID = resolved
	if s.remoteOperationTarget(deviceID) {
		return s.RemoteActuate(ctx, deviceID, actor, leaseToken, request)
	}
	session, release, _, err := s.sessionForRoutedOperation(ctx, deviceID, actor, leaseToken, routedActuationTTL)
	if err != nil {
		return Audit{}, err
	}
	defer release()
	return s.actuate(ctx, session, actor, request)
}

func (s *Service) actuate(ctx context.Context, session Session, actor string, request DirectActuation) (Audit, error) {
	deviceID := session.DeviceID
	operationCtx, finish, err := s.registerSessionOperation(ctx, session, deviceID, 30*time.Second)
	if err != nil {
		return Audit{}, err
	}
	defer finish()
	if err := authorizeAgentRunOperation(operationCtx); err != nil {
		return Audit{}, err
	}
	if _, _, err := s.requireCurrentDeviceObservation(deviceID); err != nil {
		return Audit{}, err
	}
	deviceRecord, recordFound := s.devices.Get(deviceID)
	if strings.TrimSpace(request.Transport) == "" {
		request.Transport = s.transportForDirectActuation(deviceID, request)
		if request.Transport == "" && recordFound && len(deviceRecord.Transports) > 0 {
			return Audit{}, fmt.Errorf("device %q has no available transport for the requested direct-actuation capability", deviceID)
		}
	}
	resolvedTransport, err := s.requireCurrentEffectRoute(deviceID, request.Transport)
	if err != nil {
		return Audit{}, err
	}
	request.Transport = resolvedTransport
	if recordFound && len(deviceRecord.Transports) > 0 {
		if strings.TrimSpace(request.Transport) == "" {
			return Audit{}, fmt.Errorf("device %q has no available transport for the requested direct-actuation capability", deviceID)
		}
		profile, found := findTransportProfile(deviceRecord.Transports, request.Transport)
		if !found || !profileAvailable(profile) {
			return Audit{}, fmt.Errorf("transport %q is unavailable for direct actuation on device %q", request.Transport, deviceID)
		}
		capability, found := profile.Capabilities[directActuationCapability(request)]
		if !found || capability.Status != strategy.StatusAvailable || !declaresDirectAction(profile, request) {
			return Audit{}, fmt.Errorf("transport %q does not currently prove capability %q for device %q", request.Transport, directActuationCapability(request), deviceID)
		}
	}
	if isDeviceTargetActor(session.Actor) && localAndroidTarget(deviceRecord) && (request.Key != "" || request.Text != "") {
		if err := s.requireTargetInputScreen(operationCtx, session); err != nil {
			return Audit{}, err
		}
	}
	adapter, ok, err := s.leasedEffectStrategy(operationCtx, session, deviceID, request.Transport)
	if err != nil {
		return Audit{}, err
	}
	if !ok {
		return Audit{}, fmt.Errorf("transport %q is unavailable for device %q", request.Transport, deviceID)
	}
	transport := strings.TrimSpace(request.Transport)
	if transport == "" {
		if record, found := s.devices.Get(deviceID); found {
			transport = strings.TrimSpace(record.Transport)
		}
	}
	if transport == "" {
		transport = "usb"
	}
	inputRequested := request.Key != "" || request.Text != ""
	mediaAction := strings.TrimSpace(request.Media)
	if mediaAction == "" {
		mediaAction = strings.TrimSpace(request.Action)
	}
	requested := 0
	if inputRequested {
		requested++
	}
	if request.Property != "" {
		requested++
	}
	if mediaAction != "" {
		requested++
	}
	if requested != 1 {
		return Audit{}, fmt.Errorf("direct actuation requires exactly one of key/text, media, or property")
	}
	if request.Key != "" && request.Text != "" {
		return Audit{}, fmt.Errorf("direct actuation key and text cannot be combined")
	}
	repeat := request.Repeat
	if repeat == 0 {
		repeat = 1
	}
	if repeat < 1 || repeat > maxDirectActuationRepeat {
		return Audit{}, fmt.Errorf("repeat must be between 1 and %d", maxDirectActuationRepeat)
	}
	if request.Key == "" && repeat != 1 {
		return Audit{}, fmt.Errorf("repeat is supported only for key actuation")
	}
	causationID := uuid.NewString()
	s.mu.Lock()
	s.actuationCauses[deviceID] = actuationCause{id: causationID, createdAt: time.Now()}
	s.mu.Unlock()
	if inputRequested {
		input, ok := adapter.(strategy.InputActuator)
		if !ok {
			return Audit{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapInput, Operation: "direct actuation"}
		}
		for i := 0; i < repeat && err == nil; i++ {
			if i > 0 {
				if err = s.checkLeaseAttachment(operationCtx, session); err != nil {
					break
				}
			}
			if err = operationCtx.Err(); err == nil {
				err = input.Actuate(operationCtx, strategy.Actuation{Key: keyEvent(request.Key), Text: request.Text, CausationID: causationID})
			}
		}
	} else if request.Property != "" {
		property, ok := adapter.(strategy.PropertyActuator)
		if !ok {
			return Audit{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapProperty, Operation: "direct property actuation"}
		}
		err = property.SetProperty(operationCtx, strategy.PropertySet{Name: request.Property, Value: request.Value, CausationID: causationID})
	} else if mediaAction != "" {
		media, ok := adapter.(strategy.MediaController)
		if !ok {
			return Audit{}, &strategy.UnsupportedCapabilityError{Capability: strategy.CapMedia, Operation: "direct media actuation"}
		}
		err = media.ControlMedia(operationCtx, strategy.MediaCommand{Action: mediaAction, Value: request.Value, CausationID: causationID})
	} else {
		return Audit{}, fmt.Errorf("direct actuation requires key, text, property, or action")
	}
	outcome := "success"
	if err != nil {
		outcome = "failed"
	}
	record := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: transport, CausationID: causationID, LeaseID: session.ID, Verb: "direct-actuation", Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true, EvidenceBacked: false}
	// A command failure is still an interactive actuation attempt and must be
	// auditable. It remains explicitly non-evidence-backed; only flow runs
	// create reproducible evidence.
	s.journal.Append(ctx, record)
	return record, err
}

func directActuationCapability(request DirectActuation) string {
	if request.Key != "" || request.Text != "" {
		return strategy.CapInput
	}
	if request.Property != "" {
		return strategy.CapProperty
	}
	return strategy.CapMedia
}

func findTransportProfile(profiles []strategy.DeviceTransport, requested string) (strategy.DeviceTransport, bool) {
	requested = strings.ToLower(strings.TrimSpace(requested))
	for _, profile := range profiles {
		if requested == strings.ToLower(strings.TrimSpace(profile.Name)) || requested == strings.ToLower(strings.TrimSpace(profile.StrategyID)) {
			return profile, true
		}
	}
	return strategy.DeviceTransport{}, false
}

func keyEvent(key string) *strategy.KeyEvent {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	return &strategy.KeyEvent{Kind: "press", Key: key}
}

// Both automatic and explicit transport selection must match the operation
// advertised by the current profile. A Cast receiver with volume control does
// not own playback on a separate Android TV Remote transport.
func declaresDirectAction(profile strategy.DeviceTransport, request DirectActuation) bool {
	if property := strings.TrimSpace(request.Property); property != "" {
		return profileHasWritableProperty(profile, property)
	}
	if operation := strings.TrimSpace(firstNonEmpty(request.Media, request.Action)); operation != "" {
		return slices.Contains(profile.Operations, operation)
	}
	return true
}

// directActuationRouteRequest maps one direct command to the shared route
// vocabulary. The route planner owns transport ordering; this function only
// names the operation and its arguments.
func directActuationRouteRequest(request DirectActuation) strategy.RouteRequest {
	if property := strings.TrimSpace(request.Property); property != "" {
		return strategy.RouteRequest{Operation: strategy.RouteOpProperty, Property: property, Writable: true}
	}
	if key := strings.TrimSpace(request.Key); key != "" {
		return strategy.RouteRequest{Operation: strategy.RouteOpKey, Key: key}
	}
	if request.Text != "" {
		return strategy.RouteRequest{Operation: strategy.RouteOpText}
	}
	return strategy.RouteRequest{Operation: strategy.RouteOpMedia, MediaAction: strings.TrimSpace(firstNonEmpty(request.Media, request.Action))}
}

func (s *Service) transportForDirectActuation(deviceID string, request DirectActuation) string {
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return ""
	}
	now := time.Now().UTC()
	profiles := map[string]strategy.DeviceTransport{}
	var transports []strategy.RouteTransport
	for _, profile := range record.Transports {
		if !profileAvailable(profile) || !declaresDirectAction(profile, request) {
			continue
		}
		observedAt := record.ObservedAt
		if profile.ObservedAt != nil {
			observedAt = *profile.ObservedAt
		}
		if !recentRouteObservation(observedAt, now) {
			continue
		}
		candidate, candidateOK := s.strategyForFlow(deviceID, profile.Name)
		if !candidateOK {
			continue
		}
		profiles[profile.Name] = profile
		transports = append(transports, s.routeTransportFor(deviceID, profile, candidate))
	}
	plan, err := strategy.PlanRoute(directActuationRouteRequest(request), transports)
	if err != nil {
		return ""
	}
	mediaAction := strings.TrimSpace(firstNonEmpty(request.Media, request.Action))
	for _, candidate := range plan.Candidates {
		if candidate.Status != strategy.RouteAvailable {
			continue
		}
		profile, found := profiles[candidate.Transport]
		if !found {
			continue
		}
		adapter, ok := s.strategyForFlow(deviceID, profile.Name)
		if !ok {
			continue
		}
		if request.Property != "" {
			if _, ok := adapter.(strategy.PropertyActuator); ok && profile.Capabilities[strategy.CapProperty].Status == strategy.StatusAvailable {
				return profile.Name
			}
		}
		if request.Key != "" || request.Text != "" {
			if _, ok := adapter.(strategy.InputActuator); ok && profile.Capabilities[strategy.CapInput].Status == strategy.StatusAvailable {
				return profile.Name
			}
		}
		if mediaAction != "" {
			if _, ok := adapter.(strategy.MediaController); ok && profile.Capabilities[strategy.CapMedia].Status == strategy.StatusAvailable {
				return profile.Name
			}
		}
	}
	return ""
}

// freshNameWindow bounds how old an observation may be to resolve a display
// name without re-running inventory.
const freshNameWindow = 2 * time.Minute

// freshDevicesNamed returns identities named name (case-insensitive) that were
// observed available within freshNameWindow.
func (s *Service) freshDevicesNamed(name string, now time.Time) []Device {
	var matches []Device
	for _, record := range s.devices.List() {
		if record.Name == "" || !strings.EqualFold(record.Name, name) {
			continue
		}
		if record.Kind != "physical" && record.Kind != "emulator" && record.Kind != "desktop" {
			continue
		}
		if record.Health != strategy.StatusAvailable || now.Sub(record.ObservedAt) > freshNameWindow {
			continue
		}
		matches = append(matches, deviceFromRecord(record))
	}
	return matches
}
