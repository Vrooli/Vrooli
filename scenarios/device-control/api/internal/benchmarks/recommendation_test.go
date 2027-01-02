package benchmarks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecommendationsAggregateTrialsFailuresAndPickBestMeasuredConfiguration(t *testing.T) {
	catalog := testCatalog(DirectionHigher, pointer(80), 3)
	exp1 := Experiment{
		ID: "exp-1", Status: "completed",
		Arms: []ArmState{{
			BenchmarkID: "sample", ValidTrials: 2, PassedTrials: 2, MetricMedian: pointer(100),
			Controller: ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "oracle"}},
			Trials: []TrialResult{
				{Outcome: OutcomePassed, Metric: pointer(100), Success: true, WallMS: 100, Actions: 2},
				{Outcome: OutcomeFailed, Metric: pointer(80), Success: false, WallMS: 100, Actions: 2},
			},
		}, {
			BenchmarkID: "sample", ValidTrials: 1, PassedTrials: 1, MetricMedian: pointer(90),
			Controller: ControllerSpec{ID: "b", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame"}},
			Trials: []TrialResult{
				{Outcome: OutcomePassed, Metric: pointer(90), Success: true, WallMS: 300, Actions: 4},
			},
		}},
	}
	exp2 := Experiment{
		ID: "exp-2", Status: "completed",
		Arms: []ArmState{{
			BenchmarkID: "sample", ValidTrials: 1, PassedTrials: 1, MetricMedian: pointer(100),
			Controller: ControllerSpec{ID: "a2", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "oracle"}},
			Trials: []TrialResult{
				{Outcome: OutcomePassed, Metric: pointer(100), Success: true, WallMS: 100, Actions: 2},
			},
		}},
	}
	recs := computeRecommendations(catalog, []Experiment{exp1, exp2})
	rec, ok := recs["sample"]
	require.True(t, ok)
	require.Len(t, rec.Ranked, 2, "same configuration with different ids aggregates by kind/options")
	require.NotNil(t, rec.Winner)
	require.Equal(t, "a", rec.Winner.Controller.ID)
	require.Equal(t, 2, rec.Winner.Experiments)
	require.Equal(t, 3, rec.Winner.Trials)
	require.Equal(t, 2, rec.Winner.PassedTrials)
	require.NotNil(t, rec.Winner.SuccessRate)
	require.InDelta(t, 2.0/3.0, *rec.Winner.SuccessRate, 1e-9)
	require.NotNil(t, rec.Winner.MetricMedian)
	require.Equal(t, 100.0, *rec.Winner.MetricMedian)
	require.True(t, rec.Winner.MeetsTarget)
	require.Equal(t, 2, rec.Evidence)
}

func TestRecommendationsExcludeUnmeasuredArmsAndServiceReadsStoredExperiments(t *testing.T) {
	require.Empty(t, computeRecommendations(testCatalog(DirectionHigher, nil, 1), []Experiment{{
		ID: "e", Status: "completed", Arms: []ArmState{{BenchmarkID: "sample", Controller: ControllerSpec{ID: "broken", Kind: ControllerScriptedBrowser}}},
	}}))

	service := NewService(testCatalog(DirectionHigher, pointer(80), 1), NewPlaygroundOracle(), nil, nil)
	recs, err := service.Recommendations(context.Background())
	require.NoError(t, err)
	require.Empty(t, recs)
}
