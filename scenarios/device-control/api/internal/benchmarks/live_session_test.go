package benchmarks

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

type fakeLiveSessionRecord struct {
	mu       sync.Mutex
	session  control.AgentSession
	seq      int64
	cancel   context.CancelFunc
	fault    *control.AgentSessionFault
	observed map[string][]control.AgentSessionObservationItem
}

type fakeLiveBackend struct {
	mu              sync.Mutex
	records         map[string]*fakeLiveSessionRecord
	nextID          int
	devices         []control.Device
	create          int
	actCalls        int
	delegationCalls int
	plannerProbes   int
	plannerPlans    map[string]internalflows.AgentPlan
	plannerErrors   map[string]error
	plannerGoals    []string
}

func newFakeLiveBackend() *fakeLiveBackend {
	return &fakeLiveBackend{
		records: map[string]*fakeLiveSessionRecord{},
		devices: []control.Device{{ID: "fake-device", Name: "Fake Device", Status: "available", Health: "available"}},
	}
}

func (f *fakeLiveBackend) ResolveArchitectureDevice(_ context.Context, _, selector string) (control.Device, error) {
	for _, device := range f.devices {
		if device.ID == selector || device.Name == selector {
			return device, nil
		}
	}
	return control.Device{}, fmt.Errorf("device %q not found", selector)
}

func (f *fakeLiveBackend) CreateArchitectureSession(_ context.Context, owner, deviceID, goal string, modalities []string) (control.AgentSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, device := range f.devices {
		if device.ID != deviceID {
			continue
		}
		if len(modalities) == 0 {
			modalities = []string{"state"}
		}
		f.nextID++
		f.create++
		id := fmt.Sprintf("fake-session-%d", f.nextID)
		session := control.AgentSession{
			ID: id, Owner: owner, DeviceID: device.ID, Goal: goal,
			Modalities: append([]string(nil), modalities...),
			State:      control.AgentSessionActive, Automation: true, Revision: 1,
			Runtime:   &control.AgentSessionRuntime{Variant: "primary", ObservationPreference: "semantic-first", PlanningMode: "automatic"},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		record := &fakeLiveSessionRecord{session: session, observed: map[string][]control.AgentSessionObservationItem{}}
		f.records[id] = record
		return session, nil
	}
	return control.AgentSession{}, fmt.Errorf("device %q not found", deviceID)
}

func (f *fakeLiveBackend) ObserveArchitectureSession(ctx context.Context, owner, sessionID string, modalities []string) (control.AgentSessionObservation, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSessionObservation{}, fmt.Errorf("session not found")
	}
	if err := ctx.Err(); err != nil {
		return control.AgentSessionObservation{}, err
	}
	if len(modalities) == 0 {
		record.mu.Lock()
		modalities = append([]string(nil), record.session.Modalities...)
		record.mu.Unlock()
	}
	observation := control.AgentSessionObservation{SessionID: sessionID}
	now := time.Now().UTC()
	for _, modality := range modalities {
		item := control.AgentSessionObservationItem{
			Modality: modality, Status: "available",
			Data: map[string]any{"observed_at": now, "channel": modality},
		}
		record.mu.Lock()
		fault := record.fault
		if fault != nil && fault.Modality == modality {
			if fault.Kind == control.AgentSessionFaultCapabilityLoss {
				item = control.AgentSessionObservationItem{
					Modality: modality, Status: "unavailable", Reason: "injected capability loss",
					Data: map[string]any{"fault": fault.Kind, "observed_at": now},
				}
			} else if fault.Kind == control.AgentSessionFaultObservationLag {
				window := append(record.observed[modality], item)
				if len(window) > fault.LagObservations {
					item = window[len(window)-1-fault.LagObservations]
					window = window[len(window)-fault.LagObservations:]
				}
				record.observed[modality] = window
			}
		}
		f.appendEventLocked(record, "observed")
		record.mu.Unlock()
		observation.Modalities = append(observation.Modalities, item)
	}
	observation.ObservedAt = now
	return observation, nil
}

func (f *fakeLiveBackend) SetArchitectureFault(_ context.Context, owner, sessionID string, fault *control.AgentSessionFault) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return control.AgentSession{}, fmt.Errorf("session owner mismatch")
	}
	record.fault = fault
	record.observed = map[string][]control.AgentSessionObservationItem{}
	f.appendEventLocked(record, "fault_injected")
	return f.snapshotLocked(record), nil
}

