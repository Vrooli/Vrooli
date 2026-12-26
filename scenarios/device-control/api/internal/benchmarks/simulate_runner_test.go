package benchmarks

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func boolPointer(value bool) *bool { return &value }

func TestSimulatedPolicyControllerGatesAndExecutesWithoutBrowser(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	runner := &SimulationRunner{}
	ctx := context.Background()

	require.NoError(t, runner.Gate(ctx, benchmark, ControllerSpec{
		ID: "sim", Kind: ControllerSimulated, Options: map[string]any{"max_moves": 4},
	}))
	require.ErrorContains(t, runner.Gate(ctx, benchmark, ControllerSpec{
		ID: "sim", Kind: ControllerSimulated, Options: map[string]any{"policy": "deduction-minesweeper"},
	}), "not \"2048\"")
	require.ErrorContains(t, runner.Gate(ctx, benchmark, ControllerSpec{
		ID: "sim", Kind: ControllerSimulated, Options: map[string]any{"max_steps": -1},
	}), "max_steps")

	executed, err := runner.Execute(ctx, TrialSpec{
		Benchmark: benchmark, Seed: 2, Trial: 1,
		Controller: ControllerSpec{ID: "sim", Kind: ControllerSimulated, Options: map[string]any{"max_moves": 4}},
	})
	require.NoError(t, err)
	require.Equal(t, OutcomeFailed, executed.Outcome)
	require.False(t, executed.Success)
	require.NotNil(t, executed.Metric)
	require.Equal(t, 4, executed.ObservationCalls)
	require.Equal(t, 4, executed.Actions)
	require.Equal(t, true, executed.Evidence["simulated"])
	require.EqualValues(t, 2, executed.Evidence["seed"])
	require.Contains(t, executed.Evidence, "details")
	require.Contains(t, executed.Evidence, "final_state")
	require.Equal(t, "turn_budget", executed.Reason)
}

func TestSimulatedPolicyExperimentRunsThroughEngineAndEarlyStopping(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	req := ExperimentRequest{
		Benchmarks: []string{"2048"},
		Controllers: []ControllerSpec{
			{ID: "sim-default", Kind: ControllerSimulated, Options: map[string]any{"max_moves": 5}},
			{ID: "sim-bounded", Kind: ControllerSimulated, Options: map[string]any{"policy": "heuristic-2048", "max_steps": 3}},
		},
		Policy: EarlyStopPolicy{
			MinTrials: 2, MaxTrials: 2, RoundTrials: 1,
			StopWhenTargetMet: boolPointer(false), StopBelowTarget: boolPointer(false),
		},
	}
	experiment := RunExperiment(context.Background(), catalog, "sim-exp", req, &CompositeRunner{}, nil)
	require.Equal(t, "completed", experiment.Status)
	require.Len(t, experiment.Arms, 2)
	for _, arm := range experiment.Arms {
		require.Equal(t, "stopped", arm.Status, arm.Controller.ID)
		require.Equal(t, StopMaxTrials, arm.StopReason, arm.Controller.ID)
		require.Len(t, arm.Trials, 2, arm.Controller.ID)
		if arm.PassedTrials > 0 {
			require.NotNil(t, arm.MetricMedian, arm.Controller.ID)
		} else {
			require.Nil(t, arm.MetricMedian, arm.Controller.ID, "failed trials keep their metrics but do not produce arm optimization statistics")
		}
		for _, trial := range arm.Trials {
			require.Equal(t, true, trial.Evidence["simulated"], arm.Controller.ID)
			require.NotNil(t, trial.Metric, arm.Controller.ID)
			require.Greater(t, trial.ObservationCalls, 0, arm.Controller.ID)
		}
	}
	if experiment.Arms[1].Trials[0].Reason != "step_budget" {
		t.Fatalf("bounded simulated arm did not stop on its step budget: %#v", experiment.Arms[1].Trials[0])
	}
}

func TestSimulatedPolicyExperimentFailsGateOnWrongFixture(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	req := ExperimentRequest{
		Benchmarks: []string{"2048"},
		Controllers: []ControllerSpec{
			{ID: "wrong-policy", Kind: ControllerSimulated, Options: map[string]any{"policy": "deduction-minesweeper"}},
		},
	}
	experiment := RunExperiment(context.Background(), catalog, "sim-gate", req, &CompositeRunner{}, nil)
	require.Equal(t, "completed", experiment.Status)
	require.Len(t, experiment.Arms, 1)
	require.Equal(t, "stopped", experiment.Arms[0].Status)
	require.Equal(t, StopGateFailed, experiment.Arms[0].StopReason)
	require.Empty(t, experiment.Arms[0].Trials)
}

func TestServiceExperimentWithSimulatedPolicyNeedsNoManagedBrowser(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, nil)
	experiment, err := service.CreateExperiment(context.Background(), "owner", "", ExperimentRequest{
		Benchmarks: []string{"snake"},
		Controllers: []ControllerSpec{
			{ID: "sim-snake", Kind: ControllerSimulated, Options: map[string]any{"max_steps": 12}},
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1, StopWhenTargetMet: boolPointer(false), StopBelowTarget: boolPointer(false)},
	})
	require.NoError(t, err)
	require.NotEmpty(t, experiment.ID)
	require.Eventually(t, func() bool {
		current, found, err := service.GetExperiment(context.Background(), experiment.ID)
		return err == nil && found && current.Status == "completed"
	}, 5*time.Second, 10*time.Millisecond)
	final, found, err := service.GetExperiment(context.Background(), experiment.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, final.Arms, 1)
	require.Len(t, final.Arms[0].Trials, 1)
	require.Equal(t, 12, final.Arms[0].Trials[0].ObservationCalls)
	require.Equal(t, "step_budget", final.Arms[0].Trials[0].Reason)
	require.Equal(t, true, final.Arms[0].Trials[0].Evidence["simulated"])
}
