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

func routeEvalExperiment(id, benchmarkID string, context map[string]string, arms ...ArmState) Experiment {
	for index := range arms {
		arms[index].BenchmarkID = benchmarkID
	}
	return Experiment{
		ID: id, Status: "completed", Context: context, Request: ExperimentRequest{Context: context},
		Arms: arms,
	}
}

func routeEvalArm(id, kind string, options map[string]any, metric float64, wallMS int64, costMicros int64, inference int) ArmState {
	controller := ControllerSpec{ID: id, Kind: kind, Options: options}
	return ArmState{
		Controller: controller, Status: "stopped", TrialsRun: 1, ValidTrials: 1, PassedTrials: 1,
		MetricMedian: pointer(metric), SuccessRate: pointer(1),
		Trials: []TrialResult{{
			Outcome: OutcomePassed, Metric: pointer(metric), Success: true,
			WallMS: wallMS, Actions: 1, CostMicros: costMicros, InferenceCalls: inference,
		}},
	}
}

func routeEvalSummary(evaluation RouteEvaluation, policyID string) RoutePolicyEvaluation {
	for _, policy := range evaluation.Policies {
		if policy.PolicyID == policyID {
			return policy
		}
	}
	return RoutePolicyEvaluation{}
}

func TestEvaluateRoutesNearestPolicyBeatsGlobalOnHeldOutTasks(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := []Experiment{
		routeEvalExperiment("train-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0)),
		routeEvalExperiment("train-firefox", "sample", map[string]string{"platform": "linux", "app": "firefox", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 70, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 95, 200, 0, 0)),
		routeEvalExperiment("holdout-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 110, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 85, 200, 0, 0)),
		routeEvalExperiment("holdout-firefox", "sample", map[string]string{"platform": "linux", "app": "firefox", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 60, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 100, 200, 0, 0)),
	}
	evaluation, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout:          map[string]string{"split": "holdout"},
		Train:            map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.Equal(t, 2, evaluation.TrainingExperiments, "held-out experiments must never enter training")
	require.Equal(t, 2, evaluation.HoldoutExperiments)
	require.Equal(t, 2, evaluation.Tasks)
	require.Equal(t, map[string]string{"split": "holdout"}, evaluation.Holdout)
	require.Equal(t, []string{"split"}, evaluation.StripContextKeys)

	nearest := routeEvalSummary(evaluation, RoutePolicyContextNearest)
	require.True(t, nearest.Deployable)
	require.Equal(t, 2, nearest.Summary.Tasks)
	require.Equal(t, 2, nearest.Summary.OptimalSelections)
	require.Equal(t, 0.0, *nearest.Summary.MeanMetricGap)
	require.Equal(t, 0.0, *nearest.Summary.MeanRelativeGap)
	require.Equal(t, "context-nearest", nearest.Tasks[0].SelectionSource)
	require.Equal(t, "model", nearest.Tasks[0].Chosen.ID)
	require.Equal(t, "fast", nearest.Tasks[1].Chosen.ID)

	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, 1, global.Summary.OptimalSelections)
	require.Equal(t, "fast", global.Tasks[0].Chosen.ID)
	require.NotNil(t, global.Tasks[0].MetricGap)
	require.Equal(t, 25.0, *global.Tasks[0].MetricGap)
	require.Contains(t, evaluation.Policies[0].Policy.Kind, RoutePolicyGlobal)
}

func TestEvaluateRoutesExcludesHeldOutOutliersFromTraining(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := []Experiment{
		routeEvalExperiment("train", "sample", map[string]string{"split": "train"},
			routeEvalArm("a", ControllerScriptedBrowser, nil, 50, 100, 0, 0),
			routeEvalArm("b", ControllerOllamaBrowser, nil, 40, 900, 0, 1)),
		routeEvalExperiment("holdout", "sample", map[string]string{"split": "holdout"},
			routeEvalArm("a", ControllerScriptedBrowser, nil, 10, 100, 0, 0),
			routeEvalArm("b", ControllerOllamaBrowser, nil, 90, 900, 0, 1)),
		// This outlier matches holdout; if it leaked into training the median
		// for a would rise and global would flip away from a.
		routeEvalExperiment("holdout-outlier", "sample", map[string]string{"platform": "linux", "split": "holdout"},
			routeEvalArm("leaker", ControllerExternalCommand, map[string]any{"command": "/bin/true"}, 500, 10, 0, 0)),
	}
	evaluation, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"}, Policies: []RoutePolicySpec{{Kind: RoutePolicyGlobal}},
	})
	require.NoError(t, err)
	require.Equal(t, 1, evaluation.TrainingExperiments)
	require.Equal(t, 2, evaluation.HoldoutExperiments)
	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, "a", global.Tasks[0].Chosen.ID)
	require.NotEqual(t, "leaker", global.Tasks[0].Chosen.ID)
	require.Equal(t, 80.0, *global.Tasks[0].MetricGap)
}

