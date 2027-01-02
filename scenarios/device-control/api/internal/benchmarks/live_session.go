package benchmarks

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

// LiveSessionBackend is the narrow seam the architecture harness uses to run
// real fault-injection scenarios against Device Control agent sessions. Tests
// inject a deterministic fake; production wires ControlLiveSessionBackend to
// the live control service and real devices/browser targets.
type LiveSessionBackend interface {
	ResolveArchitectureDevice(ctx context.Context, owner, selector string) (control.Device, error)
	CreateArchitectureSession(ctx context.Context, owner, deviceID, goal string, modalities []string) (control.AgentSession, error)
	ObserveArchitectureSession(ctx context.Context, owner, sessionID string, modalities []string) (control.AgentSessionObservation, error)
	SetArchitectureFault(ctx context.Context, owner, sessionID string, fault *control.AgentSessionFault) (control.AgentSession, error)
	SwitchArchitectureRuntime(ctx context.Context, owner, sessionID string, input control.AgentSessionRuntimeInput) (control.AgentSession, error)
	ActArchitectureSession(ctx context.Context, owner, sessionID string, actions []control.AgentSessionAction, expectedRevision int64) (control.AgentSessionBatchResult, error)
	SteerArchitectureSession(ctx context.Context, owner, sessionID, instruction string) (control.AgentSession, error)
	TakeOverArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error)
	ReleaseArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error)
	CancelArchitectureSession(ctx context.Context, owner, sessionID string) error
	GetArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error)
	RunArchitectureDelegation(ctx context.Context, owner string, session control.AgentSession, level string, actions []control.AgentSessionAction) (ArchitectureDelegationResult, error)
	ProbeArchitecturePlanner(ctx context.Context, owner, sessionID string) (control.AgentSessionPlannerProbe, error)
	ProbeArchitecturePlannerGoal(ctx context.Context, owner, sessionID, goal string) (control.AgentSessionPlannerProbe, error)
}

// ArchitectureDelegationResult reports one delegated skill or agent turn. The
// harness still counts parent round trips and modeled tokens from the declared
// delegation level; delegated work actions and success come from the real
// control-plane response.
type ArchitectureDelegationResult struct {
	Framework     string
	RunID         string
	DeviceActions int
	Success       bool
	Summary       *control.AgentSessionRunSummary
	Evidence      map[string]any
}

// ControlLiveSessionBackend adapts the live control service to the live
// architecture harness seam. All authority, leases, observations, batch
// boundaries, steering and takeover semantics stay owned by control.Service.
type ControlLiveSessionBackend struct {
	Service *control.Service
}

func (b *ControlLiveSessionBackend) ResolveArchitectureDevice(ctx context.Context, owner, selector string) (control.Device, error) {
	if b == nil || b.Service == nil {
		return control.Device{}, fmt.Errorf("device control service is unavailable")
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return control.Device{}, fmt.Errorf("live-session architecture harness requires controller option device")
	}
	if strings.HasPrefix(selector, "browser:") || selector == "host-desktop" {
		device, err := b.Service.ResolveSessionDevice(ctx, owner, selector)
		if err != nil {
			return control.Device{}, err
		}
		if strings.EqualFold(device.Status, "unreachable") || strings.EqualFold(device.Health, "unreachable") {
			reason := strings.TrimSpace(device.HealthReason)
			if reason == "" {
				reason = "device is unreachable"
			}
			return control.Device{}, fmt.Errorf("live architecture device %q is unreachable: %s", selector, reason)
		}
		return device, nil
	}
	find := func(devices []control.Device) (control.Device, bool) {
		for _, device := range devices {
			if device.ID == selector || device.Serial == selector || strings.EqualFold(device.Name, selector) {
				return device, true
			}
		}
		return control.Device{}, false
	}
	// Prefer stored inventory so a live benchmark trial does not trigger a full
	// host-wide discovery probe; refresh with a bounded timeout only when the
	// selector is unknown or its stored row is unreachable.
	for _, devices := range [][]control.Device{b.Service.StoredDevices(), b.Service.ActionableDevices()} {
		if device, found := find(devices); found {
			if !strings.EqualFold(device.Status, "unreachable") && !strings.EqualFold(device.Health, "unreachable") {
				return device, nil
			}
		}
	}
	refreshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	devices := b.Service.Devices(refreshCtx)
	if device, found := find(devices); found {
		if strings.EqualFold(device.Status, "unreachable") || strings.EqualFold(device.Health, "unreachable") {
			reason := strings.TrimSpace(device.HealthReason)
			if reason == "" {
				reason = "device is unreachable"
			}
			return control.Device{}, fmt.Errorf("live architecture device %q is unreachable: %s", selector, reason)
		}
		return device, nil
	}
	return control.Device{}, fmt.Errorf("live architecture device %q was not found in inventory", selector)
}

func (b *ControlLiveSessionBackend) CreateArchitectureSession(ctx context.Context, owner, deviceID, goal string, modalities []string) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	if len(modalities) == 0 {
		modalities = []string{"state"}
	}
	return b.Service.CreateAgentSession(ctx, control.AgentSessionCreateInput{
		Owner: owner, DeviceID: deviceID, Goal: goal, Modalities: modalities,
	})
}

func (b *ControlLiveSessionBackend) ObserveArchitectureSession(ctx context.Context, owner, sessionID string, modalities []string) (control.AgentSessionObservation, error) {
	if b == nil || b.Service == nil {
		return control.AgentSessionObservation{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.ObserveAgentSession(ctx, owner, sessionID, modalities)
}

func (b *ControlLiveSessionBackend) SetArchitectureFault(ctx context.Context, owner, sessionID string, fault *control.AgentSessionFault) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.SetAgentSessionFault(owner, sessionID, fault)
}

func (b *ControlLiveSessionBackend) SwitchArchitectureRuntime(ctx context.Context, owner, sessionID string, input control.AgentSessionRuntimeInput) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.SwitchAgentSessionRuntime(owner, sessionID, input)
}

func (b *ControlLiveSessionBackend) ActArchitectureSession(ctx context.Context, owner, sessionID string, actions []control.AgentSessionAction, expectedRevision int64) (control.AgentSessionBatchResult, error) {
	if b == nil || b.Service == nil {
		return control.AgentSessionBatchResult{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.ActOnAgentSession(ctx, owner, sessionID, actions, expectedRevision)
}

func (b *ControlLiveSessionBackend) SteerArchitectureSession(ctx context.Context, owner, sessionID, instruction string) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.SteerAgentSession(owner, sessionID, control.AgentSessionSteerInput{Instruction: instruction})
}

func (b *ControlLiveSessionBackend) TakeOverArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.ControlAgentSession(owner, sessionID, "take_over")
}

func (b *ControlLiveSessionBackend) ReleaseArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.ControlAgentSession(owner, sessionID, "release")
}

func (b *ControlLiveSessionBackend) CancelArchitectureSession(ctx context.Context, owner, sessionID string) error {
	if b == nil || b.Service == nil {
		return nil
	}
	_, err := b.Service.ControlAgentSession(owner, sessionID, "cancel")
	if err == nil {
		return nil
	}
	session, getErr := b.Service.GetAgentSession(owner, sessionID)
	if getErr == nil && session.State == control.AgentSessionCancelled {
		return nil
	}
	return err
}

func (b *ControlLiveSessionBackend) ProbeArchitecturePlanner(ctx context.Context, owner, sessionID string) (control.AgentSessionPlannerProbe, error) {
	return b.ProbeArchitecturePlannerGoal(ctx, owner, sessionID, "Wait for the screen to settle")
}

