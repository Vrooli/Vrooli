package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func simulationTrialOutcomes(trials []SimulationTrialResult) []SimulationTrialResult {
	out := make([]SimulationTrialResult, 0, len(trials))
	for _, trial := range trials {
		trial.MeanDecisionMS, trial.P95DecisionMS = nil, nil
		trial.FinalState = nil
		trial.FirstDivergence = nil
		if trial.Details != nil {
			details := map[string]any{}
			for key, value := range trial.Details {
				details[key] = value
			}
			trial.Details = details
		}
		out = append(out, trial)
	}
	return out
}

func TestSimulatorsDeclaredForAllTurnBasedPolicies(t *testing.T) {
	simulators := Simulators()
	require.Len(t, simulators, 8)
	simulated := map[string]bool{}
	for _, simulator := range simulators {
		simulated[simulator.Fixture] = true
		require.True(t, simulatorSupported(simulator.Fixture))
		require.Greater(t, simulator.DefaultMaxSteps, 0)
		require.NotEmpty(t, simulator.Policies)
		require.NotEmpty(t, simulator.Description)
		require.NotEmpty(t, simulator.Model)
	}
	for _, policy := range ReplayPolicies() {
		require.True(t, simulated[policy.Fixture], "policy %q has no simulator", policy.ID)
	}
}

func TestClosedLoopPolicySimulationIsDeterministicAndReproducible(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	ctx := context.Background()
	type expectation struct {
		fixture    string
		policy     string
		seed       int64
		success    bool
		metric     float64
		reason     string
		minActions int
	}
	expectations := []expectation{
		{"2048", "heuristic-2048", 1, true, 256, "turn_budget", 1},
		{"minesweeper", "deduction-minesweeper", 2, true, 1, "won", 10},
		{"snake", "heuristic-snake", 1, true, 20, "goal", 10},
		{"chrome-dino", "heuristic-chrome-dino", 1, true, 774, "completed", 6},
		{"flappy-bird", "heuristic-flappy-bird", 1, true, 6, "completed", 10},
		{"pong", "heuristic-pong", 1, true, 100, "completed", 10},
		{"tetris", "heuristic-tetris", 2, true, 3, "piece_limit", 10},
		{"rhythm", "heuristic-rhythm", 1, true, 16.63, "completed", 8},
	}
	for _, expected := range expectations {
		evaluation, err := EvaluateSimulation(ctx, catalog, SimulationRequest{
			Fixture: expected.fixture, Policies: []string{expected.policy}, Seeds: []int64{expected.seed},
		}, nil)
		require.NoError(t, err, expected.fixture)
		require.Equal(t, SimulationModePolicies, evaluation.Mode)
		require.Equal(t, expected.fixture, evaluation.Fixture)
		require.NotEmpty(t, evaluation.Metric.Name)
		require.Len(t, evaluation.Trials, 1)
		trial := evaluation.Trials[0]
		require.Equal(t, expected.success, trial.Success, expected.fixture)
		require.Equal(t, expected.metric, trial.Metric, expected.fixture)
		require.Equal(t, expected.reason, trial.Reason, expected.fixture)
		require.GreaterOrEqual(t, trial.Actions, expected.minActions, expected.fixture)
		require.Zero(t, trial.DecisionErrors, expected.fixture)
		require.Zero(t, trial.InvalidActions, expected.fixture)
		require.NotNil(t, trial.MeanDecisionMS)
		require.NotNil(t, trial.P95DecisionMS)
		require.NotEmpty(t, trial.FinalState)
		require.Len(t, evaluation.Policies, 1)
		summary := evaluation.Policies[0]
		require.Equal(t, expected.policy, summary.Policy)
		require.Equal(t, 1, summary.Trials)
		require.Equal(t, 1, summary.Successes)
		require.NotNil(t, summary.SuccessRate)
		require.Equal(t, 1.0, *summary.SuccessRate)
		require.NotNil(t, summary.MedianMetric)
		require.Equal(t, expected.metric, *summary.MedianMetric)
		require.NotNil(t, summary.BestMetric)
		require.NotNil(t, summary.MeanSteps)
		require.NotNil(t, summary.MeanDecisionMS)

		repeat, err := EvaluateSimulation(ctx, catalog, SimulationRequest{
			Fixture: expected.fixture, Policies: []string{expected.policy}, Seeds: []int64{expected.seed},
		}, nil)
		require.NoError(t, err, expected.fixture)
		require.Equal(t, simulationTrialOutcomes(evaluation.Trials), simulationTrialOutcomes(repeat.Trials), expected.fixture)
	}
}

