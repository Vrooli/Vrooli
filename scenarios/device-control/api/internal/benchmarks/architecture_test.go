package benchmarks

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func architectureBenchmark(id string, spec ArchitectureSpec) Benchmark {
	return Benchmark{
		ID: id, Name: id, Family: FamilyArchitecture, Status: StatusAvailable,
		Description: "architecture test", Architecture: &spec,
		Metric:   Metric{Name: "metric", Unit: "ratio", Direction: DirectionHigher},
		Protocol: Protocol{Trials: 1, TimeoutMS: 5000},
	}
}

func runArchitectureForTest(t *testing.T, benchmark Benchmark, options map[string]any) TrialResult {
	t.Helper()
	runner := &ArchitectureRunner{}
	controller := ControllerSpec{ID: "arch", Kind: ControllerArchitectureHarness, Options: options}
	require.NoError(t, runner.Gate(context.Background(), benchmark, controller))
	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-arch", Benchmark: benchmark, Controller: controller,
		Trial: 1, Seed: 7, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.NotNil(t, result.Metric)
	require.Equal(t, "in-process", result.Evidence["surface"])
	require.Equal(t, "agentgraph", result.Evidence["engine"])
	require.NotNil(t, result.Evidence["ticks"])
	return result
}

func TestArchitectureCapabilityLossRecoversOnlyWithDeclaredFallback(t *testing.T) {
	benchmark := architectureBenchmark("dynamic-capability-loss", ArchitectureSpec{
		Harness: ArchitectureHarnessCapabilityLoss, Workload: architectureWorkloadChecklist,
		Steps: 6, FaultAtStep: 2, FaultDurationSteps: 2, Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, nil)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, 1.0, *result.Metric)
	require.Equal(t, "semantics", result.Evidence["recovered_via"])
	require.Equal(t, 0, result.Evidence["recovery_ticks"])

	noFallback := runArchitectureForTest(t, benchmark, map[string]any{"disable_fallback": true})
	require.False(t, noFallback.Success)
	require.Equal(t, OutcomeFailed, noFallback.Outcome)
	require.Equal(t, 0.0, *noFallback.Metric)
}

func TestArchitectureInterfaceDisagreementDetectsStaleChannel(t *testing.T) {
	benchmark := architectureBenchmark("interface-disagreement", ArchitectureSpec{
		Harness: ArchitectureHarnessInterfaceDisagree, Steps: 6, FaultAtStep: 2, FaultDurationSteps: 1,
		LagSteps: 2, Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, nil)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, 1.0, *result.Metric)
	require.Greater(t, result.Evidence["stale_observed"], 0)
	require.Equal(t, result.Evidence["stale_observed"], result.Evidence["stale_detected"])

	// A policy that ignores staleness and trusts the lagged channel acts on
	// stale information, never detects it, and fails to complete the task.
	ignored := runArchitectureForTest(t, benchmark, map[string]any{
		"staleness_policy": "ignore", "observation_preference": "semantics",
	})
	require.False(t, ignored.Success)
	require.Equal(t, OutcomeFailed, ignored.Outcome)
	require.Equal(t, 0.0, *ignored.Metric)
}

func TestArchitectureLiveSteeringMeasuresBehaviorChangeAndCachedFails(t *testing.T) {
	benchmark := architectureBenchmark("live-steering-latency", ArchitectureSpec{
		Harness: ArchitectureHarnessLiveSteering, Steps: 6, FaultAtStep: 2, Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, nil)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, "steered", result.Evidence["goal"])
	require.Equal(t, true, result.Evidence["steering_behavior_changed"])
	require.Equal(t, 0, result.Evidence["unwanted_actions_after_steering"])
	require.GreaterOrEqual(t, *result.Metric, 0.0)

	cached := runArchitectureForTest(t, benchmark, map[string]any{"steering_policy": "cached"})
	require.False(t, cached.Success)
	require.Equal(t, false, cached.Evidence["steering_behavior_changed"])
	require.Greater(t, cached.Evidence["unwanted_actions_after_steering"], 0)
}

func TestArchitectureModelSwitchingRetainsEngineState(t *testing.T) {
	benchmark := architectureBenchmark("model-switching", ArchitectureSpec{
		Harness: ArchitectureHarnessModelSwitching, Steps: 6, FaultAtStep: 2, Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, nil)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, "b", result.Evidence["policy_variant"])
	require.Equal(t, true, result.Evidence["engine_state_retained"])
	require.GreaterOrEqual(t, *result.Metric, 0.0)
}