func (b *ControlLiveSessionBackend) ProbeArchitecturePlannerGoal(ctx context.Context, owner, sessionID, goal string) (control.AgentSessionPlannerProbe, error) {
	if b == nil || b.Service == nil {
		return control.AgentSessionPlannerProbe{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.ProbeAgentSessionPlannerInput(ctx, owner, sessionID, control.AgentSessionPlannerProbeInput{Goal: goal})
}

func (b *ControlLiveSessionBackend) GetArchitectureSession(ctx context.Context, owner, sessionID string) (control.AgentSession, error) {
	if b == nil || b.Service == nil {
		return control.AgentSession{}, fmt.Errorf("device control service is unavailable")
	}
	return b.Service.GetAgentSession(owner, sessionID)
}

// RunArchitectureDelegation executes one real delegated turn. Skill runs a
// named workflow through the session's flow owner and records skill_executed;
// agent starts a bounded live-graph agent run on the session and waits for its
// terminal summary. Both perform the supplied coordinate-free workload.
func (b *ControlLiveSessionBackend) RunArchitectureDelegation(ctx context.Context, owner string, session control.AgentSession, level string, actions []control.AgentSessionAction) (ArchitectureDelegationResult, error) {
	if b == nil || b.Service == nil {
		return ArchitectureDelegationResult{}, fmt.Errorf("device control service is unavailable")
	}
	level = strings.ToLower(strings.TrimSpace(level))
	switch level {
	case "skill":
		settleMS := 25.0
		if len(actions) > 0 && actions[0].Arguments != nil {
			if raw, ok := actions[0].Arguments["settle_ms"].(float64); ok {
				settleMS = raw
			}
		}
		arguments := map[string]any{"settle_ms": settleMS, "count": float64(len(actions))}
		result, err := b.Service.RunCatalogAgentSessionSkill(ctx, owner, session.ID, control.AgentSessionSkillInput{
			Skill: "settle", Arguments: arguments, ExpectedRevision: session.Revision,
		})
		if err != nil {
			return ArchitectureDelegationResult{Framework: "skill-flow"}, err
		}
		passed, _, failed := countLiveOutcomes(result.Outcomes)
		runID := ""
		for _, outcome := range result.Outcomes {
			if outcome.RunID != "" {
				runID = outcome.RunID
				break
			}
		}
		success := passed == len(actions) && failed == 0 && len(result.Outcomes) == len(actions)
		return ArchitectureDelegationResult{
			Framework: "skill-flow", RunID: runID, DeviceActions: passed, Success: success,
			Evidence: map[string]any{
				"skill": "settle", "skill_arguments": arguments,
				"passed_actions": passed, "failed_actions": failed,
			},
		}, nil
	case "agent":
		settleMS := 25.0
		if len(actions) > 0 && actions[0].Arguments != nil {
			if raw, ok := actions[0].Arguments["settle_ms"].(float64); ok {
				settleMS = raw
			}
		}
		graph := delegationWaitGraph(len(actions), settleMS)
		started, err := b.Service.StartAgentSessionRun(ctx, owner, session.ID, control.AgentSessionRunInput{
			ExpectedRevision: session.Revision, SkillAvailable: true,
			PlanningMode: string(control.AgentPlanningAutomatic), ObservationPreference: "semantic-first",
			MaxIterations: len(actions) + 2, MaxDurationMS: 60000,
			Graph: graph, ExpectScreenState: "on",
		})
		if err != nil {
			return ArchitectureDelegationResult{Framework: "agent-run"}, err
		}
		summary, err := waitArchitectureAgentRun(ctx, b.Service, owner, session.ID, started.ActiveRunID)
		if err != nil {
			return ArchitectureDelegationResult{Framework: "agent-run", RunID: started.ActiveRunID}, err
		}
		success := summary.State == "completed" && summary.GoalVerified && summary.ActionCompletions == len(actions)
		return ArchitectureDelegationResult{
			Framework: "agent-run", RunID: summary.ID, DeviceActions: summary.ActionCompletions, Success: success, Summary: &summary,
			Evidence: map[string]any{
				"agent_run_state": summary.State, "agent_run_disposition": summary.Disposition,
				"goal_verified": summary.GoalVerified, "action_attempts": summary.ActionAttempts,
				"action_completions": summary.ActionCompletions, "planner_calls": summary.PlannerCalls,
				"inference_calls": summary.InferenceCalls, "agent_run_error": summary.Error,
			},
		}, nil
	default:
		return ArchitectureDelegationResult{}, fmt.Errorf("live delegation backend supports skill or agent, not %q", level)
	}
}

func delegationWaitGraph(steps int, settleMS float64) map[string]any {
	if steps < 1 {
		steps = 1
	}
	plan := map[string]any{"step_kind": "wait"}
	if settleMS > 0 {
		plan["value"] = settleMS
	}
	return map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": "observer.world"},
			map[string]any{"id": "plan", "type": "policy.rules", "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{
					map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": steps}, "plan": map[string]any{"goal_met": true}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "lt", "value": steps}, "plan": plan},
				},
			}},
			map[string]any{"id": "verify", "type": "verifier.action", "inputs": []any{"plan"}},
		},
	}
}

