package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// StartAgent keeps the public entry point compatible while routing through the
// capability/state planner. A frame is an optional observation, never a gate.
func (s *Service) StartAgent(ctx context.Context, goal, deviceID, actor string, skillAvailable bool) (AgentRun, error) {
	return s.StartAgentWithOptions(ctx, goal, deviceID, actor, skillAvailable, false)
}

func (s *Service) StartAgentWithOptions(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool) (AgentRun, error) {
	return s.StartAgentWithPolicy(ctx, goal, deviceID, actor, skillAvailable, dryRun, internalflows.DefaultAgentPolicy(), false)
}

// StartAgentWithPolicy is the policy-aware entry point. Confirmation is an
// operator decision supplied outside the model response; it cannot be granted
// by a planner output.
func (s *Service) StartAgentWithPolicy(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool) (AgentRun, error) {
	return s.StartAgentWithOutcome(ctx, goal, deviceID, actor, skillAvailable, dryRun, policy, confirmed, "")
}

// StartAgentWithOutcome accepts an operator-supplied, independently observable
// completion condition. The planner cannot change this condition.
func (s *Service) StartAgentWithOutcome(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool, expectSelected string) (AgentRun, error) {
	return s.StartAgentWithAssertions(ctx, goal, deviceID, actor, skillAvailable, dryRun, policy, confirmed, AgentOutcomeAssertions{SelectedControl: expectSelected})
}

type AgentOutcomeAssertions struct {
	SelectedControl   string
	ForegroundPackage string
	ScreenState       string
	VisibleText       string
}

type AgentPlanningMode string

const (
	AgentPlanningAutomatic AgentPlanningMode = "automatic"
	AgentPlanningDirect    AgentPlanningMode = "direct"
	AgentPlanningBaseline  AgentPlanningMode = "direct_agent_baseline"
	AgentPlanningDecision  AgentPlanningMode = "decide_accurate_controller"
)

func countNonEmpty(values ...string) int {
	count := 0
	for _, value := range values {
		if value != "" {
			count++
		}
	}
	return count
}

