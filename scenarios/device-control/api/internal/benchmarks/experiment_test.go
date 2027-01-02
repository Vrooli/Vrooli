package benchmarks

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testCatalog(direction string, target *float64, trials int) Catalog {
	return Catalog{Version: 1, Benchmarks: []Benchmark{{
		ID: "sample", Name: "Sample", Family: FamilyPlayground, Surface: "browser", Level: 2,
		Status: StatusAvailable, Description: "desc", Fixture: "sample", Controller: ControllerScriptedBrowser,
		Metric:   Metric{Name: "score", Unit: "points", Direction: direction, Target: target},
		Protocol: Protocol{Trials: trials, TimeoutMS: 5000, Reset: "page-reload"},
	}}}
}

func timeoutSeconds(value float64) *float64 { return &value }

func trial(metric float64, success bool) TrialResult {
	return TrialResult{Outcome: outcomeFor(success), Metric: &metric, Success: success, WallMS: 100, Actions: 2}
}

func outcomeFor(success bool) string {
	if success {
		return OutcomePassed
	}
	return OutcomeFailed
}

func TestExperimentStopsGateFailureBeforeTrials(t *testing.T) {
	catalog := testCatalog(DirectionLower, timeoutSeconds(100), 5)
	calls := 0
	executor := gateExecutor{
		gateErr: errors.New("benchmark requires setup"),
		execute: func(context.Context, TrialSpec) (TrialResult, error) {
			calls++
			return trial(50, true), nil
		},
	}
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}},
	}, executor, nil)
	require.Zero(t, calls)
	require.Equal(t, "completed", exp.Status)
	require.Equal(t, StopGateFailed, exp.Arms[0].StopReason)
	require.Empty(t, exp.Arms[0].Trials)
	require.Empty(t, exp.Winners["sample"])
}

type gateExecutor struct {
	gateErr error
	execute func(context.Context, TrialSpec) (TrialResult, error)
}

func (g gateExecutor) Gate(context.Context, Benchmark, ControllerSpec) error { return g.gateErr }
func (g gateExecutor) Execute(ctx context.Context, spec TrialSpec) (TrialResult, error) {
	return g.execute(ctx, spec)
}

type funcExecutor func(context.Context, TrialSpec) (TrialResult, error)

func (f funcExecutor) Execute(ctx context.Context, spec TrialSpec) (TrialResult, error) {
	return f(ctx, spec)
}

func TestExperimentStopsArmOnTargetAfterMinimumTrials(t *testing.T) {
	catalog := testCatalog(DirectionLower, timeoutSeconds(100), 5)
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "fast", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 5},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		return trial(80, true), nil
	}), nil)
	arm := exp.Arms[0]
	require.Equal(t, 1, arm.TrialsRun)
	require.Equal(t, StopTargetMet, arm.StopReason)
	require.NotNil(t, arm.MetricMedian)
	require.Equal(t, 80.0, *arm.MetricMedian)
	require.Equal(t, "sample/fast", exp.Winners["sample"])
}

func TestExperimentFastFailedTrialDoesNotMeetTargetOrWin(t *testing.T) {
	catalog := testCatalog(DirectionLower, timeoutSeconds(100), 3)
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "fast-fail", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 3},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		return trial(5, false), nil
	}), nil)
	arm := exp.Arms[0]
	require.NotEqual(t, StopTargetMet, arm.StopReason, "a failed trial cannot satisfy the metric target")
	require.Equal(t, StopTooManyFailures, arm.StopReason)
	require.Zero(t, arm.ValidTrials)
	require.Nil(t, arm.MetricMedian, "failed metrics stay on the trial but not in arm optimization statistics")
	require.Empty(t, exp.Winners["sample"], "a failed arm must not be selected as winner")
}

func TestExperimentMixedOutcomesNeverMeetTarget(t *testing.T) {
	catalog := testCatalog(DirectionLower, timeoutSeconds(100), 3)
	results := []TrialResult{trial(5, false), trial(80, true)}
	index := 0
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "mixed", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 2, MaxTrials: 3},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		result := results[index]
		index++
		return result, nil
	}), nil)
	arm := exp.Arms[0]
	require.NotEqual(t, StopTargetMet, arm.StopReason)
	require.Equal(t, 1, arm.PassedTrials)
	require.Equal(t, 1, arm.FailedTrials)
	require.NotNil(t, arm.MetricMedian)
	require.Equal(t, 80.0, *arm.MetricMedian)
}

func TestExperimentStopsArmBelowTargetAfterPatience(t *testing.T) {
	catalog := testCatalog(DirectionHigher, timeoutSeconds(100), 5)
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "slow", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 5, RoundTrials: 1, Patience: 2},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		return trial(50, true), nil
	}), nil)
	arm := exp.Arms[0]
	require.Equal(t, 2, arm.TrialsRun, "one round is not enough while patience is two")
	require.Equal(t, StopBelowTarget, arm.StopReason)
	require.Contains(t, arm.StopDetail, "below target")
}