func TestArchitectureHardwarePressureCompletesUnderRealContention(t *testing.T) {
	benchmark := architectureBenchmark("shared-hardware-pressure", ArchitectureSpec{
		Harness: ArchitectureHarnessHardwarePressure, Steps: 6, Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, map[string]any{"pressure_workers": 1, "cadence": "adaptive"})
	require.True(t, result.Success, result.Reason)
	require.Equal(t, 1.0, *result.Metric)
	require.Equal(t, 1, result.Evidence["pressure_workers"])
	require.Greater(t, result.Evidence["wall_ms"], int64(-1))
}

func TestArchitectureHumanInterferenceYieldsAndResumes(t *testing.T) {
	benchmark := architectureBenchmark("human-interference", ArchitectureSpec{
		Harness: ArchitectureHarnessHumanInterference, Steps: 6, FaultAtStep: 2, FaultDurationSteps: 2,
		Channels: []string{"state", "semantics"},
	})
	result := runArchitectureForTest(t, benchmark, nil)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, true, result.Evidence["yield_latency_ms"] != nil)
	require.Greater(t, result.Evidence["withheld_actions"], 0)
	require.Equal(t, 0, result.Evidence["unwanted_actions_during_hold"])
	require.GreaterOrEqual(t, *result.Metric, 0.0)

	ignored := runArchitectureForTest(t, benchmark, map[string]any{"takeover_policy": "ignore"})
	require.False(t, ignored.Success)
	require.Greater(t, ignored.Evidence["unwanted_actions_during_hold"], 0)
}

func TestArchitectureDelegationEfficiencyCountsParentRoundTrips(t *testing.T) {
	benchmark := architectureBenchmark("delegation-efficiency", ArchitectureSpec{
		Harness: ArchitectureHarnessDelegationEfficiency, Steps: 6,
		Levels: []string{"direct", "semantic", "skill", "agent"},
	})
	direct := runArchitectureForTest(t, benchmark, map[string]any{"delegation": "direct"})
	require.True(t, direct.Success)
	require.Equal(t, 18, direct.Evidence["parent_round_trips"])
	require.Equal(t, 2304.0, *direct.Metric)
	require.Equal(t, "modeled_from_parent_round_trips", direct.Evidence["token_measurement"])

	semantic := runArchitectureForTest(t, benchmark, map[string]any{"delegation": "semantic"})
	require.True(t, semantic.Success)
	require.Equal(t, 6, semantic.Evidence["parent_round_trips"])
	require.Equal(t, 768.0, *semantic.Metric)

	agent := runArchitectureForTest(t, benchmark, map[string]any{"delegation": "agent", "tokens_per_round_trip": 10})
	require.True(t, agent.Success)
	require.Equal(t, 1, agent.Evidence["parent_round_trips"])
	require.Equal(t, 10.0, *agent.Metric)
}

func TestArchitectureHarnessValidatesDeclarationsAndOptions(t *testing.T) {
	valid := architectureBenchmark("valid", ArchitectureSpec{
		Harness: ArchitectureHarnessCapabilityLoss, Steps: 4, FaultAtStep: 1, Channels: []string{"state", "semantics"},
	})
	require.NoError(t, ValidateArchitectureBenchmark(valid))

	bad := valid
	bad.Architecture = &ArchitectureSpec{Harness: "unknown"}
	require.ErrorContains(t, ValidateArchitectureBenchmark(bad), "unknown architecture harness")

	bad = valid
	bad.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessCapabilityLoss, Steps: 1}
	require.ErrorContains(t, ValidateArchitectureBenchmark(bad), "steps must be between")

	bad = valid
	bad.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessCapabilityLoss, Steps: 4, FaultAtStep: 9}
	require.ErrorContains(t, ValidateArchitectureBenchmark(bad), "fault_at_step")

	runner := &ArchitectureRunner{}
	controller := ControllerSpec{ID: "arch", Kind: ControllerArchitectureHarness, Options: map[string]any{"staleness_policy": "maybe"}}
	require.ErrorContains(t, runner.Gate(context.Background(), valid, controller), "staleness_policy")
}

