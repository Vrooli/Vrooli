package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	simulationMaxSeeds    = 64
	simulationMaxStepsCap = 100000

	SimulationModePolicies = "policies"
	SimulationModeActions  = "actions"
	SimulationModeTrace    = "trace"
)

// SimulatorInfo declares which turn-based fixtures have deterministic Go
// models for closed-loop simulation and their default decision/step budgets.
type SimulatorInfo struct {
	Fixture         string   `json:"fixture"`
	Description     string   `json:"description"`
	Model           string   `json:"model"`
	DefaultMaxSteps int      `json:"default_max_steps"`
	Policies        []string `json:"policies,omitempty"`
}

// Simulators is the declared simulator vocabulary returned with the catalog.
func Simulators() []SimulatorInfo {
	policiesByFixture := map[string][]string{}
	for _, policy := range ReplayPolicies() {
		policiesByFixture[policy.Fixture] = append(policiesByFixture[policy.Fixture], policy.ID)
	}
	descriptions := []struct {
		fixture string
		model   string
		text    string
	}{
		{"2048", "turn-based", "4x4 sliding-tile model with the fixture's mulberry32 tile draws and 250-move default limit."},
		{"minesweeper", "turn-based", "8x8/10-mine model with the fixture's mine placement and first-click safety."},
		{"snake", "turn-based", "20x15 snake model with the fixture's food placement; one policy decision advances one 110 ms tick."},
		{"chrome-dino", "tick-25ms", "Continuous model advancing one 25 ms physics tick per decision; scores passed obstacles and distance."},
		{"flappy-bird", "tick-25ms", "Continuous model advancing one 25 ms physics tick per decision; one flap input allowed per tick."},
		{"pong", "tick-25ms", "Continuous model advancing one 25 ms tick per decision with wall bounces, serves and paddle steps."},
		{"tetris", "input-driven", "10x20 board with the fixture's seven-bag-free random piece spawn and line clearing; wall-clock gravity is not modeled, so steps are discrete inputs."},
		{"rhythm", "tick-20ms", "Virtual-clock model advancing one 20 ms tick per decision against eight seeded note windows."},
	}
	out := make([]SimulatorInfo, 0, len(descriptions))
	for _, item := range descriptions {
		out = append(out, SimulatorInfo{
			Fixture: item.fixture, Description: item.text, Model: item.model,
			DefaultMaxSteps: defaultSimMaxSteps(item.fixture),
			Policies:        policiesByFixture[item.fixture],
		})
	}
	return out
}

func simulatorSupported(fixture string) bool {
	switch fixture {
	case "2048", "minesweeper", "snake", "chrome-dino", "flappy-bird", "pong", "tetris", "rhythm":
		return true
	default:
		return false
	}
}

// SimulationRequest selects one closed-loop simulation mode:
//   - policy mode: declared replay policies over one or more seeds;
//   - actions mode: one explicit action script through a seeded fixture model;
//   - trace mode: recorded state-trace actions replayed through the fixture model.
type SimulationRequest struct {
	Fixture  string           `json:"fixture,omitempty"`
	Policies []string         `json:"policies,omitempty"`
	Seeds    []int64          `json:"seeds,omitempty"`
	Seed     *int64           `json:"seed,omitempty"`
	Trials   int              `json:"trials,omitempty"`
	MaxSteps int              `json:"max_steps,omitempty"`
	MaxMoves int              `json:"max_moves,omitempty"`
	Actions  []map[string]any `json:"actions,omitempty"`
	TraceID  string           `json:"trace_id,omitempty"`
}

// SimulationDivergence records the first recorded state that differed from the
// simulator's observation during trace replay.
type SimulationDivergence struct {
	Sequence  int            `json:"sequence"`
	Recorded  map[string]any `json:"recorded,omitempty"`
	Simulated map[string]any `json:"simulated,omitempty"`
}