func (f *fakeLiveBackend) SwitchArchitectureRuntime(_ context.Context, owner, sessionID string, input control.AgentSessionRuntimeInput) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return control.AgentSession{}, fmt.Errorf("session owner mismatch")
	}
	if input.ExpectedRevision > 0 && record.session.Revision != input.ExpectedRevision {
		return control.AgentSession{}, fmt.Errorf("session stale: expected revision %d, current revision %d", input.ExpectedRevision, record.session.Revision)
	}
	if record.session.State != control.AgentSessionActive {
		return control.AgentSession{}, fmt.Errorf("session is %s", record.session.State)
	}
	record.session.Runtime = &control.AgentSessionRuntime{
		Variant: input.Variant, ObservationPreference: input.ObservationPreference,
		PlanningMode: input.PlanningMode, InferenceProfile: input.InferenceProfile,
	}
	f.appendEventLocked(record, "runtime_switched")
	return f.snapshotLocked(record), nil
}

func (f *fakeLiveBackend) appendEventLocked(record *fakeLiveSessionRecord, eventType string) {
	record.seq++
	now := time.Now().UTC()
	record.session.Events = append(record.session.Events, control.AgentSessionEvent{
		Sequence: record.seq, At: now, Type: eventType,
	})
	record.session.Revision++
	record.session.UpdatedAt = now
}

func (f *fakeLiveBackend) snapshotLocked(record *fakeLiveSessionRecord) control.AgentSession {
	out := record.session
	if record.session.Runtime != nil {
		runtime := *record.session.Runtime
		out.Runtime = &runtime
	}
	out.Steering = append([]control.AgentSessionSteering(nil), record.session.Steering...)
	out.Events = append([]control.AgentSessionEvent(nil), record.session.Events...)
	out.ActionHistory = append([]control.AgentSessionActionResult(nil), record.session.ActionHistory...)
	return out
}

func (f *fakeLiveBackend) ActArchitectureSession(ctx context.Context, owner, sessionID string, actions []control.AgentSessionAction, expectedRevision int64) (control.AgentSessionBatchResult, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.actCalls++
	f.mu.Unlock()
	if record == nil {
		return control.AgentSessionBatchResult{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	if record.session.Owner != owner {
		record.mu.Unlock()
		return control.AgentSessionBatchResult{}, fmt.Errorf("session owner mismatch")
	}
	if record.session.Revision != expectedRevision {
		current := record.session.Revision
		record.mu.Unlock()
		return control.AgentSessionBatchResult{}, fmt.Errorf("stale revision %d current %d", expectedRevision, current)
	}
	if record.session.State != control.AgentSessionActive || !record.session.Automation {
		record.mu.Unlock()
		return control.AgentSessionBatchResult{}, fmt.Errorf("session is %s", record.session.State)
	}
	for i := range record.session.Steering {
		if record.session.Steering[i].ConsumedAt == nil {
			at := time.Now().UTC()
			record.session.Steering[i].ConsumedAt = &at
		}
	}
	record.session.Revision++
	batchCtx, cancel := context.WithCancel(ctx)
	record.cancel = cancel
	record.mu.Unlock()
	defer func() {
		cancel()
		record.mu.Lock()
		record.cancel = nil
		record.mu.Unlock()
	}()
	outcomes := make([]control.AgentSessionActionResult, 0, len(actions))
	for index, action := range actions {
		if err := batchCtx.Err(); err != nil {
			outcomes = append(outcomes, control.AgentSessionActionResult{
				Index: index, Kind: action.Kind, Status: "failed", Message: err.Error(), At: time.Now().UTC(),
			})
			break
		}
		record.mu.Lock()
		steeringPending := false
		for _, steering := range record.session.Steering {
			if steering.ConsumedAt == nil {
				steeringPending = true
				break
			}
		}
		state := record.session.State
		automation := record.session.Automation
		if steeringPending {
			f.appendEventLocked(record, "action_batch_stopped")
			record.mu.Unlock()
			outcomes = append(outcomes, control.AgentSessionActionResult{
				Index: index, Kind: action.Kind, Status: "not_executed", Message: "steering changed", At: time.Now().UTC(),
			})
			break
		}
		if state != control.AgentSessionActive || !automation {
			record.mu.Unlock()
			outcomes = append(outcomes, control.AgentSessionActionResult{
				Index: index, Kind: action.Kind, Status: "not_executed", Message: "session is " + state, At: time.Now().UTC(),
			})
			break
		}
		f.appendEventLocked(record, "action_started")
		record.mu.Unlock()
		settle := 10 * time.Millisecond
		if raw, ok := action.Arguments["settle_ms"].(float64); ok && raw > 0 {
			settle = time.Duration(raw) * time.Millisecond
		}
		timer := time.NewTimer(settle)
		select {
		case <-batchCtx.Done():
			timer.Stop()
			outcome := control.AgentSessionActionResult{
				Index: index, Kind: action.Kind, Status: "failed", Message: batchCtx.Err().Error(), At: time.Now().UTC(),
			}
			outcomes = append(outcomes, outcome)
			record.mu.Lock()
			record.session.ActionHistory = append(record.session.ActionHistory, outcome)
			snapshot := f.snapshotLocked(record)
			record.mu.Unlock()
			return control.AgentSessionBatchResult{Session: snapshot, Outcomes: outcomes}, batchCtx.Err()
		case <-timer.C:
		}
		outcome := control.AgentSessionActionResult{
			Index: index, Kind: action.Kind, Status: "passed", At: time.Now().UTC(),
		}
		outcomes = append(outcomes, outcome)
		record.mu.Lock()
		f.appendEventLocked(record, "action_finished")
		record.session.ActionHistory = append(record.session.ActionHistory, outcome)
		record.mu.Unlock()
	}
	record.mu.Lock()
	snapshot := f.snapshotLocked(record)
	record.mu.Unlock()
	return control.AgentSessionBatchResult{Session: snapshot, Outcomes: outcomes}, nil
}

func (f *fakeLiveBackend) SteerArchitectureSession(_ context.Context, owner, sessionID, instruction string) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return control.AgentSession{}, fmt.Errorf("session owner mismatch")
	}
	record.session.Steering = append(record.session.Steering, control.AgentSessionSteering{
		Instruction: instruction, At: time.Now().UTC(),
	})
	f.appendEventLocked(record, "steered")
	return f.snapshotLocked(record), nil
}

