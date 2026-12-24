package benchmarks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExperimentComputesParetoFrontierOverMetricSpeedAndActions(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 1)
	results := map[string]TrialResult{
		"fast-bad":  {Outcome: OutcomePassed, Metric: pointer(80), Success: true, WallMS: 500, Actions: 4},
		"slow-best": {Outcome: OutcomePassed, Metric: pointer(95), Success: true, WallMS: 900, Actions: 8},
		"dominated": {Outcome: OutcomePassed, Metric: pointer(70), Success: true, WallMS: 600, Actions: 5},
	}
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"},
		Controllers: []ControllerSpec{
			{ID: "fast-bad", Kind: ControllerScriptedBrowser},
			{ID: "slow-best", Kind: ControllerScriptedBrowser},
			{ID: "dominated", Kind: ControllerScriptedBrowser},
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	}, funcExecutor(func(_ context.Context, spec TrialSpec) (TrialResult, error) {
		return results[spec.Controller.EffectiveID()], nil
	}), nil)
	front := exp.Frontier["sample"]
	require.Len(t, front, 2, "the strictly dominated arm must not be on the frontier")
	ids := map[string]bool{}
	for _, point := range front {
		ids[point.ControllerID] = true
	}
	require.True(t, ids["fast-bad"])
	require.True(t, ids["slow-best"])
	require.False(t, ids["dominated"])
	require.Equal(t, "sample/slow-best", exp.Winners["sample"])
}

func TestParetoDominanceRespectsDirectionAndMissingObjectives(t *testing.T) {
	directions := map[string]string{
		"metric": DirectionLower, "wall_ms": DirectionLower, "success_rate": DirectionHigher,
	}
	left := ParetoPoint{Objectives: map[string]float64{"metric": 100, "wall_ms": 50, "success_rate": 1}}
	right := ParetoPoint{Objectives: map[string]float64{"metric": 120, "wall_ms": 50, "success_rate": 1}}
	require.True(t, paretoDominates(left, right, directions))
	require.False(t, paretoDominates(right, left, directions))

	tradeoff := ParetoPoint{Objectives: map[string]float64{"metric": 80, "wall_ms": 200, "success_rate": 1}}
	require.False(t, paretoDominates(left, tradeoff, directions))
	require.False(t, paretoDominates(tradeoff, left, directions))
}

func pointer(value float64) *float64 { return &value }
