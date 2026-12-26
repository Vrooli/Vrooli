package benchmarks

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func learnedRouterExperiments() []Experiment {
	return []Experiment{
		routeEvalExperiment("train-linux-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 100, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 70, 100, 0, 0)),
		routeEvalExperiment("train-android-settings", "sample", map[string]string{"platform": "android", "app": "settings", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 40, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 95, 100, 0, 0)),
		routeEvalExperiment("train-macos-safari", "sample", map[string]string{"platform": "macos", "app": "safari", "split": "train"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 30, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 90, 100, 0, 0)),
		routeEvalExperiment("holdout-linux-chromium", "sample", map[string]string{"platform": "linux", "app": "chromium", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 90, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 60, 100, 0, 0)),
		routeEvalExperiment("holdout-android-settings", "sample", map[string]string{"platform": "android", "app": "settings", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 30, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 100, 100, 0, 0)),
		routeEvalExperiment("holdout-macos-safari", "sample", map[string]string{"platform": "macos", "app": "safari", "split": "holdout"},
			routeEvalArm("model", ControllerOllamaBrowser, nil, 20, 500, 300, 3),
			routeEvalArm("fast", ControllerScriptedBrowser, nil, 95, 100, 0, 0)),
	}
}

func TestEvaluateRoutesLearnedTreeAndBanditPolicies(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := learnedRouterExperiments()
	evaluation, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Policies: []RoutePolicySpec{
			{Kind: RoutePolicyGlobal},
			{Kind: RoutePolicyContextTree},
			{ID: "bandit-linear", Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": 0.0, "ridge": 1.0, "max_features": 16}},
			{Kind: RoutePolicyOracle},
		},
	})
	require.NoError(t, err)
	require.Len(t, evaluation.Policies, 4)

	global := routeEvalSummary(evaluation, RoutePolicyGlobal)
	require.Equal(t, 3, global.Summary.Tasks)
	require.Equal(t, 2, global.Summary.OptimalSelections)
	require.Equal(t, "fast", global.Tasks[0].Chosen.ID)
	require.Equal(t, "model", global.Tasks[0].BestKnown.Controller.ID)
	require.Equal(t, 30.0, *global.Tasks[0].MetricGap)
	require.Equal(t, 0.0, *global.Tasks[1].MetricGap)
	require.Equal(t, 0.0, *global.Tasks[2].MetricGap)
	require.Equal(t, 10.0, *global.Summary.MeanMetricGap)
	require.InDelta(t, (30.0/90.0)/3.0, *global.Summary.MeanRelativeGap, 1e-9)

	tree := routeEvalSummary(evaluation, RoutePolicyContextTree)
	require.Equal(t, 3, tree.Summary.Tasks)
	require.Equal(t, 3, tree.Summary.OptimalSelections)
	require.Equal(t, 0.0, *tree.Summary.MeanMetricGap)
	require.Equal(t, "model", tree.Tasks[0].Chosen.ID)
	require.Equal(t, "fast", tree.Tasks[1].Chosen.ID)
	require.Equal(t, "fast", tree.Tasks[2].Chosen.ID)
	require.Equal(t, "context-tree", tree.Tasks[0].SelectionSource)
	require.NotNil(t, tree.Models)
	treeModel := tree.Models["sample"]
	require.NotNil(t, treeModel)
	require.Equal(t, RoutePolicyContextTree, treeModel.Kind)
	require.Equal(t, 3, treeModel.Samples)
	require.Equal(t, 2, treeModel.Candidates)
	require.NotNil(t, treeModel.Depth)
	require.Equal(t, 1, *treeModel.Depth)
	require.NotNil(t, treeModel.Tree)
	require.NotNil(t, treeModel.Tree.Split)
	require.Equal(t, "app", treeModel.Tree.Split.Key)
	require.Equal(t, "chromium", treeModel.Tree.Split.Value)
	require.Equal(t, "model", treeModel.Tree.Left.Controller.ID)
	require.Equal(t, "fast", treeModel.Tree.Right.Controller.ID)

	bandit := routeEvalSummary(evaluation, "bandit-linear")
	require.Equal(t, 3, bandit.Summary.Tasks)
	require.Equal(t, 3, bandit.Summary.OptimalSelections)
	require.Equal(t, 0.0, *bandit.Summary.MeanMetricGap)
	require.Equal(t, "model", bandit.Tasks[0].Chosen.ID)
	require.Equal(t, "fast", bandit.Tasks[1].Chosen.ID)
	require.Equal(t, "fast", bandit.Tasks[2].Chosen.ID)
	require.Equal(t, "context-linucb", bandit.Tasks[0].SelectionSource)
	require.NotNil(t, bandit.Models)
	banditModel := bandit.Models["sample"]
	require.NotNil(t, banditModel)
	require.Equal(t, RoutePolicyContextLinUCB, banditModel.Kind)
	require.Equal(t, 3, banditModel.Samples)
	require.Equal(t, 2, banditModel.Candidates)
	require.Equal(t, 0.0, banditModel.Parameters["alpha"])

	oracle := routeEvalSummary(evaluation, RoutePolicyOracle)
	require.Equal(t, 3, oracle.Summary.OptimalSelections)
	require.Equal(t, 0.0, *oracle.Summary.MeanMetricGap)

	// A tree depth cap of zero degrades to the global training winner.
	capped, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Policies: []RoutePolicySpec{{
			ID: "stump", Kind: RoutePolicyContextTree, Options: map[string]any{"max_depth": 0},
		}},
	})
	require.NoError(t, err)
	stump := routeEvalSummary(capped, "stump")
	require.Equal(t, 2, stump.Summary.OptimalSelections)
	require.NotNil(t, stump.Models["sample"].Depth)
	require.Equal(t, 0, *stump.Models["sample"].Depth)
	require.Equal(t, "fast", stump.Tasks[0].Chosen.ID)

	// Constraints remove the model config from both training candidates and
	// held-out best-known, so the learned policies still route optimally.
	constrained, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
		Constraints:      RouteConstraints{MaxCostMicros: pointer(10)},
		Policies: []RoutePolicySpec{
			{Kind: RoutePolicyContextTree},
			{Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": 0.0}},
		},
	})
	require.NoError(t, err)
	for _, policy := range constrained.Policies {
		require.Equal(t, 0, policy.Summary.ConstraintViolations, policy.PolicyID)
		require.Equal(t, 3, policy.Summary.OptimalSelections, policy.PolicyID)
		for _, task := range policy.Tasks {
			require.Equal(t, "fast", task.Chosen.ID, policy.PolicyID)
			require.Equal(t, "fast", task.BestKnown.Controller.ID, policy.PolicyID)
		}
	}
}

