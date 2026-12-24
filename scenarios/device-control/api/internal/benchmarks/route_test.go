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
)

func routeTestRecommendation() Recommendation {
	return Recommendation{
		BenchmarkID: "sample",
		Metric:      Metric{Name: "score", Unit: "points", Direction: DirectionHigher, Target: pointer(80)},
		Ranked: []ConfigRecommendation{
			{
				ConfigKey: "best-costly", Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser},
				Trials: 2, MetricMedian: pointer(100), SuccessRate: pointer(1), AvgWallMS: 1200,
				AvgCostMicros: 300, AvgInferenceCalls: 3, MeetsTarget: true,
			},
			{
				ConfigKey: "fast-cheap", Controller: ControllerSpec{ID: "scripted", Kind: ControllerScriptedBrowser},
				Trials: 2, MetricMedian: pointer(80), SuccessRate: pointer(1), AvgWallMS: 200,
				AvgCostMicros: 0, AvgInferenceCalls: 0, MeetsTarget: true,
			},
			{
				ConfigKey: "slow-bad", Controller: ControllerSpec{ID: "slow", Kind: ControllerScriptedBrowser, Options: map[string]any{"poll_ms": 500}},
				Trials: 2, MetricMedian: pointer(50), SuccessRate: pointer(0.5), AvgWallMS: 900,
				AvgCostMicros: 0, AvgInferenceCalls: 0, MeetsTarget: false,
			},
		},
	}
}

func TestRouteRecommendationAppliesHardConstraintsAndReportsGap(t *testing.T) {
	recommendation := routeTestRecommendation()
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	decision := RouteRecommendation(recommendation, RouteConstraints{
		MaxWallMS: pointer(500), MinSuccessRate: pointer(0.9), RequireTarget: true,
	}, at)
	require.True(t, decision.Routed)
	require.NotNil(t, decision.Selected)
	require.Equal(t, "fast-cheap", decision.Selected.ConfigKey)
	require.NotNil(t, decision.BestKnown)
	require.Equal(t, "best-costly", decision.BestKnown.ConfigKey)
	require.Equal(t, 1, decision.Eligible)
	require.Len(t, decision.Rejected, 2)
	require.Equal(t, "best-costly", decision.Rejected[0].ConfigKey)
	require.Contains(t, decision.Rejected[0].Reason, "avg_wall_ms")
	require.Equal(t, "slow-bad", decision.Rejected[1].ConfigKey)
	require.Contains(t, decision.Rejected[1].Reason, "avg_wall_ms")
	require.Contains(t, decision.Rejected[1].Reason, "success_rate")
	require.Contains(t, decision.Rejected[1].Reason, "does_not_meet_target")
	require.NotNil(t, decision.MetricGap)
	require.Equal(t, 20.0, *decision.MetricGap)
	require.NotNil(t, decision.RelativeGap)
	require.InDelta(t, 0.2, *decision.RelativeGap, 1e-9)
	require.Equal(t, at, decision.EvaluatedAt)
}

func TestRouteRecommendationHonoursCostKindAndTargetConstraints(t *testing.T) {
	recommendation := routeTestRecommendation()
	decision := RouteRecommendation(recommendation, RouteConstraints{MaxCostMicros: pointer(10)}, time.Now())
	require.True(t, decision.Routed)
	require.Equal(t, "fast-cheap", decision.Selected.ConfigKey)
	require.Equal(t, 20.0, *decision.MetricGap)

	noModel := RouteRecommendation(recommendation, RouteConstraints{ExcludedKinds: []string{ControllerOllamaBrowser}}, time.Now())
	require.True(t, noModel.Routed)
	require.Equal(t, "fast-cheap", noModel.Selected.ConfigKey)

	onlyModelNoCost := RouteRecommendation(recommendation, RouteConstraints{
		AllowedKinds: []string{ControllerOllamaBrowser}, MaxCostMicros: pointer(10),
	}, time.Now())
	require.False(t, onlyModelNoCost.Routed)
	require.Nil(t, onlyModelNoCost.Selected)
	require.Contains(t, onlyModelNoCost.Reason, "no measured configuration satisfies")
	require.Contains(t, onlyModelNoCost.Rejected[0].Reason, "avg_cost_micros")
	require.Contains(t, onlyModelNoCost.Rejected[1].Reason, "kind_not_allowed")
}

func TestRouteRecommendationHandlesLowerIsBetterAndNoEvidence(t *testing.T) {
	lower := Recommendation{
		BenchmarkID: "latency",
		Metric:      Metric{Name: "reaction_ms", Unit: "ms", Direction: DirectionLower},
		Ranked: []ConfigRecommendation{
			{ConfigKey: "best", Controller: ControllerSpec{ID: "frame", Kind: ControllerScriptedBrowser}, Trials: 1, MetricMedian: pointer(100), SuccessRate: pointer(1), AvgWallMS: 100},
			{ConfigKey: "slow", Controller: ControllerSpec{ID: "oracle", Kind: ControllerScriptedBrowser}, Trials: 1, MetricMedian: pointer(150), SuccessRate: pointer(1), AvgWallMS: 400},
		},
	}
	decision := RouteRecommendation(lower, RouteConstraints{ExcludedKinds: []string{ControllerScriptedBrowser}}, time.Now())
	require.False(t, decision.Routed)
	require.Equal(t, 0, decision.Eligible)

	onlySlow := Recommendation{
		BenchmarkID: "latency", Metric: lower.Metric,
		Ranked: []ConfigRecommendation{lower.Ranked[1]},
	}
	routed := RouteRecommendation(onlySlow, RouteConstraints{}, time.Now())
	require.True(t, routed.Routed)
	require.Equal(t, 0.0, *routed.MetricGap)

	empty := RouteRecommendation(Recommendation{BenchmarkID: "latency", Metric: lower.Metric}, RouteConstraints{}, time.Now())
	require.False(t, empty.Routed)
	require.Contains(t, empty.Reason, "no measured configuration")
}

