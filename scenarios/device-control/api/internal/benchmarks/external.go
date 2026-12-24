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

type externalTrialRequest struct {
	ExperimentID string         `json:"experiment_id"`
	BenchmarkID  string         `json:"benchmark_id"`
	Benchmark    Benchmark      `json:"benchmark"`
	Controller   ControllerSpec `json:"controller"`
	Trial        int            `json:"trial"`
	Seed         int64          `json:"seed"`
	TimeoutMS    int64          `json:"timeout_ms"`
}

type externalTrialOutput struct {
	Metric           *float64       `json:"metric"`
	Success          bool           `json:"success"`
	Reason           string         `json:"reason,omitempty"`
	Details          map[string]any `json:"details,omitempty"`
	Actions          int            `json:"actions,omitempty"`
	ObservationCalls int            `json:"observation_calls,omitempty"`
	InferenceCalls   int            `json:"inference_calls,omitempty"`
	CostMicros       int64          `json:"cost_micros,omitempty"`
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
	return nil
}

// Execute runs one adapter process, sends the trial request on stdin and
// reads exactly one typed JSON outcome from stdout. A timeout or cancellation
// terminates the adapter and is reported as an execution error so the
// experiment records an honest timeout rather than a measurement.
func (r *ExternalCommandRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	if trial.Controller.Kind != ControllerExternalCommand {
		return TrialResult{}, fmt.Errorf("external runner cannot execute controller kind %q", trial.Controller.Kind)
	}
	command := externalCommand(trial.Benchmark, trial.Controller)
	if len(command) == 0 {
		return TrialResult{}, fmt.Errorf("benchmark %q has no external-command adapter configured", trial.Benchmark.ID)
	}
	payload, err := json.Marshal(externalTrialRequest{
		ExperimentID: trial.ExperimentID,
		BenchmarkID:  trial.Benchmark.ID,
		Benchmark:    trial.Benchmark,
		Controller:   trial.Controller,
		Trial:        trial.Trial,
		Seed:         trial.Seed,
		TimeoutMS:    trial.Timeout.Milliseconds(),
	})
	if err != nil {
		return TrialResult{}, fmt.Errorf("encode external trial request: %w", err)
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stdin = bytes.NewReader(payload)
	if dir := trial.Controller.OptionString("working_dir", ""); dir != "" {
		cmd.Dir = dir
	}
	if env := trial.Controller.OptionMap("env"); len(env) > 0 {
		cmd.Env = mergedEnv(env)
	}
	configureProcessGroup(cmd)
	stdout := &limitedBuffer{limit: 1 << 20}
	stderr := &limitedBuffer{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	started := time.Now()
	runErr := cmd.Run()
	wall := time.Since(started).Milliseconds()
	if ctx.Err() != nil {
		return TrialResult{}, fmt.Errorf("external benchmark command did not finish within %s: %w", trial.Timeout, ctx.Err())
	}
	if runErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return TrialResult{}, fmt.Errorf("external benchmark command failed: %w: %s", runErr, detail)
		}
		return TrialResult{}, fmt.Errorf("external benchmark command failed: %w", runErr)
	}
	var output externalTrialOutput
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	if err := decoder.Decode(&output); err != nil {
		return TrialResult{}, fmt.Errorf("external benchmark command wrote invalid JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return TrialResult{}, fmt.Errorf("external benchmark command wrote trailing output after its result JSON")
	}
	if output.Metric != nil && invalidMetric(*output.Metric) {
		return TrialResult{}, fmt.Errorf("external benchmark command returned a non-finite metric")
	}
	outcome := OutcomeFailed
	if output.Success {
		outcome = OutcomePassed
	}
	return TrialResult{
		BenchmarkID:      trial.Benchmark.ID,
		ControllerID:     trial.Controller.EffectiveID(),
		Trial:            trial.Trial,
		Outcome:          outcome,
		Metric:           output.Metric,
		Success:          output.Success,
		Reason:           output.Reason,
		WallMS:           wall,
		Actions:          output.Actions,
		ObservationCalls: output.ObservationCalls,
		InferenceCalls:   output.InferenceCalls,
		CostMicros:       output.CostMicros,
		Evidence:         output.Details,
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
	Scripted *ScriptedRunner
	External *ExternalCommandRunner
	Agent    *AgentSessionRunner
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