// SimulationTrialResult is one seeded closed-loop run.
type SimulationTrialResult struct {
	Policy          string                `json:"policy,omitempty"`
	Fixture         string                `json:"fixture"`
	Seed            int64                 `json:"seed"`
	Success         bool                  `json:"success"`
	Reason          string                `json:"reason,omitempty"`
	Metric          float64               `json:"metric"`
	Steps           int                   `json:"steps"`
	Actions         int                   `json:"actions"`
	InvalidActions  int                   `json:"invalid_actions,omitempty"`
	NoOpActions     int                   `json:"noop_actions,omitempty"`
	DecisionErrors  int                   `json:"decision_errors,omitempty"`
	MeanDecisionMS  *float64              `json:"mean_decision_ms,omitempty"`
	P95DecisionMS   *float64              `json:"p95_decision_ms,omitempty"`
	FinalState      map[string]any        `json:"final_state,omitempty"`
	Details         map[string]any        `json:"details,omitempty"`
	StateCompared   int                   `json:"state_compared,omitempty"`
	StateMatched    int                   `json:"state_matched,omitempty"`
	StateMatchRate  *float64              `json:"state_match_rate,omitempty"`
	FirstDivergence *SimulationDivergence `json:"first_divergence,omitempty"`
}

// SimulationPolicySummary aggregates one policy across its seeded trials.
type SimulationPolicySummary struct {
	Policy         string   `json:"policy"`
	Fixture        string   `json:"fixture"`
	MetricName     string   `json:"metric_name"`
	Trials         int      `json:"trials"`
	Successes      int      `json:"successes"`
	SuccessRate    *float64 `json:"success_rate,omitempty"`
	MedianMetric   *float64 `json:"metric_median,omitempty"`
	MeanMetric     *float64 `json:"metric_mean,omitempty"`
	BestMetric     *float64 `json:"best_metric,omitempty"`
	MeanSteps      *float64 `json:"mean_steps,omitempty"`
	MeanDecisionMS *float64 `json:"mean_decision_ms,omitempty"`
	P95DecisionMS  *float64 `json:"p95_decision_ms,omitempty"`
}

// SimulationEvaluation is the durable result of a closed-loop simulation run.
type SimulationEvaluation struct {
	ID        string                    `json:"id"`
	Fixture   string                    `json:"fixture"`
	TraceID   string                    `json:"trace_id,omitempty"`
	Mode      string                    `json:"mode"`
	Metric    Metric                    `json:"metric"`
	CreatedAt time.Time                 `json:"created_at"`
	WallMS    int64                     `json:"wall_ms,omitempty"`
	Policies  []SimulationPolicySummary `json:"policy_results,omitempty"`
	Trials    []SimulationTrialResult   `json:"trials"`
}

func simulationMetric(catalog Catalog, fixture string) (Metric, error) {
	benchmark, ok := catalog.Benchmark(fixture)
	if !ok {
		return Metric{}, fmt.Errorf("no benchmark is declared for simulator fixture %q", fixture)
	}
	return benchmark.Metric, nil
}

func normalizeSimulationSteps(fixture string, requested int) (int, error) {
	if requested < 0 {
		return 0, fmt.Errorf("max_steps must not be negative")
	}
	if requested > simulationMaxStepsCap {
		return 0, fmt.Errorf("max_steps exceeds %d", simulationMaxStepsCap)
	}
	if requested == 0 {
		return defaultSimMaxSteps(fixture), nil
	}
	return requested, nil
}

func validateSimulationMoves(fixture string, maxMoves int) error {
	if maxMoves < 0 {
		return fmt.Errorf("max_moves must not be negative")
	}
	if maxMoves > 0 && fixture != "2048" && fixture != "minesweeper" {
		return fmt.Errorf("max_moves is only supported by the 2048 and minesweeper simulators, not %q", fixture)
	}
	return nil
}

