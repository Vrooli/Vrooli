package benchmarks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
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
	_, _ = io.Copy(io.Discard, os.Stdin)
	switch os.Getenv("EXTERNAL_HELPER_MODE") {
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
