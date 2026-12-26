package benchmarks

import (
	"context"
	"fmt"
	"time"
)

// SimulationRunner executes turn-based playground benchmarks closed-loop
// against deterministic Go fixture models. It is a TrialExecutor and TrialGater
// for the simulated-policy controller kind and needs no browser or device.
type SimulationRunner struct{}

func resolveSimulationPolicy(controller ControllerSpec, fixture string) (replayPolicy, error) {
	if !simulatorSupported(fixture) {
		return replayPolicy{}, fmt.Errorf("simulated-policy supports turn-based simulated fixtures, not %q", fixture)
	}
	policyID := controller.OptionString("policy", "")
	if policyID == "" {
		var matches []replayPolicy
		for _, policy := range replayPolicies() {
			if policy.Fixture == fixture {
				matches = append(matches, policy)
			}
		}
		if len(matches) != 1 {
			return replayPolicy{}, fmt.Errorf("simulated-policy requires option policy for fixture %q", fixture)
		}
		return matches[0], nil
	}
	return replayPolicyFor(policyID, fixture)
}

func simulationControllerOptions(controller ControllerSpec, fixture string) (int, int, error) {
	maxMoves := controller.OptionInt("max_moves", 0)
	if err := validateSimulationMoves(fixture, maxMoves); err != nil {
		return 0, 0, err
	}
	maxSteps, err := normalizeSimulationSteps(fixture, controller.OptionInt("max_steps", 0))
	if err != nil {
		return 0, 0, err
	}
	return maxMoves, maxSteps, nil
}

func (r *SimulationRunner) Gate(_ context.Context, benchmark Benchmark, controller ControllerSpec) error {
	if controller.Kind != ControllerSimulated {
		return fmt.Errorf("simulation runner requires %s, not %q", ControllerSimulated, controller.Kind)
	}
	if err := ValidatePlaygroundBenchmark(benchmark); err != nil && benchmark.Family == FamilyPlayground {
		return err
	}
	if benchmark.Family != FamilyPlayground || benchmark.Fixture == "" {
		return fmt.Errorf("benchmark %q has no local playground fixture", benchmark.ID)
	}
	if _, err := resolveSimulationPolicy(controller, benchmark.Fixture); err != nil {
		return err
	}
	_, _, err := simulationControllerOptions(controller, benchmark.Fixture)
	return err
}

func (r *SimulationRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	if trial.Controller.Kind != ControllerSimulated {
		return TrialResult{}, fmt.Errorf("simulation runner cannot execute controller kind %q", trial.Controller.Kind)
	}
	if err := ValidatePlaygroundBenchmark(trial.Benchmark); err != nil {
		return TrialResult{}, err
	}
	policy, err := resolveSimulationPolicy(trial.Controller, trial.Benchmark.Fixture)
	if err != nil {
		return TrialResult{}, err
	}
	maxMoves, maxSteps, err := simulationControllerOptions(trial.Controller, trial.Benchmark.Fixture)
	if err != nil {
		return TrialResult{}, err
	}
	started := time.Now()
	simulated, err := runPolicyTrial(ctx, policy, trial.Benchmark.Fixture, trial.Seed, maxMoves, maxSteps)
	if err != nil {
		return TrialResult{}, err
	}
	outcome := OutcomeFailed
	if simulated.Success {
		outcome = OutcomePassed
	}
	switch {
	case simulated.DecisionErrors > 0 || simulated.Reason == "policy_error":
		outcome = OutcomeError
	case simulated.InvalidActions > 0 || simulated.Reason == "invalid_action":
		outcome = OutcomeInvalid
	}
	metric := simulated.Metric
	evidence := map[string]any{
		"simulated": true, "fixture": simulated.Fixture, "seed": simulated.Seed,
		"steps": simulated.Steps, "actions": simulated.Actions,
		"noop_actions": simulated.NoOpActions, "invalid_actions": simulated.InvalidActions,
		"decision_errors": simulated.DecisionErrors, "simulator": policy.ID,
	}
	if simulated.MeanDecisionMS != nil {
		evidence["mean_decision_ms"] = *simulated.MeanDecisionMS
	}
	if simulated.P95DecisionMS != nil {
		evidence["p95_decision_ms"] = *simulated.P95DecisionMS
	}
	if len(simulated.Details) > 0 {
		evidence["details"] = simulated.Details
	}
	if len(simulated.FinalState) > 0 {
		evidence["final_state"] = simulated.FinalState
	}
	return TrialResult{
		Outcome: outcome, Metric: &metric, Success: simulated.Success,
		Reason: simulated.Reason, WallMS: time.Since(started).Milliseconds(),
		Actions: simulated.Actions, ObservationCalls: simulated.Steps,
		Evidence: evidence,
	}, nil
}

func (r *SimulationRunner) Close(context.Context) error { return nil }