func TestSimulationMultiSeedSummaryAndBestDirection(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	evaluation, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seeds: []int64{1, 2, 3},
	}, nil)
	require.NoError(t, err)
	require.Len(t, evaluation.Trials, 3)
	require.Len(t, evaluation.Policies, 1)
	summary := evaluation.Policies[0]
	require.Equal(t, 3, summary.Trials)
	require.Equal(t, 3, summary.Successes)
	require.NotNil(t, summary.SuccessRate)
	require.Equal(t, 1.0, *summary.SuccessRate)
	require.NotNil(t, summary.MedianMetric)
	require.Equal(t, 256.0, *summary.MedianMetric)
	require.NotNil(t, summary.BestMetric)
	require.GreaterOrEqual(t, *summary.BestMetric, *summary.MedianMetric)

	// Lower-is-better summaries select the smallest metric as best.
	rhythm, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "rhythm", Seeds: []int64{1, 2, 3},
	}, nil)
	require.NoError(t, err)
	require.Len(t, rhythm.Policies, 1)
	require.NotNil(t, rhythm.Policies[0].BestMetric)
	require.LessOrEqual(t, *rhythm.Policies[0].BestMetric, *rhythm.Policies[0].MedianMetric)
}

func TestSimulationSeedAndTrialsExpansion(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	evaluation, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "chrome-dino", Seed: int64Pointer(10), Trials: 2,
	}, nil)
	require.NoError(t, err)
	require.Len(t, evaluation.Trials, 2)
	require.Equal(t, int64(10), evaluation.Trials[0].Seed)
	require.Equal(t, int64(11), evaluation.Trials[1].Seed)

	_, err = EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "chrome-dino", Seeds: []int64{1}, Seed: int64Pointer(1),
	}, nil)
	require.Error(t, err)
	_, err = EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "chrome-dino", Seed: int64Pointer(1), Trials: 100,
	}, nil)
	require.Error(t, err)
}

func int64Pointer(value int64) *int64 { return &value }

func TestActionSimulationIsClosedLoopAndSeeded(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	actions := []map[string]any{
		{"action": "left"}, {"action": "down"}, {"action": "right"}, {"action": "up"},
	}
	first, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seed: int64Pointer(5), Actions: actions,
	}, nil)
	require.NoError(t, err)
	require.Equal(t, SimulationModeActions, first.Mode)
	require.Len(t, first.Trials, 1)
	trial := first.Trials[0]
	require.Equal(t, "actions", trial.Policy)
	require.Equal(t, int64(5), trial.Seed)
	require.Equal(t, len(actions), trial.Steps)
	require.Equal(t, "actions_exhausted", trial.Reason)
	require.Greater(t, trial.Actions, 0)
	require.Zero(t, trial.InvalidActions)
	require.NotEmpty(t, trial.FinalState)

	repeat, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seed: int64Pointer(5), Actions: actions,
	}, nil)
	require.NoError(t, err)
	require.Equal(t, simulationTrialOutcomes(first.Trials), simulationTrialOutcomes(repeat.Trials))
	firstFinal, _ := json.Marshal(first.Trials[0].FinalState)
	repeatFinal, _ := json.Marshal(repeat.Trials[0].FinalState)
	require.Equal(t, string(firstFinal), string(repeatFinal))

	other, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seed: int64Pointer(6), Actions: actions,
	}, nil)
	require.NoError(t, err)
	otherFinal, _ := json.Marshal(other.Trials[0].FinalState)
	require.NotEqual(t, string(firstFinal), string(otherFinal), "the seed drives tile placement")

	invalid, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seed: int64Pointer(5), Actions: []map[string]any{{"action": "diagonal"}},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, 1, invalid.Trials[0].InvalidActions)
	require.Equal(t, "invalid_action", invalid.Trials[0].Reason)
}

func TestSimulationMaxMovesAndStepBudget(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	evaluation, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "2048", Seed: int64Pointer(1), MaxMoves: 3,
	}, nil)
	require.NoError(t, err)
	trial := evaluation.Trials[0]
	require.Equal(t, "turn_budget", trial.Reason)
	require.LessOrEqual(t, trial.Steps, 3)

	capped, err := EvaluateSimulation(context.Background(), catalog, SimulationRequest{
		Fixture: "snake", Seed: int64Pointer(1), MaxSteps: 5,
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "step_budget", capped.Trials[0].Reason)
	require.Equal(t, 5, capped.Trials[0].Steps)
	require.False(t, capped.Trials[0].Success)
}

func simulationPolicyForFixture(fixture string) string {
	if fixture == "minesweeper" {
		return "deduction-minesweeper"
	}
	return "heuristic-" + fixture
}

