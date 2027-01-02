package benchmarks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func externalTestBenchmark(command []string) Benchmark {
	target := 40.0
	return Benchmark{
		ID: "external-fixture", Name: "External fixture", Family: FamilyExternal, Surface: "browser", Level: 3,
		Status: StatusAvailable, Description: "external adapter fixture",
		Adapter: ControllerExternalCommand, AdapterCommand: command,
		Metric:   Metric{Name: "score", Unit: "points", Direction: DirectionHigher, Target: &target},
		Protocol: Protocol{Trials: 1, TimeoutMS: 2000, Reset: "adapter"},
	}
}

func TestExternalCommandHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_EXTERNAL_HELPER") != "1" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var request map[string]any
	_ = json.Unmarshal(raw, &request)
	mode := os.Getenv("EXTERNAL_HELPER_MODE")
	if mode == "describe_ok" {
		fmt.Print(`{"schema":"vrooli.device-control.benchmark-adapter/v1","adapter":"fixture","version":"2.0.0","ready":true,"tasks":["click-button","focus-text"],"capabilities":["describe","task-selection"],"issues":[],"details":{"installed":true}}`)
		os.Exit(0)
	}
	if mode == "describe_not_ready" {
		fmt.Print(`{"schema":"vrooli.device-control.benchmark-adapter/v1","adapter":"fixture","ready":false,"issues":[" install miniwob ", "set MINIWOB_URL"]}`)
		os.Exit(0)
	}
	if mode == "describe_bad" {
		fmt.Print(`not json`)
		os.Exit(0)
	}
	if mode == "describe_missing_name" {
		fmt.Print(`{"schema":"vrooli.device-control.benchmark-adapter/v1","ready":true}`)
		os.Exit(0)
	}
	if mode == "describe_slow" {
		time.Sleep(5 * time.Second)
		fmt.Print(`{"schema":"vrooli.device-control.benchmark-adapter/v1","adapter":"fixture","ready":true}`)
		os.Exit(0)
	}
	switch mode {
	case "fail":
		fmt.Print(`{"metric":10,"success":false,"reason":"missed","actions":2}`)
	case "bad":
		fmt.Print(`not json`)
	case "exit":
		fmt.Fprintln(os.Stderr, "adapter exploded")
		os.Exit(2)
	case "slow":
		time.Sleep(5 * time.Second)
		fmt.Print(`{"metric":1,"success":true}`)
	case "outcome":
		fmt.Print(`{"schema":"vrooli.device-control.benchmark-adapter/v1","metric":42.5,"metric_name":"score","success":true,"outcome":"passed","task_id":"requested-task","input_tokens":11,"output_tokens":5,"details":{"note":"ok"}}`)
	case "outcome_mismatch":
		fmt.Print(`{"metric":42.5,"success":false,"outcome":"passed"}`)
	case "schema_bad":
		fmt.Print(`{"schema":"other/v9","metric":42.5,"success":true}`)
	case "metric_mismatch":
		fmt.Print(`{"metric":42.5,"success":true,"metric_name":"wrong_metric"}`)
	case "task_mismatch":
		fmt.Print(`{"metric":42.5,"success":true,"task_id":"other-task"}`)
	case "echo_request":
		encoded, _ := json.Marshal(request)
		fmt.Printf(`{"metric":1,"success":true,"details":{"request":%s}}`, encoded)
	default:
		fmt.Print(`{"metric":42.5,"success":true,"reason":"","details":{"note":"ok"},"actions":3,"observation_calls":2,"inference_calls":1,"cost_micros":7}`)
	}
	os.Exit(0)
}

func externalTestCommand() []string {
	return []string{os.Args[0], "-test.run=TestExternalCommandHelperProcess"}
}

func externalTestController(mode string) ControllerSpec {
	return ControllerSpec{
		ID: "adapter", Kind: ControllerExternalCommand,
		Options: map[string]any{"env": map[string]any{"GO_WANT_EXTERNAL_HELPER": "1", "EXTERNAL_HELPER_MODE": mode}},
	}
}