func appendUniqueObservation(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func agentStateFieldsForAssertions(foregroundPackage, screenState string) []string {
	fields := make([]string, 0, 2)
	if strings.TrimSpace(foregroundPackage) != "" {
		fields = append(fields, strategy.AgentStateFieldForegroundPackage)
	}
	if strings.TrimSpace(screenState) != "" {
		fields = append(fields, strategy.AgentStateFieldScreenState)
	}
	return fields
}

func (s *Service) StartAgentWithAssertions(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool, assertions AgentOutcomeAssertions) (AgentRun, error) {
	return s.StartAgentWithPlanningMode(ctx, goal, deviceID, actor, skillAvailable, dryRun, policy, confirmed, assertions, AgentPlanningAutomatic)
}

// agentRunHooks are internal boundaries a session-owned delegated run uses to
// consume steering and honor pause/takeover between iterations. They can
// replace the goal and supply steering text, never widen authority or steps.
type agentRunHooks struct {
	BeforeIteration func(ctx context.Context, iteration int) (goal string, steering []string, err error)
	AfterIteration  func(ctx context.Context, iteration int, completed bool, disposition string)
}

// StartAgentWithPlanningMode adds an explicit, auditable mode for matched
// research cohorts while keeping existing callers on the production default.
func (s *Service) StartAgentWithPlanningMode(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool, assertions AgentOutcomeAssertions, mode AgentPlanningMode) (AgentRun, error) {
	return s.startAgentWithPlanningModeHooks(ctx, goal, deviceID, actor, skillAvailable, dryRun, policy, confirmed, assertions, mode, nil)
}

func (s *Service) startAgentWithPlanningModeHooks(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool, assertions AgentOutcomeAssertions, mode AgentPlanningMode, hooks *agentRunHooks) (AgentRun, error) {
	startedAt := time.Now().UTC()
	if mode == "" {
		mode = AgentPlanningAutomatic
	}
	switch mode {
	case AgentPlanningAutomatic, AgentPlanningDirect, AgentPlanningBaseline, AgentPlanningDecision:
	default:
		return AgentRun{}, fmt.Errorf("unsupported agent planning mode %q", mode)
	}
	observationPreference, err := internalflows.NormalizeObservationPreference(policy.ObservationPreference)
	if err != nil {
		return AgentRun{}, err
	}
	policy.ObservationPreference = observationPreference
	s.mu.Lock()
	observationPolicy := s.agentObservationPolicy
	s.mu.Unlock()
	if observationPolicy.Mode == "" {
		observationPolicy = internalflows.DefaultAgentObservationPolicy()
	}
	observationPlan, err := internalflows.ResolveAgentObservationPlan(observationPolicy, observationPreference)
	if err != nil {
		return AgentRun{}, err
	}
	if !skillAvailable {
		return AgentRun{}, fmt.Errorf("agent mode refused: prompt-manager device-control skill is unavailable")
	}
	goal = strings.TrimSpace(goal)
	expectSelected := strings.TrimSpace(assertions.SelectedControl)
	exactSelection := goal == "select_visible_control"
	if exactSelection && (expectSelected == "" || mode != AgentPlanningDirect || !directAgentSemanticGoalSafe(normalizeAgentMatchText(expectSelected))) {
		return AgentRun{}, fmt.Errorf("select_visible_control requires direct planning and a permitted selected-control label")
	}
	expectForegroundPackage := strings.TrimSpace(assertions.ForegroundPackage)
	expectScreenState := strings.TrimSpace(assertions.ScreenState)
	expectVisibleText := strings.TrimSpace(assertions.VisibleText)
	if len(expectSelected) > 256 {
		return AgentRun{}, fmt.Errorf("selected-control expectation exceeds 256 bytes")
	}
	if len(expectForegroundPackage) > 256 {
		return AgentRun{}, fmt.Errorf("foreground-package expectation exceeds 256 bytes")
	}
	if len(expectVisibleText) > 512 {
		return AgentRun{}, fmt.Errorf("visible-text expectation exceeds 512 bytes")
	}
	if countNonEmpty(expectSelected, expectForegroundPackage, expectScreenState, expectVisibleText) > 1 {
		return AgentRun{}, fmt.Errorf("only one independently observed terminal outcome assertion may be supplied")
	}
	if expectScreenState != "" && expectScreenState != "on" && expectScreenState != "off" {
		return AgentRun{}, fmt.Errorf("screen-state expectation must be on or off")
	}
	if expectForegroundPackage != "" && !androidPackageName.MatchString(expectForegroundPackage) {
		return AgentRun{}, fmt.Errorf("foreground-package expectation %q is not a valid Android package identity", expectForegroundPackage)
	}
	calibrationDirectory, calibrationMetadata, calibrationRequested, calibrationErr := prepareSemanticCalibrationCapture(ctx, expectSelected)
	if calibrationErr != nil {
		return AgentRun{}, calibrationErr
	}
	if goal == "" {
		return AgentRun{}, fmt.Errorf("agent goal is required")
	}

	target, err := s.agentTarget(ctx, deviceID)
	if err != nil {
		return AgentRun{}, err
	}
	allowed := target.allowed
	runtimeOptions := internalflows.AgentRuntimeOptionsFromContext(ctx)
	graphEnabled := runtimeOptions.GraphSpec != nil
	directPlan, hasTypedDirectRoute := directAgentGoalPlanForAssertion(goal, expectForegroundPackage, allowed)
	if graphEnabled {
		directPlan, hasTypedDirectRoute = internalflows.AgentPlan{}, false
	}
	minimalAgentState := !graphEnabled && (hasTypedDirectRoute || mode == AgentPlanningDirect && (exactSelection || directAgentSemanticLabelIntent(goal, allowed)))
	duration := maxAgentDuration
	if policy.MaxDurationMS > 0 && time.Duration(policy.MaxDurationMS)*time.Millisecond < duration {
		duration = time.Duration(policy.MaxDurationMS) * time.Millisecond
	}
	agentCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	s.mu.Lock()
	planner := s.agentPlanner
	semanticOptions := s.semanticOptions
	s.mu.Unlock()
	if mode == AgentPlanningDirect || mode == AgentPlanningBaseline {
		semanticOptions = nil
	}
	if mode == AgentPlanningDirect {
		planner = nil
	}
	// Exact typed routes do not need a semantic snapshot, planner, or decision
	// controller to choose an action. Keep their hot path deterministic even
	// when the caller selected the decision-controller mode; the terminal
	// assertion is still read back independently after the action.
	if hasTypedDirectRoute {
		planner = nil
		semanticOptions = nil
	}
	var graphPlanner *LiveGraphPlanner
	if runtimeOptions.GraphSpec != nil {
		if mode != AgentPlanningAutomatic {
			return AgentRun{}, fmt.Errorf("live graph runtime requires planning_mode automatic")
		}
		visualLocator := func(ctx context.Context, target string, frame internalflows.Frame) (internalflows.Result, error) {
			s.mu.Lock()
			runner := s.visualInferenceRunner
			s.mu.Unlock()
			return internalflows.NewResolver(runner).Resolve(ctx, internalflows.Request{Target: target, Frame: frame})
		}
		graphPlanner, err = NewLiveGraphPlanner(*runtimeOptions.GraphSpec, planner, WithLiveGraphVisualLocator(visualLocator))
		if err != nil {
			return AgentRun{}, fmt.Errorf("live graph runtime: %w", err)
		}
		planner = graphPlanner
		semanticOptions = nil
	}
	if mode == AgentPlanningDecision && semanticOptions == nil && !hasTypedDirectRoute && graphPlanner == nil {
		return AgentRun{}, fmt.Errorf("decide.accurate controller is unavailable")
	}
	if semanticOptions != nil {
		var releaseResidency func()
		agentCtx, releaseResidency = semanticOptions.BeginRun(agentCtx)
		defer releaseResidency()
	}

	r := agentExecution{
		agentTarget: target, service: s, policy: policy, confirmed: confirmed, exactSelection: exactSelection, minimalAgentState: minimalAgentState,
		observationPlan: observationPlan, planner: planner, graphPlanner: graphPlanner, semanticOptions: semanticOptions, directPlan: directPlan, hasTypedDirectRoute: hasTypedDirectRoute,
		hooks: hooks, dpadEnabled: isAgentTVTarget(target.record.Name, target.record.Model),
		memoryDisabled: runtimeOptions.NavigationMemory == internalflows.AgentNavigationMemoryDisabled,
		run: AgentRun{
			ID: uuid.NewString(), Goal: goal, DeviceID: deviceID, Actor: actor, Skill: "prompt-manager/device-control",
			CreatedAt: startedAt, InferenceSource: internalflows.InferenceSourceFromContext(ctx), DryRun: dryRun,
			Result:                  RunResult{RunID: uuid.NewString(), Disposition: "passed", Chapters: []Chapter{}},
			ExpectedSelectedControl: expectSelected, ExpectedForegroundPackage: expectForegroundPackage, ExpectedScreenState: expectScreenState, ExpectedVisibleText: expectVisibleText,
			PlanningRole: internalflows.AgentPlanRole, PlanningMode: mode, PlannedSteps: []Step{}, InferenceCalls: []internalflows.AgentInferenceEvidence{},
			StageMetrics: AgentStageMetrics{ObservationPreference: observationPreference, ObservationPolicy: observationPolicy.Mode, ObservationPolicyRevision: observationPolicy.Revision},
		},
	}
	r.run.PolicyHash, _ = internalflows.HashAgentPayload(policy)
	goalKeyParts := map[string]string{"goal": normalizeAgentMatchText(goal), "selected": expectSelected, "foreground_package": expectForegroundPackage, "screen_state": expectScreenState}
	if expectVisibleText != "" {
		goalKeyParts["visible_text"] = normalizeAgentMatchText(expectVisibleText)
	}
	r.goalKey, _ = internalflows.HashAgentPayload(goalKeyParts)
	r.execute(agentCtx)
	if r.graphPlanner != nil {
		summary := r.graphPlanner.GraphSummary()
		r.run.StageMetrics.Graph = &summary
		r.run.StageMetrics.GraphSpecHash = r.graphPlanner.GraphSpecHash()
		r.run.StageMetrics.GraphUsedGateway = r.graphPlanner.GraphUsesGateway()
		r.appendChapter("graph-runtime", "passed", fmt.Sprintf("live graph spec=%s ticks=%d nodes=%d gateway=%t", r.graphPlanner.GraphSpecHash(), summary.Ticks, len(summary.Nodes), r.graphPlanner.GraphUsesGateway()))
	}
	agent := r.run
	agent.CompletedAt = time.Now().UTC()
	agent.DurationMS = agent.CompletedAt.Sub(startedAt).Milliseconds()
	switch agent.Result.Disposition {
	case "passed":
		agent.State = "completed"
	case "planned", "unverified":
		agent.State = agent.Result.Disposition
	case "confirmation_required":
		agent.State = "awaiting_confirmation"
	default:
		agent.State = "failed"
	}
	terminalObserved := r.terminalObserved
	expectSelected = agent.ExpectedSelectedControl
	inferenceCalls := agent.InferenceCalls
	if calibrationRequested {
		written, captureErr := writeSemanticCalibrationCaptures(calibrationDirectory, calibrationMetadata, agent.ID, expectSelected, terminalObserved, inferenceCalls)
		agent.SemanticCalibrationRecordsWritten = written
		switch {
		case errors.Is(captureErr, errSemanticCalibrationMultipleDecisions):
			agent.SemanticCalibrationCaptureStatus = "multiple_provider_decisions"
		case captureErr != nil:
			agent.SemanticCalibrationCaptureStatus = "write_failed"
		case written == 0:
			agent.SemanticCalibrationCaptureStatus = "no_provider_call"
		default:
			agent.SemanticCalibrationCaptureStatus = "captured"
		}
	}
	s.mu.Lock()
	s.agents[agent.ID] = agent
	s.mu.Unlock()
	return agent, nil
}

// Mutable state is owned by one bounded run. Neither the planner nor a saved
// flow supplies its grant, lease, confirmation, or verified action count.
type agentExecution struct {
	agentTarget
	service                                      *Service
	run                                          AgentRun
	policy                                       internalflows.AgentPolicy
	confirmed, exactSelection, minimalAgentState bool
	observationPlan                              internalflows.AgentObservationPlan
	planner                                      internalflows.AgentPlanner
	graphPlanner                                 *LiveGraphPlanner
	semanticOptions                              *internalflows.SemanticOptionController
	directPlan                                   internalflows.AgentPlan
	hasTypedDirectRoute                          bool

	state            strategy.DeviceState
	history          []internalflows.AgentHistory
	observed         *strategy.SemanticSnapshot
	terminalObserved string
	completed        bool

	goalKey                                                           string
	memoryDisabled, knownGoalPlannerLoaded, knownGoalPlannerAvailable bool
	knownGoalPlanner                                                  navigationmemory.GoalPlanner
	dpadEnabled                                                       bool
	dpadExpectedFocus, dpadTarget                                     string
	hooks                                                             *agentRunHooks
	steering                                                          []string
}

type agentIteration struct {
	declaredPlan internalflows.AgentPlan
	*agentExecution
	iteration                                                        int
	worldModel                                                       internalflows.AgentWorld
	offered                                                          []string
	visualObservationAttempted, uncertain                            bool
	plan                                                             internalflows.AgentPlan
	replayedEdge                                                     *navigationmemory.Transition
	replayedPathLength                                               int
	usedDirectRoute, semanticOptionAttempted, semanticOptionBypassed bool
}

func (r *agentExecution) appendChapter(id, disposition, message string) {
	r.run.Result.Chapters = append(r.run.Result.Chapters, Chapter{ID: id, Title: "Agent " + id, Disposition: disposition, Message: message})
}

func (t *agentIteration) fail(stage string, err error) {
	t.run.Result.Disposition = "failed"
	t.appendChapter(fmt.Sprintf("%s-%d", stage, t.iteration), "failed", err.Error())
}

func (r *agentExecution) readState(ctx context.Context, foregroundPackage, screenState string) (strategy.DeviceState, error) {
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return strategy.DeviceState{}, err
	}
	fields := strategy.AllAgentStateFields()
	if r.minimalAgentState {
		fields = agentStateFieldsForAssertions(foregroundPackage, screenState)
	}
	if len(fields) == 0 {
		return strategy.DeviceState{}, nil
	}
	readStarted := time.Now()
	state, path, readErr := r.service.readAgentOutcomeStateFieldsWithPath(ctx, r.run.DeviceID, r.declaration.Transport, foregroundPackage, screenState, fields)
	recordAgentStateObservation(&r.run.StageMetrics, r.declaration.Transport, path, fields, state, time.Since(readStarted), readErr)
	return state, readErr
}

