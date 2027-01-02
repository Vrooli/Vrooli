package benchmarks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

func TestRuntimeFromControllerMapsTypedAgentSessionOptions(t *testing.T) {
	runtime, err := RuntimeFromController(ControllerSpec{
		ID: "live-1", Kind: ControllerAgentSession,
		Options: map[string]any{
			"planning_mode":             "direct",
			"observation_preference":    "semantic-only",
			"max_iterations":            float64(4),
			"max_duration_ms":           30000,
			"planner_timeout_ms":        float64(12000),
			"planner_max_output_tokens": 256,
			"navigation_memory":         "disabled",
			"inference_profile":         "local-first",
		},
	})
	require.NoError(t, err)
	require.Equal(t, routecapture.Runtime{
		PlanningMode: "direct", ObservationPreference: "semantic-only",
		MaxIterations: 4, MaxDurationMS: 30000,
		PlannerTimeoutMS: 12000, PlannerMaxOutputTokens: 256, NavigationMemory: routecapture.NavigationMemoryDisabled,
		InferenceProfile: routecapture.InferenceProfileLocalFirst,
	}, runtime)

	empty, err := RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession})
	require.NoError(t, err)
	require.True(t, empty.IsZero())

	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"planning_mode": "bogus"}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"observation_preference": "bogus"}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"max_iterations": 0}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"max_iterations": 2.5}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"max_duration_ms": "30000"}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"graph": map[string]any{}}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	require.Contains(t, err.Error(), "not a valid live agent graph")
	for _, key := range []string{"model", "provider", "backend", "endpoint"} {
		_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{key: "x"}})
		require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable, key)
		require.Contains(t, err.Error(), "ai-gateway owns provider and model selection", key)
	}
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"navigation_memory": "always"}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"planner_timeout_ms": 99}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"planner_max_output_tokens": 4097}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	_, err = RuntimeFromController(ControllerSpec{Kind: ControllerAgentSession, Options: map[string]any{"inference_profile": "remote-only"}})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
}

func testLiveGraphDocument() map[string]any {
	return map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": "observer.world"},
			map[string]any{"id": "semantics", "type": "observer.semantics", "inputs": []any{"world"}},
			map[string]any{"id": "plan", "type": "policy.semantic", "inputs": []any{"semantics"}, "config": map[string]any{"target": "Settings"}},
			map[string]any{"id": "verify", "type": "verifier.action", "inputs": []any{"plan"}},
		},
	}
}

func TestRuntimeFromControllerAcceptsValidatedLiveGraphRuntime(t *testing.T) {
	runtime, err := RuntimeFromController(ControllerSpec{
		ID: "graph-live", Kind: ControllerAgentSession,
		Options: map[string]any{
			"observation_preference": "semantic-only", "max_iterations": 3,
			"graph": testLiveGraphDocument(),
		},
	})
	require.NoError(t, err)
	require.Equal(t, "semantic-only", runtime.ObservationPreference)
	require.Equal(t, 3, runtime.MaxIterations)
	require.Equal(t, "verify", runtime.Graph["output"])
	require.Len(t, runtime.Graph["nodes"], 4)

	_, err = RuntimeFromController(ControllerSpec{
		ID: "bad-graph", Kind: ControllerAgentSession,
		Options: map[string]any{"graph": map[string]any{
			"output": "verify",
			"nodes": []any{
				map[string]any{"id": "plan", "type": "policy.unknown"},
			},
		}},
	})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	require.Contains(t, err.Error(), "unknown component type")
}

func TestResolveRouteRuntimeMapsSelectedControllerAndRejectsUnsupportedKinds(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := []Experiment{
		routeEvalExperiment("train-live", "sample", map[string]string{"platform": "linux", "split": "train"},
			routeEvalArm("live", ControllerAgentSession, map[string]any{
				"planning_mode": "direct", "observation_preference": "image-first",
				"max_iterations": 5, "max_duration_ms": 45000,
				"planner_timeout_ms": 12000, "planner_max_output_tokens": 320,
				"navigation_memory": "disabled",
			}, 95, 400, 0, 1)),
	}
	dbService, _ := routeFeedbackTestService(t, experiments)
	// The test helper uses its own catalog; adapt the cached test catalog so
	// evidence invalidation and routing see the same benchmark contract.
	dbService.Catalog = catalog

	decision, err := dbService.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, decision.Routed)
	require.Equal(t, "live", decision.Selected.ID)
	require.NotNil(t, decision.Runtime)
	require.Equal(t, "direct", decision.Runtime.PlanningMode)
	require.Empty(t, decision.RuntimeError)

	storedDecision, found, err := dbService.GetRouteDecision(context.Background(), decision.DecisionID)
	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, storedDecision.Runtime)
	require.Equal(t, 5, storedDecision.Runtime.MaxIterations)

	binding, runtime, err := dbService.ResolveRouteRuntime(context.Background(), decision.DecisionID)
	require.NoError(t, err)
	require.Equal(t, decision.DecisionID, binding.DecisionID)
	require.Equal(t, routecapture.Runtime{
		PlanningMode: "direct", ObservationPreference: "image-first",
		MaxIterations: 5, MaxDurationMS: 45000,
		PlannerTimeoutMS: 12000, PlannerMaxOutputTokens: 320,
		NavigationMemory: routecapture.NavigationMemoryDisabled,
	}, runtime)

	// A benchmark-only controller whose selected configuration cannot drive a
	// live agent session fails closed with a typed contract error.
	_, _, err = dbService.ResolveRouteRuntime(context.Background(), "missing")
	require.ErrorIs(t, err, routecapture.ErrDecisionNotFound)

	scriptedService, _ := routeFeedbackTestService(t, routePolicyTestExperiments())
	scripted, err := scriptedService.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, scripted.Routed)
	require.Nil(t, scripted.Runtime)
	require.Contains(t, scripted.RuntimeError, "not deployable to an agent session")
	_, _, err = scriptedService.ResolveRouteRuntime(context.Background(), scripted.DecisionID)
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
	require.Contains(t, err.Error(), "not deployable to an agent session")
}