func TestExternalCommandGateRequiresConfiguredExecutableAdapter(t *testing.T) {
	runner := &ExternalCommandRunner{}
	benchmark := externalTestBenchmark(nil)
	err := runner.Gate(context.Background(), benchmark, ControllerSpec{ID: "x", Kind: ControllerExternalCommand})
	require.ErrorContains(t, err, "requires a configured external-command adapter")

	benchmark.AdapterCommand = []string{"/definitely/not/a/benchmark/adapter"}
	err = runner.Gate(context.Background(), benchmark, ControllerSpec{ID: "x", Kind: ControllerExternalCommand})
	require.ErrorContains(t, err, "is not executable")

	benchmark.AdapterCommand = externalTestCommand()
	require.NoError(t, runner.Gate(context.Background(), benchmark, ControllerSpec{ID: "x", Kind: ControllerExternalCommand}))

	playground := testCatalog(DirectionHigher, nil, 1).Benchmarks[0]
	require.ErrorContains(t, runner.Gate(context.Background(), playground, ControllerSpec{ID: "x", Kind: ControllerExternalCommand}), "external benchmarks")
}

func TestExternalCommandExecuteReadsTypedContractAndFailureStates(t *testing.T) {
	runner := &ExternalCommandRunner{}
	benchmark := externalTestBenchmark(externalTestCommand())
	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("ok"),
		Trial: 1, Seed: 7, Timeout: 2 * time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 42.5, *result.Metric)
	require.Equal(t, 3, result.Actions)
	require.Equal(t, 2, result.ObservationCalls)
	require.Equal(t, 1, result.InferenceCalls)
	require.Equal(t, int64(7), result.CostMicros)
	require.Equal(t, "ok", result.Evidence["note"])

	failed, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("fail"),
		Trial: 2, Seed: 8, Timeout: 2 * time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, OutcomeFailed, failed.Outcome)
	require.False(t, failed.Success)
	require.Equal(t, "missed", failed.Reason)
	require.NotNil(t, failed.Metric)
	require.Equal(t, 10.0, *failed.Metric)

	_, err = runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("bad"),
		Trial: 3, Seed: 9, Timeout: 2 * time.Second,
	})
	require.ErrorContains(t, err, "invalid JSON")

	_, err = runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("exit"),
		Trial: 4, Seed: 10, Timeout: 2 * time.Second,
	})
	require.ErrorContains(t, err, "adapter exploded")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err = runner.Execute(ctx, TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("slow"),
		Trial: 5, Seed: 11, Timeout: 150 * time.Millisecond,
	})
	require.Error(t, err)
	require.True(t, errors.Is(err, context.DeadlineExceeded), "timeout must wrap the context deadline: %v", err)
}

func TestServiceRunsExternalExperimentWithoutManagedBrowser(t *testing.T) {
	catalog := Catalog{Version: 1, Benchmarks: []Benchmark{externalTestBenchmark(externalTestCommand())}}
	service := NewService(catalog, NewPlaygroundOracle(), nil, nil)
	experiment, err := service.CreateExperiment(context.Background(), "owner", "http://fixture.local", ExperimentRequest{
		Benchmarks:  []string{"external-fixture"},
		Controllers: []ControllerSpec{externalTestController("ok")},
		Policy:      EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "failed" || got.Status == "cancelled"
	}, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status)
	require.Len(t, final.Arms, 1)
	require.Equal(t, 1, final.Arms[0].TrialsRun)
	require.NotNil(t, final.Arms[0].MetricMedian)
	require.Equal(t, 42.5, *final.Arms[0].MetricMedian)
	require.Equal(t, "external-fixture/adapter", final.Winners["external-fixture"])
}

func TestExternalCommandAdapterDescribeReportsReadinessAndIssues(t *testing.T) {
	runner := &ExternalCommandRunner{}
	benchmark := externalTestBenchmark(externalTestCommand())

	described, err := runner.Describe(context.Background(), benchmark, externalTestController("describe_ok"))
	require.NoError(t, err)
	require.Equal(t, benchmark.ID, described.BenchmarkID)
	require.Equal(t, ExternalAdapterSchema, described.Schema)
	require.Equal(t, "fixture", described.Adapter)
	require.Equal(t, "2.0.0", described.Version)
	require.True(t, described.Ready)
	require.Equal(t, []string{"click-button", "focus-text"}, described.Tasks)
	require.False(t, described.CheckedAt.IsZero())

	notReady, err := runner.Describe(context.Background(), benchmark, externalTestController("describe_not_ready"))
	require.NoError(t, err)
	require.False(t, notReady.Ready)
	require.Equal(t, []string{"install miniwob", "set MINIWOB_URL"}, notReady.Issues)

	_, err = runner.Describe(context.Background(), benchmark, externalTestController("describe_bad"))
	require.ErrorContains(t, err, "invalid JSON")
	_, err = runner.Describe(context.Background(), benchmark, externalTestController("describe_missing_name"))
	require.ErrorContains(t, err, "requires an adapter name")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	slow := externalTestController("describe_slow")
	slow.Options["env"] = map[string]any{"GO_WANT_EXTERNAL_HELPER": "1", "EXTERNAL_HELPER_MODE": "describe_slow"}
	slow.Options["probe_timeout_ms"] = 150
	_, err = runner.Describe(ctx, benchmark, slow)
	require.Error(t, err)
	require.True(t, errors.Is(err, context.DeadlineExceeded))

	playground := testCatalog(DirectionHigher, nil, 1).Benchmarks[0]
	_, err = runner.Describe(context.Background(), playground, externalTestController("describe_ok"))
	require.ErrorContains(t, err, "external benchmarks")
}

