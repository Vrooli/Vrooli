package benchmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ExternalCommandRunner executes an operator-configured external benchmark
// adapter. The adapter owns the JSON contract on stdin/stdout; Device Control
// owns process lifecycle, cancellation and conversion into TrialResult.
//
// This keeps external suites (OSWorld, WebArena, MiniWoB++, AndroidWorld,
// ScreenSpot, ...) as declarations and adapters rather than reimplementing
// their environments inside Device Control.
type ExternalCommandRunner struct{}

// ExternalAdapterSchema names the stdin/stdout contract an external benchmark
// adapter implements. The request is one JSON object; operation selects
// "trial" (run one benchmark attempt) or "describe" (report setup readiness,
// task inventory and issues without consuming a trial).
const (
	ExternalAdapterSchema            = "vrooli.device-control.benchmark-adapter/v1"
	ExternalAdapterOperationTrial    = "trial"
	ExternalAdapterOperationDescribe = "describe"
	externalAdapterDefaultProbeMS    = 10000
	externalAdapterMaxTasks          = 2000
)

type externalTrialRequest struct {
	Schema       string         `json:"schema"`
	Operation    string         `json:"operation"`
	ExperimentID string         `json:"experiment_id,omitempty"`
	BenchmarkID  string         `json:"benchmark_id"`
	TaskID       string         `json:"task_id,omitempty"`
	TaskSet      string         `json:"task_set,omitempty"`
	Benchmark    Benchmark      `json:"benchmark"`
	Controller   ControllerSpec `json:"controller"`
	Trial        int            `json:"trial,omitempty"`
	Seed         int64          `json:"seed,omitempty"`
	TimeoutMS    int64          `json:"timeout_ms"`
}

type externalTrialOutput struct {
	Schema           string         `json:"schema,omitempty"`
	Metric           *float64       `json:"metric"`
	MetricName       string         `json:"metric_name,omitempty"`
	Success          bool           `json:"success"`
	Outcome          string         `json:"outcome,omitempty"`
	TaskID           string         `json:"task_id,omitempty"`
	Reason           string         `json:"reason,omitempty"`
	Details          map[string]any `json:"details,omitempty"`
	Actions          int            `json:"actions,omitempty"`
	ObservationCalls int            `json:"observation_calls,omitempty"`
	InferenceCalls   int            `json:"inference_calls,omitempty"`
	InputTokens      int            `json:"input_tokens,omitempty"`
	OutputTokens     int            `json:"output_tokens,omitempty"`
	CostMicros       int64          `json:"cost_micros,omitempty"`
}

type externalAdapterDescription struct {
	Schema       string         `json:"schema,omitempty"`
	Adapter      string         `json:"adapter"`
	Version      string         `json:"version,omitempty"`
	Ready        bool           `json:"ready"`
	Tasks        []string       `json:"tasks,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
	Issues       []string       `json:"issues,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
}

// ExternalAdapterDescription is the operator-facing result of probing an
// adapter with operation=describe. It reports setup readiness and issues
// without spending a benchmark trial.
type ExternalAdapterDescription struct {
	BenchmarkID  string         `json:"benchmark_id,omitempty"`
	Schema       string         `json:"schema"`
	Adapter      string         `json:"adapter"`
	Version      string         `json:"version,omitempty"`
	Ready        bool           `json:"ready"`
	Tasks        []string       `json:"tasks,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
	Issues       []string       `json:"issues,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
	CheckedAt    time.Time      `json:"checked_at"`
}

func externalTaskSelection(controller ControllerSpec) (string, string) {
	return controller.OptionString("task_id", ""), controller.OptionString("task_set", "")
}