// EvaluateSimulation runs a closed-loop simulation against deterministic
// fixture models with no browser or device interaction. For trace mode the
// caller supplies the loaded state trace; the model is seeded from the trace
// (or request seed) and recorded actions are replayed through fixture dynamics.
func EvaluateSimulation(ctx context.Context, catalog Catalog, request SimulationRequest, trace *ObservationTrace) (SimulationEvaluation, error) {
	if err := ctx.Err(); err != nil {
		return SimulationEvaluation{}, err
	}
	request.Fixture = strings.TrimSpace(request.Fixture)
	request.TraceID = strings.TrimSpace(request.TraceID)
	if request.TraceID != "" {
		return evaluateTraceSimulation(ctx, catalog, request, trace)
	}
	if len(request.Actions) > 0 {
		return evaluateActionSimulation(ctx, catalog, request)
	}
	return evaluatePolicySimulation(ctx, catalog, request)
}

func evaluateActionSimulation(ctx context.Context, catalog Catalog, request SimulationRequest) (SimulationEvaluation, error) {
	if len(request.Policies) > 0 {
		return SimulationEvaluation{}, fmt.Errorf("actions mode cannot also declare policies")
	}
	fixture := request.Fixture
	if fixture == "" {
		return SimulationEvaluation{}, fmt.Errorf("actions mode requires a fixture")
	}
	if !simulatorSupported(fixture) {
		return SimulationEvaluation{}, fmt.Errorf("no deterministic simulator is declared for fixture %q", fixture)
	}
	if err := validateSimulationMoves(fixture, request.MaxMoves); err != nil {
		return SimulationEvaluation{}, err
	}
	maxSteps, err := normalizeSimulationSteps(fixture, request.MaxSteps)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	seed := int64(1)
	if len(request.Seeds) > 1 {
		return SimulationEvaluation{}, fmt.Errorf("actions mode accepts one seed")
	}
	if len(request.Seeds) == 1 {
		if request.Seed != nil {
			return SimulationEvaluation{}, fmt.Errorf("pass either seeds or seed, not both")
		}
		seed = request.Seeds[0]
	} else if request.Seed != nil {
		seed = *request.Seed
	}
	if request.Trials > 1 {
		return SimulationEvaluation{}, fmt.Errorf("actions mode runs one trial")
	}
	metric, err := simulationMetric(catalog, fixture)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	started := time.Now()
	model, err := newGameSimulator(fixture, seed, request.MaxMoves, maxSteps)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	trial := SimulationTrialResult{Policy: "actions", Fixture: fixture, Seed: seed}
	for index, action := range request.Actions {
		if model.Done() {
			break
		}
		if err := ctx.Err(); err != nil {
			return SimulationEvaluation{}, err
		}
		if trial.Steps >= maxSteps {
			break
		}
		name := simActionName(action)
		if name != "" && name != "wait" {
			trial.Actions++
		}
		changed, stepErr := model.Step(action)
		trial.Steps++
		if stepErr != nil {
			trial.InvalidActions++
			trial.Reason = "invalid_action"
			trial.Details = map[string]any{"invalid_step": index + 1, "error": stepErr.Error()}
			break
		}
		if !changed && name != "" && name != "wait" {
			trial.NoOpActions++
		}
	}
	if !model.Done() && trial.Reason == "" {
		if trial.Steps >= maxSteps {
			trial.Reason = "step_budget"
		} else {
			trial.Reason = "actions_exhausted"
		}
	}
	finishSimulationTrial(model, &trial, maxSteps, nil)
	return SimulationEvaluation{
		Fixture: fixture, Mode: SimulationModeActions, Metric: metric,
		WallMS: time.Since(started).Milliseconds(),
		Trials: []SimulationTrialResult{trial},
	}, nil
}

