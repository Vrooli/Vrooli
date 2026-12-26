package control

import (
	"context"
	"maps"
	"slices"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// DeviceSurface is one device's complete operational answer: its identity, each
// transport's declared status, the native flow steps it can execute (with the
// exact gap when the adapter interface is missing), the observation modalities it
// offers (with the gap and the live follow command) and, optionally, a bounded
// current-state read. It composes the operation and observation catalogs so a
// caller learns everything about a target in one read instead of several.
type DeviceSurface struct {
	Device     Device                `json:"device"`
	Transports []TransportSurface    `json:"transports"`
	State      *strategy.DeviceState `json:"state,omitempty"`
	StateError string                `json:"state_error,omitempty"`
	// LiveCDPEndpoint is set when the device has an attached debug-enabled
	// WebView, or a local desktop transport discovers a loopback browser
	// session with remote debugging, whose CDP surface the console and network
	// modalities follow. Its presence means those two modalities are
	// observable here right now.
	LiveCDPEndpoint string `json:"live_cdp_endpoint,omitempty"`
	// RoutePlans is the server-owned ordered transport choice for each standard
	// operation, with the exact reason and next action for every unavailable
	// alternative. Callers render this instead of duplicating transport policy.
	RoutePlans  []strategy.RoutePlan `json:"route_plans,omitempty"`
	NextActions []string             `json:"next_actions,omitempty"`
	// References is the deduplicated union of the transports' declared
	// guidance: the exact docs/skills that explain how to use this device,
	// without loading every transport's documentation up front.
	References []strategy.GuidanceRef `json:"references,omitempty"`
}

// TransportSurface is one transport's projected capability, step and observation
// surface. ExecutableSteps and StepGaps are bound to the adapter when its route
// is loaded, so a missing executor interface is named as precisely as a missing
// capability; otherwise they degrade to the declaration alone.
type TransportSurface struct {
	Transport       string                       `json:"transport"`
	StrategyID      string                       `json:"strategy_id,omitempty"`
	Status          string                       `json:"status"`
	ExecutableSteps []string                     `json:"executable_steps"`
	StepGaps        map[string]string            `json:"step_gaps,omitempty"`
	Operations      []string                     `json:"operations,omitempty"`
	Observations    []strategy.ObservationStatus `json:"observations"`
	Guidance        []strategy.GuidanceRef       `json:"guidance,omitempty"`
	// CaptureProfile is the last measured live-capture profile for this
	// transport, when its adapter can report one. It makes adaptive capture
	// selection and its evidence queryable from the same surface read.
	CaptureProfile *strategy.CaptureProfileMeasurement `json:"capture_profile,omitempty"`
}

// DeviceSurface projects the operation and observation catalogs against one
// known device without probing it. When withState is set it adds a bounded live
// state read and records its error rather than failing the whole read.
func (s *Service) DeviceSurface(ctx context.Context, id string, withState bool) (DeviceSurface, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return DeviceSurface{}, err
	}
	surface := DeviceSurface{Device: device}
	transports := device.Transports
	if len(transports) == 0 {
		transports = []strategy.DeviceTransport{{
			StrategyID: device.StrategyID, Name: device.Transport,
			Health: device.Health, HealthReason: device.HealthReason,
			Capabilities: capabilityMap(device.Capabilities), Properties: device.Properties,
		}}
	}
	actions := map[string]bool{}
	references := map[string]strategy.GuidanceRef{}
	routeTransports := make([]strategy.RouteTransport, 0, len(transports))
	for _, transport := range transports {
		declaration := transportDeclaration(transport)
		view := TransportSurface{
			Transport: transport.Name, StrategyID: transport.StrategyID, Status: declaration.Status,
			ExecutableSteps: strategy.StepKinds(declaration),
			StepGaps:        strategy.StepGaps(declaration),
			Operations:      append([]string(nil), transport.Operations...),
			Observations:    strategy.ObservationStatusesFor(declaration),
			Guidance:        s.strategyGuidance(transport.StrategyID),
		}
		for _, reference := range view.Guidance {
			if _, seen := references[reference.Path]; !seen {
				references[reference.Path] = reference
			}
		}
		// Bind the adapter when its route is loaded, so an interface gap is named
		// exactly. A route that is not currently loadable keeps the declaration-only
		// view rather than failing the whole surface.
		var adapter strategy.Strategy
		if loaded, ok := s.strategyForFlow(id, firstNonEmpty(transport.Name, transport.StrategyID)); ok {
			adapter = loaded
			view.ExecutableSteps = strategy.ExecutableStepKinds(adapter, declaration)
			view.StepGaps = strategy.StepGapsFor(adapter, declaration)
		}
		if reporter, ok := adapter.(strategy.CaptureProfileReporter); ok {
			if measurement, reported := reporter.CaptureProfileStatus(); reported {
				view.CaptureProfile = &measurement
			}
		}
		routeTransports = append(routeTransports, s.routeTransportFor(id, transport, adapter))
		surface.Transports = append(surface.Transports, view)
		if declaration.Status != strategy.StatusAvailable {
			// A transport that is present but unprobed is the common case right
			// after a restart; name the refresh so the gap is actionable.
			actions["Refresh the device's transport inventory (`device-control device discover`, then retry)"] = true
		}
		for _, capability := range declaration.Capabilities {
			if capability.Status != strategy.StatusAvailable && capability.NextAction != "" {
				actions[capability.NextAction] = true
			}
		}
		for _, status := range view.Observations {
			if !status.Available && status.NextAction != "" {
				actions[status.NextAction] = true
			}
		}
	}
	for _, request := range standardRouteRequests {
		if plan, planErr := strategy.PlanRoute(request, routeTransports); planErr == nil {
			surface.RoutePlans = append(surface.RoutePlans, plan)
		}
	}
	// A device-level live surface: an attached WebView or a discovered local
	// desktop browser session makes console and network observable now, so the
	// read names the exact follow instead of leaving them looking unavailable.
	if endpoint, ok := s.activeWebViewCDPEndpoint(id); ok {
		surface.LiveCDPEndpoint = endpoint
		actions["device-control device follow "+id+" --modality console --modality network"] = true
	} else if endpoint, ok := s.localDesktopCDPEndpoint(id); ok {
		surface.LiveCDPEndpoint = endpoint
		actions["device-control device follow "+id+" --modality console --modality network"] = true
	}
	surface.NextActions = slices.Sorted(maps.Keys(actions))
	for _, location := range slices.Sorted(maps.Keys(references)) {
		surface.References = append(surface.References, references[location])
	}
	if withState {
		state, stateErr := s.ReadDeviceState(ctx, id)
		if stateErr != nil {
			surface.StateError = stateErr.Error()
		} else {
			surface.State = &state
		}
	}
	return surface, nil
}