func TestEvaluateRoutesGlobalExactNearestRulesOracleAndConstraints(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := []Experiment{
		routeEvalExperiment("train-linux-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0)),
		routeEvalExperiment("train-linux-firefox", "sample", map[string]string{"platform": "linux", "app": "firefox", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 70, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 95, 200, 0, 0)),
		routeEvalExperiment("holdout-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 110, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 85, 200, 0, 0)),
		routeEvalExperiment("holdout-firefox", "sample", map[string]string{"platform": "linux", "app": "firefox", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 60, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 100, 200, 0, 0)),
	}
	fastKey := configKey(ControllerSpec{Kind: ControllerScriptedBrowser})
	modelKey := configKey(ControllerSpec{Kind: ControllerOllamaBrowser})
	rules := RoutePolicySpec{
		ID: "rules-chromium", Kind: RoutePolicyRules,
		Rules: []RouteRule{
			{When: map[string]string{"app": "firefox"}, ConfigKey: fastKey},
			{When: map[string]string{"app": "chromium"}, ConfigKey: modelKey},
		},
	}
	evaluation, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout:          map[string]string{"split": "holdout"},
		Train:            map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Policies: []RoutePolicySpec{
			{Kind: RoutePolicyGlobal},
			{Kind: RoutePolicyContextExact},
			{Kind: RoutePolicyContextNearest},
			rules,
			{Kind: RoutePolicyOracle},
		},
	})
	require.NoError(t, err)
	require.Len(t, evaluation.Policies, 5)

	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, 2, global.Summary.Tasks)
	require.Equal(t, 1, global.Summary.OptimalSelections)
	require.Equal(t, 12.5, *global.Summary.MeanMetricGap)
	require.NotNil(t, global.Summary.MeanRelativeGap)
	require.InDelta(t, (25.0/110.0)/2.0, *global.Summary.MeanRelativeGap, 1e-9)
	require.Equal(t, "fast", global.Tasks[0].Chosen.ID)
	require.Equal(t, "model", global.Tasks[0].BestKnown.Controller.ID)
	require.Equal(t, 25.0, *global.Tasks[0].MetricGap)
	require.Equal(t, 0.0, *global.Tasks[1].MetricGap)
	require.True(t, global.Tasks[1].Optimal)

	exact := routeEvalSummary(evaluation, RoutePolicyContextExact)
	require.Equal(t, 2, exact.Summary.OptimalSelections)
	require.Equal(t, "context-exact", exact.Tasks[0].SelectionSource)
	require.Equal(t, "context-exact", exact.Tasks[1].SelectionSource)

	nearest := routeEvalSummary(evaluation, RoutePolicyContextNearest)
	require.Equal(t, 2, nearest.Summary.OptimalSelections)
	require.Equal(t, "context-nearest", nearest.Tasks[0].SelectionSource)

	ruleEval := routeEvalSummary(evaluation, "rules-chromium")
	require.Equal(t, 2, ruleEval.Summary.OptimalSelections)
	require.Equal(t, "rules", ruleEval.Tasks[0].SelectionSource)
	require.NotNil(t, ruleEval.Tasks[0].RuleIndex)
	require.Equal(t, 1, *ruleEval.Tasks[0].RuleIndex)
	require.Equal(t, "model", ruleEval.Tasks[0].Chosen.ID)
	require.Equal(t, "rules", ruleEval.Tasks[1].SelectionSource)
	require.Equal(t, 0, *ruleEval.Tasks[1].RuleIndex)

	oracle := routeEvalSummary(evaluation, RoutePolicyOracle)
	require.False(t, oracle.Deployable)
	require.Equal(t, 2, oracle.Summary.OptimalSelections)
	require.Equal(t, 0.0, *oracle.Summary.MeanMetricGap)

	fallback, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Policies: []RoutePolicySpec{{
			ID: "fallback", Kind: RoutePolicyRules,
			Rules: []RouteRule{{When: map[string]string{"platform": "android"}, ConfigKey: modelKey}},
		}},
	})
	require.NoError(t, err)
	fallbackEval := routeEvalSummary(fallback, "fallback")
	require.Equal(t, "rules-fallback", fallbackEval.Tasks[0].SelectionSource)
	require.Equal(t, "fast", fallbackEval.Tasks[0].Chosen.ID)
	require.Equal(t, 1, fallbackEval.Summary.OptimalSelections)

	constrained, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Constraints:      RouteConstraints{MaxCostMicros: pointer(10)},
		Policies: []RoutePolicySpec{
			{Kind: RoutePolicyGlobal}, {Kind: RoutePolicyContextNearest}, {Kind: RoutePolicyOracle},
		},
	})
	require.NoError(t, err)
	for _, policy := range constrained.Policies {
		require.Equal(t, 0, policy.Summary.ConstraintViolations, policy.PolicyID)
		require.Equal(t, 2, policy.Summary.OptimalSelections, policy.PolicyID)
		for _, task := range policy.Tasks {
			require.Equal(t, "fast", task.Chosen.ID, policy.PolicyID)
			require.Equal(t, "fast", task.BestKnown.Controller.ID, policy.PolicyID)
		}
	}
}