func TestExperimentSuccessiveHalvingEliminatesDominatedArm(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 3)
	var order []string
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"},
		Controllers: []ControllerSpec{
			{ID: "good", Kind: ControllerScriptedBrowser},
			{ID: "poor", Kind: ControllerScriptedBrowser},
		},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 3, RoundTrials: 1, Eta: 2},
	}, funcExecutor(func(_ context.Context, spec TrialSpec) (TrialResult, error) {
		order = append(order, spec.Controller.EffectiveID())
		if spec.Controller.EffectiveID() == "good" {
			return trial(90, true), nil
		}
		return trial(10, true), nil
	}), nil)
	byID := map[string]ArmState{}
	for _, arm := range exp.Arms {
		byID[arm.Controller.EffectiveID()] = arm
	}
	require.Equal(t, StopDominated, byID["poor"].StopReason)
	require.Equal(t, 1, byID["poor"].TrialsRun)
	require.Equal(t, StopMaxTrials, byID["good"].StopReason)
	require.Equal(t, 3, byID["good"].TrialsRun)
	require.Equal(t, "sample/good", exp.Winners["sample"])
	require.Equal(t, []string{"good", "poor", "good", "good"}, order)
}

func TestExperimentBudgetCapStopsRemainingArms(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 5)
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks:  []string{"sample"},
		Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}},
		Policy:      EarlyStopPolicy{MaxTrials: 5, MaxTotalTrials: 2},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		return trial(10, true), nil
	}), nil)
	require.Equal(t, StopBudgetExhausted, exp.Arms[0].StopReason)
	require.Equal(t, 2, exp.Arms[0].TrialsRun)
}

func TestExperimentKeepsFailedTrialsAndNeverSelectsUnmeasuredArm(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 3)
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "broken", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 3},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		return TrialResult{Outcome: OutcomeFailed, Success: false, Reason: "no measurement", WallMS: 50}, nil
	}), nil)
	arm := exp.Arms[0]
	require.Equal(t, 1, arm.TrialsRun)
	require.Equal(t, 1, arm.FailedTrials)
	require.Equal(t, StopTooManyFailures, arm.StopReason)
	require.Equal(t, 1, len(arm.Trials), "failed trials stay in the denominator")
	require.Empty(t, exp.Winners["sample"], "an unmeasured arm never wins")
}

func TestExperimentStatsIncludeSuccessRateActionsPerSecondAndPercentile(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 4)
	metrics := []float64{10, 20, 30, 40}
	index := 0
	exp := RunExperiment(context.Background(), catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 4, RoundTrials: 1},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		value := metrics[index]
		index++
		return TrialResult{Outcome: OutcomePassed, Metric: &value, Success: true, WallMS: 100, Actions: 4}, nil
	}), nil)
	arm := exp.Arms[0]
	require.Equal(t, 4, arm.TrialsRun)
	require.Equal(t, 4, arm.ValidTrials)
	require.NotNil(t, arm.MetricMedian)
	require.Equal(t, 25.0, *arm.MetricMedian)
	require.NotNil(t, arm.MetricP95)
	require.Equal(t, 40.0, *arm.MetricP95)
	require.NotNil(t, arm.SuccessRate)
	require.Equal(t, 1.0, *arm.SuccessRate)
	require.NotNil(t, arm.ActionsPerSecond)
	require.Equal(t, 40.0, *arm.ActionsPerSecond)
	require.Equal(t, 16, int(arm.Actions))
	require.WithinDuration(t, time.Now().UTC(), *exp.FinishedAt, 5*time.Second)
}

func TestExperimentCancellationStopsActiveArms(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 3)
	ctx, cancel := context.WithCancel(context.Background())
	spec := TrialSpec{}
	exp := RunExperiment(ctx, catalog, "exp-1", ExperimentRequest{
		Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}},
		Policy: EarlyStopPolicy{MaxTrials: 3},
	}, funcExecutor(func(context.Context, TrialSpec) (TrialResult, error) {
		cancel()
		return trial(10, true), nil
	}), nil)
	require.Equal(t, "cancelled", exp.Status)
	require.Equal(t, StopContextCanceled, exp.Arms[0].StopReason)
	_ = spec
}