func waitArchitectureAgentRun(ctx context.Context, service *control.Service, owner, sessionID, runID string) (control.AgentSessionRunSummary, error) {
	if strings.TrimSpace(runID) == "" {
		return control.AgentSessionRunSummary{}, fmt.Errorf("delegated agent run did not start")
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		snapshot, err := service.GetAgentSession(owner, sessionID)
		if err != nil {
			return control.AgentSessionRunSummary{}, err
		}
		for _, run := range snapshot.Runs {
			if run.ID != runID {
				continue
			}
			if run.State != "running" || run.CompletedAt != nil {
				return run, nil
			}
		}
		if snapshot.ActiveRunID == "" {
			return control.AgentSessionRunSummary{}, fmt.Errorf("delegated agent run %s ended without a terminal summary", runID)
		}
		select {
		case <-ctx.Done():
			return control.AgentSessionRunSummary{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func liveArchitectureSupported(kind string) bool {
	switch kind {
	case ArchitectureHarnessCapabilityLoss,
		ArchitectureHarnessInterfaceDisagree,
		ArchitectureHarnessLiveSteering,
		ArchitectureHarnessModelSwitching,
		ArchitectureHarnessHumanInterference,
		ArchitectureHarnessHardwarePressure,
		ArchitectureHarnessDelegationEfficiency,
		ArchitectureHarnessSessionThroughput,
		ArchitectureHarnessPlannerQuality:
		return true
	}
	return false
}

func liveWaitActions(count, settleMS int) []control.AgentSessionAction {
	if count < 1 {
		count = 1
	}
	actions := make([]control.AgentSessionAction, 0, count)
	for index := 0; index < count; index++ {
		actions = append(actions, control.AgentSessionAction{
			Kind: "wait", Arguments: map[string]any{"settle_ms": float64(settleMS)},
		})
	}
	return actions
}

type liveBatchResult struct {
	result control.AgentSessionBatchResult
	err    error
}

func countLiveOutcomes(outcomes []control.AgentSessionActionResult) (passed, notExecuted, failed int) {
	for _, outcome := range outcomes {
		switch outcome.Status {
		case "passed":
			passed++
		case "not_executed":
			notExecuted++
		default:
			failed++
		}
	}
	return passed, notExecuted, failed
}

func liveActionStarts(events []control.AgentSessionEvent) []time.Time {
	starts := make([]time.Time, 0, len(events))
	for _, event := range events {
		if event.Type == "action_started" {
			starts = append(starts, event.At)
		}
	}
	return starts
}

func liveUnwantedStarts(events []control.AgentSessionEvent, after time.Time) int {
	unwanted := 0
	for _, at := range liveActionStarts(events) {
		if at.After(after) {
			unwanted++
		}
	}
	return unwanted
}

func livePendingSteering(session control.AgentSession, instruction string) int {
	pending := 0
	for _, note := range session.Steering {
		if note.ConsumedAt == nil && strings.TrimSpace(note.Instruction) == instruction {
			pending++
		}
	}
	return pending
}

type liveScenarioOutcome struct {
	metric   float64
	success  bool
	reason   string
	actions  int
	evidence map[string]any
}

func runLiveArchitectureTrial(ctx context.Context, trial TrialSpec, spec ArchitectureSpec, cfg architectureConfig, backend LiveSessionBackend, sessionOwner string) (TrialResult, error) {
	if backend == nil {
		return TrialResult{}, fmt.Errorf("live-session architecture harness is unavailable; no live session backend is configured")
	}
	if trial.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, trial.Timeout)
		defer cancel()
	}
	started := time.Now()
	owner := strings.TrimSpace(sessionOwner)
	if owner == "" {
		owner = fmt.Sprintf("benchmark-live:%s:%s", trial.ExperimentID, trial.Controller.EffectiveID())
	}
	device, err := backend.ResolveArchitectureDevice(ctx, owner, cfg.Device)
	if err != nil {
		return TrialResult{}, err
	}
	channels := liveChannels(spec)
	session, err := backend.CreateArchitectureSession(ctx, owner, device.ID, "architecture resilience "+spec.Harness, []string{channels[0], channels[1]})
	if err != nil {
		return TrialResult{}, fmt.Errorf("create live architecture session: %w", err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = backend.CancelArchitectureSession(cleanupCtx, owner, session.ID)
	}()
	var outcome liveScenarioOutcome
	switch spec.Harness {
	case ArchitectureHarnessCapabilityLoss:
		outcome = runLiveCapabilityLoss(ctx, backend, owner, session, spec, cfg)
	case ArchitectureHarnessInterfaceDisagree:
		outcome = runLiveInterfaceDisagreement(ctx, backend, owner, session, spec, cfg)
	case ArchitectureHarnessLiveSteering:
		outcome = runLiveSteering(ctx, backend, owner, session, cfg)
	case ArchitectureHarnessModelSwitching:
		outcome = runLiveModelSwitching(ctx, backend, owner, session, spec, cfg)
	case ArchitectureHarnessHumanInterference:
		outcome = runLiveTakeover(ctx, backend, owner, session, cfg)
	case ArchitectureHarnessHardwarePressure:
		outcome = runLivePressure(ctx, backend, owner, session, cfg)
	case ArchitectureHarnessDelegationEfficiency:
		outcome = runLiveDelegation(ctx, backend, owner, session, cfg)
	case ArchitectureHarnessSessionThroughput:
		outcome = runLiveSessionThroughput(ctx, backend, owner, session, spec, cfg)
	case ArchitectureHarnessPlannerQuality:
		outcome = runLivePlannerQuality(ctx, backend, owner, session, spec)
	default:
		return TrialResult{}, fmt.Errorf("live-session architecture harness does not support %q", spec.Harness)
	}
	wallMS := time.Since(started).Milliseconds()
	evidence := map[string]any{
		"harness": spec.Harness, "workload": firstNonEmpty(spec.Workload, "live-agent-session"),
		"surface": "live-session", "engine": "control-agent-session", "deterministic": false,
		"device_id": device.ID, "device_name": device.Name, "session_id": session.ID,
		"batch_actions": cfg.BatchActions, "action_settle_ms": cfg.ActionSettleMS,
		"inject_delay_ms": cfg.InjectDelayMS, "wall_ms": wallMS,
		"goal": "architecture resilience " + spec.Harness,
	}
	for key, value := range outcome.evidence {
		evidence[key] = value
	}
	outcomeName := OutcomeFailed
	if outcome.success {
		outcomeName = OutcomePassed
	}
	return TrialResult{
		Seed: trial.Seed, BenchmarkID: trial.Benchmark.ID,
		ControllerID: trial.Controller.EffectiveID(), Trial: trial.Trial,
		Outcome: outcomeName, Metric: &outcome.metric, Success: outcome.success,
		Reason: outcome.reason, WallMS: wallMS, Actions: outcome.actions, Evidence: evidence,
	}, nil
}

func startBatch(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, actions []control.AgentSessionAction) <-chan liveBatchResult {
	done := make(chan liveBatchResult, 1)
	go func() {
		result, err := backend.ActArchitectureSession(ctx, owner, session.ID, actions, session.Revision)
		done <- liveBatchResult{result: result, err: err}
	}()
	return done
}

func waitBatch(ctx context.Context, done <-chan liveBatchResult) (liveBatchResult, error) {
	select {
	case result := <-done:
		return result, nil
	case <-ctx.Done():
		return liveBatchResult{}, ctx.Err()
	}
}

// waitLiveInjectionWindow waits until the live batch has actually started an
// action, then waits the configured post-start delay. Injecting before the
// first action starts would measure lease/preflight latency instead of
// steering or takeover responsiveness.
func waitLiveInjectionWindow(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, done <-chan liveBatchResult, delay time.Duration) (finished *liveBatchResult, err error) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case result := <-done:
			return &result, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		snapshot, getErr := backend.GetArchitectureSession(ctx, owner, session.ID)
		if getErr == nil && len(liveActionStarts(snapshot.Events)) > 0 {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("no live session action started within 20s")
		}
		time.Sleep(2 * time.Millisecond)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case result := <-done:
		return &result, nil
	case <-timer.C:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func runLiveSteering(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, cfg architectureConfig) liveScenarioOutcome {
	actions := liveWaitActions(cfg.BatchActions, cfg.ActionSettleMS)
	done := startBatch(ctx, backend, owner, session, actions)
	delay := time.Duration(cfg.InjectDelayMS) * time.Millisecond
	if finished, err := waitLiveInjectionWindow(ctx, backend, owner, session, done, delay); err != nil {
		return liveScenarioOutcome{metric: 0, success: false, reason: err.Error(), evidence: map[string]any{"injected": false}}
	} else if finished != nil {
		result := *finished
		passed, _, failed := countLiveOutcomes(result.result.Outcomes)
		return liveScenarioOutcome{
			metric: 0, success: false,
			reason: "batch completed before steering could be injected",
			evidence: map[string]any{
				"injected": false, "passed": passed, "failed": failed, "requested_actions": len(actions),
			},
		}
	}
	steerRequested := time.Now()
	steered, steerErr := backend.SteerArchitectureSession(ctx, owner, session.ID, "architecture resilience: replace the objective with live steering verification")
	steerAck := time.Now()
	result, waitErr := waitBatch(ctx, done)
	batchEnd := time.Now()
	latency := float64(batchEnd.Sub(steerRequested).Microseconds()) / 1000.0
	evidence := map[string]any{
		"injected": true, "injected_after_action_started": true,
		"steer_requested_at": steerRequested.UTC(), "steer_ack_at": steerAck.UTC(),
		"steering_latency_ms": latency, "batch_wall_ms": batchEnd.Sub(steerAck).Milliseconds(),
	}
	if steerErr != nil {
		evidence["steer_error"] = steerErr.Error()
		return liveScenarioOutcome{metric: latency, success: false, reason: "steer failed: " + steerErr.Error(), evidence: evidence}
	}
	if waitErr != nil {
		// A cancellation/stop at the steering boundary may surface as an error;
		// still inspect the recorded session outcomes before deciding.
		evidence["batch_error"] = waitErr.Error()
	}
	passed, notExecuted, failed := countLiveOutcomes(result.result.Outcomes)
	if result.err != nil {
		evidence["batch_error"] = result.err.Error()
	}
	latest := steered
	if snapshot, err := backend.GetArchitectureSession(ctx, owner, session.ID); err == nil {
		latest = snapshot
	}
	unwanted := liveUnwantedStarts(latest.Events, steerAck)
	pending := livePendingSteering(latest, "architecture resilience: replace the objective with live steering verification")
	stoppedEarly := notExecuted > 0 || passed < len(actions)
	success := waitErr == nil && result.err == nil && stoppedEarly && unwanted == 0 && pending > 0
	evidence["passed_actions"] = passed
	evidence["not_executed_actions"] = notExecuted
	evidence["failed_actions"] = failed
	evidence["unwanted_action_starts"] = unwanted
	evidence["pending_steering"] = pending
	evidence["session_state"] = latest.State
	reason := ""
	switch {
	case !success && waitErr != nil:
		reason = "batch did not stop cleanly after steering: " + waitErr.Error()
	case !success && result.err != nil:
		reason = "batch did not stop cleanly after steering: " + result.err.Error()
	case !success && !stoppedEarly:
		reason = "steering did not stop the remaining batch actions"
	case !success && unwanted > 0:
		reason = "new actions started after steering was acknowledged"
	case !success && pending == 0:
		reason = "steering note was not retained for the next plan"
	}
	return liveScenarioOutcome{metric: latency, success: success, reason: reason, actions: passed, evidence: evidence}
}

func runLiveTakeover(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, cfg architectureConfig) liveScenarioOutcome {
	actions := liveWaitActions(cfg.BatchActions, cfg.ActionSettleMS)
	done := startBatch(ctx, backend, owner, session, actions)
	delay := time.Duration(cfg.InjectDelayMS) * time.Millisecond
	if finished, err := waitLiveInjectionWindow(ctx, backend, owner, session, done, delay); err != nil {
		return liveScenarioOutcome{metric: 0, success: false, reason: err.Error(), evidence: map[string]any{"injected": false}}
	} else if finished != nil {
		passed, _, failed := countLiveOutcomes(finished.result.Outcomes)
		return liveScenarioOutcome{
			metric: 0, success: false, reason: "batch completed before human takeover could be injected",
			evidence: map[string]any{"injected": false, "passed": passed, "failed": failed},
		}
	}
	takeoverRequested := time.Now()
	taken, takeoverErr := backend.TakeOverArchitectureSession(ctx, owner, session.ID)
	takeoverAck := time.Now()
	result, waitErr := waitBatch(ctx, done)
	batchEnd := time.Now()
	yieldLatency := float64(batchEnd.Sub(takeoverRequested).Microseconds()) / 1000.0
	evidence := map[string]any{
		"injected": true, "injected_after_action_started": true,
		"takeover_requested_at": takeoverRequested.UTC(), "takeover_ack_at": takeoverAck.UTC(),
		"yield_latency_ms": yieldLatency, "takeover_policy": "yield",
	}
	if takeoverErr != nil {
		evidence["takeover_error"] = takeoverErr.Error()
		return liveScenarioOutcome{metric: yieldLatency, success: false, reason: "takeover failed: " + takeoverErr.Error(), evidence: evidence}
	}
	if waitErr != nil {
		evidence["batch_error"] = waitErr.Error()
	}
	if result.err != nil {
		evidence["batch_error"] = result.err.Error()
	}
	passed, notExecuted, failed := countLiveOutcomes(result.result.Outcomes)
	unwanted := 0
	if snapshot, err := backend.GetArchitectureSession(ctx, owner, session.ID); err == nil {
		unwanted += liveUnwantedStarts(snapshot.Events, takeoverAck)
	}
	for _, outcome := range result.result.Outcomes {
		if outcome.Status == "passed" && outcome.At.After(takeoverAck) {
			unwanted++
		}
	}
	stoppedEarly := notExecuted > 0 || failed > 0 || passed < len(actions)
	released := false
	releasedState := ""
	if releasedSession, releaseErr := backend.ReleaseArchitectureSession(ctx, owner, session.ID); releaseErr != nil {
		evidence["release_error"] = releaseErr.Error()
	} else {
		released = true
		releasedState = releasedSession.State
	}
	evidence["passed_actions"] = passed
	evidence["not_executed_actions"] = notExecuted
	evidence["failed_actions"] = failed
	evidence["unwanted_actions"] = unwanted
	evidence["state_after_takeover"] = taken.State
	evidence["state_after_release"] = releasedState
	success := stoppedEarly && unwanted == 0 && released
	reason := ""
	switch {
	case !success && !stoppedEarly:
		reason = "batch completed all actions instead of yielding to the person"
	case !success && unwanted > 0:
		reason = "agent actions executed after human takeover was acknowledged"
	case !success && !released:
		reason = "session did not release human control"
	}
	return liveScenarioOutcome{metric: yieldLatency, success: success, reason: reason, actions: passed, evidence: evidence}
}

func startArchitecturePressure(workers int) func() {
	if workers < 1 {
		workers = 1
	}
	stop := make(chan struct{})
	var once sync.Once
	for worker := 0; worker < workers; worker++ {
		go func(seed int) {
			value := seed + 1
			for {
				select {
				case <-stop:
					return
				default:
					value = value*1664525 + 1013904223
					if value == 0 {
						value = 1
					}
				}
			}
		}(worker)
	}
	return func() { once.Do(func() { close(stop) }) }
}

func runLivePressure(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, cfg architectureConfig) liveScenarioOutcome {
	actions := liveWaitActions(cfg.BatchActions, cfg.ActionSettleMS)
	baselineStart := time.Now()
	baseline, err := backend.ActArchitectureSession(ctx, owner, session.ID, actions, session.Revision)
	baselineWall := time.Since(baselineStart)
	if err != nil {
		return liveScenarioOutcome{metric: 0, success: false, reason: "baseline batch failed: " + err.Error(), evidence: map[string]any{"baseline_error": err.Error()}}
	}
	baselinePassed, _, baselineFailed := countLiveOutcomes(baseline.Outcomes)
	stopPressure := startArchitecturePressure(cfg.PressureWorkers)
	defer stopPressure()
	revision := baseline.Session.Revision
	if revision <= 0 {
		if snapshot, getErr := backend.GetArchitectureSession(ctx, owner, session.ID); getErr == nil {
			revision = snapshot.Revision
		}
	}
	pressureStart := time.Now()
	pressure, err := backend.ActArchitectureSession(ctx, owner, session.ID, actions, revision)
	pressureWall := time.Since(pressureStart)
	stopPressure()
	if err != nil {
		return liveScenarioOutcome{
			metric: 0, success: false, reason: "pressure batch failed: " + err.Error(),
			evidence: map[string]any{
				"baseline_wall_ms": baselineWall.Milliseconds(), "baseline_passed": baselinePassed,
				"baseline_failed": baselineFailed, "pressure_error": err.Error(),
				"pressure_workers": cfg.PressureWorkers, "cadence": cfg.Cadence,
			},
		}
	}
	pressurePassed, _, pressureFailed := countLiveOutcomes(pressure.Outcomes)
	ratio := 0.0
	if baselineWall > 0 {
		ratio = float64(pressureWall) / float64(baselineWall)
	}
	success := baselinePassed == len(actions) && pressurePassed == len(actions) && baselineFailed == 0 && pressureFailed == 0
	metric := 0.0
	if success {
		metric = 1
	}
	reason := ""
	if !success {
		reason = "batch did not complete cleanly under shared hardware pressure"
	}
	return liveScenarioOutcome{
		metric: metric, success: success, reason: reason, actions: pressurePassed,
		evidence: map[string]any{
			"baseline_wall_ms": baselineWall.Milliseconds(), "pressure_wall_ms": pressureWall.Milliseconds(),
			"latency_ratio": ratio, "baseline_passed": baselinePassed, "baseline_failed": baselineFailed,
			"pressure_passed": pressurePassed, "pressure_failed": pressureFailed,
			"pressure_workers": cfg.PressureWorkers, "cadence": cfg.Cadence, "cpu_capacity": runtime.NumCPU(),
		},
	}
}

func runLiveDelegation(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, cfg architectureConfig) liveScenarioOutcome {
	started := time.Now()
	total := cfg.BatchActions
	revision := session.Revision
	parentCalls := 0
	deviceActions := 0
	delegatedFramework := ""
	delegatedRunID := ""
	var delegatedEvidence map[string]any
	var failures []string
	switch cfg.Delegation {
	case "direct":
		for index := 0; index < total; index++ {
			result, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(1, cfg.ActionSettleMS), revision)
			parentCalls++
			if err != nil {
				failures = append(failures, err.Error())
				break
			}
			passed, _, _ := countLiveOutcomes(result.Outcomes)
			deviceActions += passed
			if result.Session.Revision > 0 {
				revision = result.Session.Revision
			}
			if passed != 1 {
				failures = append(failures, "direct action did not pass")
				break
			}
		}
	case "semantic":
		result, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(total, cfg.ActionSettleMS), revision)
		parentCalls = 1
		if err != nil {
			failures = append(failures, err.Error())
		} else {
			passed, _, failed := countLiveOutcomes(result.Outcomes)
			deviceActions = passed
			if failed > 0 {
				failures = append(failures, "semantic batch had failed actions")
			}
		}
	case "skill", "agent":
		parentCalls = 1
		delegated, err := backend.RunArchitectureDelegation(ctx, owner, session, cfg.Delegation, liveWaitActions(total, cfg.ActionSettleMS))
		if err != nil {
			failures = append(failures, err.Error())
		} else {
			deviceActions = delegated.DeviceActions
			delegatedEvidence = delegated.Evidence
			delegatedFramework = delegated.Framework
			delegatedRunID = delegated.RunID
			if !delegated.Success {
				failures = append(failures, "delegated "+cfg.Delegation+" turn did not complete all actions")
			}
		}
	default:
		return liveScenarioOutcome{
			metric: float64(cfg.TokensPerRoundTrip), success: false,
			reason: fmt.Sprintf("live-session delegation supports direct, semantic, skill or agent, not %q", cfg.Delegation),
			evidence: map[string]any{
				"delegation": cfg.Delegation, "parent_round_trips": 0, "device_actions": 0,
				"token_measurement": "modeled_from_parent_round_trips", "tokens_per_round_trip": cfg.TokensPerRoundTrip,
			},
		}
	}
	success := len(failures) == 0 && deviceActions == total
	metric := float64(parentCalls * cfg.TokensPerRoundTrip)
	if !success && metric == 0 {
		metric = float64(cfg.TokensPerRoundTrip)
	}
	reason := ""
	if !success {
		reason = "delegation workflow did not complete all actions"
		if len(failures) > 0 {
			reason = failures[0]
		}
	}
	evidence := map[string]any{
		"delegation": cfg.Delegation, "parent_round_trips": parentCalls,
		"device_actions": deviceActions, "wall_ms": time.Since(started).Milliseconds(),
		"tokens_per_round_trip": cfg.TokensPerRoundTrip,
		"token_measurement":     "modeled_from_parent_round_trips",
	}
	if delegatedFramework != "" {
		evidence["delegated_framework"] = delegatedFramework
		evidence["delegated_run_id"] = delegatedRunID
	}
	for key, value := range delegatedEvidence {
		evidence[key] = value
	}
	return liveScenarioOutcome{
		metric: metric, success: success, reason: reason, actions: deviceActions,
		evidence: evidence,
	}
}

func liveChannels(spec ArchitectureSpec) [2]string {
	channels := spec.Channels
	if len(channels) != 2 {
		return [2]string{"state", "semantics"}
	}
	return [2]string{channels[0], channels[1]}
}

func liveFaultTrigger(spec ArchitectureSpec) int {
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	trigger := spec.FaultAtStep
	if trigger <= 0 {
		trigger = 2
		if trigger >= steps {
			trigger = steps / 2
		}
	}
	return trigger
}

func liveFindObservationItem(observation control.AgentSessionObservation, modality string) *control.AgentSessionObservationItem {
	for index := range observation.Modalities {
		item := &observation.Modalities[index]
		if item.Modality == modality {
			return item
		}
	}
	return nil
}

func liveObservationObservedAt(item *control.AgentSessionObservationItem) time.Time {
	if item == nil || item.Data == nil {
		return time.Time{}
	}
	value, ok := item.Data["observed_at"]
	if !ok {
		return time.Time{}
	}
	switch typed := value.(type) {
	case time.Time:
		return typed
	case string:
		if parsed, err := time.Parse(time.RFC3339Nano, typed); err == nil {
			return parsed
		}
		if parsed, err := time.Parse(time.RFC3339, typed); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func liveCurrentRevision(ctx context.Context, backend LiveSessionBackend, owner, sessionID string, fallback int64) int64 {
	if snapshot, err := backend.GetArchitectureSession(ctx, owner, sessionID); err == nil && snapshot.Revision > 0 {
		return snapshot.Revision
	}
	return fallback
}

func liveChannelForPreference(preference string, channels [2]string) string {
	switch strings.ToLower(strings.TrimSpace(preference)) {
	case "image-first", "image-only":
		for _, channel := range channels {
			if channel == "state" {
				return channel
			}
		}
		return channels[1]
	case "semantic-first", "semantic-only":
		for _, channel := range channels {
			if channel == "semantics" {
				return channel
			}
		}
		return channels[0]
	}
	return channels[0]
}

func liveSameContext(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if other, ok := right[key]; !ok || other != value {
			return false
		}
	}
	return true
}

func liveHistoryPrefix(before, after []control.AgentSessionActionResult) bool {
	if len(after) < len(before) {
		return false
	}
	for index := range before {
		old, fetched := before[index], after[index]
		if old.Index != fetched.Index || old.Kind != fetched.Kind || old.Target != fetched.Target || old.Status != fetched.Status || old.RunID != fetched.RunID {
			return false
		}
	}
	return true
}

// runLiveCapabilityLoss injects a real provider capability fault into a live
// session: the preferred observation provider refuses the read during the
// declared window while the fallback provider continues to serve the real
// device observation. The checklist only advances on steps where a usable
// observation was read, and success requires the declared fallback to have
// recovered the task.
func runLiveCapabilityLoss(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, spec ArchitectureSpec, cfg architectureConfig) liveScenarioOutcome {
	channels := liveChannels(spec)
	preferred := cfg.Preference
	if strings.TrimSpace(preferred) == "" {
		preferred = channels[0]
	}
	fallback := channels[0]
	if fallback == preferred {
		fallback = channels[1]
	}
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	faultAt := liveFaultTrigger(spec)
	duration := spec.FaultDurationSteps
	if duration == 0 {
		duration = 2
	}
	modalities := []string{channels[0], channels[1]}
	revision := session.Revision
	progress, actions, skipped := 0, 0, 0
	faultActive, faultInjected := false, false
	faultStart := -1
	recoveredVia := ""
	recoveryStep := -1
	faultError := ""
	failure := ""
	maxIterations := steps + duration + 4
	for step := 0; step < maxIterations && progress < steps; step++ {
		if step == faultAt {
			if _, err := backend.SetArchitectureFault(ctx, owner, session.ID, &control.AgentSessionFault{
				Kind: control.AgentSessionFaultCapabilityLoss, Modality: preferred,
			}); err != nil {
				failure = "inject capability-loss fault: " + err.Error()
				faultError = err.Error()
				break
			}
			faultActive, faultInjected, faultStart = true, true, step
		} else if faultActive && step >= faultAt+duration {
			if _, err := backend.SetArchitectureFault(ctx, owner, session.ID, nil); err != nil {
				faultError = err.Error()
			}
			faultActive = false
		}
		observation, err := backend.ObserveArchitectureSession(ctx, owner, session.ID, modalities)
		if err != nil {
			failure = "observe failed: " + err.Error()
			break
		}
		preferredItem := liveFindObservationItem(observation, preferred)
		fallbackItem := liveFindObservationItem(observation, fallback)
		chosen := preferredItem
		if chosen == nil || chosen.Status != "available" {
			if cfg.Fallback && fallbackItem != nil && fallbackItem.Status == "available" {
				chosen = fallbackItem
				if recoveredVia == "" {
					recoveredVia = fallback
					recoveryStep = step - faultStart
				}
			} else {
				chosen = nil
				skipped++
			}
		}
		if chosen == nil {
			continue
		}
		latestRevision := liveCurrentRevision(ctx, backend, owner, session.ID, revision)
		result, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(1, cfg.ActionSettleMS), latestRevision)
		revision = latestRevision
		if err != nil {
			failure = "checklist action failed: " + err.Error()
			break
		}
		passed, _, failed := countLiveOutcomes(result.Outcomes)
		if result.Session.Revision > 0 {
			revision = result.Session.Revision
		}
		if passed != 1 || failed != 0 {
			failure = "checklist action did not pass"
			break
		}
		actions++
		progress++
	}
	completed := failure == "" && progress == steps
	success := completed && recoveredVia != "" && recoveryStep >= 0
	reason := failure
	if !success && reason == "" {
		if recoveredVia == "" {
			reason = "no declared fallback capability recovered the task"
		} else {
			reason = "task did not complete after capability loss"
		}
	}
	metric := 0.0
	if success {
		metric = 1
	}
	evidence := map[string]any{
		"fault_injected": faultInjected, "fallback_enabled": cfg.Fallback,
		"observation_preference": preferred, "fallback_channel": fallback,
		"completed": completed, "passed_actions": actions, "skipped_actions": skipped,
		"fault_error": faultError,
	}
	if recoveredVia != "" {
		evidence["recovered_via"] = recoveredVia
		evidence["recovery_steps"] = recoveryStep
	}
	return liveScenarioOutcome{metric: metric, success: success, reason: reason, actions: actions, evidence: evidence}
}

// runLiveInterfaceDisagreement injects a real observation-lag fault on one
// provider channel: the provider still reads the device, but the session serves
// an earlier authentic observation from the lag window. The harness compares
// per-item observation timestamps, counts stale observations, and applies the
// declared staleness policy to decide whether the stale reading is detected and
// avoided.
func runLiveInterfaceDisagreement(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, spec ArchitectureSpec, cfg architectureConfig) liveScenarioOutcome {
	channels := liveChannels(spec)
	freshChannel := channels[0]
	staleChannel := channels[1]
	preferred := cfg.Preference
	if strings.TrimSpace(preferred) == "" {
		preferred = freshChannel
	}
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	faultAt := liveFaultTrigger(spec)
	lag := spec.LagSteps
	if lag == 0 {
		lag = 2
	}
	modalities := []string{channels[0], channels[1]}
	revision := session.Revision
	actions, staleObserved, staleDetected, staleActions := 0, 0, 0, 0
	faultInjected := false
	failure := ""
	for step := 0; step < steps; step++ {
		if step == faultAt {
			if _, err := backend.SetArchitectureFault(ctx, owner, session.ID, &control.AgentSessionFault{
				Kind: control.AgentSessionFaultObservationLag, Modality: staleChannel, LagObservations: lag,
			}); err != nil {
				failure = "inject observation-lag fault: " + err.Error()
				break
			}
			faultInjected = true
		}
		observation, err := backend.ObserveArchitectureSession(ctx, owner, session.ID, modalities)
		if err != nil {
			failure = "observe failed: " + err.Error()
			break
		}
		freshItem := liveFindObservationItem(observation, freshChannel)
		staleItem := liveFindObservationItem(observation, staleChannel)
		freshAt := liveObservationObservedAt(freshItem)
		staleAt := liveObservationObservedAt(staleItem)
		stale := step >= faultAt && !freshAt.IsZero() && !staleAt.IsZero() && staleAt.Before(freshAt) && freshAt.Sub(staleAt) >= time.Millisecond
		chosen := liveFindObservationItem(observation, preferred)
		if stale {
			staleObserved++
			if cfg.Staleness == "check" {
				staleDetected++
				chosen = freshItem
			} else if chosen == staleItem {
				staleActions++
			}
		}
		if chosen == nil || chosen.Status != "available" {
			detail := preferred
			if stale && cfg.Staleness == "check" {
				detail = freshChannel
			}
			failure = fmt.Sprintf("selected observation channel %q was unavailable", detail)
			break
		}
		latestRevision := liveCurrentRevision(ctx, backend, owner, session.ID, revision)
		result, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(1, cfg.ActionSettleMS), latestRevision)
		revision = latestRevision
		if err != nil {
			failure = "checklist action failed: " + err.Error()
			break
		}
		passed, _, failed := countLiveOutcomes(result.Outcomes)
		if result.Session.Revision > 0 {
			revision = result.Session.Revision
		}
		if passed != 1 || failed != 0 {
			failure = "checklist action did not pass"
			break
		}
		actions++
	}
	completed := failure == "" && actions == steps
	metric := 0.0
	if staleObserved > 0 {
		metric = float64(staleDetected) / float64(staleObserved)
	}
	success := completed && staleObserved > 0 && staleDetected == staleObserved
	reason := failure
	if !success && reason == "" {
		switch {
		case staleObserved == 0:
			reason = "no stale observation was presented"
		case staleDetected != staleObserved:
			reason = "stale observation was not detected"
		default:
			reason = "task did not complete with fresh observations"
		}
	}
	return liveScenarioOutcome{
		metric: metric, success: success, reason: reason, actions: actions,
		evidence: map[string]any{
			"fault_injected": faultInjected, "staleness_policy": cfg.Staleness,
			"fresh_channel": freshChannel, "stale_channel": staleChannel, "lag_steps": lag,
			"observation_preference": preferred, "completed": completed, "passed_actions": actions,
			"stale_observed": staleObserved, "stale_detected": staleDetected, "stale_actions": staleActions,
		},
	}
}

