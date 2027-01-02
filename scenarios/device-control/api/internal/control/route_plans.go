package control

import (
	"context"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// standardRouteRequests is the per-device set projected into DeviceSurface.
// Specialized arguments (a key, property, state domain or media action) use
// Service.PlanDeviceRoute and the routes endpoint instead of multiplying rows.
var standardRouteRequests = []strategy.RouteRequest{
	{Operation: strategy.RouteOpFrame},
	{Operation: strategy.RouteOpRecord},
	{Operation: strategy.RouteOpKey},
	{Operation: strategy.RouteOpText},
	{Operation: strategy.RouteOpTap},
	{Operation: strategy.RouteOpSwipe},
	{Operation: strategy.RouteOpNavigate},
	{Operation: strategy.RouteOpMedia},
	{Operation: strategy.RouteOpProperty},
	{Operation: strategy.RouteOpVolume},
	{Operation: strategy.RouteOpScreen},
	{Operation: strategy.RouteOpAppLifecycle},
	{Operation: strategy.RouteOpSemantics},
	{Operation: strategy.RouteOpLogs},
	{Operation: strategy.RouteOpController},
	{Operation: strategy.RouteOpPairing},
}

// routeTransportFor projects one stored transport profile (and its bound
// adapter when loadable) into the route planner's input. Passing nil adapter
// leaves interface checks to the declaration, which is the honest projection
// when the transport cannot be loaded right now.
func (s *Service) routeTransportFor(deviceID string, transport strategy.DeviceTransport, adapter strategy.Strategy) strategy.RouteTransport {
	declaration := transportDeclaration(transport)
	rt := strategy.RouteTransport{
		Name:        firstNonEmpty(transport.Name, transport.StrategyID),
		StrategyID:  transport.StrategyID,
		Health:      transport.Health,
		Reason:      transport.HealthReason,
		Declaration: declaration,
	}
	if s != nil && s.registry != nil {
		if profile, ok := s.registry.Profile(transport.StrategyID); ok {
			rt.Profile = profile
		}
	}
	if adapter != nil {
		rt.StepGaps = strategy.StepGapsFor(adapter, declaration)
		rt.ExecutableSteps = strategy.ExecutableStepKinds(adapter, declaration)
	}
	return rt
}

func (s *Service) routeTransportsFor(device Device) []strategy.RouteTransport {
	transports := device.Transports
	if len(transports) == 0 {
		transports = []strategy.DeviceTransport{{
			StrategyID: device.StrategyID, Name: device.Transport,
			Health: device.Health, HealthReason: device.HealthReason,
			Capabilities: capabilityMap(device.Capabilities), Properties: device.Properties,
		}}
	}
	out := make([]strategy.RouteTransport, 0, len(transports))
	for _, transport := range transports {
		var adapter strategy.Strategy
		if candidate, ok := s.strategyForFlow(device.ID, firstNonEmpty(transport.Name, transport.StrategyID)); ok {
			adapter = candidate
		}
		out = append(out, s.routeTransportFor(device.ID, transport, adapter))
	}
	return out
}

// RoutePlans resolves the standard route operation set for one device. It is a
// pure projection of retained declarations and health; it never probes, takes a
// lease or starts a transport connection.
func (s *Service) RoutePlans(ctx context.Context, id string) ([]strategy.RoutePlan, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return nil, err
	}
	transports := s.routeTransportsFor(device)
	plans := make([]strategy.RoutePlan, 0, len(standardRouteRequests))
	for _, request := range standardRouteRequests {
		plan, planErr := strategy.PlanRoute(request, transports)
		if planErr != nil {
			return nil, planErr
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// PlanDeviceRoute resolves one operation with exact arguments (transport pin,
// key, property, state domain or media action). The returned plan is the
// server-owned routing answer; callers do not re-derive transport policy.
func (s *Service) PlanDeviceRoute(ctx context.Context, id string, request strategy.RouteRequest) (strategy.RoutePlan, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return strategy.RoutePlan{}, err
	}
	request.Operation = strings.TrimSpace(request.Operation)
	return strategy.PlanRoute(request, s.routeTransportsFor(device))
}