func evaluatePolicySimulation(ctx context.Context, catalog Catalog, request SimulationRequest) (SimulationEvaluation, error) {
	fixture := request.Fixture
	policyIDs := make([]string, 0, len(request.Policies))
	for _, id := range request.Policies {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			policyIDs = append(policyIDs, trimmed)
		}
	}
	if fixture == "" {
		if len(policyIDs) == 0 {
			return SimulationEvaluation{}, fmt.Errorf("simulation requires policies, actions or trace_id (and a fixture for actions)")
		}
		first, err := replayPolicyFor(policyIDs[0], "")
		if err != nil {
			return SimulationEvaluation{}, err
		}
		fixture = first.Fixture
	}
	if !simulatorSupported(fixture) {
		return SimulationEvaluation{}, fmt.Errorf("no deterministic simulator is declared for fixture %q", fixture)
	}
	if err := validateSimulationMoves(fixture, request.MaxMoves); err != nil {
		return SimulationEvaluation{}, err
	}
	maxSteps, err := normalizeSimulationSteps(fixture, request.MaxSteps)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	if len(policyIDs) == 0 {
		for _, policy := range ReplayPolicies() {
			if policy.Fixture == fixture {
				policyIDs = append(policyIDs, policy.ID)
			}
		}
	}
	if len(policyIDs) == 0 {
		return SimulationEvaluation{}, fmt.Errorf("no replay policies are declared for fixture %q", fixture)
	}
	seen := map[string]bool{}
	policies := make([]replayPolicy, 0, len(policyIDs))
	for _, id := range policyIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		policy, err := replayPolicyFor(id, fixture)
		if err != nil {
			return SimulationEvaluation{}, err
		}
		policies = append(policies, policy)
	}
	seeds, err := normalizeSimulationSeeds(request)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	metric, err := simulationMetric(catalog, fixture)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	started := time.Now()
	evaluation := SimulationEvaluation{
		Fixture: fixture, Mode: SimulationModePolicies, Metric: metric,
	}
	for _, policy := range policies {
		for _, seed := range seeds {
			if err := ctx.Err(); err != nil {
				return SimulationEvaluation{}, err
			}
			trial, err := runPolicyTrial(ctx, policy, fixture, seed, request.MaxMoves, maxSteps)
			if err != nil {
				return SimulationEvaluation{}, err
			}
			evaluation.Trials = append(evaluation.Trials, trial)
		}
		evaluation.Policies = append(evaluation.Policies, summarizeSimulationPolicy(policy.ID, fixture, metric, seeds, evaluation.Trials))
	}
	evaluation.WallMS = time.Since(started).Milliseconds()
	return evaluation, nil
}

func normalizeSimulationSeeds(request SimulationRequest) ([]int64, error) {
	if len(request.Seeds) > 0 {
		if request.Seed != nil || request.Trials != 0 {
			return nil, fmt.Errorf("pass either seeds or seed/trials, not both")
		}
		if len(request.Seeds) > simulationMaxSeeds {
			return nil, fmt.Errorf("seeds exceeds %d entries", simulationMaxSeeds)
		}
		out := make([]int64, 0, len(request.Seeds))
		for _, seed := range request.Seeds {
			out = append(out, seed)
		}
		return out, nil
	}
	if request.Trials < 0 {
		return nil, fmt.Errorf("trials must not be negative")
	}
	trials := request.Trials
	if trials == 0 {
		trials = 1
	}
	if trials > simulationMaxSeeds {
		return nil, fmt.Errorf("trials exceeds %d", simulationMaxSeeds)
	}
	base := int64(1)
	if request.Seed != nil {
		base = *request.Seed
	}
	seeds := make([]int64, 0, trials)
	for index := 0; index < trials; index++ {
		seeds = append(seeds, base+int64(index))
	}
	return seeds, nil
}