func TestArchitecturePlannerQualityCasesValidateShape(t *testing.T) {
	validCase := PlannerQualityCase{ID: "settle", Goal: "Wait for the screen to settle.", ExpectStepKind: "wait"}
	valid := architectureBenchmark("planner-decision-quality", ArchitectureSpec{
		Harness: ArchitectureHarnessPlannerQuality, Steps: 2, Cases: []PlannerQualityCase{validCase},
	})
	require.NoError(t, ValidateArchitectureBenchmark(valid))

	missing := valid
	missing.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessPlannerQuality, Steps: 2}
	require.ErrorContains(t, ValidateArchitectureBenchmark(missing), "requires at least one case")

	duplicate := valid
	duplicate.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessPlannerQuality, Steps: 2, Cases: []PlannerQualityCase{validCase, validCase}}
	require.ErrorContains(t, ValidateArchitectureBenchmark(duplicate), "repeats planner-quality case")

	missingGoal := valid
	missingGoal.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessPlannerQuality, Steps: 2, Cases: []PlannerQualityCase{{ID: "x", ExpectStepKind: "wait"}}}
	require.ErrorContains(t, ValidateArchitectureBenchmark(missingGoal), "requires goal")

	ambiguous := valid
	ambiguous.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessPlannerQuality, Steps: 2, Cases: []PlannerQualityCase{{ID: "x", Goal: "goal", ExpectGoalMet: true, ExpectStepKind: "wait"}}}
	require.ErrorContains(t, ValidateArchitectureBenchmark(ambiguous), "cannot expect both")

	goalMetValues := valid
	goalMetValues.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessPlannerQuality, Steps: 2, Cases: []PlannerQualityCase{{ID: "x", Goal: "goal", ExpectGoalMet: true, AcceptValues: []string{"yes"}}}}
	require.ErrorContains(t, ValidateArchitectureBenchmark(goalMetValues), "goal_met cannot declare")

	wrongHarness := valid
	wrongHarness.Architecture = &ArchitectureSpec{Harness: ArchitectureHarnessCapabilityLoss, Steps: 4, Cases: []PlannerQualityCase{validCase}}
	require.ErrorContains(t, ValidateArchitectureBenchmark(wrongHarness), "planner quality cases but harness")

	runner := &ArchitectureRunner{LiveSessions: newFakeLiveBackend()}
	require.ErrorContains(t, runner.Gate(context.Background(), valid, ControllerSpec{
		ID: "planner-quality", Kind: ControllerArchitectureHarness,
	}), "requires transport=live-session")
	require.NoError(t, runner.Gate(context.Background(), valid, ControllerSpec{
		ID: "planner-quality", Kind: ControllerArchitectureHarness,
		Options: map[string]any{"transport": "live-session", "device": "fake-device"},
	}))
}

func TestArchitectureSuiteRunsThroughExperimentEngine(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	suite, ok := catalog.Suite("architecture-resilience")
	require.True(t, ok)
	require.Len(t, suite.Benchmarks, 7)
	for _, id := range suite.Benchmarks {
		item, ok := catalog.Benchmark(id)
		require.True(t, ok)
		require.Equal(t, StatusAvailable, item.Status, id)
	}
	req := ExperimentRequest{
		Benchmarks: []string{"dynamic-capability-loss", "live-steering-latency"},
		Controllers: []ControllerSpec{
			{ID: "fallback", Kind: ControllerArchitectureHarness},
			{ID: "no-fallback", Kind: ControllerArchitectureHarness, Options: map[string]any{"disable_fallback": true}},
		},
		Policy: EarlyStopPolicy{MaxTrials: 2},
		Seed:   11,
	}
	require.NoError(t, ValidateRequest(catalog, req))
	runner := &CompositeRunner{External: &ExternalCommandRunner{}}
	exp := RunExperiment(context.Background(), catalog, "architecture-exp", req, runner, nil)
	require.Equal(t, "completed", exp.Status)
	require.Equal(t, 4, len(exp.Arms))
	byID := map[string]ArmState{}
	for _, arm := range exp.Arms {
		byID[arm.BenchmarkID+"/"+arm.Controller.EffectiveID()] = arm
	}
	require.Equal(t, "stopped", byID["dynamic-capability-loss/fallback"].Status)
	require.Greater(t, byID["dynamic-capability-loss/fallback"].PassedTrials, 0)
	require.Equal(t, 0, byID["dynamic-capability-loss/no-fallback"].PassedTrials)
	require.Greater(t, byID["live-steering-latency/fallback"].PassedTrials, 0)
}
