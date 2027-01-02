package strategy_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func routeTV() []strategy.RouteTransport {
	return []strategy.RouteTransport{
		{
			Name: "cast", StrategyID: "google-cast", Health: strategy.StatusAvailable,
			Declaration: strategy.Declaration{
				StrategyID: "google-cast", Status: strategy.StatusAvailable,
				Operations: []string{"volume-set", "mute"},
				Capabilities: map[string]strategy.Capability{
					strategy.CapMedia:      {Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
					strategy.CapProperty:   {Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
					strategy.CapInput:      {Name: strategy.CapInput, Status: strategy.StatusUnavailable, Reason: "Google Cast does not expose directional input", NextAction: "Use Android TV Remote"},
					strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Reason: "Google Cast does not expose a screen capture modality"},
				},
				Properties: []strategy.PropertyDescriptor{
					{Name: "volume", ValueType: "number", Writable: true, StateClass: strategy.StateBearing, StateDomain: "receiver_volume"},
					{Name: "muted", ValueType: "boolean", Writable: true, StateClass: strategy.StateBearing, StateDomain: "receiver_mute"},
				},
			},
		},
		{
			Name: "remote", StrategyID: "android-tv-remote", Health: strategy.StatusAvailable,
			Declaration: strategy.Declaration{
				StrategyID: "android-tv-remote", Status: strategy.StatusAvailable,
				Operations: []string{"play", "pause", "volume-up", "volume-down", "mute"},
				Capabilities: map[string]strategy.Capability{
					strategy.CapInput: {
						Name: strategy.CapInput, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing,
						InputSteps: []string{"key", "text"},
						KeySupport: &strategy.KeySupport{Mode: "exact", Keys: []string{"DPAD_CENTER", "HOME", "BACK"}, AllowsNumeric: true},
					},
					strategy.CapMedia:        {Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing},
					strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Reason: "remote has no capture"},
					strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusUnavailable, Reason: "remote has no view tree"},
				},
			},
		},
		{
			Name: "adb", StrategyID: "android-adb", Health: strategy.StatusAvailable,
			Declaration: strategy.Declaration{
				StrategyID: "android-adb", Status: strategy.StatusAvailable,
				Capabilities: map[string]strategy.Capability{
					strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
					strategy.CapInput: {
						Name: strategy.CapInput, Status: strategy.StatusAvailable,
						InputSteps: append(strategy.TouchInputSteps(), "screen"),
						KeySupport: &strategy.KeySupport{Mode: "any"},
					},
					strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
				},
			},
		},
	}
}

func candidateByTransport(plan strategy.RoutePlan, transport string) strategy.RouteCandidate {
	for _, candidate := range plan.Candidates {
		if candidate.Transport == transport {
			return candidate
		}
	}
	return strategy.RouteCandidate{}
}

func TestPlanRouteSelectsOnlyTheTransportThatCanServeTheOperation(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpFrame}, routeTV())
	require.NoError(t, err)
	require.Equal(t, "adb", plan.Selected)
	require.Equal(t, strategy.RouteAvailable, candidateByTransport(plan, "adb").Status)
	require.Equal(t, strategy.RouteUnavailable, candidateByTransport(plan, "cast").Status)
	require.Contains(t, candidateByTransport(plan, "cast").Reason, "Google Cast does not expose")
	require.Equal(t, strategy.RouteUnavailable, candidateByTransport(plan, "remote").Status)
	require.Contains(t, candidateByTransport(plan, "remote").Reason, "remote has no capture")
	require.Empty(t, plan.NextActions, "a successful route needs no recovery action")
}

func TestPlanRouteRanksStateBearingAndPreservesReasons(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpMedia, MediaAction: "mute"}, routeTV())
	require.NoError(t, err)
	require.Equal(t, "cast", plan.Selected)
	require.Equal(t, "cast", plan.Candidates[0].Transport)
	require.Equal(t, strategy.StateBearing, plan.Candidates[0].StateClass)
	require.Equal(t, "remote", plan.Candidates[1].Transport)
	require.Equal(t, "declared operation mute", plan.Candidates[1].Basis)
}