func TestEvaluateRoutesReportsUncoveredUnroutedAndRuleFailures(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	train := routeEvalExperiment("train", "sample", map[string]string{"split": "train"},
		routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 1200, 300, 3),
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0))
	// Holdout task measures only fast, so a global model choice is uncovered.
	holdout := routeEvalExperiment("holdout", "sample", map[string]string{"platform": "linux", "split": "holdout"},
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 90, 200, 0, 0))
	evaluation, err := EvaluateRoutes(catalog, []Experiment{train, holdout}, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Policies: []RoutePolicySpec{
			{Kind: RoutePolicyGlobal},
			{ID: "missing-rule", Kind: RoutePolicyRules, Rules: []RouteRule{{When: map[string]string{"platform": "linux"}, ConfigKey: "does-not-exist"}}},
		},
	})
	require.NoError(t, err)
	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, 1, global.Summary.Uncovered)
	require.Nil(t, global.Tasks[0].MetricGap)
	require.Contains(t, global.Tasks[0].Reason, "not measured on this held-out task")
	missingRule := routeEvalSummary(evaluation, "missing-rule")
	require.Equal(t, 1, missingRule.Summary.Unrouted)
	require.Contains(t, missingRule.Tasks[0].Reason, "not measured in training evidence")

	// A rule selecting a training config that violates the held-out
	// constraints is surfaced as a constraint violation, never optimal.
	holdoutIneligible := routeEvalExperiment("holdout-model", "sample", map[string]string{"platform": "android", "split": "holdout"},
		routeEvalArm("model", ControllerOllamaBrowser, nil, 200, 5000, 900, 5),
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 85, 200, 0, 0))
	modelKey := configKey(ControllerSpec{Kind: ControllerOllamaBrowser})
	evaluation, err = EvaluateRoutes(catalog, []Experiment{train, holdoutIneligible}, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Constraints:      RouteConstraints{MaxWallMS: pointer(500)},
		Policies: []RoutePolicySpec{{
			ID: "model-rule", Kind: RoutePolicyRules,
			Rules: []RouteRule{{When: map[string]string{"platform": "android"}, ConfigKey: modelKey}},
		}},
	})
	require.NoError(t, err)
	rule := routeEvalSummary(evaluation, "model-rule")
	require.Equal(t, 1, rule.Summary.Unrouted, "rule config is ineligible in training evidence under max_wall_ms")
	require.Contains(t, rule.Tasks[0].Reason, "ineligible in training evidence")
	require.Nil(t, rule.Tasks[0].Chosen)

	// Training shows the model within the wall ceiling, but the held-out
	// measurement is slower: nearest selects it, then records a constraint
	// violation instead of scoring an ineligible configuration.
	trainEligible := routeEvalExperiment("train-eligible", "sample", map[string]string{"split": "train"},
		routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 200, 300, 3),
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0))
	evaluation, err = EvaluateRoutes(catalog, []Experiment{trainEligible, holdoutIneligible}, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Constraints:      RouteConstraints{MaxWallMS: pointer(500)},
		Policies:         []RoutePolicySpec{{Kind: RoutePolicyContextNearest}},
	})
	require.NoError(t, err)
	nearest := routeEvalSummary(evaluation, RoutePolicyContextNearest)
	require.Equal(t, 1, nearest.Summary.ConstraintViolations)
	require.Zero(t, nearest.Summary.Scored)
	require.Nil(t, nearest.Tasks[0].MetricGap)
	require.False(t, nearest.Tasks[0].Optimal)
	require.Contains(t, nearest.Tasks[0].Reason, "violates held-out constraints")
}

