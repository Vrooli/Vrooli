package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func routeFeedbackTestService(t *testing.T, experiments []Experiment) (*Service, *sql.DB) {
	t.Helper()
	catalog := testCatalog(DirectionHigher, floatPointer(80), 2)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "route-feedback.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	for _, exp := range experiments {
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}
	return NewService(catalog, NewPlaygroundOracle(), nil, db), db
}

func TestRouteFeedbackUpdatesLearnedPolicyAndTracksRegretAcrossRestart(t *testing.T) {
	service, db := routeFeedbackTestService(t, routePolicyTestExperiments())
	request := RoutePolicyRequest{
		Policy:           RoutePolicySpec{Kind: RoutePolicyContextLinUCB, Options: map[string]any{"alpha": 0.0, "ridge": 1.0, "max_features": 16}},
		Context:          map[string]string{"platform": "linux", "app": "firefox"},
		StripContextKeys: []string{"split"},
	}
	decision, err := service.RouteUsingPolicy(context.Background(), "sample", request)
	require.NoError(t, err)
	require.True(t, decision.Routed)
	require.NotEmpty(t, decision.DecisionID)
	require.Equal(t, "fast", decision.Selected.ID)
	require.NotNil(t, decision.Model)
	require.Equal(t, RoutePolicyContextLinUCB, decision.Model.Kind)

	// A persistent decision can be read back for audit before any outcome.
	storedDecision, found, err := service.GetRouteDecision(context.Background(), decision.DecisionID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, decision.SelectedConfigKey, storedDecision.SelectedConfigKey)

	feedback, err := service.RecordRouteFeedback(context.Background(), RouteFeedbackRequest{
		DecisionID: decision.DecisionID,
		Metric:     floatPointer(10),
		Success:    pointerBool(true),
		WallMS:     400,
		Actions:    3,
		Note:       "live firefox regression",
	})
	require.NoError(t, err)
	require.NotEmpty(t, feedback.ID)
	require.Equal(t, decision.DecisionID, feedback.DecisionID)
	require.Equal(t, "sample", feedback.BenchmarkID)
	require.Equal(t, "fast", feedback.Selected.ID)
	require.Equal(t, configKey(ControllerSpec{Kind: ControllerOllamaBrowser}), feedback.BestKnownConfigKey)
	require.NotNil(t, feedback.BestKnownMetric)
	require.Equal(t, 70.0, *feedback.BestKnownMetric)
	require.NotNil(t, feedback.MetricGap)
	require.Equal(t, 60.0, *feedback.MetricGap)
	require.NotNil(t, feedback.RelativeGap)
	require.InDelta(t, 60.0/70.0, *feedback.RelativeGap, 1e-9)
	require.False(t, feedback.Optimal)
	require.InDelta(t, 10.0/70.0, feedback.Reward, 1e-9)
	require.InDelta(t, 60.0/70.0, feedback.Regret, 1e-9)
	require.Equal(t, 1, feedback.ModelVersion)
	require.NotNil(t, feedback.Model)
	require.Equal(t, RoutePolicyContextLinUCB, feedback.Model.Kind)
	require.Equal(t, 3, feedback.Model.Samples)
	require.NotNil(t, feedback.Summary)
	require.Equal(t, 1, feedback.Summary.Observations)
	require.Equal(t, "insufficient", feedback.Summary.Drift)
	require.InDelta(t, 60.0/70.0, feedback.Summary.CumulativeRegret, 1e-9)
	require.NotNil(t, feedback.Summary.LastObservedAt)

	// The learned policy is refitted with the live outcome: fast is now the
	// worse configuration in linux/firefox, so the next route selects model.
	next, err := service.RouteUsingPolicy(context.Background(), "sample", request)
	require.NoError(t, err)
	require.True(t, next.Routed)
	require.Equal(t, "model", next.Selected.ID)
	require.Equal(t, decision.SelectedConfigKey != next.SelectedConfigKey, true)
	require.NotEqual(t, decision.DecisionID, next.DecisionID)

	// Everything survives a service restart against the same database.
	restarted := NewService(service.Catalog, NewPlaygroundOracle(), nil, db)
	got, found, err := restarted.GetRouteFeedback(context.Background(), feedback.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, feedback.ID, got.ID)
	require.Equal(t, 60.0, *got.MetricGap)
	require.Nil(t, got.Summary, "derived summary is not duplicated inside persisted feedback rows")
	state, err := restarted.RouterState(context.Background(), RouteFeedbackStateQuery{BenchmarkID: "sample", PolicyID: RoutePolicyContextLinUCB})
	require.NoError(t, err)
	require.Len(t, state, 1)
	require.Equal(t, 1, state[0].Observations)
	require.Equal(t, 1, state[0].ModelVersion)
	require.NotNil(t, state[0].Model)
	require.NotNil(t, state[0].MeanRegret)
	require.InDelta(t, 60.0/70.0, *state[0].MeanRegret, 1e-9)
	listed, err := restarted.ListRouteFeedback(context.Background(), RouteFeedbackFilter{BenchmarkID: "sample", PolicyID: RoutePolicyContextLinUCB, Limit: 10})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, feedback.ID, listed[0].ID)
	decisions, err := restarted.ListRouteDecisions(context.Background(), "sample", RoutePolicyContextLinUCB, 10)
	require.NoError(t, err)
	require.Len(t, decisions, 2)
}

func pointerBool(value bool) *bool { return &value }