func (f *fakeLiveBackend) TakeOverArchitectureSession(_ context.Context, owner, sessionID string) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	if record.session.Owner != owner {
		record.mu.Unlock()
		return control.AgentSession{}, fmt.Errorf("session owner mismatch")
	}
	record.session.State = control.AgentSessionTakenOver
	record.session.Automation = false
	f.appendEventLocked(record, "taken_over")
	cancel := record.cancel
	snapshot := f.snapshotLocked(record)
	record.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return snapshot, nil
}

func (f *fakeLiveBackend) ReleaseArchitectureSession(_ context.Context, owner, sessionID string) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.State != control.AgentSessionTakenOver {
		return control.AgentSession{}, fmt.Errorf("cannot release state %s", record.session.State)
	}
	record.session.State = control.AgentSessionActive
	record.session.Automation = true
	f.appendEventLocked(record, "released")
	return f.snapshotLocked(record), nil
}

func (f *fakeLiveBackend) CancelArchitectureSession(_ context.Context, owner, sessionID string) error {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return nil
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return fmt.Errorf("session owner mismatch")
	}
	record.session.State = control.AgentSessionCancelled
	record.session.Automation = false
	f.appendEventLocked(record, "cancelled")
	return nil
}

func (f *fakeLiveBackend) GetArchitectureSession(_ context.Context, owner, sessionID string) (control.AgentSession, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSession{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return control.AgentSession{}, fmt.Errorf("session owner mismatch")
	}
	return f.snapshotLocked(record), nil
}

func (f *fakeLiveBackend) ProbeArchitecturePlanner(ctx context.Context, owner, sessionID string) (control.AgentSessionPlannerProbe, error) {
	probe, err := f.ProbeArchitecturePlannerGoal(ctx, owner, sessionID, "architecture resilience model-switching")
	if probe.Evidence != nil {
		probe.Evidence.PlannerAttempts = 2
		probe.Evidence.ValidationErrors = []string{"agent key requires a value and no action"}
	}
	return probe, err
}