func TestEvaluateRoutesValidation(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	_, err := EvaluateRoutes(catalog, nil, RouteEvaluationRequest{})
	require.ErrorContains(t, err, "holdout context selector is required")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{TaskSetID: "missing"})
	require.ErrorContains(t, err, "unknown task set")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		TaskSetID: "missing", Holdout: map[string]string{"split": "holdout"},
	})
	require.ErrorContains(t, err, "cannot be combined")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "x"}, Train: map[string]string{"split": "x"},
	})
	require.ErrorContains(t, err, "overlap")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:     map[string]string{"split": "holdout"},
		Constraints: RouteConstraints{Context: map[string]string{"platform": "linux"}},
	})
	require.ErrorContains(t, err, "must not include context")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Benchmarks: []string{"missing"},
	})
	require.ErrorContains(t, err, "unknown benchmark")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:  map[string]string{"split": "holdout"},
		Policies: []RoutePolicySpec{{Kind: "missing"}},
	})
	require.ErrorContains(t, err, "unknown route policy")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:  map[string]string{"split": "holdout"},
		Policies: []RoutePolicySpec{{Kind: RoutePolicyRules}},
	})
	require.ErrorContains(t, err, "requires at least one rule")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:  map[string]string{"split": "holdout"},
		Policies: []RoutePolicySpec{{Kind: RoutePolicyGlobal, Rules: []RouteRule{{When: map[string]string{"a": "b"}, ConfigKey: "x"}}}},
	})
	require.ErrorContains(t, err, "must not declare rules")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:  map[string]string{"split": "holdout"},
		Policies: []RoutePolicySpec{{ID: "same", Kind: RoutePolicyGlobal}, {ID: "same", Kind: RoutePolicyOracle}},
	})
	require.ErrorContains(t, err, "repeated")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout:  map[string]string{"split": "holdout"},
		Policies: []RoutePolicySpec{{Kind: RoutePolicyContextNearest}}, StripContextKeys: []string{""},
	})
	require.ErrorContains(t, err, "strip_context_keys")
	_, err = EvaluateRoutes(catalog, nil, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, StripContextKeys: []string{"split"},
	})
	require.ErrorContains(t, err, "no held-out experiments")

	trainOnly := routeEvalExperiment("train", "sample", map[string]string{"split": "train"},
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 90, 200, 0, 0))
	holdout := routeEvalExperiment("holdout", "sample", map[string]string{"split": "holdout"},
		routeEvalArm("fast", ControllerScriptedBrowser, nil, 90, 200, 0, 0))
	_, err = EvaluateRoutes(catalog, []Experiment{trainOnly, holdout}, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "missing"},
	})
	require.ErrorContains(t, err, "no training experiments")

	noTarget := Catalog{Version: 1, Benchmarks: []Benchmark{{
		ID: "sample", Name: "Sample", Family: FamilyPlayground, Surface: "browser", Level: 2,
		Status: StatusAvailable, Description: "desc", Fixture: "sample", Controller: ControllerScriptedBrowser,
		Metric:   Metric{Name: "score", Unit: "points", Direction: DirectionHigher},
		Protocol: Protocol{Trials: 1, TimeoutMS: 1000, Reset: "page-reload"},
	}}}
	_, err = EvaluateRoutes(noTarget, []Experiment{trainOnly, holdout}, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		Constraints: RouteConstraints{RequireTarget: true},
	})
	require.ErrorContains(t, err, "has no declared target")
}