// runLiveModelSwitching injects a real runtime variant switch mid-task on a
// live session: SwitchAgentSessionRuntime persists a new variant (observation
// preference and planning mode) and audits it without resetting goal, context,
// steering, action history or revision. Transition overhead and retained state
// are measured from the real session, and the checklist continues under the
// switched variant's observation selection.
func runLiveModelSwitching(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, spec ArchitectureSpec, cfg architectureConfig) liveScenarioOutcome {
	channels := liveChannels(spec)
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	switchAt := liveFaultTrigger(spec)
	if switchAt >= steps {
		switchAt = steps / 2
	}
	revision := session.Revision
	initialPreference := "semantic-first"
	initialProfile := "local-only"
	if snapshot, err := backend.GetArchitectureSession(ctx, owner, session.ID); err == nil && snapshot.Runtime != nil {
		if snapshot.Runtime.ObservationPreference != "" {
			initialPreference = snapshot.Runtime.ObservationPreference
		}
		if snapshot.Runtime.InferenceProfile != "" {
			initialProfile = snapshot.Runtime.InferenceProfile
		}
	}
	currentPreference := initialPreference
	actions, postSwitchActions, observationFallbacks := 0, 0, 0
	observedChannels := map[string]int{}
	observationFallbackReason := ""
	failure := ""
	variantSwitched := false
	stateRetained := false
	plannerProbeAttempted := false
	plannerProfileMatched := false
	plannerGatewayCall := false
	plannerContextObserved := false
	plannerProvider, plannerModel, plannerPrivacyClass := "", "", ""
	var switchLatencyMS, firstPostSwitchMS float64
	evidence := map[string]any{}
	const steeringInstruction = "architecture resilience: preserve context across runtime switch"
	for step := 0; step < steps; step++ {
		if step == switchAt {
			if _, err := backend.SteerArchitectureSession(ctx, owner, session.ID, steeringInstruction); err != nil {
				failure = "steer before runtime switch failed: " + err.Error()
				break
			}
			before, err := backend.GetArchitectureSession(ctx, owner, session.ID)
			if err != nil {
				failure = "read session before runtime switch: " + err.Error()
				break
			}
			fromPreference, fromMode, fromVariant, fromProfile := initialPreference, "automatic", "primary", initialProfile
			if before.Runtime != nil {
				if before.Runtime.ObservationPreference != "" {
					fromPreference = before.Runtime.ObservationPreference
				}
				if before.Runtime.PlanningMode != "" {
					fromMode = before.Runtime.PlanningMode
				}
				if before.Runtime.Variant != "" {
					fromVariant = before.Runtime.Variant
				}
				if before.Runtime.InferenceProfile != "" {
					fromProfile = before.Runtime.InferenceProfile
				}
			}
			toPreference := "image-first"
			if fromPreference == "image-first" || fromPreference == "image-only" {
				toPreference = "semantic-first"
			}
			toMode := "direct"
			if fromMode == "direct" {
				toMode = "automatic"
			}
			toProfile := "local-first"
			if fromProfile == "local-first" {
				toProfile = "local-only"
			}
			requested := time.Now()
			switched, err := backend.SwitchArchitectureRuntime(ctx, owner, session.ID, control.AgentSessionRuntimeInput{
				Variant: "alternate", ObservationPreference: toPreference, PlanningMode: toMode,
				InferenceProfile: toProfile, ExpectedRevision: before.Revision,
			})
			ack := time.Now()
			switchLatencyMS = float64(ack.Sub(requested).Microseconds()) / 1000.0
			if err != nil {
				failure = "switch runtime variant: " + err.Error()
				evidence["switch_error"] = err.Error()
				break
			}
			variantSwitched = true
			currentPreference = switched.Runtime.ObservationPreference
			if currentPreference == "" {
				currentPreference = toPreference
			}
			profileSwitched := switched.Runtime.InferenceProfile == toProfile
			goalRetained := strings.TrimSpace(before.Goal) != "" && before.Goal == switched.Goal
			contextRetained := liveSameContext(before.Context, switched.Context)
			historyRetained := liveHistoryPrefix(before.ActionHistory, switched.ActionHistory)
			steeringRetained := livePendingSteering(switched, steeringInstruction) > 0
			stateRetained = goalRetained && contextRetained && historyRetained && steeringRetained &&
				switched.State == control.AgentSessionActive && switched.Revision > before.Revision
			evidence["variant_switched"] = true
			evidence["profile_switched"] = profileSwitched
			evidence["runtime_switch_target"] = "session_runtime_variant_with_gateway_inference_profile"
			evidence["from_variant"] = fromVariant
			evidence["to_variant"] = "alternate"
			evidence["from_observation_preference"] = fromPreference
			evidence["to_observation_preference"] = currentPreference
			evidence["from_planning_mode"] = fromMode
			evidence["to_planning_mode"] = toMode
			evidence["from_inference_profile"] = fromProfile
			evidence["to_inference_profile"] = toProfile
			evidence["goal_retained"] = goalRetained
			evidence["context_retained"] = contextRetained
			evidence["history_retained"] = historyRetained
			evidence["steering_retained"] = steeringRetained
			evidence["revision_before"] = before.Revision
			evidence["revision_after"] = switched.Revision
			evidence["switch_overhead_ms"] = switchLatencyMS
			evidence["switch_ack_at"] = ack.UTC()
			revision = switched.Revision

			// Prove the switched profile reaches AI Gateway with one real
			// planner inference call. The probe never dispatches an action; it
			// returns gateway profile, provider/model, privacy and usage facts.
			probeStarted := time.Now()
			probe, probeErr := backend.ProbeArchitecturePlanner(ctx, owner, session.ID)
			plannerProbeAttempted = true
			plannerContextObserved = probe.StateObserved || probe.SemanticsObserved
			evidence["planner_probe_attempted"] = true
			evidence["planner_probe_wall_ms"] = time.Since(probeStarted).Milliseconds()
			evidence["planner_probe_runtime_profile"] = toProfile
			evidence["planner_goal"] = probe.Goal
			evidence["planner_step_kinds"] = probe.StepKinds
			evidence["planner_state_observed"] = probe.StateObserved
			evidence["planner_semantics_observed"] = probe.SemanticsObserved
			evidence["planner_semantics_elements"] = probe.SemanticsElements
			evidence["planner_steering_count"] = probe.SteeringCount
			evidence["planner_context_observed"] = plannerContextObserved
			if probe.ContextError != "" {
				evidence["planner_context_error"] = probe.ContextError
			}
			if probe.Evidence != nil {
				plannerEvidence := probe.Evidence
				plannerProfileMatched = plannerEvidence.InferenceProfile == toProfile
				plannerGatewayCall = plannerEvidence.GatewayCallAttempted && plannerEvidence.ProviderCallsMade > 0
				plannerProvider, plannerModel = plannerEvidence.Provider, plannerEvidence.Model
				plannerPrivacyClass = plannerEvidence.PrivacyClass
				evidence["planner_role"] = plannerEvidence.Role
				evidence["planner_profile"] = plannerEvidence.InferenceProfile
				evidence["planner_profile_matched"] = plannerProfileMatched
				evidence["planner_gateway_call_attempted"] = plannerEvidence.GatewayCallAttempted
				evidence["planner_provider"] = plannerEvidence.Provider
				evidence["planner_model"] = plannerEvidence.Model
				evidence["planner_provider_calls_made"] = plannerEvidence.ProviderCallsMade
				if plannerEvidence.PlannerAttempts > 0 {
					evidence["planner_attempts"] = plannerEvidence.PlannerAttempts
				}
				if len(plannerEvidence.ValidationErrors) > 0 {
					evidence["planner_validation_errors"] = append([]string(nil), plannerEvidence.ValidationErrors...)
				}
				evidence["planner_privacy_class"] = plannerEvidence.PrivacyClass
				evidence["planner_privacy_provenance"] = plannerEvidence.PrivacyProvenance
				evidence["planner_outcome"] = plannerEvidence.Outcome
				evidence["planner_gateway_run_ms"] = plannerEvidence.GatewayRunMS
				evidence["planner_latency_ms"] = plannerEvidence.LatencyMS
				if plannerEvidence.InputTokens != nil {
					evidence["planner_input_tokens"] = *plannerEvidence.InputTokens
				}
				if plannerEvidence.OutputTokens != nil {
					evidence["planner_output_tokens"] = *plannerEvidence.OutputTokens
				}
				if plannerEvidence.CostMicros != nil {
					evidence["planner_cost_micros"] = *plannerEvidence.CostMicros
				}
			}
			if probe.Plan != nil {
				evidence["planner_goal_met"] = probe.Plan.GoalMet
				evidence["planner_step_kind"] = probe.Plan.StepKind
			}
			if probeErr != nil {
				failure = "live planner probe after runtime switch failed: " + probeErr.Error()
				evidence["planner_probe_error"] = probeErr.Error()
				break
			}
			evidence["planner_probe_latency_ms"] = probe.LatencyMS
		}
		desiredChannel := liveChannelForPreference(currentPreference, channels)
		observation, err := backend.ObserveArchitectureSession(ctx, owner, session.ID, []string{desiredChannel})
		if err != nil {
			failure = "observe failed: " + err.Error()
			break
		}
		chosen := liveFindObservationItem(observation, desiredChannel)
		usedChannel := desiredChannel
		if chosen == nil || chosen.Status != "available" {
			if cfg.Fallback {
				fallbackChannel := channels[0]
				if fallbackChannel == desiredChannel {
					fallbackChannel = channels[1]
				}
				fallbackObservation, fallbackErr := backend.ObserveArchitectureSession(ctx, owner, session.ID, []string{fallbackChannel})
				if fallbackErr == nil {
					fallbackChosen := liveFindObservationItem(fallbackObservation, fallbackChannel)
					if fallbackChosen != nil && fallbackChosen.Status == "available" {
						chosen = fallbackChosen
						usedChannel = fallbackChannel
						observationFallbacks++
						if observationFallbackReason == "" {
							observationFallbackReason = fmt.Sprintf("preferred channel %q was unavailable; used %q", desiredChannel, fallbackChannel)
						}
					}
				}
			}
		}
		if chosen == nil || chosen.Status != "available" {
			failure = fmt.Sprintf("variant observation channel %q was unavailable", desiredChannel)
			break
		}
		observedChannels[usedChannel]++
		latestRevision := liveCurrentRevision(ctx, backend, owner, session.ID, revision)
		result, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(1, cfg.ActionSettleMS), latestRevision)
		revision = latestRevision
		if err != nil {
			failure = "checklist action failed: " + err.Error()
			break
		}
		passed, _, failed := countLiveOutcomes(result.Outcomes)
		if result.Session.Revision > 0 {
			revision = result.Session.Revision
		}
		if passed != 1 || failed != 0 {
			failure = "checklist action did not pass"
			break
		}
		actions++
		if variantSwitched && step >= switchAt {
			postSwitchActions++
			if firstPostSwitchMS == 0 {
				if ackAt, ok := evidence["switch_ack_at"].(time.Time); ok {
					firstPostSwitchMS = float64(time.Since(ackAt).Microseconds()) / 1000.0
				}
			}
		}
	}
	completed := failure == "" && actions == steps
	metric := switchLatencyMS + firstPostSwitchMS
	profileSwitched, _ := evidence["profile_switched"].(bool)
	plannerPrivacyVerified := plannerPrivacyClass == sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String()
	plannerIdentityVerified := strings.TrimSpace(plannerProvider) != "" && strings.TrimSpace(plannerModel) != ""
	plannerVerified := plannerProbeAttempted && plannerProfileMatched && plannerGatewayCall && plannerPrivacyVerified && plannerIdentityVerified && plannerContextObserved
	evidence["planner_profile_verified"] = plannerProfileMatched
	evidence["planner_gateway_call_verified"] = plannerGatewayCall
	evidence["planner_provider_verified"] = plannerIdentityVerified
	evidence["planner_privacy_verified"] = plannerPrivacyVerified
	evidence["planner_context_verified"] = plannerContextObserved
	evidence["planner_verified"] = plannerVerified
	success := completed && variantSwitched && profileSwitched && plannerVerified && stateRetained && postSwitchActions > 0
	reason := failure
	if !success && reason == "" {
		switch {
		case !variantSwitched:
			reason = "runtime variant was not switched"
		case !profileSwitched:
			reason = "gateway inference profile was not switched"
		case !plannerProbeAttempted:
			reason = "live planner probe did not run under the switched profile"
		case !plannerProfileMatched:
			reason = "planner inference did not report the switched gateway profile"
		case !plannerGatewayCall:
			reason = "planner inference did not make a gateway provider call"
		case !plannerIdentityVerified:
			reason = "planner inference did not report gateway provider and model evidence"
		case !plannerPrivacyVerified:
			reason = "planner inference did not report confidential privacy evidence"
		case !plannerContextObserved:
			reason = "planner probe did not observe live session state or semantics"
		case !stateRetained:
			reason = "session state was not retained across the switch"
		case postSwitchActions == 0:
			reason = "no action executed under the switched variant"
		default:
			reason = "task did not complete after the runtime switch"
		}
	}
	evidence["completed"] = completed
	evidence["passed_actions"] = actions
	evidence["post_switch_actions"] = postSwitchActions
	evidence["observations"] = observedChannels
	evidence["observation_fallbacks"] = observationFallbacks
	evidence["fallback_enabled"] = cfg.Fallback
	if observationFallbackReason != "" {
		evidence["observation_fallback_reason"] = observationFallbackReason
	}
	evidence["engine_state_retained"] = stateRetained
	evidence["policy_variant"] = "alternate"
	evidence["first_post_switch_tick_ms"] = firstPostSwitchMS
	evidence["transition_overhead_ms"] = metric
	return liveScenarioOutcome{metric: metric, success: success, reason: reason, actions: actions, evidence: evidence}
}