func TestExternalCommandTrialContractCarriesTaskSelectionAndValidation(t *testing.T) {
	runner := &ExternalCommandRunner{}
	benchmark := externalTestBenchmark(externalTestCommand())
	controller := externalTestController("outcome")
	controller.Options["task_id"] = "requested-task"
	controller.Options["task_set"] = "smoke"
	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: controller,
		Trial: 1, Seed: 7, Timeout: 2 * time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, 11, result.InputTokens)
	require.Equal(t, 5, result.OutputTokens)
	require.Equal(t, "requested-task", result.Evidence["task_id"])

	echoed, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp", Benchmark: benchmark, Controller: externalTestController("echo_request"),
		Trial: 2, Seed: 8, Timeout: 2 * time.Second,
	})
	require.NoError(t, err)
	request, ok := echoed.Evidence["request"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, ExternalAdapterSchema, request["schema"])
	require.Equal(t, ExternalAdapterOperationTrial, request["operation"])
	require.Equal(t, "external-fixture", request["benchmark_id"])

	for _, tc := range []struct{ mode, want string }{
		{"outcome_mismatch", "disagrees with success"},
		{"schema_bad", "unsupported schema"},
		{"metric_mismatch", "benchmark declares"},
		{"task_mismatch", "request selected"},
	} {
		bad := externalTestController(tc.mode)
		bad.Options["task_id"] = "requested-task"
		_, err = runner.Execute(context.Background(), TrialSpec{
			ExperimentID: "exp", Benchmark: benchmark, Controller: bad,
			Trial: 4, Seed: 10, Timeout: 2 * time.Second,
		})
		require.ErrorContains(t, err, tc.want, tc.mode)
	}

	invalidProbe := externalTestController("ok")
	invalidProbe.Options["probe_timeout_ms"] = 50
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, invalidProbe), "probe_timeout_ms")
}

func TestReferenceAdapterConformsToDescribeAndTrialContract(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is unavailable")
	}
	script := "../../../adapters/reference_adapter.py"
	if _, err := os.Stat(script); err != nil {
		t.Skipf("reference adapter script unavailable: %v", err)
	}
	benchmark := externalTestBenchmark([]string{"python3", script})
	benchmark.Metric.Name = "score"
	controller := ControllerSpec{ID: "ref", Kind: ControllerExternalCommand, Options: map[string]any{"task_id": "echo", "task_set": "smoke"}}
	runner := &ExternalCommandRunner{}
	described, err := runner.Describe(context.Background(), benchmark, controller)
	require.NoError(t, err)
	require.True(t, described.Ready)
	require.Equal(t, "reference", described.Adapter)
	require.Contains(t, described.Tasks, "echo")
	require.Contains(t, described.Tasks, "echo-fail")

	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-ref", Benchmark: benchmark, Controller: controller,
		Trial: 1, Seed: 7, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, 100.0, *result.Metric)
	require.Equal(t, 120, result.InputTokens)
	require.Equal(t, 24, result.OutputTokens)
	require.Equal(t, "echo", result.Evidence["task_id"])

	failController := ControllerSpec{ID: "ref-fail", Kind: ControllerExternalCommand, Options: map[string]any{"task_id": "echo-fail"}}
	failed, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-ref", Benchmark: benchmark, Controller: failController,
		Trial: 2, Seed: 7, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.False(t, failed.Success)
	require.Equal(t, OutcomeFailed, failed.Outcome)
}