func runPolicyTrial(ctx context.Context, policy replayPolicy, fixture string, seed int64, maxMoves, maxSteps int) (SimulationTrialResult, error) {
	model, err := newGameSimulator(fixture, seed, maxMoves, maxSteps)
	if err != nil {
		return SimulationTrialResult{}, err
	}
	result := SimulationTrialResult{Policy: policy.ID, Fixture: fixture, Seed: seed}
	latencies := make([]float64, 0, 64)
	for !model.Done() && result.Steps < maxSteps {
		if err := ctx.Err(); err != nil {
			return SimulationTrialResult{}, err
		}
		state := model.Observe()
		started := time.Now()
		action, decideErr := policy.decide(state)
		latency := float64(time.Since(started).Microseconds()) / 1000.0
		latencies = append(latencies, latency)
		if decideErr != nil {
			result.DecisionErrors++
			result.Reason = "policy_error"
			result.Details = map[string]any{"error": decideErr.Error()}
			break
		}
		name := simActionName(action)
		if name != "" && name != "wait" {
			result.Actions++
		}
		changed, stepErr := model.Step(action)
		result.Steps++
		if stepErr != nil {
			result.InvalidActions++
			result.Reason = "invalid_action"
			result.Details = map[string]any{"error": stepErr.Error()}
			break
		}
		if !changed && name != "" && name != "wait" {
			result.NoOpActions++
		}
	}
	finishSimulationTrial(model, &result, maxSteps, latencies)
	return result, nil
}

func finishSimulationTrial(model gameSimulator, result *SimulationTrialResult, maxSteps int, latencies []float64) {
	if model.Done() {
		result.Success = model.Success()
		result.Reason = model.Reason()
	} else if result.Reason == "" {
		result.Success = model.Success()
		result.Reason = "step_budget"
		if result.Details == nil {
			result.Details = map[string]any{"max_steps": maxSteps}
		}
	}
	result.Metric = model.Metric()
	result.FinalState = model.Observe()
	if details := model.Details(); len(details) > 0 {
		if result.Details == nil {
			result.Details = details
		} else {
			for key, value := range details {
				result.Details[key] = value
			}
		}
	}
	if len(latencies) > 0 {
		result.MeanDecisionMS, result.P95DecisionMS = latencyStats(latencies)
	}
}

func summarizeSimulationPolicy(policyID, fixture string, metric Metric, seeds []int64, trials []SimulationTrialResult) SimulationPolicySummary {
	summary := SimulationPolicySummary{Policy: policyID, Fixture: fixture, MetricName: metric.Name}
	values := make([]float64, 0, len(seeds))
	steps := 0
	decisionWeighted, decisionSteps := 0.0, 0
	latencies := make([]float64, 0, len(seeds))
	for _, trial := range trials {
		if trial.Policy != policyID || trial.Fixture != fixture {
			continue
		}
		summary.Trials++
		if trial.Success {
			summary.Successes++
		}
		values = append(values, trial.Metric)
		steps += trial.Steps
		if trial.MeanDecisionMS != nil {
			latencies = append(latencies, *trial.MeanDecisionMS)
			decisionWeighted += *trial.MeanDecisionMS * float64(trial.Steps)
			decisionSteps += trial.Steps
		}
	}
	if summary.Trials > 0 {
		rate := float64(summary.Successes) / float64(summary.Trials)
		summary.SuccessRate = &rate
		meanSteps := float64(steps) / float64(summary.Trials)
		summary.MeanSteps = &meanSteps
		sorted := append([]float64(nil), values...)
		sort.Float64s(sorted)
		median := sorted[len(sorted)/2]
		if len(sorted)%2 == 0 {
			median = (sorted[len(sorted)/2-1] + sorted[len(sorted)/2]) / 2
		}
		summary.MedianMetric = &median
		total := 0.0
		for _, value := range values {
			total += value
		}
		mean := total / float64(len(values))
		summary.MeanMetric = &mean
		best := sorted[len(sorted)-1]
		if metric.Direction == DirectionLower {
			best = sorted[0]
		}
		summary.BestMetric = &best
	}
	if decisionSteps > 0 {
		mean := decisionWeighted / float64(decisionSteps)
		summary.MeanDecisionMS = &mean
	}
	if len(latencies) > 0 {
		_, p95 := latencyStats(latencies)
		summary.P95DecisionMS = p95
	}
	return summary
}