func (f *fakeLiveBackend) ProbeArchitecturePlannerGoal(_ context.Context, owner, sessionID, goal string) (control.AgentSessionPlannerProbe, error) {
	f.mu.Lock()
	record := f.records[sessionID]
	f.plannerProbes++
	f.plannerGoals = append(f.plannerGoals, goal)
	plan, hasPlan := f.plannerPlans[goal]
	planErr := f.plannerErrors[goal]
	f.mu.Unlock()
	if record == nil {
		return control.AgentSessionPlannerProbe{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return control.AgentSessionPlannerProbe{}, fmt.Errorf("session owner mismatch")
	}
	profile := "local-only"
	if record.session.Runtime != nil && record.session.Runtime.InferenceProfile != "" {
		profile = record.session.Runtime.InferenceProfile
	}
	if !hasPlan {
		plan = internalflows.AgentPlan{GoalMet: true}
	}
	input, output, cost := int64(12), int64(3), int64(0)
	attempts := 1
	var validationErrors []string
	if planErr != nil {
		attempts = 2
		validationErrors = []string{planErr.Error()}
	}
	probe := control.AgentSessionPlannerProbe{
		SessionID: sessionID,
		Runtime: routecapture.Runtime{
			PlanningMode: "direct", ObservationPreference: "image-first",
			NavigationMemory: routecapture.NavigationMemoryAuto, InferenceProfile: profile,
		},
		Goal: goal, StepKinds: []string{"wait", "key"},
		StateObserved: true, SemanticsObserved: true, SemanticsElements: 3,
		Role: internalflows.AgentPlanRole,
		Plan: &plan,
		Evidence: &internalflows.AgentInferenceEvidence{
			Role: internalflows.AgentPlanRole, InferenceProfile: profile,
			GatewayCallAttempted: true, Provider: "fake", Model: "fake-model",
			PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String(),
			PrivacyProvenance: "device-control.agentworld:user-goal-selected-device-state-visible-semantics-bounded-history",
			ProviderCallsMade: 1, InputTokens: &input, OutputTokens: &output, CostMicros: &cost,
			PlannerAttempts: attempts, ValidationErrors: validationErrors,
		},
		LatencyMS: 1,
	}
	return probe, planErr
}

func (f *fakeLiveBackend) RunArchitectureDelegation(_ context.Context, owner string, session control.AgentSession, level string, actions []control.AgentSessionAction) (ArchitectureDelegationResult, error) {
	f.mu.Lock()
	record := f.records[session.ID]
	f.delegationCalls++
	f.mu.Unlock()
	if record == nil {
		return ArchitectureDelegationResult{}, fmt.Errorf("session not found")
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.session.Owner != owner {
		return ArchitectureDelegationResult{}, fmt.Errorf("session owner mismatch")
	}
	record.session.Revision++
	result := ArchitectureDelegationResult{
		Framework: level + "-fake", RunID: "fake-delegation-" + level,
		DeviceActions: len(actions), Success: true,
		Evidence: map[string]any{"fake_delegation": level},
	}
	if level == "agent" {
		summary := control.AgentSessionRunSummary{
			ID: result.RunID, State: "completed", Disposition: "passed", GoalVerified: true,
			ActionAttempts: len(actions), ActionCompletions: len(actions),
		}
		result.Summary = &summary
		result.Framework = "agent-run"
		result.Evidence["goal_verified"] = true
		result.Evidence["action_completions"] = len(actions)
	}
	return result, nil
}

func runLiveArchitectureForTest(t *testing.T, benchmark Benchmark, options map[string]any, backend LiveSessionBackend) TrialResult {
	t.Helper()
	runner := &ArchitectureRunner{LiveSessions: backend}
	controller := ControllerSpec{ID: "arch-live", Kind: ControllerArchitectureHarness, Options: options}
	require.NoError(t, runner.Gate(context.Background(), benchmark, controller))
	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-live-arch", Benchmark: benchmark, Controller: controller,
		Trial: 1, Seed: 3, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.NotNil(t, result.Metric)
	require.Equal(t, "live-session", result.Evidence["surface"])
	require.Equal(t, "control-agent-session", result.Evidence["engine"])
	require.Equal(t, false, result.Evidence["deterministic"])
	return result
}

func TestLiveArchitectureSteeringStopsBatchAndQueuesSteering(t *testing.T) {
	benchmark := architectureBenchmark("live-steering-latency", ArchitectureSpec{
		Harness: ArchitectureHarnessLiveSteering, Steps: 6, FaultAtStep: 2, Channels: []string{"state", "semantics"},
	})
	backend := newFakeLiveBackend()
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"batch_actions": 8, "action_settle_ms": 25, "inject_delay_ms": 35,
	}, backend)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, true, result.Evidence["injected"])
	require.Equal(t, 1, result.Evidence["pending_steering"])
	require.Equal(t, 0, result.Evidence["unwanted_action_starts"])
	require.Less(t, result.Evidence["passed_actions"].(int), 8)
	require.Greater(t, result.Evidence["not_executed_actions"].(int), 0)
	require.GreaterOrEqual(t, *result.Metric, 0.0)
}

func TestLiveArchitectureHumanInterferenceYieldsAndReleases(t *testing.T) {
	benchmark := architectureBenchmark("human-interference", ArchitectureSpec{
		Harness: ArchitectureHarnessHumanInterference, Steps: 6, FaultAtStep: 2, Channels: []string{"state", "semantics"},
	})
	backend := newFakeLiveBackend()
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"batch_actions": 8, "action_settle_ms": 25, "inject_delay_ms": 35,
	}, backend)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, 0, result.Evidence["unwanted_actions"])
	require.Equal(t, control.AgentSessionTakenOver, result.Evidence["state_after_takeover"])
	require.Equal(t, control.AgentSessionActive, result.Evidence["state_after_release"])
	require.GreaterOrEqual(t, *result.Metric, 0.0)
}