func buildPolicyTrace(t *testing.T, fixture string, seed int64) ObservationTrace {
	t.Helper()
	policy, err := replayPolicyFor(simulationPolicyForFixture(fixture), fixture)
	if err != nil {
		t.Fatalf("policy lookup: %v", err)
	}
	model, err := newGameSimulator(fixture, seed, 0, 1200)
	require.NoError(t, err)
	trace := ObservationTrace{
		ID: "trace-" + fixture, BenchmarkID: fixture, Fixture: fixture,
		Source: "state", Seed: seed, CreatedAt: time.Now().UTC(),
	}
	for !model.Done() && len(trace.Entries) < 800 {
		state := model.Observe()
		action, err := policy.decide(state)
		require.NoError(t, err)
		trace.Entries = append(trace.Entries, TraceEntry{
			Sequence: len(trace.Entries) + 1, State: state, Action: action,
		})
		_, err = model.Step(action)
		require.NoError(t, err)
	}
	trace.Seen = len(trace.Entries)
	return trace
}

func TestTraceSimulationReplaysRecordedActionsClosedLoop(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	ctx := context.Background()
	for _, fixture := range []string{"2048", "minesweeper", "snake", "chrome-dino", "flappy-bird", "pong", "tetris", "rhythm"} {
		trace := buildPolicyTrace(t, fixture, 7)
		evaluation, err := EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: trace.ID}, &trace)
		require.NoError(t, err, fixture)
		require.Equal(t, SimulationModeTrace, evaluation.Mode)
		require.Equal(t, trace.ID, evaluation.TraceID)
		require.Len(t, evaluation.Trials, 1)
		trial := evaluation.Trials[0]
		require.Equal(t, "recorded-actions", trial.Policy)
		require.Equal(t, int64(7), trial.Seed)
		require.Equal(t, len(trace.Entries), trial.StateCompared, fixture)
		require.Equal(t, len(trace.Entries), trial.StateMatched, fixture)
		require.NotNil(t, trial.StateMatchRate)
		require.Equal(t, 1.0, *trial.StateMatchRate, fixture)
		require.Nil(t, trial.FirstDivergence, fixture)
		require.Zero(t, trial.InvalidActions, fixture)
		require.NotEqual(t, "recorded_actions_end", trial.Reason, fixture)
		direct, err := EvaluateSimulation(ctx, catalog, SimulationRequest{
			Fixture: fixture, Policies: []string{simulationPolicyForFixture(fixture)}, Seeds: []int64{7},
		}, nil)
		require.NoError(t, err, fixture)
		require.Equal(t, direct.Trials[0].Success, trial.Success, fixture)
		require.Equal(t, direct.Trials[0].Metric, trial.Metric, fixture)
		require.Equal(t, direct.Trials[0].Reason, trial.Reason, fixture)
	}
}

func TestTraceSimulationReportsDivergenceAndFailsClosed(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	ctx := context.Background()
	trace := buildPolicyTrace(t, "2048", 11)
	require.NotEmpty(t, trace.Entries)
	// Tamper with an intermediate observation: the model still computes the
	// closed-loop outcome from the recorded actions, but reports divergence.
	tampered := trace
	entries := append([]TraceEntry(nil), trace.Entries...)
	tamperedState := copyAnyMap(entries[len(entries)/2].State)
	grid, ok := parseGrid2048(tamperedState["grid"])
	require.True(t, ok)
	tamperedState["grid"] = gridState2048(grid)
	tamperedState["grid"].([]any)[0].([]any)[0] = 128.0
	entries[len(entries)/2].State = tamperedState
	tampered.Entries = entries
	evaluation, err := EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: tampered.ID}, &tampered)
	require.NoError(t, err)
	trial := evaluation.Trials[0]
	require.Less(t, trial.StateMatched, trial.StateCompared)
	require.NotNil(t, trial.FirstDivergence)
	require.NotEmpty(t, trial.FirstDivergence.Recorded)
	require.NotEmpty(t, trial.FirstDivergence.Simulated)

	truncated := trace
	truncated.Entries = append([]TraceEntry(nil), trace.Entries[:10]...)
	partial, err := EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: truncated.ID}, &truncated)
	require.NoError(t, err)
	require.Equal(t, "recorded_actions_end", partial.Trials[0].Reason)
	require.Equal(t, 10, partial.Trials[0].StateCompared)
	require.Equal(t, 10, partial.Trials[0].StateMatched)

	frame := buildPolicyTrace(t, "2048", 11)
	frame.Source = "frame"
	_, err = EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: frame.ID}, &frame)
	require.Error(t, err)

	noSeed := buildPolicyTrace(t, "2048", 11)
	noSeed.Seed = 0
	_, err = EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: noSeed.ID}, &noSeed)
	require.Error(t, err)
	withSeed, err := EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: noSeed.ID, Seed: int64Pointer(11)}, &noSeed)
	require.NoError(t, err)
	require.NotNil(t, withSeed.Trials[0].StateMatchRate)
	require.Equal(t, 1.0, *withSeed.Trials[0].StateMatchRate)

	_, err = EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: trace.ID, Fixture: "snake"}, &trace)
	require.Error(t, err)
	_, err = EvaluateSimulation(ctx, catalog, SimulationRequest{TraceID: trace.ID}, nil)
	require.Error(t, err)
}