func (r *agentExecution) observeInitialState(ctx context.Context) {
	if r.minimalAgentState {
		r.run.StageMetrics.StateObservationStatus = "not_required"
	} else {
		start := time.Now()
		var err error
		r.state, err = r.readState(ctx, r.run.ExpectedForegroundPackage, r.run.ExpectedScreenState)
		r.run.StageMetrics.ObservationMS += time.Since(start).Milliseconds()
		if err != nil {
			r.appendChapter("world-model-state-1", "passed", "typed state unavailable on the selected transport; planner may continue without it: "+err.Error())
		}
	}
}

func (r *agentExecution) execute(ctx context.Context) {
	budget := maxAgentIterations
	if n := r.policy.MaxIterations; n > 0 && n < budget {
		budget = n
	}
	for i := 1; i <= budget && !r.completed && r.run.Result.Disposition == "passed"; i++ {
		t := agentIteration{agentExecution: r, iteration: i}
		if err := ctx.Err(); err != nil {
			t.fail("budget", err)
			r.run.Result.Disposition = agentDispositionForContext(err)
			break
		}
		if r.hooks != nil && r.hooks.BeforeIteration != nil {
			goal, steering, hookErr := r.hooks.BeforeIteration(ctx, i)
			if hookErr != nil {
				t.fail("session", hookErr)
				r.run.Result.Disposition = agentDispositionForContext(hookErr)
				break
			}
			if current := strings.TrimSpace(goal); current != "" {
				r.run.Goal = current
			}
			r.steering = append([]string(nil), steering...)
		}
		// Resolve the current goal after session steering. An unasserted
		// declared command ends after one dispatch, with no terminal proof
		// or navigation target for a screen observation to establish.
		if r.graphPlanner == nil && !r.hasTypedDirectRoute && (i == 1 || r.memoryDisabled) {
			t.declaredPlan, _ = declaredAgentStepPlan(r.run.Goal, r.allowed, r.declaration)
			if t.declaredPlan.StepKind != "" && !t.hasAssertion() && t.policy.ObservationPreference == internalflows.ObservationSemanticFirst {
				r.minimalAgentState = true
				r.planner, r.semanticOptions = nil, nil
			}
		}
		if i == 1 {
			r.observeInitialState(ctx)
		}
		if !t.observe(ctx) || !t.choose(ctx) || !t.review(ctx) {
			if r.hooks != nil && r.hooks.AfterIteration != nil {
				r.hooks.AfterIteration(ctx, i, r.completed, r.run.Result.Disposition)
			}
			continue
		}
		t.executeAction(ctx)
		if r.hooks != nil && r.hooks.AfterIteration != nil {
			r.hooks.AfterIteration(ctx, i, r.completed, r.run.Result.Disposition)
		}
	}
	if r.run.Result.Disposition == "passed" && !r.completed {
		r.appendChapter("budget", "failed", fmt.Sprintf("agent step budget exhausted after %d iterations", budget))
		r.run.Result.Disposition = "failed"
	}
	if len(r.run.Result.Chapters) == 0 && r.run.Result.Disposition == "passed" {
		r.run.Result.Disposition = "failed"
	}
}