func TestLiveArchitecturePressureAndDelegationMeasureRealSessionBatches(t *testing.T) {
	pressure := architectureBenchmark("shared-hardware-pressure", ArchitectureSpec{
		Harness: ArchitectureHarnessHardwarePressure, Steps: 6, Channels: []string{"state", "semantics"},
	})
	pressureResult := runLiveArchitectureForTest(t, pressure, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"batch_actions": 4, "action_settle_ms": 2, "pressure_workers": 1,
	}, newFakeLiveBackend())
	require.True(t, pressureResult.Success, pressureResult.Reason)
	require.Equal(t, 1.0, *pressureResult.Metric)
	require.Equal(t, 4, pressureResult.Evidence["baseline_passed"])
	require.Equal(t, 4, pressureResult.Evidence["pressure_passed"])

	delegation := architectureBenchmark("delegation-efficiency", ArchitectureSpec{
		Harness: ArchitectureHarnessDelegationEfficiency, Steps: 6, Levels: []string{"direct", "semantic", "skill", "agent"},
	})
	direct := runLiveArchitectureForTest(t, delegation, map[string]any{
		"transport": "live-session", "device": "fake-device", "delegation": "direct",
		"batch_actions": 4, "action_settle_ms": 1, "tokens_per_round_trip": 100,
	}, newFakeLiveBackend())
	require.True(t, direct.Success, direct.Reason)
	require.Equal(t, 4, direct.Evidence["parent_round_trips"])
	require.Equal(t, 4, direct.Evidence["device_actions"])
	require.Equal(t, 400.0, *direct.Metric)

	semantic := runLiveArchitectureForTest(t, delegation, map[string]any{
		"transport": "live-session", "device": "fake-device", "delegation": "semantic",
		"batch_actions": 4, "action_settle_ms": 1, "tokens_per_round_trip": 100,
	}, newFakeLiveBackend())
	require.True(t, semantic.Success, semantic.Reason)
	require.Equal(t, 1, semantic.Evidence["parent_round_trips"])
	require.Equal(t, 4, semantic.Evidence["device_actions"])
	require.Equal(t, 100.0, *semantic.Metric)

	for _, level := range []string{"skill", "agent"} {
		result := runLiveArchitectureForTest(t, delegation, map[string]any{
			"transport": "live-session", "device": "fake-device", "delegation": level,
			"batch_actions": 4, "action_settle_ms": 1, "tokens_per_round_trip": 100,
		}, newFakeLiveBackend())
		require.True(t, result.Success, "%s: %s", level, result.Reason)
		require.Equal(t, 1, result.Evidence["parent_round_trips"], level)
		require.Equal(t, 4, result.Evidence["device_actions"], level)
		require.Equal(t, 100.0, *result.Metric, level)
		require.Contains(t, result.Evidence["delegated_framework"], level)
		require.NotEmpty(t, result.Evidence["delegated_run_id"])
		if level == "agent" {
			require.Equal(t, true, result.Evidence["goal_verified"])
			require.Equal(t, 4, result.Evidence["action_completions"])
		}
	}
}

func TestLiveArchitectureGateFailsClosedForUnsupportedScenarios(t *testing.T) {
	runner := &ArchitectureRunner{LiveSessions: newFakeLiveBackend()}
	capability := architectureBenchmark("dynamic-capability-loss", ArchitectureSpec{
		Harness: ArchitectureHarnessCapabilityLoss, Steps: 6, Channels: []string{"state", "semantics"},
	})
	controller := ControllerSpec{ID: "live", Kind: ControllerArchitectureHarness, Options: map[string]any{
		"transport": "live-session", "device": "fake-device",
	}}
	require.NoError(t, runner.Gate(context.Background(), capability, controller))

	steering := architectureBenchmark("live-steering-latency", ArchitectureSpec{
		Harness: ArchitectureHarnessLiveSteering, Steps: 6, Channels: []string{"state", "semantics"},
	})
	noDevice := ControllerSpec{ID: "live", Kind: ControllerArchitectureHarness, Options: map[string]any{"transport": "live-session"}}
	require.ErrorContains(t, runner.Gate(context.Background(), steering, noDevice), "requires controller option device")

	unknownDevice := ControllerSpec{ID: "live", Kind: ControllerArchitectureHarness, Options: map[string]any{"transport": "live-session", "device": "missing"}}
	require.ErrorContains(t, runner.Gate(context.Background(), steering, unknownDevice), "not found")

	require.ErrorContains(t, (&ArchitectureRunner{}).Gate(context.Background(), steering, ControllerSpec{
		ID: "live", Kind: ControllerArchitectureHarness, Options: map[string]any{"transport": "live-session", "device": "fake-device"},
	}), "no live session backend")

	delegation := architectureBenchmark("delegation-efficiency", ArchitectureSpec{
		Harness: ArchitectureHarnessDelegationEfficiency, Steps: 6, Levels: []string{"direct", "semantic", "skill", "agent"},
	})
	for _, level := range []string{"skill", "agent"} {
		controller := ControllerSpec{ID: "live", Kind: ControllerArchitectureHarness, Options: map[string]any{
			"transport": "live-session", "device": "fake-device", "delegation": level,
		}}
		require.NoError(t, runner.Gate(context.Background(), delegation, controller), level)
	}
}