func TestRouteEvaluationServicePersistsCatalogTaskSetRuns(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	catalog.TaskSets = []TaskSet{{
		ID: "sample-holdout", Description: "Sample split",
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
	}}
	require.NoError(t, ValidateCatalog(catalog))
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "route-eval.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	experiments := []Experiment{
		routeEvalExperiment("train", "sample", map[string]string{"platform": "linux", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 80, 200, 0, 0)),
		routeEvalExperiment("holdout", "sample", map[string]string{"platform": "linux", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 110, 1200, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 85, 200, 0, 0)),
	}
	for _, exp := range experiments {
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	evaluation, err := service.RunRouteEvaluation(context.Background(), RouteEvaluationRequest{TaskSetID: "sample-holdout"})
	require.NoError(t, err)
	require.NotEmpty(t, evaluation.ID)
	require.Equal(t, "catalog", evaluation.Source)
	require.Equal(t, "sample-holdout", evaluation.TaskSetID)
	require.Equal(t, 1, evaluation.TrainingExperiments)
	require.Equal(t, 1, evaluation.HoldoutExperiments)
	require.Equal(t, 1, evaluation.Tasks)
	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, "model", global.Tasks[0].Chosen.ID)
	require.Equal(t, 0.0, *global.Summary.MeanMetricGap)
	oracle := routeEvalSummary(evaluation, RoutePolicyOracle)
	require.Equal(t, 0.0, *oracle.Summary.MeanMetricGap)

	stored, found, err := service.GetRouteEvaluation(context.Background(), evaluation.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, evaluation.ID, stored.ID)
	listed, err := service.ListRouteEvaluations(context.Background(), "sample-holdout", 10)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	other, err := service.ListRouteEvaluations(context.Background(), "other", 10)
	require.NoError(t, err)
	require.Empty(t, other)
	missing, found, err := service.GetRouteEvaluation(context.Background(), "missing")
	require.NoError(t, err)
	require.False(t, found)
	require.Empty(t, missing.ID)

	_, err = service.RunRouteEvaluation(context.Background(), RouteEvaluationRequest{
		TaskSetID: "sample-holdout", Benchmarks: []string{"sample"},
	})
	require.NoError(t, err)
	require.Error(t, ValidateCatalog(Catalog{Version: 1, Benchmarks: catalog.Benchmarks, TaskSets: []TaskSet{{
		ID: "bad", Description: "Bad", Holdout: map[string]string{}, Train: map[string]string{},
	}}}))
}