func TestExperimentWorkersRunIndependentArmsConcurrently(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 1)
	catalog.Benchmarks[0].Protocol.Trials = 1
	var mu sync.Mutex
	arrived := 0
	allArrived := make(chan struct{})
	workers := map[int]bool{}
	exp := RunExperiment(context.Background(), catalog, "exp-parallel", ExperimentRequest{
		Benchmarks: []string{"sample"},
		Controllers: []ControllerSpec{
			{ID: "a", Kind: ControllerScriptedBrowser},
			{ID: "b", Kind: ControllerScriptedBrowser},
			{ID: "c", Kind: ControllerScriptedBrowser},
			{ID: "d", Kind: ControllerScriptedBrowser},
		},
		Policy:  EarlyStopPolicy{MinTrials: 1, MaxTrials: 1, RoundTrials: 1},
		Workers: 4,
	}, funcExecutor(func(_ context.Context, spec TrialSpec) (TrialResult, error) {
		mu.Lock()
		workers[spec.Worker] = true
		arrived++
		if arrived == 4 {
			close(allArrived)
		}
		mu.Unlock()
		select {
		case <-allArrived:
		case <-time.After(2 * time.Second):
			return TrialResult{}, errors.New("arms did not run concurrently")
		}
		metric := 10.0
		return TrialResult{Outcome: OutcomePassed, Metric: &metric, Success: true}, nil
	}), nil)
	require.Equal(t, "completed", exp.Status)
	require.Equal(t, 4, exp.Request.Workers)
	require.Len(t, exp.Arms, 4)
	for _, arm := range exp.Arms {
		require.Equal(t, 1, arm.TrialsRun)
		require.Equal(t, OutcomePassed, arm.Trials[0].Outcome)
	}
	require.Len(t, workers, 4, "each concurrent arm used a distinct worker slot")
	for slot := 0; slot < 4; slot++ {
		require.True(t, workers[slot], "slot %d was used", slot)
	}
}

func TestExperimentRejectsOutOfRangeWorkers(t *testing.T) {
	catalog := testCatalog(DirectionHigher, nil, 1)
	err := ValidateRequest(catalog, ExperimentRequest{
		Benchmarks:  []string{"sample"},
		Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}},
		Workers:     maxExperimentWorkers + 1,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "workers")
}

func TestExperimentControllerTrialTimeoutOverride(t *testing.T) {
	catalog := testCatalog(DirectionLower, timeoutSeconds(100), 1)
	var observed time.Duration
	executor := TrialExecutorFunc(func(_ context.Context, trial TrialSpec) (TrialResult, error) {
		observed = trial.Timeout
		return trialResultForTest(50, true), nil
	})
	exp := RunExperiment(context.Background(), catalog, "exp-timeout", ExperimentRequest{
		Benchmarks: []string{"sample"},
		Controllers: []ControllerSpec{{
			ID: "slow", Kind: ControllerScriptedBrowser,
			Options: map[string]any{"trial_timeout_ms": 12345},
		}},
	}, executor, nil)
	require.Equal(t, 12345*time.Millisecond, observed)
	require.Equal(t, "completed", exp.Status)

	invalid := ExperimentRequest{
		Benchmarks: []string{"sample"},
		Controllers: []ControllerSpec{{
			ID: "bad", Kind: ControllerScriptedBrowser,
			Options: map[string]any{"trial_timeout_ms": 99},
		}},
	}
	require.ErrorContains(t, ValidateRequest(catalog, invalid), "trial_timeout_ms must be between 100 and 600000")
}

func trialResultForTest(metric float64, success bool) TrialResult {
	return TrialResult{Outcome: outcomeFor(success), Metric: &metric, Success: success, WallMS: 100, Actions: 2}
}

func TestExperimentPairsFixtureSeedsAcrossControllersAndRounds(t *testing.T) {
	run := func(roundTrials int) []int64 {
		seeds := map[string][]int64{}
		exp := RunExperiment(context.Background(), testCatalog(DirectionHigher, nil, 3), "paired", ExperimentRequest{
			Seed: -7919, Benchmarks: []string{"sample"}, Controllers: []ControllerSpec{{ID: "a", Kind: ControllerScriptedBrowser}, {ID: "long-label", Kind: ControllerScriptedBrowser}},
			Policy: EarlyStopPolicy{MinTrials: 3, MaxTrials: 3, RoundTrials: roundTrials},
		}, funcExecutor(func(_ context.Context, spec TrialSpec) (TrialResult, error) {
			id := spec.Controller.EffectiveID()
			seeds[id] = append(seeds[id], spec.Seed)
			return trial(80, true), nil
		}), nil)
		for _, arm := range exp.Arms {
			for i, trial := range arm.Trials {
				require.Equal(t, seeds[arm.Controller.ID][i], trial.Seed)
			}
		}
		require.Len(t, seeds["a"], 3)
		require.Equal(t, seeds["a"], seeds["long-label"])
		require.NotContains(t, seeds["a"], int64(0))
		require.NotEqual(t, seeds["a"][0], seeds["a"][1])
		return seeds["a"]
	}
	require.Equal(t, run(1), run(3))
}