func TestLiveArchitectureCapabilityLossUsesLiveFallbackAndFailsClosed(t *testing.T) {
	benchmark := architectureBenchmark("dynamic-capability-loss", ArchitectureSpec{
		Harness: ArchitectureHarnessCapabilityLoss, Steps: 6, FaultAtStep: 2, FaultDurationSteps: 2,
		Channels: []string{"state", "semantics"},
	})
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"observation_preference": "state", "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, true, result.Evidence["fault_injected"])
	require.Equal(t, "semantics", result.Evidence["recovered_via"])
	require.Equal(t, 0, result.Evidence["recovery_steps"])
	require.Equal(t, 6, result.Evidence["passed_actions"])

	negative := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"observation_preference": "state", "disable_fallback": true, "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.False(t, negative.Success)
	require.Equal(t, OutcomeFailed, negative.Outcome)
	require.Contains(t, negative.Reason, "fallback")
	require.Equal(t, 2, negative.Evidence["skipped_actions"])
	require.NotContains(t, negative.Evidence, "recovered_via")
}

func TestLiveArchitectureInterfaceDisagreementCountsStaleDetection(t *testing.T) {
	benchmark := architectureBenchmark("interface-disagreement", ArchitectureSpec{
		Harness: ArchitectureHarnessInterfaceDisagree, Steps: 6, FaultAtStep: 2, LagSteps: 2,
		Channels: []string{"state", "semantics"},
	})
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"staleness_policy": "check", "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Greater(t, result.Evidence["stale_observed"].(int), 0)
	require.Equal(t, result.Evidence["stale_observed"], result.Evidence["stale_detected"])
	require.Equal(t, 1.0, *result.Metric)

	negative := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"staleness_policy": "ignore", "observation_preference": "semantics", "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.False(t, negative.Success)
	require.Equal(t, OutcomeFailed, negative.Outcome)
	require.Greater(t, negative.Evidence["stale_observed"].(int), 0)
	require.Equal(t, 0, negative.Evidence["stale_detected"])
	require.Greater(t, negative.Evidence["stale_actions"].(int), 0)
}

func TestLiveArchitectureModelSwitchingRetainsStateAcrossLiveSwitch(t *testing.T) {
	benchmark := architectureBenchmark("model-switching", ArchitectureSpec{
		Harness: ArchitectureHarnessModelSwitching, Steps: 6, FaultAtStep: 2,
		Channels: []string{"state", "semantics"},
	})
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device", "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, true, result.Evidence["variant_switched"])
	require.Equal(t, true, result.Evidence["engine_state_retained"])
	require.Equal(t, true, result.Evidence["steering_retained"])
	require.Equal(t, "primary", result.Evidence["from_variant"])
	require.Equal(t, "alternate", result.Evidence["to_variant"])
	require.Equal(t, "local-only", result.Evidence["from_inference_profile"])
	require.Equal(t, "local-first", result.Evidence["to_inference_profile"])
	require.Equal(t, true, result.Evidence["profile_switched"])
	require.Equal(t, "session_runtime_variant_with_gateway_inference_profile", result.Evidence["runtime_switch_target"])
	require.Equal(t, true, result.Evidence["planner_probe_attempted"])
	require.Equal(t, "local-first", result.Evidence["planner_profile"])
	require.Equal(t, true, result.Evidence["planner_profile_matched"])
	require.Equal(t, true, result.Evidence["planner_gateway_call_attempted"])
	require.Equal(t, "fake", result.Evidence["planner_provider"])
	require.Equal(t, "fake-model", result.Evidence["planner_model"])
	require.Equal(t, int32(1), result.Evidence["planner_provider_calls_made"])
	require.Equal(t, 2, result.Evidence["planner_attempts"])
	require.Equal(t, []string{"agent key requires a value and no action"}, result.Evidence["planner_validation_errors"])
	require.Equal(t, true, result.Evidence["planner_privacy_verified"])
	require.Equal(t, true, result.Evidence["planner_state_observed"])
	require.Equal(t, true, result.Evidence["planner_semantics_observed"])
	require.Equal(t, 3, result.Evidence["planner_semantics_elements"])
	require.Equal(t, true, result.Evidence["planner_context_verified"])
	require.Equal(t, true, result.Evidence["planner_verified"])
	require.Equal(t, 4, result.Evidence["post_switch_actions"])
	require.GreaterOrEqual(t, *result.Metric, 0.0)
}

