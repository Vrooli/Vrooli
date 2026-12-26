package benchmarks

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type fakeDeviceAgentBackend struct {
	mu          sync.Mutex
	target      DeviceAgentTarget
	resolveErr  error
	runErr      error
	resetErr    error
	resetCalls  []string
	runRequests []DeviceAgentRequest
	result      DeviceAgentResult
}

func (f *fakeDeviceAgentBackend) ResolveDeviceForSurface(context.Context, string) (DeviceAgentTarget, error) {
	if f.resolveErr != nil {
		return DeviceAgentTarget{}, f.resolveErr
	}
	return f.target, nil
}

func (f *fakeDeviceAgentBackend) RunDeviceAgent(_ context.Context, request DeviceAgentRequest) (DeviceAgentResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runRequests = append(f.runRequests, request)
	if f.runErr != nil {
		return DeviceAgentResult{}, f.runErr
	}
	return f.result, nil
}

func (f *fakeDeviceAgentBackend) ResetDeviceHome(_ context.Context, deviceID, actor string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resetCalls = append(f.resetCalls, deviceID+":"+actor)
	return f.resetErr
}

func testDeviceBenchmark() Benchmark {
	return Benchmark{
		ID: "android-open-settings", Name: "Android open Settings", Family: FamilyDevice,
		Surface: "android", Level: 4, Status: StatusAvailable, Description: "Open Settings",
		Task: "Open Settings", Controller: ControllerAgentSession,
		Live:     &LiveTask{Goal: "open package:com.android.settings", ExpectForegroundPackage: "com.android.settings"},
		Metric:   Metric{Name: "wall_ms", Unit: "ms", Direction: DirectionLower, Source: MetricSourceWallMS},
		Protocol: Protocol{Trials: 2, TimeoutMS: 30000, Reset: "home"},
	}
}

func testDeviceCatalog() Catalog {
	return Catalog{Version: 1, Benchmarks: []Benchmark{testDeviceBenchmark()}}
}

func TestAgentSessionRunnerExecutesLiveDeviceTaskWithRuntimeAndTelemetry(t *testing.T) {
	backend := &fakeDeviceAgentBackend{
		target: DeviceAgentTarget{ID: "android-device", Name: "Phone", Surface: "android"},
		result: DeviceAgentResult{
			GoalVerified: true, State: "completed", Disposition: "passed", WallMS: 421,
			ActionAttempts: 1, ActionCompletions: 1, PlannerCalls: 0, InferenceCalls: 0,
			ObservationCalls: 2, DirectRouteSteps: 1, Details: map[string]any{"observation_ms": int64(35)},
		},
	}
	runner := &AgentSessionRunner{Backend: backend, Owner: "operator"}
	controller := ControllerSpec{ID: "direct", Kind: ControllerAgentSession, Options: map[string]any{
		"planning_mode": "direct", "observation_preference": "semantic-only",
		"max_iterations": 2, "max_duration_ms": 5000,
		"planner_timeout_ms": 12000, "planner_max_output_tokens": 320,
		"navigation_memory": "disabled",
	}}
	benchmark := testDeviceBenchmark()
	require.NoError(t, runner.Gate(context.Background(), benchmark, controller))

	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-1", Benchmark: benchmark, Controller: controller, Trial: 1,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.NotNil(t, result.Metric)
	require.Equal(t, 421.0, *result.Metric)
	require.Equal(t, int64(421), result.WallMS)
	require.Equal(t, 1, result.Actions)
	require.Equal(t, 2, result.ObservationCalls)
	require.Equal(t, "android-device", result.Evidence["device_id"])
	require.Equal(t, "direct", result.Evidence["planning_mode"])
	require.Equal(t, 12000, result.Evidence["planner_timeout_ms"])
	require.Equal(t, 320, result.Evidence["planner_max_output_tokens"])
	require.Equal(t, "disabled", result.Evidence["navigation_memory"])
	require.Equal(t, int64(35), result.Evidence["observation_ms"])
	require.Len(t, backend.resetCalls, 1)
	require.Equal(t, "android-device:benchmark:exp-1:direct", backend.resetCalls[0])
	require.Len(t, backend.runRequests, 1)
	request := backend.runRequests[0]
	require.Equal(t, "android-device", request.DeviceID)
	require.Equal(t, "open package:com.android.settings", request.Goal)
	require.Equal(t, "direct", request.PlanningMode)
	require.Equal(t, "semantic-only", request.ObservationPreference)
	require.Equal(t, 2, request.MaxIterations)
	require.Equal(t, 5000, request.MaxDurationMS)
	require.Equal(t, 12000, request.PlannerTimeoutMS)
	require.Equal(t, 320, request.PlannerMaxOutputTokens)
	require.Equal(t, "disabled", request.NavigationMemory)
	require.Equal(t, "com.android.settings", request.ExpectForegroundPackage)
}