func evaluateTraceSimulation(ctx context.Context, catalog Catalog, request SimulationRequest, trace *ObservationTrace) (SimulationEvaluation, error) {
	if len(request.Policies) > 0 || len(request.Actions) > 0 {
		return SimulationEvaluation{}, fmt.Errorf("trace simulation cannot also declare policies or actions")
	}
	if trace == nil {
		return SimulationEvaluation{}, fmt.Errorf("trace simulation requires a stored observation trace")
	}
	if trace.Source != "state" {
		return SimulationEvaluation{}, fmt.Errorf("trace simulation requires a state trace; %q has source %q", trace.ID, trace.Source)
	}
	fixture := trace.Fixture
	if request.Fixture != "" && request.Fixture != fixture {
		return SimulationEvaluation{}, fmt.Errorf("simulation fixture %q does not match trace fixture %q", request.Fixture, fixture)
	}
	if !simulatorSupported(fixture) {
		return SimulationEvaluation{}, fmt.Errorf("no deterministic simulator is declared for fixture %q", fixture)
	}
	if err := validateSimulationMoves(fixture, request.MaxMoves); err != nil {
		return SimulationEvaluation{}, err
	}
	maxSteps, err := normalizeSimulationSteps(fixture, request.MaxSteps)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	if len(request.Seeds) > 1 {
		return SimulationEvaluation{}, fmt.Errorf("trace simulation accepts one seed")
	}
	seed := int64(0)
	hasSeed := false
	if len(request.Seeds) == 1 {
		seed, hasSeed = request.Seeds[0], true
	} else if request.Seed != nil {
		seed, hasSeed = *request.Seed, true
	} else if trace.Seed != 0 {
		seed, hasSeed = trace.Seed, true
	}
	if !hasSeed {
		return SimulationEvaluation{}, fmt.Errorf("trace %q has no recorded seed; pass seed to simulate its actions", trace.ID)
	}
	metric, err := simulationMetric(catalog, fixture)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	started := time.Now()
	model, err := newGameSimulator(fixture, seed, request.MaxMoves, maxSteps)
	if err != nil {
		return SimulationEvaluation{}, err
	}
	result := SimulationTrialResult{Policy: "recorded-actions", Fixture: fixture, Seed: seed}
	for _, entry := range trace.Entries {
		if model.Done() || result.Steps >= maxSteps {
			break
		}
		if err := ctx.Err(); err != nil {
			return SimulationEvaluation{}, err
		}
		if entry.State == nil {
			continue
		}
		observed := model.Observe()
		result.StateCompared++
		if simStatesEquivalent(fixture, observed, entry.State) {
			result.StateMatched++
		} else if result.FirstDivergence == nil {
			result.FirstDivergence = &SimulationDivergence{
				Sequence: entry.Sequence, Recorded: entry.State, Simulated: observed,
			}
		}
		if len(entry.Action) == 0 {
			continue
		}
		name := simActionName(entry.Action)
		if name != "" && name != "wait" {
			result.Actions++
		}
		changed, stepErr := model.Step(entry.Action)
		result.Steps++
		if stepErr != nil {
			result.InvalidActions++
			result.Reason = "invalid_recorded_action"
			result.Details = map[string]any{"error": stepErr.Error(), "sequence": entry.Sequence}
			break
		}
		if !changed && name != "" && name != "wait" {
			result.NoOpActions++
		}
	}
	if model.Done() {
		result.Success = model.Success()
		result.Reason = model.Reason()
	} else if result.Reason == "" {
		result.Reason = "recorded_actions_end"
	}
	result.Metric = model.Metric()
	result.FinalState = model.Observe()
	if details := model.Details(); len(details) > 0 {
		if result.Details == nil {
			result.Details = details
		} else {
			for key, value := range details {
				result.Details[key] = value
			}
		}
	}
	if result.StateCompared > 0 {
		rate := float64(result.StateMatched) / float64(result.StateCompared)
		result.StateMatchRate = &rate
	}
	return SimulationEvaluation{
		Fixture: fixture, TraceID: trace.ID, Mode: SimulationModeTrace, Metric: metric,
		WallMS: time.Since(started).Milliseconds(),
		Trials: []SimulationTrialResult{result},
	}, nil
}