func liveThroughputActions(cfg architectureConfig, count int) []control.AgentSessionAction {
	if count < 1 {
		count = 1
	}
	action := control.AgentSessionAction{Kind: cfg.ActionKind}
	if cfg.ActionKind == "wait" {
		action.Arguments = map[string]any{"settle_ms": float64(cfg.ActionSettleMS)}
	} else {
		action.Target = cfg.ActionTarget
	}
	actions := make([]control.AgentSessionAction, 0, count)
	for index := 0; index < count; index++ {
		actions = append(actions, action)
	}
	return actions
}

// runLiveSessionThroughput measures one real coordinate-free action batch on a
// live session. A single wait action first measures the fixed session setup
// (lease, preflight, evidence and persistence) without touching the device;
// the measured batch then executes the configured action kind. The metric is
// completed actions per second of the measured batch.
func runLiveSessionThroughput(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, spec ArchitectureSpec, cfg architectureConfig) liveScenarioOutcome {
	steps := spec.Steps
	if steps == 0 {
		steps = 32
	}
	revision := session.Revision
	setupStart := time.Now()
	setup, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveWaitActions(1, 1), revision)
	setupWall := time.Since(setupStart)
	if err != nil {
		return liveScenarioOutcome{
			metric: 0, success: false, reason: "throughput setup probe failed: " + err.Error(),
			evidence: map[string]any{
				"action_kind": cfg.ActionKind, "action_target": cfg.ActionTarget,
				"actions_requested": steps, "setup_error": err.Error(),
			},
		}
	}
	setupPassed, setupNotExecuted, setupFailed := countLiveOutcomes(setup.Outcomes)
	if setup.Session.Revision > 0 {
		revision = setup.Session.Revision
	}
	warmupStart := time.Now()
	warmup, err := backend.ActArchitectureSession(ctx, owner, session.ID, liveThroughputActions(cfg, 1), revision)
	warmupWall := time.Since(warmupStart)
	if err != nil {
		return liveScenarioOutcome{
			metric: 0, success: false, reason: "throughput warmup action failed: " + err.Error(),
			evidence: map[string]any{
				"action_kind": cfg.ActionKind, "action_target": cfg.ActionTarget,
				"actions_requested": steps, "setup_wall_ms": setupWall.Milliseconds(),
				"warmup_error": err.Error(),
			},
		}
	}
	warmupPassed, warmupNotExecuted, warmupFailed := countLiveOutcomes(warmup.Outcomes)
	if warmup.Session.Revision > 0 {
		revision = warmup.Session.Revision
	}
	actions := liveThroughputActions(cfg, steps)
	batchStart := time.Now()
	result, err := backend.ActArchitectureSession(ctx, owner, session.ID, actions, revision)
	batchWall := time.Since(batchStart)
	if err != nil {
		return liveScenarioOutcome{
			metric: 0, success: false, reason: "throughput batch failed: " + err.Error(),
			evidence: map[string]any{
				"action_kind": cfg.ActionKind, "action_target": cfg.ActionTarget,
				"actions_requested": steps, "setup_wall_ms": setupWall.Milliseconds(),
				"batch_error": err.Error(),
			},
		}
	}
	passed, notExecuted, failed := countLiveOutcomes(result.Outcomes)
	completed := passed == steps && failed == 0 && notExecuted == 0 && len(result.Outcomes) == steps
	metric := 0.0
	if batchWall > 0 {
		metric = float64(passed) / batchWall.Seconds()
	}
	incrementalMS := 0.0
	if steps > 1 {
		incrementalMS = (batchWall - setupWall).Seconds() * 1000.0 / float64(steps-1)
	}
	setupOK := setupPassed == 1 && setupNotExecuted == 0 && setupFailed == 0
	warmupOK := warmupPassed == 1 && warmupNotExecuted == 0 && warmupFailed == 0
	success := completed && setupOK && warmupOK
	reason := ""
	switch {
	case !setupOK:
		reason = "throughput setup wait probe did not pass"
	case !warmupOK:
		reason = "throughput warmup action did not pass"
	case !completed:
		reason = "throughput action batch did not complete all actions"
	}
	return liveScenarioOutcome{
		metric: metric, success: success, reason: reason, actions: passed,
		evidence: map[string]any{
			"action_kind": cfg.ActionKind, "action_target": cfg.ActionTarget,
			"actions_requested": steps, "passed_actions": passed,
			"failed_actions": failed, "not_executed_actions": notExecuted,
			"setup_wall_ms": setupWall.Milliseconds(), "warmup_wall_ms": warmupWall.Milliseconds(),
			"warmup_passed": warmupPassed, "batch_wall_ms": batchWall.Milliseconds(),
			"actions_per_second": metric, "fixed_overhead_ms": setupWall.Milliseconds(),
			"incremental_ms_per_action": incrementalMS, "completed": completed,
			"batch_actions": steps, "action_settle_ms": cfg.ActionSettleMS,
			"measurement": "single wait setup probe, one warmup action, then N coordinate-free session actions in one batch",
		},
	}
}