func gridState2048(grid grid2048) []any {
	rows := make([]any, 4)
	for y := 0; y < 4; y++ {
		row := make([]any, 4)
		for x := 0; x < 4; x++ {
			row[x] = float64(grid[y*4+x])
		}
		rows[y] = row
	}
	return rows
}

func TestSimulationValidationFailsClosed(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	ctx := context.Background()
	cases := []SimulationRequest{
		{},
		{Fixture: "reaction-time"},
		{Fixture: "snake", Policies: []string{"heuristic-2048"}},
		{Fixture: "tetris", Policies: []string{"unknown"}},
		{Fixture: "snake", MaxMoves: 10},
		{Fixture: "snake", MaxSteps: -1},
		{Fixture: "snake", MaxSteps: simulationMaxStepsCap + 1},
		{Fixture: "snake", Actions: []map[string]any{{"action": "wait"}}, Policies: []string{"heuristic-snake"}},
		{Fixture: "snake", Actions: []map[string]any{{"action": "right"}}, Seeds: []int64{1, 2}},
		{Fixture: "snake", Policies: []string{"heuristic-snake"}, TraceID: "trace-x"},
	}
	for _, request := range cases {
		_, err := EvaluateSimulation(ctx, catalog, request, nil)
		require.Error(t, err, "%+v", request)
	}
}

func TestSimulationServicePersistsAndReplaysTrace(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "simulations.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	ctx := context.Background()

	evaluation, err := service.RunSimulation(ctx, SimulationRequest{Fixture: "2048", Seed: int64Pointer(4)})
	require.NoError(t, err)
	require.NotEmpty(t, evaluation.ID)
	require.False(t, evaluation.CreatedAt.IsZero())
	require.Len(t, evaluation.Trials, 1)
	require.Equal(t, "heuristic-2048", evaluation.Trials[0].Policy)

	restarted := NewService(catalog, NewPlaygroundOracle(), nil, db)
	loaded, found, err := restarted.GetSimulation(ctx, evaluation.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, evaluation.Fixture, loaded.Fixture)
	require.Equal(t, len(evaluation.Trials), len(loaded.Trials))
	listed, err := restarted.ListSimulations(ctx, "2048", 10)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, evaluation.ID, listed[0].ID)

	trace := buildPolicyTrace(t, "snake", 9)
	trace.ID = "trace-service-snake"
	require.NoError(t, service.RecordTrace(ctx, trace))
	replayed, err := service.RunSimulation(ctx, SimulationRequest{TraceID: trace.ID})
	require.NoError(t, err)
	require.Equal(t, SimulationModeTrace, replayed.Mode)
	require.Equal(t, 1.0, *replayed.Trials[0].StateMatchRate)

	_, err = service.RunSimulation(ctx, SimulationRequest{TraceID: "missing-trace"})
	require.ErrorIs(t, err, ErrTraceNotFound)
	_, found, err = service.GetSimulation(ctx, "missing-simulation")
	require.NoError(t, err)
	require.False(t, found)

	// Memory-only service behaves the same when no database is attached.
	memory := NewService(catalog, NewPlaygroundOracle(), nil, nil)
	memoryEvaluation, err := memory.RunSimulation(ctx, SimulationRequest{Fixture: "rhythm", Seed: int64Pointer(2)})
	require.NoError(t, err)
	_, found, err = memory.GetSimulation(ctx, memoryEvaluation.ID)
	require.NoError(t, err)
	require.True(t, found)
	memoryList, err := memory.ListSimulations(ctx, "rhythm", 10)
	require.NoError(t, err)
	require.Len(t, memoryList, 1)
	require.False(t, errors.Is(err, ErrSimulationNotFound))
}

func TestPlayground2048LegalMoveProbeDoesNotMutateBoard(t *testing.T) {
	raw, err := os.ReadFile("playground.html")
	require.NoError(t, err)
	html := string(raw)
	require.Contains(t, html, "function slideDirection(source, direction)")
	require.Contains(t, html, "if (slideDirection(grid, direction).moved) return true;")
	require.NotContains(t, html, "if (move(direction).moved) return true;", "anyMove must be pure; live play previously slid the board while probing legal moves")
}