// simStatesEquivalent compares the game-state projection a fixture publishes
// (excluding cosmetic sequence counters) between simulator and browser states.
func simStatesEquivalent(fixture string, simulated, recorded map[string]any) bool {
	left, okLeft := simStateProjection(fixture, simulated)
	right, okRight := simStateProjection(fixture, recorded)
	if !okLeft || !okRight {
		return false
	}
	encodedLeft, _ := json.Marshal(left)
	encodedRight, _ := json.Marshal(right)
	return string(encodedLeft) == string(encodedRight)
}

func simStateProjection(fixture string, state map[string]any) (any, bool) {
	switch fixture {
	case "2048":
		grid, ok := parseGrid2048(state["grid"])
		if !ok {
			return nil, false
		}
		return map[string]any{
			"grid": grid, "score": int(dataFloat(state, "score")),
			"moves": int(dataFloat(state, "moves")), "max_tile": int(dataFloat(state, "max_tile")),
		}, true
	case "minesweeper":
		revealed, ok := parseMineGrid(state["revealed"])
		if !ok {
			return nil, false
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(state["flagged"], rows, cols)
		if !ok {
			return nil, false
		}
		return map[string]any{
			"revealed": revealed, "flagged": flagged,
			"safe_revealed": int(dataFloat(state, "safe_revealed")),
			"safe_total":    int(dataFloat(state, "safe_total")),
		}, true
	case "snake":
		cells, ok := parseSnakeCells(state["snake"])
		if !ok {
			return nil, false
		}
		foodX, foodY, _ := dataPoint(state, "food")
		return map[string]any{
			"snake": cells, "food": map[string]any{"x": int(foodX), "y": int(foodY)},
			"direction": dataString(state, "direction"), "length": int(dataFloat(state, "length")),
		}, true
	case "chrome-dino":
		obstacles, ok := state["obstacles"].([]any)
		if !ok {
			return nil, false
		}
		return map[string]any{
			"dino_y": dataFloat(state, "dino_y"), "dino_vy": dataFloat(state, "dino_vy"),
			"on_ground": dataBool(state, "on_ground"), "obstacles": obstacles,
			"distance": int(dataFloat(state, "distance")), "passed": int(dataFloat(state, "passed")),
		}, true
	case "flappy-bird":
		pipes, ok := state["pipes"].([]any)
		if !ok {
			return nil, false
		}
		return map[string]any{
			"bird_y": dataFloat(state, "bird_y"), "bird_vy": dataFloat(state, "bird_vy"),
			"pipes": pipes, "passed": int(dataFloat(state, "passed")),
		}, true
	case "pong":
		projection := map[string]any{
			"paddle_y": dataFloat(state, "paddle_y"),
			"returns":  int(dataFloat(state, "returns")),
			"misses":   int(dataFloat(state, "misses")),
		}
		if ball, ok := state["ball"].(map[string]any); ok {
			projection["ball"] = map[string]any{
				"x": dataFloat(ball, "x"), "y": dataFloat(ball, "y"),
				"vx": dataFloat(ball, "vx"), "vy": dataFloat(ball, "vy"),
			}
		}
		return projection, true
	case "tetris":
		board, ok := parseBoard(state["board"])
		if !ok {
			return nil, false
		}
		projection := map[string]any{
			"board": board, "lines": int(dataFloat(state, "lines")),
			"score": int(dataFloat(state, "score")), "pieces": int(dataFloat(state, "pieces")),
		}
		if shape, x, y, rot, ok := parseActivePiece(state["active"]); ok {
			projection["active"] = map[string]any{"shape": shape, "x": x, "y": y, "rot": rot}
		}
		return projection, true
	case "rhythm":
		projection := map[string]any{
			"hits": int(dataFloat(state, "hits")), "misses": int(dataFloat(state, "misses")),
		}
		if next, ok := state["next"].(map[string]any); ok && next != nil {
			projection["next_lane"] = int(dataFloat(next, "lane"))
		}
		return projection, true
	default:
		return nil, false
	}
}
