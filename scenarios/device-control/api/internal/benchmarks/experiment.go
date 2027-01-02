package benchmarks

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

const (
	OutcomePassed  = "passed"
	OutcomeFailed  = "failed"
	OutcomeTimeout = "timeout"
	OutcomeInvalid = "invalid"
	OutcomeError   = "error"

	StopGateFailed      = "gate_failed"
	StopTargetMet       = "target_met"
	StopBelowTarget     = "below_target"
	StopDominated       = "dominated"
	StopTooManyFailures = "too_many_failures"
	StopMaxTrials       = "max_trials"
	StopBudgetExhausted = "budget_exhausted"
	StopContextCanceled = "context_cancelled"
	StopExecutorError   = "executor_error"
)

// ControllerSpec selects a controller implementation and its experiment
// options. Two specs may share a kind and differ only in Options (for example
// typing text mode vs per-key mode), so ID is the arm identity.
type ControllerSpec struct {
	ID      string            `json:"id"`
	Name    string            `json:"name,omitempty"`
	Kind    string            `json:"kind"`
	Version int               `json:"version,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
	Options map[string]any    `json:"options,omitempty"`
}

func (c ControllerSpec) EffectiveID() string {
	if id := strings.TrimSpace(c.ID); id != "" {
		return id
	}
	return strings.TrimSpace(c.Kind)
}

func (c ControllerSpec) OptionString(name, fallback string) string {
	if value, ok := c.Options[name].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func (c ControllerSpec) OptionInt(name string, fallback int) int {
	switch value := c.Options[name].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return fallback
	}
}

func (c ControllerSpec) OptionStrings(name string) []string {
	switch value := c.Options[name].(type) {
	case []string:
		return append([]string(nil), value...)
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{value}
	default:
		return nil
	}
}

func (c ControllerSpec) OptionBool(name string) bool {
	switch value := c.Options[name].(type) {
	case bool:
		return value
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "yes", "on":
			return true
		}
	}
	return false
}

func (c ControllerSpec) OptionMap(name string) map[string]string {
	switch value := c.Options[name].(type) {
	case map[string]string:
		return value
	case map[string]any:
		out := make(map[string]string, len(value))
		for key, item := range value {
			if text, ok := item.(string); ok {
				out[key] = text
			}
		}
		return out
	default:
		return nil
	}
}

// TrialSpec is one bounded attempt handed to a controller executor.
type TrialSpec struct {
	ExperimentID string
	Benchmark    Benchmark
	Controller   ControllerSpec
	Trial        int
	Seed         int64
	Timeout      time.Duration
	Playground   string
	// Worker is the zero-based concurrent worker slot assigned to this trial.
	// Executors that own per-session state (for example a managed browser)
	// may open one isolated session per worker. Zero is always the first slot.
	Worker int
}

// TrialResult is one measured attempt. Metric is nil when the attempt did not
// produce a measurement; failures with a metric stay in the denominator.
type TrialResult struct {
	Seed             int64          `json:"seed,omitempty"` // Assigned fixture seed, absent from historical trials.
	BenchmarkID      string         `json:"benchmark_id"`
	ControllerID     string         `json:"controller_id"`
	Trial            int            `json:"trial"`
	Outcome          string         `json:"outcome"`
	Metric           *float64       `json:"metric,omitempty"`
	Success          bool           `json:"success"`
	Reason           string         `json:"reason,omitempty"`
	WallMS           int64          `json:"wall_ms"`
	Actions          int            `json:"actions"`
	ObservationCalls int            `json:"observation_calls,omitempty"`
	InferenceCalls   int            `json:"inference_calls,omitempty"`
	InputTokens      int            `json:"input_tokens,omitempty"`
	OutputTokens     int            `json:"output_tokens,omitempty"`
	CostMicros       int64          `json:"cost_micros,omitempty"`
	Evidence         map[string]any `json:"evidence,omitempty"`
}

// EarlyStopPolicy controls when an arm stops and when successive halving
// removes a configuration. Zero values select the documented defaults.
type EarlyStopPolicy struct {
	MinTrials         int      `json:"min_trials,omitempty" yaml:"min_trials,omitempty"`
	MaxTrials         int      `json:"max_trials,omitempty" yaml:"max_trials,omitempty"`
	RoundTrials       int      `json:"round_trials,omitempty" yaml:"round_trials,omitempty"`
	MaxFailures       int      `json:"max_failures,omitempty" yaml:"max_failures,omitempty"`
	Patience          int      `json:"patience,omitempty" yaml:"patience,omitempty"`
	Eta               float64  `json:"eta,omitempty" yaml:"eta,omitempty"`
	MaxTotalTrials    int      `json:"max_total_trials,omitempty" yaml:"max_total_trials,omitempty"`
	MaxWallMS         int64    `json:"max_wall_ms,omitempty" yaml:"max_wall_ms,omitempty"`
	MaxActions        int64    `json:"max_actions,omitempty" yaml:"max_actions,omitempty"`
	MaxCostMicros     int64    `json:"max_cost_micros,omitempty" yaml:"max_cost_micros,omitempty"`
	Target            *float64 `json:"target,omitempty" yaml:"target,omitempty"`
	StopWhenTargetMet *bool    `json:"stop_when_target_met,omitempty" yaml:"stop_when_target_met,omitempty"`
	StopBelowTarget   *bool    `json:"stop_below_target,omitempty" yaml:"stop_below_target,omitempty"`
}

func (p EarlyStopPolicy) normalized(benchmark Benchmark) EarlyStopPolicy {
	if p.MinTrials < 1 {
		p.MinTrials = 1
	}
	if p.MaxTrials < 1 {
		p.MaxTrials = benchmark.Protocol.Trials
	}
	if p.MaxTrials < 1 {
		p.MaxTrials = 1
	}
	if p.MinTrials > p.MaxTrials {
		p.MinTrials = p.MaxTrials
	}
	if p.RoundTrials < 1 {
		p.RoundTrials = 1
	}
	if p.RoundTrials > p.MaxTrials {
		p.RoundTrials = p.MaxTrials
	}
	if p.Patience < 1 {
		p.Patience = 1
	}
	if p.Eta <= 1 {
		p.Eta = 2
	}
	if p.Target == nil && benchmark.Metric.Target != nil {
		target := *benchmark.Metric.Target
		p.Target = &target
	}
	if p.StopWhenTargetMet == nil {
		value := true
		p.StopWhenTargetMet = &value
	}
	if p.StopBelowTarget == nil {
		value := true
		p.StopBelowTarget = &value
	}
	return p
}

// ExperimentRequest declares a benchmark × controller matrix.
type ExperimentRequest struct {
	Benchmarks  []string          `json:"benchmarks"`
	Controllers []ControllerSpec  `json:"controllers"`
	Policy      EarlyStopPolicy   `json:"policy,omitempty"`
	Seed        int64             `json:"seed,omitempty"`
	Context     map[string]string `json:"context,omitempty"`
	// Workers bounds how many arms execute a round concurrently. Zero means
	// one (sequential). Concurrent arms are isolated by worker slot so a
	// stateful executor can keep one independent session per slot.
	Workers int `json:"workers,omitempty"`
	// RouteDecisionID binds this run to a persisted benchmark router decision.
	// The decision owns benchmark, context and selected controller; completion
	// is recorded automatically as D-102 route feedback.
	RouteDecisionID string `json:"route_decision_id,omitempty"`
	RouteNote       string `json:"route_note,omitempty"`
}

const maxExperimentWorkers = 16

func effectiveWorkers(requested int) int {
	if requested < 1 {
		return 1
	}
	if requested > maxExperimentWorkers {
		return maxExperimentWorkers
	}
	return requested
}

// ArmState carries the trials and decisions for one benchmark/controller pair.
type ArmState struct {
	BenchmarkID      string         `json:"benchmark_id"`
	Controller       ControllerSpec `json:"controller"`
	Status           string         `json:"status"`
	StopReason       string         `json:"stop_reason,omitempty"`
	StopDetail       string         `json:"stop_detail,omitempty"`
	Trials           []TrialResult  `json:"trials,omitempty"`
	TrialsRun        int            `json:"trials_run"`
	ValidTrials      int            `json:"valid_trials"`
	PassedTrials     int            `json:"passed_trials"`
	FailedTrials     int            `json:"failed_trials"`
	InvalidTrials    int            `json:"invalid_trials"`
	MetricMedian     *float64       `json:"metric_median,omitempty"`
	MetricP95        *float64       `json:"metric_p95,omitempty"`
	BestMetric       *float64       `json:"best_metric,omitempty"`
	SuccessRate      *float64       `json:"success_rate,omitempty"`
	Actions          int64          `json:"actions"`
	WallMS           int64          `json:"wall_ms"`
	ActionsPerSecond *float64       `json:"actions_per_second,omitempty"`
	InferenceCalls   int            `json:"inference_calls,omitempty"`
	InputTokens      int            `json:"input_tokens,omitempty"`
	OutputTokens     int            `json:"output_tokens,omitempty"`
	CostMicros       int64          `json:"cost_micros"`
	belowRounds      int
}

func (a *ArmState) Key() string { return a.BenchmarkID + "/" + a.Controller.EffectiveID() }

func (a *ArmState) Active() bool { return a.Status == "active" }

// Event is one live experiment event. Sequence is monotonic within an
// experiment so a subscriber can resume deterministically.
type Event struct {
	Sequence     int64        `json:"sequence"`
	At           time.Time    `json:"at"`
	Type         string       `json:"type"`
	ExperimentID string       `json:"experiment_id"`
	BenchmarkID  string       `json:"benchmark_id,omitempty"`
	ControllerID string       `json:"controller_id,omitempty"`
	Trial        int          `json:"trial,omitempty"`
	Result       *TrialResult `json:"result,omitempty"`
	StopReason   string       `json:"stop_reason,omitempty"`
	Detail       string       `json:"detail,omitempty"`
	Message      string       `json:"message,omitempty"`
}

// Experiment is the durable/live state of one request. Environment records
// the host and catalog identity so a result can be reproduced or compared.
type Experiment struct {
	ID           string                   `json:"id"`
	Status       string                   `json:"status"`
	Request      ExperimentRequest        `json:"request"`
	Optimization *OptimizationSummary     `json:"optimization,omitempty"`
	Context      map[string]string        `json:"context,omitempty"`
	Environment  map[string]string        `json:"environment,omitempty"`
	Arms         []ArmState               `json:"arms"`
	Winners      map[string]string        `json:"winners,omitempty"`
	Frontier     map[string][]ParetoPoint `json:"pareto_frontier,omitempty"`
	StartedAt    time.Time                `json:"started_at"`
	FinishedAt   *time.Time               `json:"finished_at,omitempty"`
	RouteCapture *routecapture.Result     `json:"route_capture,omitempty"`
	Error        string                   `json:"error,omitempty"`
}

// TrialExecutor performs one trial. Implementations must honor ctx and return
// a result even when the benchmark did not pass; an error means the trial
// could not be executed at all.
type TrialExecutor interface {
	Execute(ctx context.Context, trial TrialSpec) (TrialResult, error)
}

// TrialExecutorFunc adapts a function.
type TrialExecutorFunc func(context.Context, TrialSpec) (TrialResult, error)

func (f TrialExecutorFunc) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	return f(ctx, trial)
}

// TrialGater lets an executor fail an arm before any trial runs.
type TrialGater interface {
	Gate(ctx context.Context, benchmark Benchmark, controller ControllerSpec) error
}

// ValidateRequest checks catalog membership and arm uniqueness.
func ValidateRequest(catalog Catalog, req ExperimentRequest) error {
	if len(req.Benchmarks) == 0 {
		return fmt.Errorf("choose at least one benchmark")
	}
	if len(req.Controllers) == 0 {
		return fmt.Errorf("choose at least one controller")
	}
	seenBenchmark := map[string]bool{}
	for _, id := range req.Benchmarks {
		if seenBenchmark[id] {
			return fmt.Errorf("benchmark %q is repeated", id)
		}
		seenBenchmark[id] = true
		item, ok := catalog.Benchmark(id)
		if !ok {
			return fmt.Errorf("unknown benchmark %q", id)
		}
		if item.Status != StatusAvailable {
			reason := item.RequiresSetup
			if reason == "" {
				reason = "not implemented yet"
			}
			return fmt.Errorf("benchmark %q is %s: %s", id, item.Status, reason)
		}
	}
	seenController := map[string]bool{}
	for _, spec := range req.Controllers {
		id := spec.EffectiveID()
		if id == "" {
			return fmt.Errorf("controller requires an id or kind")
		}
		if seenController[id] {
			return fmt.Errorf("controller id %q is repeated", id)
		}
		seenController[id] = true
		if _, ok := Controller(spec.Kind); !ok {
			return fmt.Errorf("unknown controller kind %q", spec.Kind)
		}
		if raw, ok := spec.Options["trial_timeout_ms"]; ok && raw != nil {
			timeout := spec.OptionInt("trial_timeout_ms", 0)
			if timeout < 100 || timeout > 600000 {
				return fmt.Errorf("controller %q trial_timeout_ms must be between 100 and 600000", id)
			}
		}
	}
	if _, err := normalizeContextMap(req.Context); err != nil {
		return err
	}
	if req.Workers < 0 || req.Workers > maxExperimentWorkers {
		return fmt.Errorf("experiment workers must be between 1 and %d", maxExperimentWorkers)
	}
	return nil
}

const (
	maxContextEntries = 16
	maxContextKey     = 64
	maxContextValue   = 256
)

// normalizeContextMap validates and trims a context declaration. Context is
// the evidence scope for contextual routing (platform, application, task
// class, hardware, ...); it never changes benchmark fixtures or controllers.
func copyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	out := make(map[string]string, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func normalizeContextMap(context map[string]string) (map[string]string, error) {
	if len(context) == 0 {
		return nil, nil
	}
	if len(context) > maxContextEntries {
		return nil, fmt.Errorf("experiment context has %d entries; the bound is %d", len(context), maxContextEntries)
	}
	out := make(map[string]string, len(context))
	for rawKey, rawValue := range context {
		key := strings.TrimSpace(rawKey)
		value := strings.TrimSpace(rawValue)
		if key == "" {
			return nil, fmt.Errorf("experiment context keys must not be empty")
		}
		if value == "" {
			return nil, fmt.Errorf("experiment context value for %q must not be empty", key)
		}
		if len(key) > maxContextKey {
			return nil, fmt.Errorf("experiment context key %q exceeds %d bytes", key, maxContextKey)
		}
		if len(value) > maxContextValue {
			return nil, fmt.Errorf("experiment context value for %q exceeds %d bytes", key, maxContextValue)
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("experiment context key %q is repeated after trimming", key)
		}
		out[key] = value
	}
	return out, nil
}

// RunExperiment executes the matrix with early stopping. emit is optional;
// events are also stored on the returned snapshot by the caller.
func RunExperiment(ctx context.Context, catalog Catalog, id string, req ExperimentRequest, executor TrialExecutor, emit func(Event)) Experiment {
	started := time.Now().UTC()
	contextCopy, _ := normalizeContextMap(req.Context)
	if contextCopy != nil {
		req.Context = contextCopy
	}
	exp := Experiment{ID: id, Status: "running", Request: req, Context: copyStringMap(contextCopy), StartedAt: started, Winners: map[string]string{}}
	if err := ValidateRequest(catalog, req); err != nil {
		exp.Status = "failed"
		exp.Error = err.Error()
		finished := time.Now().UTC()
		exp.FinishedAt = &finished
		return exp
	}
	sequence := int64(0)
	send := func(event Event) {
		sequence++
		event.Sequence = sequence
		event.ExperimentID = id
		event.At = time.Now().UTC()
		if emit != nil {
			emit(event)
		}
	}
	if closer, ok := executor.(interface{ Close(context.Context) error }); ok {
		defer func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = closer.Close(closeCtx)
		}()
	}
	benchmarks := make(map[string]Benchmark, len(req.Benchmarks))
	groups := make(map[string][]*ArmState, len(req.Benchmarks))
	for _, benchmarkID := range req.Benchmarks {
		item, _ := catalog.Benchmark(benchmarkID)
		benchmarks[benchmarkID] = item
		for _, controller := range req.Controllers {
			if controller.Name == "" {
				controller.Name = controller.EffectiveID()
			}
			exp.Arms = append(exp.Arms, ArmState{
				BenchmarkID: benchmarkID, Controller: controller, Status: "active",
			})
		}
	}
	// Pointers into exp.Arms become stale if the slice is appended; build them
	// once and keep the slice fixed for the rest of the run.
	armRefs := make([]*ArmState, len(exp.Arms))
	for i := range exp.Arms {
		armRefs[i] = &exp.Arms[i]
	}
	for _, arm := range armRefs {
		groups[arm.BenchmarkID] = append(groups[arm.BenchmarkID], arm)
	}

	send(Event{Type: "experiment_started", Message: fmt.Sprintf("%d benchmarks × %d controllers", len(req.Benchmarks), len(req.Controllers))})

	gater, _ := executor.(TrialGater)
	for _, arm := range armRefs {
		item := benchmarks[arm.BenchmarkID]
		if gater != nil {
			if err := gater.Gate(ctx, item, arm.Controller); err != nil {
				arm.Status = "stopped"
				arm.StopReason = StopGateFailed
				arm.StopDetail = err.Error()
				send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopGateFailed, Detail: err.Error()})
				continue
			}
		}
	}

	policies := make(map[string]EarlyStopPolicy, len(req.Benchmarks))
	for benchmarkID, item := range benchmarks {
		policies[benchmarkID] = req.Policy.normalized(item)
	}
	runStart := time.Now()
	totalTrials := 0
	var totalActions int64
	var totalCost int64
	stopAll := func(reason, detail string) {
		for _, arm := range armRefs {
			if arm.Active() {
				arm.Status = "stopped"
				arm.StopReason = reason
				arm.StopDetail = detail
				updateArmStats(arm)
				send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: reason, Detail: detail})
			}
		}
	}

	budgetExceededWithPending := func(policy EarlyStopPolicy, pendingTrials int) (bool, string) {
		if policy.MaxTotalTrials > 0 && totalTrials+pendingTrials >= policy.MaxTotalTrials {
			return true, fmt.Sprintf("max_total_trials %d reached", policy.MaxTotalTrials)
		}
		if policy.MaxWallMS > 0 && time.Since(runStart).Milliseconds() >= policy.MaxWallMS {
			return true, fmt.Sprintf("max_wall_ms %d reached", policy.MaxWallMS)
		}
		if policy.MaxActions > 0 && totalActions >= policy.MaxActions {
			return true, fmt.Sprintf("max_actions %d reached", policy.MaxActions)
		}
		if policy.MaxCostMicros > 0 && totalCost >= policy.MaxCostMicros {
			return true, fmt.Sprintf("max_cost_micros %d reached", policy.MaxCostMicros)
		}
		return false, ""
	}
	budgetExceeded := func(policy EarlyStopPolicy) (bool, string) {
		return budgetExceededWithPending(policy, 0)
	}

	if ctx.Err() != nil {
		stopAll(StopContextCanceled, ctx.Err().Error())
		exp.Status = "cancelled"
		finished := time.Now().UTC()
		exp.FinishedAt = &finished
		return exp
	}

	workers := effectiveWorkers(req.Workers)
	type trialTask struct {
		arm         *ArmState
		item        Benchmark
		policy      EarlyStopPolicy
		trialNumber int
		seed        int64
		timeout     time.Duration
		worker      int
		result      TrialResult
		err         error
		trialErr    error
		wallMS      int64
	}
	runTask := func(task *trialTask) {
		trialCtx, cancel := context.WithTimeout(ctx, task.timeout)
		startedTrial := time.Now()
		task.result, task.err = executor.Execute(trialCtx, TrialSpec{
			ExperimentID: id, Benchmark: task.item, Controller: task.arm.Controller,
			Trial: task.trialNumber, Seed: task.seed, Timeout: task.timeout, Worker: task.worker,
		})
		task.trialErr = trialCtx.Err()
		cancel()
		task.wallMS = time.Since(startedTrial).Milliseconds()
	}

	round := 0
	for {
		activeAny := false
		for _, group := range groups {
			for _, arm := range group {
				if arm.Active() {
					activeAny = true
				}
			}
		}
		if !activeAny {
			break
		}
		if ctx.Err() != nil {
			stopAll(StopContextCanceled, ctx.Err().Error())
			exp.Status = "cancelled"
			finished := time.Now().UTC()
			exp.FinishedAt = &finished
			return exp
		}
		// Round-robin across benchmarks/controllers keeps conditions fair.
		round++
		ran := make(map[*ArmState]int)
		// Each wave schedules at most one trial per active arm so early-stop
		// decisions on one arm cannot be invalidated by another pending trial
		// of the same arm. Workers run different arms in parallel.
	waveLoop:
		for {
			tasks := make([]*trialTask, 0)
			stoppedByBudget := false
			for _, benchmarkID := range req.Benchmarks {
				policy := policies[benchmarkID]
				item := benchmarks[benchmarkID]
				for _, arm := range groups[benchmarkID] {
					if !arm.Active() || ran[arm] >= policy.RoundTrials || arm.TrialsRun >= policy.MaxTrials {
						continue
					}
					if exceeded, detail := budgetExceededWithPending(policy, len(tasks)); exceeded {
						stopAll(StopBudgetExhausted, detail)
						stoppedByBudget = true
						break
					}
					trialNumber := arm.TrialsRun + 1
					timeout := time.Duration(item.Protocol.TimeoutMS) * time.Millisecond
					if override := arm.Controller.OptionInt("trial_timeout_ms", 0); override > 0 {
						timeout = time.Duration(override) * time.Millisecond
					}
					if timeout <= 0 {
						timeout = 30 * time.Second
					}
					// Pair fixtures by attempt across controllers, regardless of scheduling or labels.
					seed := req.Seed + int64(trialNumber)*7919
					if seed == 0 { // Playground pages use the clock when given zero.
						seed = 1
					}
					tasks = append(tasks, &trialTask{
						arm: arm, item: item, policy: policy, trialNumber: trialNumber,
						seed: seed, timeout: timeout,
					})
				}
				if stoppedByBudget {
					break
				}
			}
			if stoppedByBudget {
				break waveLoop
			}
			if len(tasks) == 0 {
				break
			}
			for _, task := range tasks {
				send(Event{Type: "trial_started", BenchmarkID: task.arm.BenchmarkID, ControllerID: task.arm.Controller.EffectiveID(), Trial: task.trialNumber})
			}
			if workers == 1 || len(tasks) == 1 {
				for _, task := range tasks {
					runTask(task)
				}
			} else {
				slots := workers
				if slots > len(tasks) {
					slots = len(tasks)
				}
				jobs := make(chan int)
				var wait sync.WaitGroup
				for slot := 0; slot < slots; slot++ {
					wait.Add(1)
					go func(slot int) {
						defer wait.Done()
						for index := range jobs {
							tasks[index].worker = slot
							runTask(tasks[index])
						}
					}(slot)
				}
				for index := range tasks {
					jobs <- index
				}
				close(jobs)
				wait.Wait()
			}
			// Apply results in deterministic scheduling order so event
			// sequences, budget accounting and winner selection stay
			// reproducible regardless of completion timing.
			for _, task := range tasks {
				arm := task.arm
				result := task.result
				if task.err != nil {
					outcome := OutcomeError
					if errors.Is(task.trialErr, context.DeadlineExceeded) || errors.Is(task.err, context.DeadlineExceeded) {
						outcome = OutcomeTimeout
					}
					result = TrialResult{BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), Trial: task.trialNumber, Outcome: outcome, Success: false, Reason: task.err.Error(), WallMS: task.wallMS}
				} else if result.WallMS == 0 {
					result.WallMS = task.wallMS
				}
				result.BenchmarkID, result.ControllerID, result.Trial = arm.BenchmarkID, arm.Controller.EffectiveID(), task.trialNumber
				result.Seed = task.seed
				if result.WallMS < 0 {
					result.WallMS = 0
				}
				if result.Outcome == "" {
					if result.Success {
						result.Outcome = OutcomePassed
					} else {
						result.Outcome = OutcomeFailed
					}
				}
				arm.Trials = append(arm.Trials, result)
				arm.TrialsRun++
				totalTrials++
				totalActions += int64(result.Actions)
				totalCost += result.CostMicros
				updateArmStats(arm)
				ran[arm]++
				send(Event{Type: "trial_finished", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), Trial: task.trialNumber, Result: &result})
				evaluateTerminal(arm, task.item, task.policy, send)
			}
			if ctx.Err() != nil {
				stopAll(StopContextCanceled, ctx.Err().Error())
				exp.Status = "cancelled"
				finished := time.Now().UTC()
				exp.FinishedAt = &finished
				return exp
			}
		}
		if ctx.Err() != nil {
			stopAll(StopContextCanceled, ctx.Err().Error())
			exp.Status = "cancelled"
			finished := time.Now().UTC()
			exp.FinishedAt = &finished
			return exp
		}
		// Per-round evaluation: target, below-target patience, max trials and
		// successive halving across the remaining controllers.
		for _, benchmarkID := range req.Benchmarks {
			policy := policies[benchmarkID]
			item := benchmarks[benchmarkID]
			group := groups[benchmarkID]
			for _, arm := range group {
				if !arm.Active() || arm.TrialsRun < policy.MinTrials {
					continue
				}
				if arm.TrialsRun >= policy.MaxTrials {
					arm.Status = "stopped"
					arm.StopReason = StopMaxTrials
					arm.StopDetail = fmt.Sprintf("reached max_trials %d", policy.MaxTrials)
					send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopMaxTrials, Detail: arm.StopDetail})
					continue
				}
				if policy.Target != nil && arm.MetricMedian != nil {
					if armMeetsTarget(arm, *policy.Target, item.Metric.Direction) {
						if policy.StopWhenTargetMet != nil && *policy.StopWhenTargetMet {
							arm.Status = "stopped"
							arm.StopReason = StopTargetMet
							arm.StopDetail = fmt.Sprintf("median %.2f %s met target %.2f", *arm.MetricMedian, item.Metric.Unit, *policy.Target)
							send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopTargetMet, Detail: arm.StopDetail})
						}
						continue
					}
					if policy.StopBelowTarget != nil && *policy.StopBelowTarget {
						arm.belowRounds++
						if arm.belowRounds >= policy.Patience {
							arm.Status = "stopped"
							arm.StopReason = StopBelowTarget
							arm.StopDetail = fmt.Sprintf("median %.2f %s below target %.2f after %d round(s)", *arm.MetricMedian, item.Metric.Unit, *policy.Target, arm.belowRounds)
							send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopBelowTarget, Detail: arm.StopDetail})
							continue
						}
					}
				}
				// No valid measurement after the minimum sample is a failed arm.
				if arm.ValidTrials == 0 {
					arm.Status = "stopped"
					arm.StopReason = StopTooManyFailures
					arm.StopDetail = fmt.Sprintf("no valid measurement in %d trial(s)", arm.TrialsRun)
					send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopTooManyFailures, Detail: arm.StopDetail})
				}
			}
			eliminateDominated(benchmarkID, item, group, policy, send)
		}
		if exceeded, detail := budgetExceeded(req.Policy.normalized(Benchmark{})); exceeded {
			stopAll(StopBudgetExhausted, detail)
		}
	}

	// Determine a winner per benchmark: prefer an arm that met target, then
	// the best measured metric; never invent a winner with no valid trial.
	for _, benchmarkID := range req.Benchmarks {
		item := benchmarks[benchmarkID]
		var best *ArmState
		for _, arm := range groups[benchmarkID] {
			if arm.ValidTrials == 0 || arm.MetricMedian == nil {
				continue
			}
			if best == nil || better(*arm.MetricMedian, *best.MetricMedian, item.Metric.Direction) {
				best = arm
			}
		}
		if best != nil {
			exp.Winners[benchmarkID] = best.Key()
		}
	}
	exp.Frontier = computeFrontier(groups, benchmarks)
	// Any arm never stopped (for example validation skipped it) is closed.
	for _, arm := range armRefs {
		if arm.Active() {
			arm.Status = "stopped"
			arm.StopReason = StopMaxTrials
			arm.StopDetail = "trial budget completed"
		}
	}
	exp.Status = "completed"
	finished := time.Now().UTC()
	exp.FinishedAt = &finished
	send(Event{Type: "experiment_finished", Message: fmt.Sprintf("experiment completed with %d trial(s)", totalTrials)})
	return exp
}

func evaluateTerminal(arm *ArmState, item Benchmark, policy EarlyStopPolicy, send func(Event)) {
	if !arm.Active() || arm.TrialsRun < policy.MinTrials {
		return
	}
	_ = item
	if policy.MaxFailures > 0 && arm.FailedTrials+arm.InvalidTrials >= policy.MaxFailures {
		arm.Status = "stopped"
		arm.StopReason = StopTooManyFailures
		arm.StopDetail = fmt.Sprintf("%d failed/invalid trial(s) reached max_failures %d", arm.FailedTrials+arm.InvalidTrials, policy.MaxFailures)
		send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopTooManyFailures, Detail: arm.StopDetail})
		return
	}
	if policy.Target != nil && arm.MetricMedian != nil && policy.StopWhenTargetMet != nil && *policy.StopWhenTargetMet &&
		armMeetsTarget(arm, *policy.Target, item.Metric.Direction) {
		arm.Status = "stopped"
		arm.StopReason = StopTargetMet
		arm.StopDetail = fmt.Sprintf("median %.2f %s met target %.2f", *arm.MetricMedian, item.Metric.Unit, *policy.Target)
		send(Event{Type: "arm_stopped", BenchmarkID: arm.BenchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopTargetMet, Detail: arm.StopDetail})
	}
}

func eliminateDominated(benchmarkID string, item Benchmark, group []*ArmState, policy EarlyStopPolicy, send func(Event)) {
	active := make([]*ArmState, 0, len(group))
	for _, arm := range group {
		if arm.Active() && arm.TrialsRun >= policy.MinTrials {
			active = append(active, arm)
		}
	}
	if len(active) <= 1 {
		return
	}
	keep := int(math.Ceil(float64(len(active)) / policy.Eta))
	if keep < 1 {
		keep = 1
	}
	if keep >= len(active) {
		return
	}
	sort.SliceStable(active, func(i, j int) bool {
		left, right := active[i], active[j]
		if left.MetricMedian == nil {
			return false
		}
		if right.MetricMedian == nil {
			return true
		}
		if *left.MetricMedian == *right.MetricMedian {
			return left.TrialsRun > right.TrialsRun
		}
		return better(*left.MetricMedian, *right.MetricMedian, item.Metric.Direction)
	})
	leader := active[0]
	for _, arm := range active[keep:] {
		arm.Status = "stopped"
		arm.StopReason = StopDominated
		detail := fmt.Sprintf("ranked %d of %d in round halving", indexOfArm(active, arm)+1, len(active))
		if leader.MetricMedian != nil && arm.MetricMedian != nil {
			detail += fmt.Sprintf("; leader %s median %.2f %s", leader.Controller.EffectiveID(), *leader.MetricMedian, item.Metric.Unit)
		}
		arm.StopDetail = detail
		send(Event{Type: "arm_stopped", BenchmarkID: benchmarkID, ControllerID: arm.Controller.EffectiveID(), StopReason: StopDominated, Detail: detail})
	}
}

func indexOfArm(arms []*ArmState, want *ArmState) int {
	for index, arm := range arms {
		if arm == want {
			return index
		}
	}
	return -1
}

func updateArmStats(arm *ArmState) {
	values := make([]float64, 0, len(arm.Trials))
	arm.ValidTrials, arm.PassedTrials, arm.FailedTrials, arm.InvalidTrials = 0, 0, 0, 0
	arm.Actions, arm.WallMS, arm.CostMicros = 0, 0, 0
	arm.InferenceCalls, arm.InputTokens, arm.OutputTokens = 0, 0, 0
	for _, result := range arm.Trials {
		arm.Actions += int64(result.Actions)
		arm.WallMS += result.WallMS
		arm.CostMicros += result.CostMicros
		arm.InferenceCalls += result.InferenceCalls
		arm.InputTokens += result.InputTokens
		arm.OutputTokens += result.OutputTokens
		switch result.Outcome {
		case OutcomePassed:
			arm.PassedTrials++
		case OutcomeInvalid:
			arm.InvalidTrials++
		default:
			arm.FailedTrials++
		}
		// A fast failed trial is not an improvement. Metric statistics and
		// target/winner eligibility come only from passed trials; failures
		// stay in TrialsRun and SuccessRate's denominator.
		if result.Outcome == OutcomePassed && result.Metric != nil {
			values = append(values, *result.Metric)
			arm.ValidTrials++
		}
	}
	if len(values) > 0 {
		sorted := append([]float64(nil), values...)
		sort.Float64s(sorted)
		median := sorted[len(sorted)/2]
		if len(sorted)%2 == 0 {
			median = (sorted[len(sorted)/2-1] + sorted[len(sorted)/2]) / 2
		}
		arm.MetricMedian = &median
		p95Index := int(math.Ceil(0.95*float64(len(sorted)))) - 1
		if p95Index < 0 {
			p95Index = 0
		}
		p95 := sorted[p95Index]
		arm.MetricP95 = &p95
		// BestMetric is the numeric extreme; callers use the benchmark
		// direction when displaying "best". Recommendations recompute the
		// direction-aware best from persisted trials.
		high := sorted[len(sorted)-1]
		arm.BestMetric = &high
	} else {
		arm.MetricMedian, arm.MetricP95, arm.BestMetric = nil, nil, nil
	}
	total := len(arm.Trials)
	if total > 0 {
		successRate := float64(arm.PassedTrials) / float64(total)
		arm.SuccessRate = &successRate
	} else {
		arm.SuccessRate = nil
	}
	if arm.WallMS > 0 {
		rate := float64(arm.Actions) / (float64(arm.WallMS) / 1000.0)
		arm.ActionsPerSecond = &rate
	} else {
		arm.ActionsPerSecond = nil
	}
}

func armMeetsTarget(arm *ArmState, target float64, direction string) bool {
	if arm == nil || arm.MetricMedian == nil || arm.PassedTrials == 0 {
		return false
	}
	if arm.FailedTrials > 0 || arm.InvalidTrials > 0 || arm.PassedTrials != len(arm.Trials) {
		return false
	}
	return targetMet(*arm.MetricMedian, target, direction)
}

func targetMet(value, target float64, direction string) bool {
	if direction == DirectionLower {
		return value <= target
	}
	return value >= target
}

func better(left, right float64, direction string) bool {
	if direction == DirectionLower {
		return left < right
	}
	return left > right
}