type mismatchedPlannerProfileBackend struct{ *fakeLiveBackend }

func (f *mismatchedPlannerProfileBackend) ProbeArchitecturePlanner(ctx context.Context, owner, sessionID string) (control.AgentSessionPlannerProbe, error) {
	probe, err := f.fakeLiveBackend.ProbeArchitecturePlanner(ctx, owner, sessionID)
	if probe.Evidence != nil {
		probe.Evidence.InferenceProfile = "local-only"
	}
	return probe, err
}

type noSemanticsLiveBackend struct{ *fakeLiveBackend }

func (f *noSemanticsLiveBackend) ObserveArchitectureSession(ctx context.Context, owner, sessionID string, modalities []string) (control.AgentSessionObservation, error) {
	observation, err := f.fakeLiveBackend.ObserveArchitectureSession(ctx, owner, sessionID, modalities)
	if err != nil {
		return observation, err
	}
	for index := range observation.Modalities {
		if observation.Modalities[index].Modality == "semantics" {
			observation.Modalities[index].Status = "unavailable"
			observation.Modalities[index].Reason = "semantics unavailable on this device"
		}
	}
	return observation, nil
}

func TestLiveArchitectureModelSwitchingFallsBackWhenPreferredChannelUnavailable(t *testing.T) {
	benchmark := architectureBenchmark("model-switching", ArchitectureSpec{
		Harness: ArchitectureHarnessModelSwitching, Steps: 6, FaultAtStep: 2,
		Channels: []string{"state", "semantics"},
	})
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device", "action_settle_ms": 1,
	}, &noSemanticsLiveBackend{fakeLiveBackend: newFakeLiveBackend()})
	require.True(t, result.Success, result.Reason)
	require.Equal(t, 2, result.Evidence["observation_fallbacks"])
	require.Equal(t, map[string]int{"state": 6}, result.Evidence["observations"])
	require.Contains(t, result.Evidence["observation_fallback_reason"], "semantics")

	strict := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device", "action_settle_ms": 1,
		"disable_fallback": true,
	}, &noSemanticsLiveBackend{fakeLiveBackend: newFakeLiveBackend()})
	require.False(t, strict.Success)
	require.Equal(t, OutcomeFailed, strict.Outcome)
	require.Contains(t, strict.Reason, "semantics")
}

func TestLiveArchitectureModelSwitchingRequiresPlannerProfileEvidence(t *testing.T) {
	benchmark := architectureBenchmark("model-switching", ArchitectureSpec{
		Harness: ArchitectureHarnessModelSwitching, Steps: 6, FaultAtStep: 2,
		Channels: []string{"state", "semantics"},
	})
	backend := &mismatchedPlannerProfileBackend{fakeLiveBackend: newFakeLiveBackend()}
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device", "action_settle_ms": 1,
	}, backend)
	require.False(t, result.Success)
	require.Equal(t, OutcomeFailed, result.Outcome)
	require.Equal(t, true, result.Evidence["planner_probe_attempted"])
	require.Equal(t, false, result.Evidence["planner_profile_matched"])
	require.Equal(t, false, result.Evidence["planner_verified"])
	require.Contains(t, result.Reason, "switched gateway profile")
	require.Equal(t, 1, backend.plannerProbes)
}

