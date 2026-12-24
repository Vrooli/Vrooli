package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func routePolicyTestExperiments() []Experiment {
	return []Experiment{
		routeEvalExperiment("train-linux-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0)),
		routeEvalExperiment("train-linux-firefox", "sample", map[string]string{"platform": "linux", "app": "firefox", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 70, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 95, 200, 0, 0)),
		routeEvalExperiment("holdout-other", "sample", map[string]string{"platform": "windows", "app": "edge", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 10, 100, 0, 0),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 20, 100, 0, 0)),
	}
}

func TestRouteWithPolicySelectsDeployableConfigurationsFromTrainingEvidence(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := routePolicyTestExperiments()
	context := map[string]string{"platform": "linux", "app": "chromium"}

	global, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context,
	})
	require.NoError(t, err)
	require.True(t, global.Routed)
	require.Equal(t, "fast", global.Selected.ID)
	require.Equal(t, "global", global.SelectionSource)
	require.NotNil(t, global.Evidence)
	require.Equal(t, 80.0, *global.Evidence.MetricMedian)

	exact, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyContextExact}, Context: context,
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, exact.Routed)
	require.Equal(t, "model", exact.Selected.ID)
	require.Equal(t, "context-exact", exact.SelectionSource)

	nearest, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyContextNearest}, Context: map[string]string{"platform": "linux", "app": "chromium"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, nearest.Routed)
	require.Equal(t, "model", nearest.Selected.ID)
	require.Equal(t, "context-nearest", nearest.SelectionSource)

	modelKey := configKey(ControllerSpec{Kind: ControllerOllamaBrowser})
	rules, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{ID: "pinned", Kind: RoutePolicyRules, Rules: []RouteRule{
			{When: map[string]string{"platform": "linux"}, ConfigKey: modelKey},
		}},
		Context: context, StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, rules.Routed)
	require.Equal(t, "model", rules.Selected.ID)
	require.Equal(t, "rules", rules.SelectionSource)
	require.NotNil(t, rules.RuleIndex)
	require.Equal(t, 0, *rules.RuleIndex)

	fallback, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{ID: "fallback", Kind: RoutePolicyRules, Rules: []RouteRule{
			{When: map[string]string{"platform": "android"}, ConfigKey: modelKey},
		}},
		Context: context, StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, fallback.Routed)
	require.Equal(t, "rules-fallback", fallback.SelectionSource)
	require.Equal(t, "fast", fallback.Selected.ID)
}

func TestRouteWithPolicyHonoursConstraintsTaskSetAndRefusesOracle(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	catalog.TaskSets = []TaskSet{{
		ID: "sample-holdout", Description: "Sample split", Benchmarks: []string{"sample"},
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
	}}
	require.NoError(t, ValidateCatalog(catalog))
	experiments := routePolicyTestExperiments()
	context := map[string]string{"platform": "linux", "app": "chromium"}

	_, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyOracle}, Context: context,
	})
	require.ErrorContains(t, err, "not deployable")

	constrained, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyContextExact}, Context: context,
		Constraints: RouteConstraints{MaxWallMS: pointer(500)},
	})
	require.NoError(t, err)
	require.True(t, constrained.Routed)
	require.Equal(t, "fast", constrained.Selected.ID)

	noEligible, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context,
		Constraints: RouteConstraints{AllowedKinds: []string{ControllerExternalCommand}},
	})
	require.NoError(t, err)
	require.False(t, noEligible.Routed)
	require.Nil(t, noEligible.Selected)
	require.Contains(t, noEligible.Reason, "no training configuration satisfies")

	taskSetDecision, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context, TaskSetID: "sample-holdout",
	})
	require.NoError(t, err)
	require.True(t, taskSetDecision.Routed)
	require.Equal(t, "fast", taskSetDecision.Selected.ID)

	_, err = RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context,
		TaskSetID: "sample-holdout", StripContextKeys: []string{"split"},
	})
	require.ErrorContains(t, err, "cannot be combined")
	_, err = RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context, TaskSetID: "missing",
	})
	require.ErrorContains(t, err, "unknown task set")
	_, err = RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"": "x"},
	})
	require.ErrorContains(t, err, "context")
	_, err = RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: context,
		Constraints: RouteConstraints{Context: map[string]string{"platform": "linux"}},
	})
	require.ErrorContains(t, err, "must not include context")
	_, err = RouteWithPolicy(catalog, experiments, "missing", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal},
	})
	require.ErrorContains(t, err, "unknown benchmark")

	// Only held-out evidence: training scope leaves nothing to fit.
	holdoutOnly := routeEvalExperiment("holdout", "sample", map[string]string{"split": "holdout"},
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 90, 200, 0, 0))
	_, err = RouteWithPolicy(catalog, []Experiment{holdoutOnly}, "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, TaskSetID: "sample-holdout",
	})
	require.ErrorContains(t, err, "no training experiments")
}

func TestServiceRouteUsingPolicyReadsStoredEvidence(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "route-policy.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	for _, exp := range routePolicyTestExperiments() {
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	decision, err := service.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy:           RoutePolicySpec{Kind: RoutePolicyContextNearest},
		Context:          map[string]string{"platform": "linux", "app": "chromium"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, decision.Routed)
	require.Equal(t, "model", decision.Selected.ID)
	require.False(t, decision.EvaluatedAt.IsZero())
	require.Equal(t, "sample", decision.BenchmarkID)
}