func TestRouteValidationAndServiceStoredEvidence(t *testing.T) {
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{MaxWallMS: pointer(-1)}), "max_wall_ms")
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{MinSuccessRate: pointer(1.5)}), "min_success_rate")
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{AllowedKinds: []string{"missing"}}), "unknown controller kind")
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{AllowedKinds: []string{""}}), "must not be empty")

	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	service := NewService(catalog, NewPlaygroundOracle(), nil, nil)
	_, err := service.Route(context.Background(), "missing", RouteConstraints{})
	require.ErrorContains(t, err, "unknown benchmark")
	noTargetCatalog := testCatalog(DirectionHigher, nil, 2)
	noTarget := NewService(noTargetCatalog, NewPlaygroundOracle(), nil, nil)
	_, err = noTarget.Route(context.Background(), "sample", RouteConstraints{RequireTarget: true})
	require.ErrorContains(t, err, "has no declared target")

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "route-benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	stored := NewService(catalog, NewPlaygroundOracle(), nil, db)
	experiment := Experiment{
		ID: "exp-routed", Status: "completed",
		Arms: []ArmState{{
			BenchmarkID: "sample", ValidTrials: 2, PassedTrials: 2, MetricMedian: pointer(90),
			Controller: ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser},
			Trials: []TrialResult{
				{Outcome: OutcomePassed, Metric: pointer(90), Success: true, WallMS: 100, Actions: 2},
				{Outcome: OutcomePassed, Metric: pointer(90), Success: true, WallMS: 300, Actions: 2},
			},
		}},
	}
	raw, err := json.Marshal(experiment)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		experiment.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
	require.NoError(t, err)
	decision, err := stored.Route(context.Background(), "sample", RouteConstraints{RequireTarget: true, MaxWallMS: pointer(250)})
	require.NoError(t, err)
	require.True(t, decision.Routed)
	require.Equal(t, "a", decision.Selected.Controller.ID)
	require.Equal(t, 0.0, *decision.MetricGap)
}

func TestRecommendationsAndRoutingScopeEvidenceByContext(t *testing.T) {
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{Context: map[string]string{"": "x"}}), "context")
	require.ErrorContains(t, ValidateRouteConstraints(RouteConstraints{Context: map[string]string{"platform": "linux"}, MaxWallMS: pointer(-1)}), "max_wall_ms")

	catalog := testCatalog(DirectionHigher, pointer(80), 2)
	experiments := []Experiment{
		{
			ID: "linux-model", Status: "completed", Context: map[string]string{"platform": "linux", "app": "chromium"},
			Arms: []ArmState{{
				BenchmarkID: "sample", ValidTrials: 1, PassedTrials: 1, MetricMedian: pointer(100),
				Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser},
				Trials:     []TrialResult{{Outcome: OutcomePassed, Metric: pointer(100), Success: true, WallMS: 500, InferenceCalls: 2}},
			}},
		},
		{
			ID: "android-scripted", Status: "completed", Context: map[string]string{"platform": "android", "app": "settings"},
			Arms: []ArmState{{
				BenchmarkID: "sample", ValidTrials: 1, PassedTrials: 1, MetricMedian: pointer(85),
				Controller: ControllerSpec{ID: "scripted", Kind: ControllerScriptedBrowser},
				Trials:     []TrialResult{{Outcome: OutcomePassed, Metric: pointer(85), Success: true, WallMS: 120}},
			}},
		},
	}
	linux := computeRecommendationsForContext(catalog, experiments, map[string]string{"platform": "linux"})
	require.Len(t, linux["sample"].Ranked, 1)
	require.Equal(t, "model", linux["sample"].Winner.Controller.ID)
	require.Equal(t, 1, linux["sample"].Evidence)
	both := computeRecommendationsForContext(catalog, experiments, map[string]string{"platform": "linux", "app": "chromium"})
	require.Len(t, both["sample"].Ranked, 1)
	none := computeRecommendationsForContext(catalog, experiments, map[string]string{"platform": "windows"})
	require.NotContains(t, none, "sample")

	rawLinux, err := json.Marshal(experiments[0])
	require.NoError(t, err)
	rawAndroid, err := json.Marshal(experiments[1])
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "context-route.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	for _, item := range []struct {
		id  string
		raw []byte
	}{{"linux-model", rawLinux}, {"android-scripted", rawAndroid}} {
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			item.id, "completed", "{}", string(item.raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}
	stored := NewService(catalog, NewPlaygroundOracle(), nil, db)
	scoped, err := stored.Route(context.Background(), "sample", RouteConstraints{Context: map[string]string{"platform": "android"}})
	require.NoError(t, err)
	require.True(t, scoped.Routed)
	require.Equal(t, "scripted", scoped.Selected.Controller.ID)
	require.Equal(t, "android", scoped.Context["platform"])

	missing, err := stored.Route(context.Background(), "sample", RouteConstraints{Context: map[string]string{"platform": "windows"}})
	require.NoError(t, err)
	require.False(t, missing.Routed)
	require.Contains(t, missing.Reason, "in context platform=windows")

	global, err := stored.Recommendations(context.Background())
	require.NoError(t, err)
	require.Len(t, global["sample"].Ranked, 2, "global recommendations still aggregate every context")
}