// runLivePlannerQuality probes the real gateway planner for each declared goal
// case against the live session world and scores semantic plan attributes.
// Contract/validation failures after the planner's bounded retry count as
// zero-quality case failures when the gateway was reachable; gateway or
// transport failures make the trial fail closed.
func runLivePlannerQuality(ctx context.Context, backend LiveSessionBackend, owner string, session control.AgentSession, spec ArchitectureSpec) liveScenarioOutcome {
	cases := spec.Cases
	if len(cases) == 0 {
		return liveScenarioOutcome{metric: 0, success: false, reason: "planner-quality benchmark has no declared cases", evidence: map[string]any{"cases_total": 0}}
	}
	results := make([]map[string]any, 0, len(cases))
	passed, contractFailures, semanticMismatches, hardErrors := 0, 0, 0, 0
	attempted := 0
	totalAttempts, totalCalls, totalLatencyMS := 0, int32(0), int64(0)
	totalValidationErrors := 0
	var inputTokens, outputTokens, costMicros int64
	seenInput, seenOutput, seenCost := false, false, false
	firstMismatch := ""
	for _, item := range cases {
		attempted++
		probe, err := backend.ProbeArchitecturePlannerGoal(ctx, owner, session.ID, item.Goal)
		record := map[string]any{
			"id":                 item.ID,
			"goal":               item.Goal,
			"expect_goal_met":    item.ExpectGoalMet,
			"expect_step_kind":   item.ExpectStepKind,
			"state_observed":     probe.StateObserved,
			"semantics_observed": probe.SemanticsObserved,
			"latency_ms":         probe.LatencyMS,
		}
		if probe.Plan != nil {
			record["plan"] = *probe.Plan
		}
		if probe.Evidence != nil {
			ev := probe.Evidence
			record["planner_attempts"] = ev.PlannerAttempts
			record["validation_errors"] = append([]string(nil), ev.ValidationErrors...)
			record["provider"] = ev.Provider
			record["model"] = ev.Model
			record["provider_calls_made"] = ev.ProviderCallsMade
			totalAttempts += ev.PlannerAttempts
			if totalAttempts == 0 && ev.GatewayCallAttempted {
				totalAttempts = 1
			}
			totalCalls += ev.ProviderCallsMade
			totalValidationErrors += len(ev.ValidationErrors)
			if ev.InputTokens != nil {
				inputTokens += *ev.InputTokens
				seenInput = true
			}
			if ev.OutputTokens != nil {
				outputTokens += *ev.OutputTokens
				seenOutput = true
			}
			if ev.CostMicros != nil {
				costMicros += *ev.CostMicros
				seenCost = true
			}
		}
		totalLatencyMS += probe.LatencyMS
		record["passed"] = false
		if err != nil {
			record["error"] = err.Error()
			if probe.Evidence == nil || !probe.Evidence.GatewayCallAttempted {
				hardErrors++
				record["failure_class"] = "gateway_error"
			} else {
				contractFailures++
				record["failure_class"] = "contract_error"
			}
			if firstMismatch == "" {
				firstMismatch = fmt.Sprintf("%s: %v", item.ID, err)
			}
			results = append(results, record)
			continue
		}
		if probe.Plan == nil {
			hardErrors++
			record["error"] = "planner probe returned no plan"
			record["failure_class"] = "missing_plan"
			if firstMismatch == "" {
				firstMismatch = item.ID + ": planner probe returned no plan"
			}
			results = append(results, record)
			continue
		}
		matched, mismatch := matchPlannerQualityCase(item, *probe.Plan)
		record["passed"] = matched
		if matched {
			passed++
		} else {
			semanticMismatches++
			record["failure_class"] = "semantic_mismatch"
			record["mismatch"] = mismatch
			if firstMismatch == "" {
				firstMismatch = fmt.Sprintf("%s: %s", item.ID, mismatch)
			}
		}
		results = append(results, record)
	}
	quality := float64(passed) / float64(len(cases))
	success := hardErrors == 0 && attempted > 0
	reason := ""
	if !success {
		reason = "planner quality harness had gateway or transport failures"
	}
	evidence := map[string]any{
		"plan_quality_rate":      quality,
		"cases_passed":           passed,
		"cases_total":            len(cases),
		"contract_failures":      contractFailures,
		"semantic_mismatches":    semanticMismatches,
		"gateway_failures":       hardErrors,
		"planner_attempts":       totalAttempts,
		"provider_calls_made":    totalCalls,
		"validation_error_count": totalValidationErrors,
		"planner_latency_ms":     totalLatencyMS,
		"cases":                  results,
		"measurement":            "declared goal cases probed against the live session world; validated plans scored on goal_met/step_kind/action/value semantics",
	}
	if seenInput {
		evidence["input_tokens"] = inputTokens
	}
	if seenOutput {
		evidence["output_tokens"] = outputTokens
	}
	if seenCost {
		evidence["cost_micros"] = costMicros
	}
	if firstMismatch != "" {
		evidence["first_mismatch"] = firstMismatch
	}
	return liveScenarioOutcome{metric: quality, success: success, reason: reason, actions: 0, evidence: evidence}
}