func TestAgentSessionRunnerFailsClosedOnGateAndExecutionErrors(t *testing.T) {
	backend := &fakeDeviceAgentBackend{
		target: DeviceAgentTarget{ID: "android-device"},
		result: DeviceAgentResult{GoalVerified: false, WallMS: 100, ActionAttempts: 2},
	}
	runner := &AgentSessionRunner{Backend: backend}
	benchmark := testDeviceBenchmark()
	controller := ControllerSpec{ID: "direct", Kind: ControllerAgentSession}

	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, ControllerSpec{Kind: ControllerScriptedBrowser}), "requires agent-session")
	noLive := benchmark
	noLive.Live = nil
	require.ErrorContains(t, runner.Gate(context.Background(), noLive, controller), "no live device task")
	badMetric := benchmark
	badMetric.Metric.Source = MetricSourceRouteMetric
	require.ErrorContains(t, runner.Gate(context.Background(), badMetric, controller), "telemetry metric source")
	badReset := benchmark
	badReset.Protocol.Reset = "page-reload"
	require.ErrorContains(t, runner.Gate(context.Background(), badReset, controller), "reset must be home or none")
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, ControllerSpec{ID: "bad", Kind: ControllerAgentSession, Options: map[string]any{"unknown": true}}), "not an agent-session runtime setting")

	noDevice := &fakeDeviceAgentBackend{resolveErr: fmt.Errorf("no reachable device")}
	require.ErrorContains(t, (&AgentSessionRunner{Backend: noDevice}).Gate(context.Background(), benchmark, controller), "no reachable device")
	require.ErrorContains(t, (&AgentSessionRunner{}).Gate(context.Background(), benchmark, controller), "no device agent backend")

	// An unverified run records an honest failed trial with its measured metric.
	result, err := runner.Execute(context.Background(), TrialSpec{ExperimentID: "exp-2", Benchmark: benchmark, Controller: controller, Trial: 1})
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Equal(t, OutcomeFailed, result.Outcome)
	require.Contains(t, result.Reason, "goal not verified")
	require.NotNil(t, result.Metric)
	require.Equal(t, 100.0, *result.Metric)
}

func TestDeviceSurfaceResolutionFiltersUnreachableAndTVDevices(t *testing.T) {
	devices := []control.Device{
		{ID: "android-zzz", OnboardingKind: "android", StrategyID: "android-adb", Health: "available", Status: "available"},
		{ID: "android-aaa", OnboardingKind: "android", StrategyID: "android-adb", Health: "available", Status: "available"},
		{ID: "android-phone-unreachable", OnboardingKind: "android", StrategyID: "android-adb", Health: strategy.HealthUnreachable, Status: "unreachable"},
		{ID: "android-tv:living-room", OnboardingKind: "google-tv", StrategyID: "android-adb", Health: "available", Status: "available"},
	}
	target, err := resolveDeviceForSurface(devices, "android")
	require.NoError(t, err)
	require.Equal(t, "android-aaa", target.ID, "matching devices sort deterministically and TV/unreachable rows are excluded")
	tv, err := resolveDeviceForSurface(devices, "android-tv")
	require.NoError(t, err)
	require.Equal(t, "android-tv:living-room", tv.ID)
	_, err = resolveDeviceForSurface(devices, "ios")
	require.ErrorContains(t, err, "no reachable")
}

func TestServiceRunsAgentSessionControllerThroughExperimentEngine(t *testing.T) {
	backend := &fakeDeviceAgentBackend{
		target: DeviceAgentTarget{ID: "android-device", Name: "Phone", Surface: "android"},
		result: DeviceAgentResult{GoalVerified: true, WallMS: 250, ActionAttempts: 1, ObservationCalls: 1},
	}
	service := NewService(testDeviceCatalog(), NewPlaygroundOracle(), nil, nil)
	service.AgentSessions = backend
	exp, err := service.CreateExperiment(context.Background(), "operator", "", ExperimentRequest{
		Benchmarks: []string{"android-open-settings"},
		Controllers: []ControllerSpec{{ID: "direct", Kind: ControllerAgentSession, Options: map[string]any{
			"planning_mode": "direct", "observation_preference": "semantic-only",
		}}},
		Policy: EarlyStopPolicy{MinTrials: 1, MaxTrials: 1},
	})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		current, found, getErr := service.GetExperiment(context.Background(), exp.ID)
		if getErr != nil || !found || current.Status == "running" {
			return false
		}
		exp = current
		return true
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "completed", exp.Status, exp.Error)
	require.Len(t, exp.Arms, 1)
	require.Equal(t, 1, exp.Arms[0].PassedTrials)
	require.NotNil(t, exp.Arms[0].MetricMedian)
	require.Equal(t, 250.0, *exp.Arms[0].MetricMedian)
	require.Equal(t, int64(1), exp.Arms[0].Actions)
}

func TestServiceRejectsAgentSessionExperimentWithoutBackend(t *testing.T) {
	service := NewService(testDeviceCatalog(), NewPlaygroundOracle(), nil, nil)
	_, err := service.CreateExperiment(context.Background(), "operator", "", ExperimentRequest{
		Benchmarks:  []string{"android-open-settings"},
		Controllers: []ControllerSpec{{ID: "direct", Kind: ControllerAgentSession}},
	})
	require.ErrorContains(t, err, "agent-session benchmark backend is unavailable")
}