func TestLearnedRouterPolicyValidationAndRuntimeRouting(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := learnedRouterExperiments()

	for _, tc := range []struct {
		name    string
		policy  RoutePolicySpec
		message string
	}{
		{"unknown option", RoutePolicySpec{Kind: RoutePolicyContextTree, Options: map[string]any{"depth": 2}}, "unknown option"},
		{"non-integer depth", RoutePolicySpec{Kind: RoutePolicyContextTree, Options: map[string]any{"max_depth": 1.5}}, "must be an integer"},
		{"depth out of range", RoutePolicySpec{Kind: RoutePolicyContextTree, Options: map[string]any{"max_depth": 9}}, "between 0 and 8"},
		{"alpha negative", RoutePolicySpec{Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": -1}}, "between 0 and 10"},
		{"alpha nan", RoutePolicySpec{Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": "fast"}}, "finite number"},
		{"options on global", RoutePolicySpec{Kind: RoutePolicyGlobal, Options: map[string]any{"alpha": 0.1}}, "does not accept options"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvaluateRoutes(catalog, experiments, RouteEvaluationRequest{
				Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
				StripContextKeys: []string{"split"}, Policies: []RoutePolicySpec{tc.policy},
			})
			require.ErrorContains(t, err, tc.message)
		})
	}

	decision, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy:           RoutePolicySpec{Kind: RoutePolicyContextTree},
		Context:          map[string]string{"platform": "linux", "app": "chromium"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, decision.Routed)
	require.Equal(t, "model", decision.Selected.ID)
	require.Equal(t, "context-tree", decision.SelectionSource)
	require.NotNil(t, decision.Model)
	require.NotNil(t, decision.Model.Tree.Split)

	banditDecision, err := RouteWithPolicy(catalog, experiments, "sample", RoutePolicyRequest{
		Policy:           RoutePolicySpec{Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": 0.0}},
		Context:          map[string]string{"platform": "android", "app": "settings"},
		StripContextKeys: []string{"split"},
	})
	require.NoError(t, err)
	require.True(t, banditDecision.Routed)
	require.Equal(t, "fast", banditDecision.Selected.ID)
	require.Equal(t, "context-linucb", banditDecision.SelectionSource)
	require.NotNil(t, banditDecision.Model)
	require.Equal(t, RoutePolicyContextLinUCB, banditDecision.Model.Kind)
	require.Equal(t, 0.0, banditDecision.Model.Parameters["alpha"])

	taskSetCatalog := catalog
	taskSetCatalog.TaskSets = []TaskSet{{
		ID: "sample-holdout", Description: "Sample split", Benchmarks: []string{"sample"},
		Holdout: map[string]string{"split": "holdout"}, Train: map[string]string{"split": "train"},
		StripContextKeys: []string{"split"},
	}}
	require.NoError(t, ValidateCatalog(taskSetCatalog))
	taskSetDecision, err := RouteWithPolicy(taskSetCatalog, experiments, "sample", RoutePolicyRequest{
		Policy:    RoutePolicySpec{Kind: RoutePolicyContextTree},
		Context:   map[string]string{"platform": "linux", "app": "chromium"},
		TaskSetID: "sample-holdout",
	})
	require.NoError(t, err)
	require.True(t, taskSetDecision.Routed)
	require.Equal(t, "model", taskSetDecision.Selected.ID)
	require.NotNil(t, taskSetDecision.Model)
	require.Equal(t, 3, taskSetDecision.Model.Samples)
}