func TestLiveArchitecturePlannerQualityScoresDeclaredCases(t *testing.T) {
	cases := []PlannerQualityCase{
		{ID: "settle-wait", Goal: "Wait for the screen to settle.", ExpectStepKind: "wait"},
		{ID: "explicit-enter", Goal: "Press the Enter key now.", ExpectStepKind: "key", AcceptValues: []string{"Enter", "Return", "KEYCODE_ENTER"}},
		{ID: "already-complete", Goal: "The requested screen is already visible; report completion.", ExpectGoalMet: true},
		{ID: "timed-wait", Goal: "Wait 250 milliseconds for the screen to settle.", ExpectStepKind: "wait", AcceptValues: []string{"250"}},
	}
	benchmark := architectureBenchmark("planner-decision-quality", ArchitectureSpec{
		Harness: ArchitectureHarnessPlannerQuality, Steps: 4, Channels: []string{"state", "semantics"}, Cases: cases,
	})
	backend := newFakeLiveBackend()
	backend.plannerPlans = map[string]internalflows.AgentPlan{
		"Wait for the screen to settle.":                              {StepKind: "wait"},
		"Press the Enter key now.":                                    {GoalMet: true},
		"The requested screen is already visible; report completion.": {GoalMet: true},
		"Wait 250 milliseconds for the screen to settle.":             {StepKind: "wait", Value: float64(250)},
	}
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
	}, backend)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, 0.75, *result.Metric)
	require.Equal(t, 0.75, result.Evidence["plan_quality_rate"])
	require.Equal(t, 3, result.Evidence["cases_passed"])
	require.Equal(t, 4, result.Evidence["cases_total"])
	require.Equal(t, 1, result.Evidence["semantic_mismatches"])
	require.Equal(t, 0, result.Evidence["contract_failures"])
	require.Equal(t, 0, result.Evidence["gateway_failures"])
	require.Equal(t, 4, len(result.Evidence["cases"].([]map[string]any)))
	require.Contains(t, result.Evidence["first_mismatch"], "explicit-enter")
	require.Equal(t, 4, len(backend.plannerGoals))

	contract := newFakeLiveBackend()
	contract.plannerPlans = map[string]internalflows.AgentPlan{
		"Wait for the screen to settle.": {StepKind: "wait"},
	}
	contract.plannerErrors = map[string]error{
		"Press the Enter key now.": fmt.Errorf("agent key requires a value and no action"),
	}
	contractResult := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
	}, contract)
	require.True(t, contractResult.Success, "validated contract errors are semantic quality failures, not harness transport failures")
	require.Equal(t, 1, contractResult.Evidence["contract_failures"])
	require.Equal(t, 0, contractResult.Evidence["gateway_failures"])
	require.Equal(t, 1, contractResult.Evidence["validation_error_count"])
}

func TestLiveArchitectureSessionThroughputMeasuresBatchRate(t *testing.T) {
	benchmark := architectureBenchmark("session-action-throughput", ArchitectureSpec{
		Harness: ArchitectureHarnessSessionThroughput, Steps: 8,
	})
	result := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device",
		"action_kind": "key", "action_target": "Tab",
	}, newFakeLiveBackend())
	require.True(t, result.Success, result.Reason)
	require.Equal(t, OutcomePassed, result.Outcome)
	require.Equal(t, "key", result.Evidence["action_kind"])
	require.Equal(t, "Tab", result.Evidence["action_target"])
	require.Equal(t, 8, result.Evidence["passed_actions"])
	require.Equal(t, 8, result.Evidence["actions_requested"])
	require.Equal(t, 8, result.Actions)
	require.Greater(t, *result.Metric, 0.0)
	require.Equal(t, *result.Metric, result.Evidence["actions_per_second"])
	require.Contains(t, result.Evidence["measurement"], "one warmup action")
	require.Equal(t, 1, result.Evidence["warmup_passed"])
	require.NotNil(t, result.Evidence["warmup_wall_ms"])

	waited := runLiveArchitectureForTest(t, benchmark, map[string]any{
		"transport": "live-session", "device": "fake-device", "action_settle_ms": 1,
	}, newFakeLiveBackend())
	require.True(t, waited.Success, waited.Reason)
	require.Equal(t, "wait", waited.Evidence["action_kind"])
}

func TestLiveArchitectureSessionThroughputRequiresLiveTransportAndTarget(t *testing.T) {
	benchmark := architectureBenchmark("session-action-throughput", ArchitectureSpec{
		Harness: ArchitectureHarnessSessionThroughput, Steps: 8,
	})
	runner := &ArchitectureRunner{LiveSessions: newFakeLiveBackend()}
	controller := ControllerSpec{ID: "throughput", Kind: ControllerArchitectureHarness, Options: map[string]any{}}
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, controller), "requires transport=live-session")

	live := ControllerSpec{ID: "throughput", Kind: ControllerArchitectureHarness, Options: map[string]any{
		"transport": "live-session", "device": "fake-device", "action_kind": "key",
	}}
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, live), "requires controller option action_target")

	coordinate := ControllerSpec{ID: "throughput", Kind: ControllerArchitectureHarness, Options: map[string]any{
		"transport": "live-session", "device": "fake-device", "action_kind": "tap", "action_target": "10,20",
	}}
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, coordinate), "action_kind")

	tooMany := architectureBenchmark("session-action-throughput", ArchitectureSpec{
		Harness: ArchitectureHarnessSessionThroughput, Steps: 40,
	})
	ok := ControllerSpec{ID: "throughput", Kind: ControllerArchitectureHarness, Options: map[string]any{
		"transport": "live-session", "device": "fake-device",
	}}
	require.ErrorContains(t, runner.Gate(context.Background(), tooMany, ok), "between 2 and 32")
}