func TestSummarizeRouteFeedbackComputesWindowDrift(t *testing.T) {
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	build := func(regrets []float64) []RouteFeedback {
		items := make([]RouteFeedback, 0, len(regrets))
		for index, regret := range regrets {
			items = append(items, RouteFeedback{
				ID: string(rune('a' + index)), BenchmarkID: "sample", PolicyID: "policy",
				Reward: 1 - regret, Regret: regret, Success: true, Optimal: regret == 0, RecordedAt: base.Add(time.Duration(index) * time.Second),
				MetricGap: floatPointer(regret * 100), RelativeGap: floatPointer(regret),
			})
		}
		return items
	}
	improving := summarizeRouteFeedback(build([]float64{1, 1, 1, 1, 1, 0, 0, 0, 0, 0}), 5)
	require.Equal(t, "improving", improving.Drift)
	require.NotNil(t, improving.RegretDrift)
	require.InDelta(t, -1, *improving.RegretDrift, 1e-9)
	require.InDelta(t, 0, *improving.RecentMeanRegret, 1e-9)
	require.InDelta(t, 1, *improving.PreviousMeanRegret, 1e-9)
	require.InDelta(t, 0.5, *improving.MeanReward, 1e-9)
	require.InDelta(t, 0.5, *improving.MeanRegret, 1e-9)
	require.InDelta(t, 5, improving.CumulativeRegret, 1e-9)
	require.InDelta(t, 0.5, *improving.OptimalRate, 1e-9)

	degrading := summarizeRouteFeedback(build([]float64{0, 0, 0, 0, 0, 1, 1, 1, 1, 1}), 5)
	require.Equal(t, "degrading", degrading.Drift)
	require.InDelta(t, 1, *degrading.RegretDrift, 1e-9)

	stable := summarizeRouteFeedback(build([]float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5}), 5)
	require.Equal(t, "stable", stable.Drift)
	require.InDelta(t, 0, *stable.RegretDrift, 1e-9)

	insufficient := summarizeRouteFeedback(build([]float64{1, 0, 1}), 5)
	require.Equal(t, "insufficient", insufficient.Drift)
	require.Nil(t, insufficient.RegretDrift)
	require.Nil(t, insufficient.RecentMeanRegret)
}

func TestRouteFeedbackValidationAndHeldOutIsolation(t *testing.T) {
	service, _ := routeFeedbackTestService(t, routePolicyTestExperiments())
	decision, err := service.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, decision.DecisionID)

	for _, tc := range []struct {
		name    string
		request RouteFeedbackRequest
		message string
	}{
		{"missing decision", RouteFeedbackRequest{Metric: floatPointer(10)}, "decision_id is required"},
		{"unknown decision", RouteFeedbackRequest{DecisionID: "missing", Metric: floatPointer(10)}, "route decision not found"},
		{"success without metric", RouteFeedbackRequest{DecisionID: decision.DecisionID, Success: pointerBool(true)}, "metric is required"},
		{"neither metric nor success", RouteFeedbackRequest{DecisionID: decision.DecisionID}, "metric or success is required"},
		{"nan metric", RouteFeedbackRequest{DecisionID: decision.DecisionID, Metric: floatPointer(math.NaN())}, "finite number"},
		{"negative wall", RouteFeedbackRequest{DecisionID: decision.DecisionID, Metric: floatPointer(10), WallMS: -1}, "non-negative"},
		{"long note", RouteFeedbackRequest{DecisionID: decision.DecisionID, Metric: floatPointer(10), Note: string(make([]byte, maxRouteFeedbackNoteLength+1))}, "note exceeds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.RecordRouteFeedback(context.Background(), tc.request)
			require.ErrorContains(t, err, tc.message)
		})
	}

	// A failed live outcome records reward 0 / regret 1 without inventing a
	// metric or training evidence.
	failure, err := service.RecordRouteFeedback(context.Background(), RouteFeedbackRequest{
		DecisionID: decision.DecisionID, Success: pointerBool(false), Note: "timed out",
	})
	require.NoError(t, err)
	require.False(t, failure.Success)
	require.Nil(t, failure.ObservedMetric)
	require.Nil(t, failure.MetricGap)
	require.False(t, failure.Optimal)
	require.Equal(t, 0.0, failure.Reward)
	require.Equal(t, 1.0, failure.Regret)

	// Feedback tied to a held-out split is never converted into training
	// evidence, while a live target context receives the task set's train
	// selector so it can join the training split.
	scope := routeTrainingScope{train: map[string]string{"split": "train"}, holdout: map[string]string{"split": "holdout"}}
	feedback := []RouteFeedback{
		{ID: "holdout", BenchmarkID: "sample", TaskSetID: "set", Context: map[string]string{"split": "holdout"},
			Success: true, ObservedMetric: floatPointer(10), Selected: &ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser}},
		{ID: "live", BenchmarkID: "sample", TaskSetID: "set", Context: map[string]string{"platform": "linux"},
			Success: true, ObservedMetric: floatPointer(10), Selected: &ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser}},
		{ID: "other-set", BenchmarkID: "sample", TaskSetID: "other", Context: map[string]string{"platform": "linux"},
			Success: true, ObservedMetric: floatPointer(10), Selected: &ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser}},
	}
	experiments := routeFeedbackExperiments(feedback, "sample", "set", scope)
	require.Len(t, experiments, 1)
	require.Equal(t, "train", experiments[0].Context["split"])
	require.Equal(t, "live", feedback[1].ID)
	require.True(t, experimentMatchesContext(experiments[0], scope.train))
	require.False(t, experimentMatchesContext(experiments[0], scope.holdout))
}
