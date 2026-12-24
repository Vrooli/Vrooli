package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

func routeExperimentService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "route-experiment.sqlite"))
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	small := 4.0
	large := 128.0
	contextMap := map[string]string{"platform": "linux", "app": "chromium"}
	for _, item := range []struct {
		id       string
		maxMoves int
		metric   float64
	}{
		{"sim-small", 2, small},
		{"sim-large", 100, large},
	} {
		metric := item.metric
		exp := Experiment{
			ID: "seed-" + item.id, Status: "completed", Context: contextMap,
			Request: ExperimentRequest{Context: contextMap},
			Arms: []ArmState{{
				BenchmarkID: "2048", Status: "stopped",
				Controller: ControllerSpec{ID: item.id, Kind: ControllerSimulated, Options: map[string]any{"policy": "heuristic-2048", "max_moves": item.maxMoves, "max_steps": 250}},
				TrialsRun:  1, ValidTrials: 1, PassedTrials: 1, MetricMedian: &metric,
				Trials: []TrialResult{{Outcome: OutcomePassed, Metric: &metric, Success: true}},
			}},
		}
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}
	return service, db
}

func TestApplyRouteDecisionToRequestOwnsBenchmarkControllerAndContext(t *testing.T) {
	service, _ := routeExperimentService(t)
	decision, err := service.RouteUsingPolicy(context.Background(), "2048", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux", "app": "chromium"},
	})
	require.NoError(t, err)
	require.True(t, decision.Routed)

	request := ExperimentRequest{RouteDecisionID: decision.DecisionID, RouteNote: " live benchmark "}
	require.NoError(t, service.applyRouteDecisionToRequest(context.Background(), &request))
	require.Equal(t, []string{"2048"}, request.Benchmarks)
	require.Len(t, request.Controllers, 1)
	require.Equal(t, decision.SelectedConfigKey, configKey(request.Controllers[0]))
	require.Equal(t, decision.Context, request.Context)
	require.Equal(t, decision.DecisionID, request.RouteDecisionID)
	require.Equal(t, "live benchmark", request.RouteNote)

	err = service.applyRouteDecisionToRequest(context.Background(), &ExperimentRequest{RouteDecisionID: "missing"})
	require.ErrorIs(t, err, routecapture.ErrDecisionNotFound)
	require.ErrorContains(t, service.applyRouteDecisionToRequest(context.Background(), &ExperimentRequest{RouteNote: "orphan"}), "route_decision_id")
	require.ErrorContains(t, service.applyRouteDecisionToRequest(context.Background(), &ExperimentRequest{
		RouteDecisionID: decision.DecisionID, Benchmarks: []string{"reaction-time"},
	}), "must target benchmark")
	require.ErrorContains(t, service.applyRouteDecisionToRequest(context.Background(), &ExperimentRequest{
		RouteDecisionID: decision.DecisionID, Controllers: []ControllerSpec{{ID: "other", Kind: ControllerSimulated}},
	}), "omit controllers")
	require.ErrorContains(t, service.applyRouteDecisionToRequest(context.Background(), &ExperimentRequest{
		RouteDecisionID: decision.DecisionID, Context: map[string]string{"platform": "windows"},
	}), "must match decision")
}

func TestRouteBoundExperimentRunsSelectedControllerAndCapturesFeedback(t *testing.T) {
	service, db := routeExperimentService(t)
	decision, err := service.RouteUsingPolicy(context.Background(), "2048", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux", "app": "chromium"},
	})
	require.NoError(t, err)
	require.Equal(t, "sim-large", decision.Selected.ID)

	experiment, err := service.CreateExperiment(context.Background(), "operator", "", ExperimentRequest{
		RouteDecisionID: decision.DecisionID, RouteNote: "automatic benchmark run",
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"2048"}, experiment.Request.Benchmarks)
	require.Len(t, experiment.Arms, 1)
	require.Equal(t, "sim-large", experiment.Arms[0].Controller.ID)

	var final Experiment
	require.Eventually(t, func() bool {
		current, found, getErr := service.GetExperiment(context.Background(), experiment.ID)
		if getErr != nil || !found || current.Status == "running" {
			return false
		}
		final = current
		return current.RouteCapture != nil
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "completed", final.Status, final.Error)
	require.Len(t, final.Arms, 1)
	require.Equal(t, 1, final.Arms[0].TrialsRun)
	require.NotNil(t, final.Arms[0].MetricMedian)
	require.NotNil(t, final.RouteCapture)
	require.Equal(t, decision.DecisionID, final.RouteCapture.DecisionID)
	require.Equal(t, "2048", final.RouteCapture.BenchmarkID)
	require.Equal(t, "benchmark-experiment", final.RouteCapture.Source)
	require.Equal(t, final.ID, final.RouteCapture.SourceID)
	require.Empty(t, final.RouteCapture.Error)
	require.NotEmpty(t, final.RouteCapture.FeedbackID)
	require.NotNil(t, final.RouteCapture.Metric)
	require.Equal(t, *final.Arms[0].MetricMedian, *final.RouteCapture.Metric)

	stored, found, err := service.GetRouteFeedback(context.Background(), final.RouteCapture.FeedbackID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "benchmark-experiment", stored.Source)
	require.Equal(t, final.ID, stored.SourceID)
	require.Equal(t, "automatic benchmark run", stored.Note)
	require.True(t, stored.Success)
	require.NotNil(t, stored.ObservedMetric)
	require.Equal(t, *final.Arms[0].MetricMedian, *stored.ObservedMetric)
	require.GreaterOrEqual(t, stored.Reward, 0.0)
	require.LessOrEqual(t, stored.Reward, 1.0)

	// Only the real experiment was persisted; benchmark-derived feedback must
	// not add a second synthetic experiment to training evidence.
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM device_control_benchmark_experiments WHERE id NOT IN ('seed-sim-small','seed-sim-large')`).Scan(&count))
	require.Equal(t, 1, count)
	state, err := service.RouterState(context.Background(), RouteFeedbackStateQuery{BenchmarkID: "2048", PolicyID: RoutePolicyGlobal})
	require.NoError(t, err)
	require.Len(t, state, 1)
	require.Equal(t, 1, state[0].Observations)
}