func externalProbeTimeout(controller ControllerSpec) (time.Duration, error) {
	ms := controller.OptionInt("probe_timeout_ms", externalAdapterDefaultProbeMS)
	if ms < 100 || ms > 120000 {
		return 0, fmt.Errorf("external-command probe_timeout_ms must be between 100 and 120000")
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func externalCommand(benchmark Benchmark, controller ControllerSpec) []string {
	if len(benchmark.AdapterCommand) > 0 {
		return append([]string(nil), benchmark.AdapterCommand...)
	}
	command := controller.OptionString("command", "")
	if command == "" {
		return nil
	}
	out := []string{command}
	out = append(out, controller.OptionStrings("args")...)
	return out
}

// Gate checks that an external benchmark has a declared, executable adapter
// before any trial budget is spent.
func (r *ExternalCommandRunner) Gate(_ context.Context, benchmark Benchmark, controller ControllerSpec) error {
	if controller.Kind != ControllerExternalCommand {
		return fmt.Errorf("external runner requires %s, not %q", ControllerExternalCommand, controller.Kind)
	}
	if benchmark.Family != FamilyExternal {
		return fmt.Errorf("external-command adapter is for external benchmarks, not %q (%s)", benchmark.ID, benchmark.Family)
	}
	if benchmark.Adapter != "" && benchmark.Adapter != ControllerExternalCommand {
		return fmt.Errorf("benchmark %q declares adapter %q, not %s", benchmark.ID, benchmark.Adapter, ControllerExternalCommand)
	}
	command := externalCommand(benchmark, controller)
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return fmt.Errorf("benchmark %q requires a configured external-command adapter (benchmark.adapter_command or controller option command): %s", benchmark.ID, benchmark.RequiresSetup)
	}
	if _, err := exec.LookPath(command[0]); err != nil {
		return fmt.Errorf("external-command adapter %q is not executable: %w", command[0], err)
	}
	if _, err := externalProbeTimeout(controller); err != nil {
		return err
	}
	if taskID, taskSet := externalTaskSelection(controller); len(taskID) > 256 || len(taskSet) > 256 {
		return fmt.Errorf("external-command task_id and task_set must be at most 256 bytes")
	}
	return nil
}

// Execute runs one adapter process, sends the trial request on stdin and
// reads exactly one typed JSON outcome from stdout. A timeout or cancellation
// terminates the adapter and is reported as an execution error so the
// experiment records an honest timeout rather than a measurement.
type externalProcessOutput struct {
	stdout []byte
	stderr string
	wallMS int64
	runErr error
	ctxErr error
}

func (r *ExternalCommandRunner) runProcess(ctx context.Context, benchmark Benchmark, controller ControllerSpec, payload []byte) (externalProcessOutput, error) {
	command := externalCommand(benchmark, controller)
	if len(command) == 0 {
		return externalProcessOutput{}, fmt.Errorf("benchmark %q has no external-command adapter configured", benchmark.ID)
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stdin = bytes.NewReader(payload)
	if dir := controller.OptionString("working_dir", ""); dir != "" {
		cmd.Dir = dir
	}
	if env := controller.OptionMap("env"); len(env) > 0 {
		cmd.Env = mergedEnv(env)
	}
	configureProcessGroup(cmd)
	stdout := &limitedBuffer{limit: 1 << 20}
	stderr := &limitedBuffer{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	started := time.Now()
	runErr := cmd.Run()
	return externalProcessOutput{
		stdout: append([]byte(nil), stdout.Bytes()...),
		stderr: strings.TrimSpace(stderr.String()),
		wallMS: time.Since(started).Milliseconds(),
		runErr: runErr,
		ctxErr: ctx.Err(),
	}, nil
}

func (r *ExternalCommandRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	if trial.Controller.Kind != ControllerExternalCommand {
		return TrialResult{}, fmt.Errorf("external runner cannot execute controller kind %q", trial.Controller.Kind)
	}
	taskID, taskSet := externalTaskSelection(trial.Controller)
	request := externalTrialRequest{
		Schema:       ExternalAdapterSchema,
		Operation:    ExternalAdapterOperationTrial,
		ExperimentID: trial.ExperimentID,
		BenchmarkID:  trial.Benchmark.ID,
		TaskID:       taskID,
		TaskSet:      taskSet,
		Benchmark:    trial.Benchmark,
		Controller:   trial.Controller,
		Trial:        trial.Trial,
		Seed:         trial.Seed,
		TimeoutMS:    trial.Timeout.Milliseconds(),
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return TrialResult{}, fmt.Errorf("encode external trial request: %w", err)
	}
	run, err := r.runProcess(ctx, trial.Benchmark, trial.Controller, payload)
	if err != nil {
		return TrialResult{}, err
	}
	if run.ctxErr != nil {
		return TrialResult{}, fmt.Errorf("external benchmark command did not finish within %s: %w", trial.Timeout, run.ctxErr)
	}
	if run.runErr != nil {
		if run.stderr != "" {
			return TrialResult{}, fmt.Errorf("external benchmark command failed: %w: %s", run.runErr, run.stderr)
		}
		return TrialResult{}, fmt.Errorf("external benchmark command failed: %w", run.runErr)
	}
	var output externalTrialOutput
	decoder := json.NewDecoder(bytes.NewReader(run.stdout))
	if err := decoder.Decode(&output); err != nil {
		return TrialResult{}, fmt.Errorf("external benchmark command wrote invalid JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return TrialResult{}, fmt.Errorf("external benchmark command wrote trailing output after its result JSON")
	}
	if output.Schema != "" && output.Schema != ExternalAdapterSchema {
		return TrialResult{}, fmt.Errorf("external benchmark command returned unsupported schema %q", output.Schema)
	}
	if output.Metric != nil && invalidMetric(*output.Metric) {
		return TrialResult{}, fmt.Errorf("external benchmark command returned a non-finite metric")
	}
	if output.MetricName != "" && output.MetricName != trial.Benchmark.Metric.Name {
		return TrialResult{}, fmt.Errorf("external benchmark command reported metric %q; benchmark declares %q", output.MetricName, trial.Benchmark.Metric.Name)
	}
	if taskID != "" && output.TaskID != "" && output.TaskID != taskID {
		return TrialResult{}, fmt.Errorf("external benchmark command returned task %q; request selected %q", output.TaskID, taskID)
	}
	outcome := OutcomeFailed
	if output.Success {
		outcome = OutcomePassed
	}
	if output.Outcome != "" {
		switch output.Outcome {
		case OutcomePassed, OutcomeFailed, OutcomeError, OutcomeInvalid:
		default:
			return TrialResult{}, fmt.Errorf("external benchmark command returned unknown outcome %q", output.Outcome)
		}
		if (output.Outcome == OutcomePassed) != output.Success {
			return TrialResult{}, fmt.Errorf("external benchmark command outcome %q disagrees with success=%t", output.Outcome, output.Success)
		}
		outcome = output.Outcome
	}
	evidence := output.Details
	if output.TaskID != "" {
		if evidence == nil {
			evidence = map[string]any{}
		} else {
			copied := make(map[string]any, len(evidence)+1)
			for key, value := range evidence {
				copied[key] = value
			}
			evidence = copied
		}
		if _, exists := evidence["task_id"]; !exists {
			evidence["task_id"] = output.TaskID
		}
	}
	return TrialResult{
		BenchmarkID:      trial.Benchmark.ID,
		ControllerID:     trial.Controller.EffectiveID(),
		Trial:            trial.Trial,
		Outcome:          outcome,
		Metric:           output.Metric,
		Success:          output.Success,
		Reason:           output.Reason,
		WallMS:           run.wallMS,
		Actions:          output.Actions,
		ObservationCalls: output.ObservationCalls,
		InferenceCalls:   output.InferenceCalls,
		InputTokens:      output.InputTokens,
		OutputTokens:     output.OutputTokens,
		CostMicros:       output.CostMicros,
		Evidence:         evidence,
	}, nil
}

// Describe probes an external adapter with operation=describe. It reports
// setup readiness, upstream adapter identity, bounded task inventory and
// actionable issues without consuming a trial budget.
func (r *ExternalCommandRunner) Describe(ctx context.Context, benchmark Benchmark, controller ControllerSpec) (ExternalAdapterDescription, error) {
	if benchmark.Family != FamilyExternal {
		return ExternalAdapterDescription{}, fmt.Errorf("external adapter describe is for external benchmarks, not %q (%s)", benchmark.ID, benchmark.Family)
	}
	if controller.Kind != ControllerExternalCommand {
		return ExternalAdapterDescription{}, fmt.Errorf("external adapter describe requires %s, not %q", ControllerExternalCommand, controller.Kind)
	}
	probeTimeout, err := externalProbeTimeout(controller)
	if err != nil {
		return ExternalAdapterDescription{}, err
	}
	taskID, taskSet := externalTaskSelection(controller)
	payload, err := json.Marshal(externalTrialRequest{
		Schema: ExternalAdapterSchema, Operation: ExternalAdapterOperationDescribe,
		BenchmarkID: benchmark.ID, TaskID: taskID, TaskSet: taskSet,
		Benchmark: benchmark, Controller: controller, TimeoutMS: probeTimeout.Milliseconds(),
	})
	if err != nil {
		return ExternalAdapterDescription{}, fmt.Errorf("encode external describe request: %w", err)
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	run, err := r.runProcess(probeCtx, benchmark, controller, payload)
	if err != nil {
		return ExternalAdapterDescription{}, err
	}
	if run.ctxErr != nil {
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe did not finish within %s: %w", probeTimeout, run.ctxErr)
	}
	if run.runErr != nil {
		if run.stderr != "" {
			return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe failed: %w: %s", run.runErr, run.stderr)
		}
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe failed: %w", run.runErr)
	}
	var described externalAdapterDescription
	decoder := json.NewDecoder(bytes.NewReader(run.stdout))
	if err := decoder.Decode(&described); err != nil {
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe wrote invalid JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe wrote trailing output after its description JSON")
	}
	if described.Schema != "" && described.Schema != ExternalAdapterSchema {
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe returned unsupported schema %q", described.Schema)
	}
	described.Adapter = strings.TrimSpace(described.Adapter)
	if described.Adapter == "" || len(described.Adapter) > 128 {
		return ExternalAdapterDescription{}, fmt.Errorf("external benchmark adapter describe requires an adapter name up to 128 bytes")
	}
	if len(described.Tasks) > externalAdapterMaxTasks {
		described.Tasks = described.Tasks[:externalAdapterMaxTasks]
	}
	for index := range described.Issues {
		described.Issues[index] = strings.TrimSpace(described.Issues[index])
	}
	return ExternalAdapterDescription{
		BenchmarkID: benchmark.ID, Schema: ExternalAdapterSchema,
		Adapter: described.Adapter, Version: strings.TrimSpace(described.Version),
		Ready: described.Ready, Tasks: described.Tasks,
		Capabilities: described.Capabilities, Issues: described.Issues,
		Details: described.Details, CheckedAt: time.Now().UTC(),
	}, nil
}

func mergedEnv(overrides map[string]string) []string {
	values := os.Environ()
	index := make(map[string]int, len(values))
	for i, entry := range values {
		if key, _, found := strings.Cut(entry, "="); found {
			index[key] = i
		}
	}
	for key, value := range overrides {
		if strings.TrimSpace(key) == "" {
			continue
		}
		entry := key + "=" + value
		if at, ok := index[key]; ok {
			values[at] = entry
		} else {
			index[key] = len(values)
			values = append(values, entry)
		}
	}
	return values
}

type limitedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buffer.Write(p[:remaining])
		} else {
			_, _ = b.buffer.Write(p)
		}
	}
	// Report the full write so the child sees no broken pipe; excess output is
	// intentionally discarded while the process remains bounded by the timeout.
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte  { return b.buffer.Bytes() }
func (b *limitedBuffer) String() string { return b.buffer.String() }

// CompositeRunner dispatches each arm to the executor that owns its
// controller kind and closes any stateful executor when the experiment ends.
type CompositeRunner struct {
	Scripted     *ScriptedRunner
	External     *ExternalCommandRunner
	Agent        *AgentSessionRunner
	Architecture *ArchitectureRunner
}

func (r *CompositeRunner) Gate(ctx context.Context, benchmark Benchmark, controller ControllerSpec) error {
	switch controller.Kind {
	case ControllerScriptedBrowser, ControllerOllamaBrowser, ControllerGraphBrowser:
		if r == nil || r.Scripted == nil {
			return fmt.Errorf("%s controller is unavailable; configure a managed browser", controller.Kind)
		}
		return r.Scripted.Gate(ctx, benchmark, controller)
	case ControllerSimulated:
		return (&SimulationRunner{}).Gate(ctx, benchmark, controller)
	case ControllerArchitectureHarness:
		architecture := r.Architecture
		if architecture == nil {
			architecture = &ArchitectureRunner{}
		}
		return architecture.Gate(ctx, benchmark, controller)
	case ControllerAgentSession:
		if r == nil || r.Agent == nil {
			return fmt.Errorf("agent-session controller is unavailable; no device agent backend is configured")
		}
		return r.Agent.Gate(ctx, benchmark, controller)
	case ControllerExternalCommand:
		external := r.External
		if external == nil {
			external = &ExternalCommandRunner{}
		}
		return external.Gate(ctx, benchmark, controller)
	default:
		return fmt.Errorf("unknown controller kind %q", controller.Kind)
	}
}

func (r *CompositeRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	switch trial.Controller.Kind {
	case ControllerScriptedBrowser, ControllerOllamaBrowser, ControllerGraphBrowser:
		if r == nil || r.Scripted == nil {
			return TrialResult{}, fmt.Errorf("%s controller is unavailable; configure a managed browser", trial.Controller.Kind)
		}
		return r.Scripted.Execute(ctx, trial)
	case ControllerSimulated:
		return (&SimulationRunner{}).Execute(ctx, trial)
	case ControllerArchitectureHarness:
		architecture := r.Architecture
		if architecture == nil {
			architecture = &ArchitectureRunner{}
		}
		return architecture.Execute(ctx, trial)
	case ControllerAgentSession:
		if r == nil || r.Agent == nil {
			return TrialResult{}, fmt.Errorf("agent-session controller is unavailable; no device agent backend is configured")
		}
		return r.Agent.Execute(ctx, trial)
	case ControllerExternalCommand:
		external := r.External
		if external == nil {
			external = &ExternalCommandRunner{}
		}
		return external.Execute(ctx, trial)
	default:
		return TrialResult{}, fmt.Errorf("unknown controller kind %q", trial.Controller.Kind)
	}
}

func (r *CompositeRunner) Close(ctx context.Context) error {
	if r == nil || r.Scripted == nil {
		return nil
	}
	return r.Scripted.Close(ctx)
}