func TestPlanRouteRefusesAnUnavailableTransportPinWithoutSubstitution(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpMedia, MediaAction: "play", Transport: "cast"}, routeTV())
	require.NoError(t, err)
	require.Empty(t, plan.Selected)
	require.Len(t, plan.Candidates, 1)
	require.Equal(t, "cast", plan.Candidates[0].Transport)
	require.Equal(t, strategy.RouteUnavailable, plan.Candidates[0].Status)
	require.Contains(t, plan.Candidates[0].Reason, "does not declare media operation play")
	require.NotEmpty(t, plan.NextActions)
}

func TestPlanRouteReportsPinnedTransportNotAttached(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpKey, Transport: "missing"}, routeTV())
	require.NoError(t, err)
	require.Empty(t, plan.Selected)
	require.Empty(t, plan.Candidates)
	require.NotEmpty(t, plan.NextActions)
	require.Contains(t, plan.NextActions[0], "not attached")
}

func TestPlanRouteUsesDeclaredKeySupportInsteadOfStrategyIdentity(t *testing.T) {
	tab, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpKey, Key: "KEYCODE_TAB"}, routeTV())
	require.NoError(t, err)
	require.Equal(t, "adb", tab.Selected)
	remote := candidateByTransport(tab, "remote")
	require.Equal(t, strategy.RouteUnavailable, remote.Status)
	require.Contains(t, remote.Reason, "TAB is not accepted")

	center, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpKey, Key: "DPAD_CENTER"}, routeTV())
	require.NoError(t, err)
	require.Equal(t, strategy.RouteAvailable, candidateByTransport(center, "remote").Status)
	require.Equal(t, "remote", center.Selected, "declaration order decides among equally ranked input transports")
}

func TestPlanRouteMatchesPropertyAndStateDomain(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpProperty, Property: "volume", StateDomain: "receiver_volume", Writable: true}, routeTV())
	require.NoError(t, err)
	require.Equal(t, "cast", plan.Selected)
	require.Equal(t, "property volume (receiver_volume)", plan.Candidates[0].Basis)

	physical, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpProperty, Property: "volume", StateDomain: "physical_output"}, routeTV())
	require.NoError(t, err)
	require.Empty(t, physical.Selected)
	require.Contains(t, candidateByTransport(physical, "cast").Reason, "receiver_volume")
}

func TestPlanRouteVolumePrefersWritablePropertyInDomain(t *testing.T) {
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpVolume, MediaAction: "volume-set", StateDomain: "receiver_volume"}, routeTV())
	require.NoError(t, err)
	require.Equal(t, "cast", plan.Selected)
	require.Contains(t, plan.Candidates[0].Basis, "writable property volume")
	require.Equal(t, strategy.RouteUnavailable, candidateByTransport(plan, "remote").Status)
}

func TestPlanRouteUsesBoundStepGapsWhenProvided(t *testing.T) {
	transports := routeTV()
	transports[2].StepGaps = map[string]string{"observe": "Observer interface is missing"}
	transports[2].ExecutableSteps = nil
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: strategy.RouteOpFrame}, transports)
	require.NoError(t, err)
	require.Empty(t, plan.Selected)
	require.Equal(t, "Observer interface is missing", candidateByTransport(plan, "adb").Reason)
}

func TestPlanRouteRejectsUnknownAndAcceptsAliases(t *testing.T) {
	_, err := strategy.PlanRoute(strategy.RouteRequest{Operation: "teleport"}, routeTV())
	require.Error(t, err)
	plan, err := strategy.PlanRoute(strategy.RouteRequest{Operation: "screenshot"}, routeTV())
	require.NoError(t, err)
	require.Equal(t, strategy.RouteOpFrame, plan.Operation)
	require.Equal(t, "adb", plan.Selected)
	require.NotEmpty(t, strategy.RouteOperations())
	require.Contains(t, strategy.RouteOperationNames(), strategy.RouteOpKey)
}