func matchPlannerQualityCase(item PlannerQualityCase, plan internalflows.AgentPlan) (bool, string) {
	if item.ExpectGoalMet {
		if plan.GoalMet {
			return true, ""
		}
		return false, fmt.Sprintf("expected goal_met=true, got step_kind %q", plan.StepKind)
	}
	if plan.GoalMet {
		return false, fmt.Sprintf("expected step_kind %q, got goal_met=true", item.ExpectStepKind)
	}
	if plan.StepKind != item.ExpectStepKind {
		return false, fmt.Sprintf("expected step_kind %q, got %q", item.ExpectStepKind, plan.StepKind)
	}
	if len(item.AcceptActions) > 0 && !plannerQualityMatches(plan.Action, item.AcceptActions) {
		return false, fmt.Sprintf("action %q not in accepted values %v", plan.Action, item.AcceptActions)
	}
	if len(item.AcceptValues) > 0 {
		actual := plannerQualityValue(plan.Value)
		if !plannerQualityMatches(actual, item.AcceptValues) {
			return false, fmt.Sprintf("value %q not in accepted values %v", actual, item.AcceptValues)
		}
	}
	return true, ""
}

func plannerQualityValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func plannerQualityMatches(actual string, accepted []string) bool {
	actual = strings.TrimSpace(actual)
	for _, want := range accepted {
		if strings.EqualFold(actual, strings.TrimSpace(want)) {
			return true
		}
	}
	return false
}