type agentTarget struct {
	adapter     strategy.Strategy
	declaration strategy.Declaration
	record      devicedomain.Record
	stepKinds   []string
	allowed     map[string]bool
}

func (s *Service) agentTarget(ctx context.Context, deviceID string) (agentTarget, error) {
	session, err := s.agentExecutionSession(ctx, deviceID)
	if err != nil {
		return agentTarget{}, err
	}
	adapter, ok := s.strategyForFlow(deviceID, "")
	if !ok {
		return agentTarget{}, fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	selectedTransport := ""
	record, found := s.devices.Get(deviceID)
	if found {
		if binding := attachmentOf(record); binding.ID != "" {
			if session.ID != "" {
				if err := s.checkLeaseAttachment(ctx, session); err != nil {
					return agentTarget{}, err
				}
			} else if err := s.checkAttachment(ctx, deviceID, binding); err != nil {
				return agentTarget{}, err
			}
		}
		selectedTransport = record.Transport
		// Resolve the saved transport explicitly. strategyForFlow's empty-route
		// default may already have fallen back to USB when a persisted wireless
		// adapter is missing; do not overwrite that usable route with the stale
		// saved transport name.
		if preferred, preferredOK := s.strategyForFlow(deviceID, selectedTransport); preferredOK {
			adapter = preferred
		} else if usb, usbOK := s.knownSerialAndroidUSB(deviceID); usbOK {
			adapter, selectedTransport = usb, "usb"
		} else {
			selectedTransport = ""
		}
	}
	declaration, err := adapter.Describe(ctx)
	if err != nil || declaration.Status != strategy.StatusAvailable {
		if usb, ok := s.knownSerialAndroidUSB(deviceID); ok {
			if usbDeclaration, probeErr := usb.Describe(ctx); probeErr == nil && usbDeclaration.Status == strategy.StatusAvailable {
				adapter, declaration = usb, usbDeclaration
				selectedTransport = "usb"
				err = nil
			}
		}
	}
	if (err != nil || declaration.Status != strategy.StatusAvailable) && s.recoverWirelessBeforeUse(ctx, deviceID) {
		if wireless, ok := s.strategyForFlow(deviceID, "wireless"); ok {
			if recovered, probeErr := wireless.Describe(ctx); probeErr == nil && recovered.Status == strategy.StatusAvailable {
				adapter, declaration, selectedTransport, err = wireless, recovered, "wireless", nil
			}
		}
	}
	if err != nil {
		return agentTarget{}, err
	}
	if selectedTransport != "" {
		declaration.Transport = selectedTransport
	}

	kinds := slices.DeleteFunc(strategy.ExecutableStepKinds(adapter, declaration), func(kind string) bool {
		return strategy.Operation(kind).Agent == strategy.AgentNone
	})
	allowed := make(map[string]bool, len(kinds))
	for _, kind := range kinds {
		allowed[kind] = true
	}
	return agentTarget{adapter: adapter, declaration: declaration, record: record, stepKinds: kinds, allowed: allowed}, nil
}

const (
	maxAgentIterations = 8
	maxAgentDuration   = 2 * time.Minute
)

func agentDispositionForContext(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrAgentSessionState) {
		return "aborted"
	}
	return "failed"
}

// Keep a short local-only summary of the previous screen so the planner can
// distinguish an unproductive action from returning to an earlier surface.
func (s *Service) AbortAgent(id, reason string) (AgentRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[id]
	if !ok {
		return AgentRun{}, fmt.Errorf("agent run %q not found", id)
	}
	a.State = "aborted"
	a.Result.Disposition = "aborted"
	a.Result.Chapters = append(a.Result.Chapters, Chapter{ID: "abort", Title: "Agent abort", Disposition: "passed", Message: reason})
	s.agents[id] = a
	return a, nil
}

func (s *Service) ListAgents() []AgentRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AgentRun, 0, len(s.agents))
	for _, a := range s.agents {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}
