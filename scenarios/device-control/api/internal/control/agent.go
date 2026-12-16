package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	internalflows "device-control/internal/flows"
	"device-control/internal/navigationmemory"
	"device-control/strategy"

	"github.com/google/uuid"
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

// StartAgentWithPlanningMode adds an explicit, auditable mode for matched
// research cohorts while keeping existing callers on the production default.
func (s *Service) StartAgentWithPlanningMode(ctx context.Context, goal, deviceID, actor string, skillAvailable, dryRun bool, policy internalflows.AgentPolicy, confirmed bool, assertions AgentOutcomeAssertions, mode AgentPlanningMode) (AgentRun, error) {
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
	if len(expectSelected) > 256 {
		return AgentRun{}, fmt.Errorf("selected-control expectation exceeds 256 bytes")
	}
	if len(expectForegroundPackage) > 256 {
		return AgentRun{}, fmt.Errorf("foreground-package expectation exceeds 256 bytes")
	}
	if countNonEmpty(expectSelected, expectForegroundPackage, expectScreenState) > 1 {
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
	adapter, ok := s.strategyForFlow(deviceID, "")
	if !ok {
		return AgentRun{}, fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	selectedTransport := ""
	if record, found := s.devices.Get(deviceID); found {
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
				declaration = usbDeclaration
				selectedTransport = "usb"
				err = nil
			}
		}
	}
	if (err != nil || declaration.Status != strategy.StatusAvailable) && s.recoverWirelessBeforeUse(ctx, deviceID) {
		if wireless, ok := s.strategyForFlow(deviceID, "wireless"); ok {
			if recovered, probeErr := wireless.Describe(ctx); probeErr == nil && recovered.Status == strategy.StatusAvailable {
				declaration, selectedTransport, err = recovered, "wireless", nil
			}
		}
	}
	if err != nil {
		return AgentRun{}, err
	}
	if selectedTransport != "" {
		declaration.Transport = selectedTransport
	}
	allowed := map[string]bool{}
	stepKinds := strategy.ExecutableStepKinds(adapter, declaration)
	if declaration.Capabilities[strategy.CapScreenshot].Status == strategy.StatusAvailable && declaration.Capabilities[strategy.CapInput].Status == strategy.StatusAvailable {
		foundSemanticTarget := false
		for _, kind := range stepKinds {
			if kind == "semantic-target" {
				foundSemanticTarget = true
				break
			}
		}
		if !foundSemanticTarget {
			stepKinds = append(stepKinds, "semantic-target")
		}
	}
	for _, kind := range stepKinds {
		if agentPlannerCanExecute(kind) || kind == "settings-open" {
			allowed[kind] = true
		}
	}
	directPlan, hasTypedDirectRoute := directAgentGoalPlanForAssertion(goal, expectForegroundPackage, allowed)
	minimalAgentState := hasTypedDirectRoute || mode == AgentPlanningDirect && (exactSelection || directAgentSemanticLabelIntent(goal, allowed))
	result := RunResult{RunID: uuid.NewString(), Disposition: "passed", Chapters: []Chapter{}}
	appendChapter := func(id, disposition, message string) {
		result.Chapters = append(result.Chapters, Chapter{ID: id, Title: "Agent " + id, Disposition: disposition, Message: message})
	}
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
	if mode == AgentPlanningDecision && semanticOptions == nil && !hasTypedDirectRoute {
		return AgentRun{}, fmt.Errorf("decide.accurate controller is unavailable")
	}
	if semanticOptions != nil {
		var releaseResidency func()
		agentCtx, releaseResidency = semanticOptions.BeginRun(agentCtx)
		defer releaseResidency()
	}
	plannedSteps := []Step{}
	plannerCalls := 0
	inferenceCalls := []internalflows.AgentInferenceEvidence{}
	actionAttempts := 0
	actionCompletions := 0
	goalVerified := false
	terminalObserved := ""
	stageMetrics := AgentStageMetrics{
		ObservationPreference:     observationPreference,
		ObservationPolicy:         observationPolicy.Mode,
		ObservationPolicyRevision: observationPolicy.Revision,
	}
	if minimalAgentState {
		stageMetrics.StateObservationStatus = "not_required"
	}
	readAgentState := func(foregroundPackage, screenState string) (strategy.DeviceState, error) {
		if err := authorizeAgentRunOperation(agentCtx); err != nil {
			return strategy.DeviceState{}, err
		}
		fields := strategy.AllAgentStateFields()
		if minimalAgentState {
			fields = agentStateFieldsForAssertions(foregroundPackage, screenState)
		}
		if len(fields) == 0 {
			return strategy.DeviceState{}, nil
		}
		readStarted := time.Now()
		state, path, readErr := s.readAgentOutcomeStateFieldsWithPath(agentCtx, deviceID, declaration.Transport, foregroundPackage, screenState, fields)
		recordAgentStateObservation(&stageMetrics, declaration.Transport, path, fields, state, time.Since(readStarted), readErr)
		return state, readErr
	}
	var proposedStep *AgentProposedStep
	history := []internalflows.AgentHistory{}
	goalKey, _ := internalflows.HashAgentPayload(map[string]string{"goal": strings.ToLower(strings.Join(strings.Fields(goal), " ")), "selected": expectSelected, "foreground_package": expectForegroundPackage, "screen_state": expectScreenState})
	var reusedSemanticSnapshot *strategy.SemanticSnapshot
	dpadExpectedFocus, dpadTarget := "", ""
	dpadEnabled := false
	if record, found := s.devices.Get(deviceID); found {
		dpadEnabled = isAgentTVTarget(record.Name, record.Model)
	}
	planHashes := []string{}
	promptHash := ""
	policyHash, _ := internalflows.HashAgentPayload(policy)
	// A graph path is a proposal until each cached edge's destination is
	// freshly observed. If an edge cannot be verified, stop replaying cached
	// paths for this run and fall through to direct/controller planning.
	navigationMemoryDisabledForRun := false
	knownGoalPlannerLoaded := false
	knownGoalPlannerAvailable := false
	var knownGoalPlanner navigationmemory.GoalPlanner
	observeStarted := time.Now()
	var state strategy.DeviceState
	var stateErr error
	if !minimalAgentState {
		state, stateErr = readAgentState(expectForegroundPackage, expectScreenState)
	}
	stageMetrics.ObservationMS += time.Since(observeStarted).Milliseconds()
	if stateErr != nil {
		// Typed state is useful context, but its absence must not bypass planner
		// classification, policy checks, or a safe semantic observation. Keep
		// the failure explicit and let downstream steps fail closed if their
		// required field cannot be freshly read on the declared route.
		appendChapter("world-model-state-1", "passed", "typed state unavailable on the selected transport; planner may continue without it: "+stateErr.Error())
	}
	{
		completed := false
		iterationBudget := maxAgentIterations
		if policy.MaxIterations > 0 && policy.MaxIterations < iterationBudget {
			iterationBudget = policy.MaxIterations
		}
		for iteration := 1; iteration <= iterationBudget && result.Disposition == "passed"; iteration++ {
			if err := agentCtx.Err(); err != nil {
				result.Disposition = agentDispositionForContext(err)
				appendChapter(fmt.Sprintf("budget-%d", iteration), "failed", err.Error())
				break
			}
			worldModel := internalflows.AgentWorld{Goal: goal, Capabilities: declaration.Capabilities, StepKinds: stepKinds, State: state, FrameAvailable: false, App: internalflows.AgentAppContext{ApplicationID: declaration.DeviceID, Revision: declaration.StrategyID}, Policy: policy, DPadNavigation: dpadEnabled}
			needDirectSemanticLabels := mode == AgentPlanningDirect && (exactSelection || directAgentSemanticLabelIntent(goal, allowed))
			directRouteApplies := hasTypedDirectRoute && (iteration == 1 || navigationMemoryDisabledForRun)
			wantSemantic := observationPlan.ObserveAccessibility
			if !directRouteApplies && wantSemantic && (planner != nil || semanticOptions != nil || needDirectSemanticLabels) && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable {
				var snapshot strategy.SemanticSnapshot
				var observeErr error
				semanticSnapshotWasReused := reusedSemanticSnapshot != nil && freshSemanticSnapshot(*reusedSemanticSnapshot, time.Now())
				semanticObserveStarted := time.Now()
				if semanticSnapshotWasReused {
					snapshot = *reusedSemanticSnapshot
					reusedSemanticSnapshot = nil
					stageMetrics.SemanticSnapshotCacheReuses++
				} else {
					reusedSemanticSnapshot = nil
					leaseToken := ""
					if session, attached := agentExecutionSession(agentCtx); attached {
						leaseToken = session.LeaseToken
					}
					snapshot, observeErr = s.ObserveSemantics(agentCtx, deviceID, actor, leaseToken, declaration.Transport)
					observationDuration := time.Since(semanticObserveStarted)
					stageMetrics.ObservationMS += observationDuration.Milliseconds()
					if observeErr == nil {
						recordSemanticObservation(&stageMetrics, snapshot, observationDuration)
					}
				}
				if observeErr == nil {
					worldModel.Semantics = &snapshot
					if len(history) > 0 {
						last := &history[len(history)-1]
						last.AfterSnapshotHash, _ = internalflows.HashAgentPayload(snapshot.Elements)
						if last.BeforeSnapshotHash != "" && last.AfterSnapshotHash != "" {
							changed := last.BeforeSnapshotHash != last.AfterSnapshotHash
							last.SnapshotChanged = &changed
						}
					}
				} else {
					worldModel.SemanticUnavailable = "semantic observation unavailable"
				}
			}
			// Capture images only for planners that can consume them and when the
			// device is awake and unlocked. The preference selects whether image is
			// the primary modality or a bounded fallback; pixels stay out of JSON.
			semanticTargetsUnavailable := planner != nil && worldModel.Semantics != nil && !internalflows.HasAddressableSemanticControls(worldModel)
			imageFallback := observationPlan.ImageFallback && (worldModel.Semantics == nil || worldModel.Semantics.Truncated || semanticTargetsUnavailable)
			canObserveImage := planner != nil && declaration.Capabilities[strategy.CapScreenshot].Status == strategy.StatusAvailable && state.ScreenState == "on" && state.LockState == "unlocked"
			visualObservationAttempted := false
			capturePlannerFrame := func(fallback bool, fallbackReason string) {
				if !canObserveImage || visualObservationAttempted || worldModel.FrameAvailable {
					return
				}
				visualObservationAttempted = true
				stageMetrics.VisualObservationCalls++
				if observer, ok := adapter.(strategy.Observer); ok {
					frameStarted := time.Now()
					var frame strategy.Frame
					frameErr := authorizeAgentRunOperation(agentCtx)
					if frameErr == nil {
						frame, frameErr = observer.Observe(agentCtx)
					}
					frameDuration := time.Since(frameStarted)
					stageMetrics.ObservationMS += frameDuration.Milliseconds()
					stageMetrics.VisualObservationUS += frameDuration.Microseconds()
					if frameErr == nil && len(frame.Bytes) > 0 && len(frame.Bytes) <= 16*1024*1024 && frame.Width > 0 && frame.Height > 0 && strings.HasPrefix(strings.ToLower(frame.MediaType), "image/") {
						stageMetrics.VisualPreparationCalls++
						prepareStarted := time.Now()
						prepared, prepareErr := internalflows.PrepareFrame(frame.Bytes, frame.MediaType, 1024)
						if prepareErr == nil && prepared.OriginalWidth == frame.Width && prepared.OriginalHeight == frame.Height && len(prepared.Bytes) <= 4*1024*1024 {
							worldModel.FrameAvailable = true
							worldModel.FrameMediaType = prepared.MediaType
							worldModel.FrameWidth = prepared.Width
							worldModel.FrameHeight = prepared.Height
							worldModel.FrameBytes = prepared.Bytes
							frameDigest := sha256.Sum256(prepared.Bytes)
							worldModel.FrameDigest = hex.EncodeToString(frameDigest[:])
							stageMetrics.SelectedObservationModalities = appendUniqueObservation(stageMetrics.SelectedObservationModalities, "image")
							if fallback {
								stageMetrics.SelectedObservationModalities = appendUniqueObservation(stageMetrics.SelectedObservationModalities, "semantic+image")
								stageMetrics.ObservationFallbackReasons = appendUniqueObservation(stageMetrics.ObservationFallbackReasons, fallbackReason)
							}
						}
						preparationDuration := time.Since(prepareStarted)
						stageMetrics.VisualPreparationUS += preparationDuration.Microseconds()
						stageMetrics.ObservationMS += preparationDuration.Milliseconds()
					}
				} else {
					stageMetrics.VisualObservationTimingUnavailableCalls++
				}
				if !worldModel.FrameAvailable {
					appendChapter(fmt.Sprintf("world-model-frame-%d", iteration), "degraded", "visual observation unavailable or outside the bounded planner frame limits")
				}
			}
			if observationPlan.CaptureImage || imageFallback {
				reason := "semantic observation was unavailable or truncated"
				if semanticTargetsUnavailable {
					reason = "semantic snapshot has no uniquely addressable actionable control"
				}
				capturePlannerFrame(imageFallback, reason)
			}
			if observationPlan.AccessibilityFallback && !worldModel.FrameAvailable && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable && (planner != nil || semanticOptions != nil || needDirectSemanticLabels) {
				stageMetrics.ObservationFallbackReasons = appendUniqueObservation(stageMetrics.ObservationFallbackReasons, "preferred image observation was unavailable; using semantic observation")
				semanticStarted := time.Now()
				leaseToken := ""
				if session, attached := agentExecutionSession(agentCtx); attached {
					leaseToken = session.LeaseToken
				}
				snapshot, observeErr := s.ObserveSemantics(agentCtx, deviceID, actor, leaseToken, declaration.Transport)
				if observeErr == nil {
					worldModel.Semantics = &snapshot
					stageMetrics.SelectedObservationModalities = appendUniqueObservation(stageMetrics.SelectedObservationModalities, "semantic")
					observationDuration := time.Since(semanticStarted)
					stageMetrics.ObservationMS += observationDuration.Milliseconds()
					recordSemanticObservation(&stageMetrics, snapshot, observationDuration)
				} else {
					worldModel.SemanticUnavailable = "semantic fallback unavailable"
				}
			}
			if !directRouteApplies && observationPreference == internalflows.ObservationSemanticOnly && worldModel.Semantics == nil {
				result.Disposition = "failed"
				appendChapter(fmt.Sprintf("observation-%d", iteration), "failed", "semantic-only observation was requested but no semantic snapshot is available")
				break
			}
			if !directRouteApplies && observationPreference == internalflows.ObservationImageOnly && !worldModel.FrameAvailable {
				result.Disposition = "failed"
				appendChapter(fmt.Sprintf("observation-%d", iteration), "failed", "image-only observation was requested but no bounded frame is available")
				break
			}
			if worldModel.Semantics != nil && !worldModel.FrameAvailable {
				stageMetrics.SelectedObservationModalities = appendUniqueObservation(stageMetrics.SelectedObservationModalities, "semantic")
			}
			worldModel.History = append([]internalflows.AgentHistory(nil), history...)
			// The planner receives typed state, semantics, and at most one fresh
			// frame per bounded iteration. It cannot request unbounded screenshots.
			filtered := worldModel.StepKinds[:0]
			for _, kind := range worldModel.StepKinds {
				if !agentPlannerCanExecute(kind) || (planner != nil || semanticOptions != nil) && kind == "observe" {
					continue
				}
				filtered = append(filtered, kind)
			}
			worldModel.StepKinds = filtered
			if (worldModel.Semantics == nil || worldModel.Semantics.Truncated) && !worldModel.FrameAvailable {
				filtered := worldModel.StepKinds[:0]
				for _, kind := range worldModel.StepKinds {
					if kind != "semantic-target" {
						filtered = append(filtered, kind)
					}
				}
				worldModel.StepKinds = filtered
			}
			iterationPromptHash, _ := internalflows.HashAgentPayload(worldModel)
			if promptHash == "" {
				promptHash = iterationPromptHash
			}
			appendChapter(fmt.Sprintf("world-model-%d", iteration), "passed", fmt.Sprintf("bounded world model captured; prompt_hash=%s policy_hash=%s", iterationPromptHash, policyHash))

			var plan internalflows.AgentPlan
			var planningErr error
			decisionStarted := time.Now()
			semanticDecisionUsed := false
			semanticOptionAttempted := false
			semanticOptionBypassed := false
			var semanticOptionEvidence *internalflows.AgentInferenceEvidence
			forcedDPadPlan := false
			var replayedEdge *navigationmemory.Transition
			replayedPathLength := 0
			usedDirectRoute := false
			if exactSelection {
				// A missing or ambiguous label must never fall through to a guessed action.
				semanticDecisionUsed = true
				if iteration != 1 || worldModel.Semantics == nil || !allowed["semantic-target"] {
					planningErr = fmt.Errorf("visible selection requires semantic input")
				} else if label, ok := exactVisibleLabel(*worldModel.Semantics, expectSelected); ok {
					expectSelected = label
					if verifySelectedSemanticControl(worldModel.Semantics, label) == nil {
						plan = internalflows.AgentPlan{GoalMet: true}
					} else {
						plan = internalflows.AgentPlan{StepKind: "semantic-target", Action: label}
					}
					usedDirectRoute = true
					stageMetrics.DirectSemanticLabelMatches++
				} else {
					planningErr = fmt.Errorf("expected one visible actionable label")
				}
			}
			if dpadExpectedFocus != "" {
				if worldModel.Semantics != nil && focusedSemanticLabel(*worldModel.Semantics) == dpadExpectedFocus {
					// A D-pad route is only a prediction from the prior snapshot.
					// Rebuild it from this fresh focus/layout observation before each
					// key so TV reflow or a focus graph change cannot consume stale edges.
					path, pathErr := internalflows.PlanDPadPath(*worldModel.Semantics, dpadTarget)
					if pathErr != nil {
						appendChapter(fmt.Sprintf("dpad-plan-%d", iteration), "failed", "fresh semantics no longer support a verifiable D-pad path: "+pathErr.Error())
						result.Disposition = "failed"
						break
					}
					if len(path) > 0 {
						plan = internalflows.AgentPlan{StepKind: "key", Value: path[0].Key}
						dpadExpectedFocus = path[0].ExpectedControl
					} else {
						plan = internalflows.AgentPlan{StepKind: "semantic-target", Action: dpadTarget}
						dpadExpectedFocus = ""
						dpadTarget = ""
						usedDirectRoute = true
					}
					forcedDPadPlan, semanticDecisionUsed = true, true
				} else {
					dpadExpectedFocus = ""
					dpadTarget = ""
					appendChapter(fmt.Sprintf("dpad-focus-%d", iteration), "failed", "the expected focus was not freshly observed after the prior key; stopping the planned D-pad route")
					result.Disposition = "failed"
					break
				}
			}
			// Resolve supported typed routes before navigation memory or model
			// planning. This makes direct app/setting actions win consistently.
			if !semanticDecisionUsed && (iteration == 1 || navigationMemoryDisabledForRun) && hasTypedDirectRoute {
				if directPlan.StepKind == "launch" && expectForegroundPackage != "" && expectForegroundPackage != directPlan.Action {
					planningErr = fmt.Errorf("direct package route %q conflicts with required foreground package %q", directPlan.Action, expectForegroundPackage)
					semanticDecisionUsed = true // fail closed; don't let memory/model reinterpret a contradictory typed assertion
				} else {
					plan, semanticDecisionUsed = directPlan, true
					usedDirectRoute = true
					stageMetrics.DirectTypedRouteAttempts++
					appendChapter("direct-route-1", "passed", "resolved a supported direct goal to one typed action before model planning")
				}
			}
			// The direct benchmark mode always measures the deterministic route.
			// Paired model routes may use a confirmed graph path only if no direct
			// route applies.
			if !semanticDecisionUsed && !navigationMemoryDisabledForRun && mode != AgentPlanningDirect && worldModel.Semantics != nil && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable {
				navigationMemoryStarted := time.Now()
				if !knownGoalPlannerLoaded {
					knownGoalPlanner, knownGoalPlannerAvailable, _ = s.LoadKnownGoalPlanner(agentCtx, deviceID, goalKey)
					knownGoalPlannerLoaded = true
				}
				if knownGoalPlannerAvailable {
					path, found := knownGoalPlanner.Route(*worldModel.Semantics)
					if found {
						if len(path) == 0 && verifyAgentOutcomeAssertions(worldModel.Semantics, state, expectSelected, expectForegroundPackage, expectScreenState) == nil {
							plan, semanticDecisionUsed = internalflows.AgentPlan{GoalMet: true}, true
							stageMetrics.NavigationMemoryHit = true
							appendChapter(fmt.Sprintf("navigation-memory-%d", iteration), "passed", "cached terminal screen matched and its typed assertion was freshly verified without a model call")
						} else if len(path) > 0 {
							if replayPlan, ok := agentPlanForNavigationTransition(path[0]); ok {
								plan, semanticDecisionUsed = replayPlan, true
								stageMetrics.NavigationMemoryReplayAttempts++
								stageMetrics.NavigationMemoryHit = true
								if len(path) > stageMetrics.NavigationPathLength {
									stageMetrics.NavigationPathLength = len(path)
								}
								replayedEdge = &path[0]
								replayedPathLength = len(path)
								appendChapter(fmt.Sprintf("navigation-memory-%d", iteration), "passed", "replaying one confirmed reversible transition for this exact goal; fresh semantic verification is required after the action")
							}
						}
					}
				}
				stageMetrics.NavigationMemoryUS += time.Since(navigationMemoryStarted).Microseconds()
			}
			if !semanticDecisionUsed && (iteration == 1 || navigationMemoryDisabledForRun) {
				if homePlan, found := directAgentHomeBeforeSemanticTarget(worldModel, expectForegroundPackage, allowed); found {
					plan, semanticDecisionUsed, usedDirectRoute = homePlan, true, true
					stageMetrics.DirectHomeNavigationAttempts++
					appendChapter("direct-home-before-semantic-target", "passed", "goal explicitly requires returning to the home screen before choosing a visible target")
				}
			}
			if !semanticDecisionUsed && (iteration == 1 || navigationMemoryDisabledForRun || agentHasCompletedHome(history)) && worldModel.Semantics != nil {
				if semanticPlan, found := directAgentSemanticLabelPlan(goal, *worldModel.Semantics, allowed); found {
					plan, semanticDecisionUsed, usedDirectRoute = semanticPlan, true, true
					stageMetrics.DirectSemanticLabelMatches++
					appendChapter("direct-semantic-label-1", "passed", "matched one unique visible actionable label in the bounded goal text")
					if dpadEnabled {
						if path, pathErr := internalflows.PlanDPadPath(*worldModel.Semantics, plan.Action); pathErr == nil && len(path) > 0 {
							dpadExpectedFocus = path[0].ExpectedControl
							dpadTarget = plan.Action
							plan = internalflows.AgentPlan{StepKind: "key", Value: path[0].Key}
							forcedDPadPlan = true
							usedDirectRoute = false
						}
					}
				}
			}
			semanticOptionsAvailable := !semanticDecisionUsed && !forcedDPadPlan && semanticOptions != nil && worldModel.Semantics != nil && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable
			if semanticOptionsAvailable && internalflows.InferenceSourceFromContext(agentCtx) == internalflows.InferenceSourceVrooliCredit {
				// Gateway Decide refuses Vrooli-credit inference before provider
				// dispatch. Go directly to the bounded planner Run instead of paying
				// its network/deadline cost on every iteration.
				semanticOptionBypassed = true
				stageMetrics.SemanticDecisionBypassReason = "vrooli_credits_requires_bounded_run"
			}
			if semanticOptionsAvailable && !semanticOptionBypassed {
				semanticOptionAttempted = true
				stageMetrics.DecisionCalls++
				if planningErr = authorizeAgentRunOperation(agentCtx); planningErr == nil {
					plan, semanticOptionEvidence, semanticDecisionUsed, planningErr = semanticOptions.Choose(agentCtx, worldModel)
				}
				if semanticOptionEvidence != nil {
					inferenceCalls = append(inferenceCalls, *semanticOptionEvidence)
					if semanticOptionEvidence.Role == internalflows.SemanticOptionRole {
						stageMetrics.SemanticDecisionMS += semanticOptionEvidence.LatencyMS
					}
				}
				if semanticDecisionUsed && dpadEnabled && plan.StepKind == "semantic-target" {
					path, pathErr := internalflows.PlanDPadPath(*worldModel.Semantics, plan.Action)
					if pathErr == nil && len(path) > 0 {
						dpadExpectedFocus = path[0].ExpectedControl
						dpadTarget = plan.Action
						plan = internalflows.AgentPlan{StepKind: "key", Value: path[0].Key}
						usedDirectRoute = false
					}
				}
			}
			if !semanticDecisionUsed && planningErr == nil && planner != nil && semanticOptions != nil && semanticOptionEvidence != nil && observationPlan.ImageFallback && canObserveImage && !worldModel.FrameAvailable {
				reason := "semantic decision did not select an executable action"
				if semanticOptionEvidence.Outcome != "" {
					reason += ": " + semanticOptionEvidence.Outcome
				}
				capturePlannerFrame(true, reason)
			}
			if usedDirectRoute || forcedDPadPlan {
				stageMetrics.DirectRouteSteps++
			}
			if planningErr != nil {
				appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", planningErr.Error())
				result.Disposition = "failed"
				break
			}
			if !semanticDecisionUsed && planner != nil && planningErr == nil {
				plannerCalls++
				fallbackStarted := time.Now()
				fallbackCtx := agentCtx
				fallbackCancel := func() {}
				if semanticOptionEvidence != nil && semanticOptionEvidence.Outcome == "deadline_exceeded" {
					// A second local-only gateway request must not add the full
					// planner timeout after the semantic decision has already
					// exhausted its deadline. Keep one bounded recovery attempt.
					fallbackTimeout := semanticOptions.FallbackTimeout
					if fallbackTimeout <= 0 {
						fallbackTimeout = 2500 * time.Millisecond
					}
					fallbackCtx, fallbackCancel = context.WithTimeout(agentCtx, fallbackTimeout)
					stageMetrics.FallbackDeadlineMS = fallbackTimeout.Milliseconds()
				}
				fallbackOutcome := "completed"
				planningErr = authorizeAgentRunOperation(agentCtx)
				if planningErr != nil {
					fallbackOutcome = "refused"
				} else if measured, ok := planner.(internalflows.AgentPlannerWithEvidence); ok {
					var evidence *internalflows.AgentInferenceEvidence
					plan, evidence, planningErr = measured.PlanWithEvidence(fallbackCtx, worldModel)
					if evidence != nil {
						inferenceCalls = append(inferenceCalls, *evidence)
					}
				} else {
					plan, planningErr = planner.Plan(fallbackCtx, worldModel)
				}
				if errors.Is(fallbackCtx.Err(), context.DeadlineExceeded) && planningErr == nil {
					// Do not accept a candidate returned after its bounded fallback
					// context expired; elapsed time is part of the fallback contract.
					planningErr = context.DeadlineExceeded
				}
				if planningErr != nil {
					if errors.Is(planningErr, context.DeadlineExceeded) || errors.Is(fallbackCtx.Err(), context.DeadlineExceeded) {
						fallbackOutcome = "deadline_exceeded"
					} else if errors.Is(planningErr, context.Canceled) || errors.Is(fallbackCtx.Err(), context.Canceled) {
						fallbackOutcome = "canceled"
					} else {
						fallbackOutcome = "failed"
					}
				}
				fallbackCancel()
				if semanticOptionAttempted || semanticOptionBypassed {
					stageMetrics.FallbackPlannerMS += time.Since(fallbackStarted).Milliseconds()
					stageMetrics.FallbackOutcome = fallbackOutcome
				}
			} else if !semanticDecisionUsed {
				// Test and offline operation can use the deterministic capability
				// planner; production wires GatewayPlanner through ai-gateway.
				plan.StepKind, plan.Action, plan.Value = chooseAgentStep(goal, allowed)
			}
			stageMetrics.DecisionMS += time.Since(decisionStarted).Milliseconds()
			if planningErr != nil {
				appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", planningErr.Error())
				result.Disposition = "failed"
				break
			}
			// Validate plan shape against the device's declared step vocabulary
			// first. This keeps contradictory goal_met responses from being
			// misreported as confirmation requests.
			if validationErr := internalflows.ValidateAgentPlan(plan, stepKinds); validationErr != nil {
				appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", validationErr.Error()+"; no actuation executed")
				result.Disposition = "failed"
				break
			}
			// Classify the requested effect before checking device support so
			// risky unsupported choices still fail closed through the operator
			// confirmation path, without being advertised or actuated.
			if policyErr := internalflows.AgentPolicyViolation(policy, plan, confirmed); policyErr != nil {
				disposition := "failed"
				if strings.Contains(policyErr.Error(), "confirmation required") {
					disposition = "confirmation_required"
				}
				appendChapter(fmt.Sprintf("confirmation-%d", iteration), disposition, policyErr.Error()+"; no actuation executed")
				result.Disposition = disposition
				break
			}
			validatedKinds := worldModel.StepKinds
			if usedDirectRoute {
				validatedKinds = stepKinds
			}
			if validationErr := internalflows.ValidateAgentPlan(plan, validatedKinds); validationErr != nil {
				appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", validationErr.Error()+"; no actuation executed")
				result.Disposition = "failed"
				break
			}
			if planHash, hashErr := internalflows.HashAgentPayload(plan); hashErr == nil {
				planHashes = append(planHashes, planHash)
			}
			if plan.StepKind == "semantic-target" {
				if shouldBlockRepeatedSemanticAction(history, plan) {
					history[len(history)-1].RepeatBlocked = true
					appendChapter(fmt.Sprintf("planning-%d", iteration), "passed", "repeated semantic action skipped because the observed snapshot did not change")
					continue
				}
				var targetErr error
				if worldModel.Semantics != nil && !worldModel.Semantics.Truncated {
					targetErr = validateAgentSemanticTarget(worldModel.Semantics, plan.Action)
				} else if !worldModel.FrameAvailable || strings.TrimSpace(plan.Action) == "" {
					targetErr = fmt.Errorf("semantic target requires complete semantics or a fresh visual frame")
				}
				if targetErr != nil {
					appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", targetErr.Error()+"; no actuation executed")
					result.Disposition = "failed"
					break
				}
			}
			if plan.GoalMet {
				if expectSelected != "" {
					if err := verifySelectedSemanticControl(worldModel.Semantics, expectSelected); err != nil {
						appendChapter(fmt.Sprintf("goal-%d", iteration), "failed", err.Error())
						result.Disposition = "failed"
						break
					}
					terminalObserved = selectedSemanticControlLabel(worldModel.Semantics)
					goalVerified = true
					appendChapter(fmt.Sprintf("goal-%d", iteration), "passed", "operator-specified selected control independently observed")
				} else if expectForegroundPackage != "" {
					if err := verifyAgentForegroundPackage(state, expectForegroundPackage); err != nil {
						appendChapter(fmt.Sprintf("goal-%d", iteration), "failed", err.Error())
						result.Disposition = "failed"
						break
					}
					goalVerified = true
					appendChapter(fmt.Sprintf("goal-%d", iteration), "passed", fmt.Sprintf("operator-specified foreground package %q independently observed", expectForegroundPackage))
				} else if expectScreenState != "" {
					if state.ScreenState == "" || state.Unavailable["screen_state"] != "" || state.ScreenState != expectScreenState {
						appendChapter(fmt.Sprintf("goal-%d", iteration), "failed", fmt.Sprintf("observed screen state %q does not match required %q", state.ScreenState, expectScreenState))
						result.Disposition = "failed"
						break
					}
					goalVerified = true
					appendChapter(fmt.Sprintf("goal-%d", iteration), "passed", fmt.Sprintf("operator-specified screen state %q independently observed", expectScreenState))
				} else {
					appendChapter(fmt.Sprintf("goal-%d", iteration), "unverified", "planner reported the goal satisfied, but no independent terminal outcome assertion was supplied")
					result.Disposition = "unverified"
				}
				if goalVerified {
					if err := verifyAgentGoalOutcome(goal, worldModel.Semantics, state, expectSelected, expectForegroundPackage, expectScreenState); err != nil {
						appendChapter(fmt.Sprintf("goal-%d", iteration), "failed", err.Error())
						goalVerified = false
						result.Disposition = "failed"
						break
					}
				}
				if goalVerified && worldModel.Semantics != nil && !worldModel.Semantics.Truncated {
					if rememberErr := s.RememberVerifiedGoal(agentCtx, deviceID, goalKey, *worldModel.Semantics, result.RunID, time.Now().UTC()); rememberErr == nil {
						appendChapter(fmt.Sprintf("navigation-memory-goal-%d", iteration), "passed", "associated the independently verified terminal screen with this exact task key")
					}
				}
				completed = true
				break
			}
			if plan.StepKind == "semantic-target" {
				var policyErr error
				if worldModel.Semantics != nil && !worldModel.Semantics.Truncated {
					policyErr = semanticTargetPolicyViolation(policy, worldModel.Semantics, plan.Action, confirmed)
				} else if worldModel.FrameAvailable {
					policyErr = internalflows.AgentPolicyViolation(policy, plan, confirmed)
				} else {
					policyErr = fmt.Errorf("semantic or visual target evidence is unavailable")
				}
				if policyErr != nil {
					disposition := "failed"
					if strings.Contains(policyErr.Error(), "confirmation required") {
						disposition = "confirmation_required"
					}
					appendChapter(fmt.Sprintf("confirmation-%d", iteration), disposition, policyErr.Error()+"; no actuation executed")
					result.Disposition = disposition
					break
				}
			}
			if !allowed[plan.StepKind] {
				appendChapter(fmt.Sprintf("planning-%d", iteration), "failed", fmt.Sprintf("planner proposed undeclared step kind %q; no actuation executed", plan.StepKind))
				result.Disposition = "failed"
				break
			}
			plannedSteps = append(plannedSteps, agentFlowStep(iteration, plan))
			if dryRun {
				// No future state can be observed without performing this step.
				// Return the proposal instead of repeatedly planning against an
				// unchanged screen. Text and arbitrary values stay private.
				preview := AgentProposedStep{Kind: plan.StepKind}
				if plan.StepKind == "semantic-target" || plan.StepKind == "key" {
					preview.Target = plannedSteps[len(plannedSteps)-1].Target
				}
				proposedStep = &preview
				appendChapter(fmt.Sprintf("iteration-%d", iteration), "planned", fmt.Sprintf("proposed=%s; no actuation was sent", plan.StepKind))
				result.Disposition = "planned"
				break
			}
			entry := internalflows.AgentHistory{StepKind: plan.StepKind, Outcome: "completed"}
			if plan.StepKind == "semantic-target" || strings.HasPrefix(plan.StepKind, "property-") || strings.HasPrefix(plan.StepKind, "media-") {
				entry.Target = plan.Action
			}
			if plan.StepKind == "key" {
				entry.Target = fmt.Sprint(plan.Value)
			}
			if worldModel.Semantics != nil {
				entry.BeforeSnapshotHash, _ = internalflows.HashAgentPayload(worldModel.Semantics.Elements)
				entry.VisibleControls, entry.VisibleControlsTruncated = agentVisibleControls(worldModel.Semantics)
			}
			history = append(history, entry)
			if plan.StepKind == "observe" {
				observeFlow := Flow{ID: uuid.NewString(), Name: "agent-observe", Steps: []Step{{ID: "observe", Kind: "observe", TimeoutMS: 5000}}}
				var observeErr error
				if session, attached := agentExecutionSession(agentCtx); attached {
					_, observeErr = s.RunWithLease(agentCtx, observeFlow, deviceID, actor, session.LeaseToken)
				} else {
					_, observeErr = s.Run(agentCtx, observeFlow, deviceID, actor)
				}
				if observeErr != nil {
					appendChapter(fmt.Sprintf("iteration-%d", iteration), "failed", fmt.Sprintf("proposed=%s verdict=accepted observation=%v", plan.StepKind, observeErr))
					result.Disposition = "failed"
					break
				}
				appendChapter(fmt.Sprintf("iteration-%d", iteration), "passed", fmt.Sprintf("proposed=%s verdict=accepted actuation=observation completed", plan.StepKind))
				if planner == nil {
					completed = true
					break
				}
				continue
			}
			if plan.StepKind == "property-get" {
				propertyName := strings.TrimSpace(plan.Action)
				property, propertyOK := state.Properties[propertyName]
				if !propertyOK || property.Status != strategy.StatusAvailable {
					appendChapter(fmt.Sprintf("iteration-%d", iteration), "failed", fmt.Sprintf("proposed=%s verdict=accepted property=%q is unavailable", plan.StepKind, propertyName))
					result.Disposition = "failed"
					break
				}
				appendChapter(fmt.Sprintf("iteration-%d", iteration), "passed", fmt.Sprintf("proposed=%s verdict=accepted observed=%s", plan.StepKind, fmt.Sprint(property.Value)))
				if planner == nil {
					completed = true
					break
				}
				continue
			}
			lease, releaseLease, leaseErr := s.agentIterationLease(agentCtx, deviceID, actor)
			if leaseErr != nil {
				appendChapter(fmt.Sprintf("iteration-%d", iteration), "failed", fmt.Sprintf("proposed=%s verdict=accepted lease=%v", plan.StepKind, leaseErr))
				result.Disposition = "failed"
				break
			}
			var iterationErr error
			causation := ""
			actionStarted := time.Now()
			stateReadBackCompleted := false
			if plan.StepKind == "semantic-target" || plan.StepKind == "scroll-to" || isAgentAppLifecycleStep(plan.StepKind) {
				actionAttempts++
				flow := Flow{ID: uuid.NewString(), Transport: declaration.Transport, Steps: []Step{agentFlowStep(iteration, plan)}}
				flowCtx := agentCtx
				if plan.StepKind == "semantic-target" && worldModel.Semantics != nil {
					flowCtx = withAgentSemanticSnapshot(agentCtx, *worldModel.Semantics)
				}
				flowResult, flowErr := s.RunWithLease(flowCtx, flow, deviceID, actor, lease.LeaseToken)
				for _, resolution := range flowResult.Resolutions {
					switch resolution.Rung {
					case "semantic-snapshot-reuse":
						stageMetrics.SemanticSnapshotFlowReuses++
					case "semantic-snapshot-observation":
						recordSemanticObservation(&stageMetrics, strategy.SemanticSnapshot{Source: resolution.Source, FreshnessMS: resolution.FreshnessMS}, time.Duration(resolution.ObservationUS)*time.Microsecond)
						stageMetrics.ObservationMS += resolution.ObservationMS
					}
				}
				if flowErr != nil {
					iterationErr = flowErr
				} else if flowResult.Disposition != "passed" {
					detail := ""
					if len(flowResult.Chapters) > 0 {
						detail = flowResult.Chapters[len(flowResult.Chapters)-1].Message
					}
					iterationErr = fmt.Errorf("agent flow action did not pass: %s: %s", flowResult.Disposition, detail)
				} else {
					actionCompletions++
					if plan.StepKind == "launch" {
						launched, stateErr := readAgentState(plan.Action, "")
						if stateErr != nil {
							iterationErr = fmt.Errorf("read state after launch: %w", stateErr)
						} else if launched.ForegroundPackage != plan.Action || launched.Unavailable["foreground_package"] != "" {
							iterationErr = fmt.Errorf("launched package %q was not observed in the foreground", plan.Action)
						} else {
							state = launched
							stateReadBackCompleted = true
						}
					}
				}
			} else {
				actionAttempts++
				direct := directActuationForAgentPlan(plan, declaration.Transport)
				audit, actuationErr := s.ActuateDevice(agentCtx, deviceID, actor, lease.LeaseToken, direct)
				iterationErr = actuationErr
				causation = audit.CausationID
				if actuationErr == nil {
					actionCompletions++
				}
			}
			stageMetrics.ActionMS += time.Since(actionStarted).Milliseconds()
			verificationStarted := time.Now()
			hasTypedTerminalAssertion := expectSelected != "" || expectForegroundPackage != "" || expectScreenState != ""
			typedReadbackAfterActionError := false
			if iterationErr == nil && !typedReadbackAfterActionError && !stateReadBackCompleted {
				state, iterationErr = readAgentState(expectForegroundPackage, expectScreenState)
				if iterationErr == nil {
					afterHash, _ := internalflows.HashAgentPayload(state)
					appendChapter(fmt.Sprintf("iteration-%d", iteration), "passed", fmt.Sprintf("proposed=%s verdict=accepted actuation=completed causation_id=%s observed_state_hash=%s", plan.StepKind, causation, afterHash))
				}
			} else if iterationErr != nil && usedDirectRoute && hasTypedTerminalAssertion {
				// Native effects are one-shot. An adapter error can mean that the
				// acknowledgement was lost after the device changed, so verify the
				// typed outcome before deciding failure and never replay to probe it.
				actionErr := iterationErr
				readbackState, readErr := readAgentState(expectForegroundPackage, expectScreenState)
				if readErr == nil {
					var readbackSnapshot *strategy.SemanticSnapshot
					if expectSelected != "" {
						semanticObserveStarted := time.Now()
						snapshot, observeErr := s.ObserveSemanticsFresh(agentCtx, deviceID, actor, lease.LeaseToken, declaration.Transport)
						if observeErr == nil {
							recordSemanticObservation(&stageMetrics, snapshot, time.Since(semanticObserveStarted))
						}
						if observeErr == nil && len(snapshot.Elements) > 0 && !snapshot.Truncated {
							readbackSnapshot = &snapshot
							terminalObserved = selectedSemanticControlLabel(&snapshot)
						}
					}
					if verifyErr := verifyAgentGoalOutcome(goal, readbackSnapshot, readbackState, expectSelected, expectForegroundPackage, expectScreenState); verifyErr == nil {
						iterationErr = nil
						state = readbackState
						typedReadbackAfterActionError = true
						actionCompletions++
						appendChapter(fmt.Sprintf("iteration-%d-readback", iteration), "passed", "adapter returned an error; the typed terminal outcome was independently observed, so the one-shot action was not replayed")
					} else {
						iterationErr = fmt.Errorf("%w; typed readback did not verify outcome: %v", actionErr, verifyErr)
					}
				} else {
					iterationErr = fmt.Errorf("%w; typed readback failed: %v", actionErr, readErr)
				}
			}
			var observedAfter *strategy.SemanticSnapshot
			needsSemanticReadback := worldModel.Semantics != nil || expectSelected != "" || strings.EqualFold(strings.TrimSpace(goal), "open_wifi_settings")
			if iterationErr == nil && needsSemanticReadback && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable {
				semanticObserveStarted := time.Now()
				postSnapshot, observeErr := s.ObserveSemanticsFresh(agentCtx, deviceID, actor, lease.LeaseToken, declaration.Transport)
				if observeErr == nil {
					recordSemanticObservation(&stageMetrics, postSnapshot, time.Since(semanticObserveStarted))
				}
				if observeErr == nil && !postSnapshot.Truncated && len(postSnapshot.Elements) > 0 {
					observedAfter = &postSnapshot
					terminalObserved = selectedSemanticControlLabel(&postSnapshot)
					reusedSemanticSnapshot = &postSnapshot
					if len(history) > 0 {
						last := &history[len(history)-1]
						last.AfterSnapshotHash, _ = internalflows.HashAgentPayload(postSnapshot.Elements)
						if last.BeforeSnapshotHash != "" && last.AfterSnapshotHash != "" {
							changed := last.BeforeSnapshotHash != last.AfterSnapshotHash
							last.SnapshotChanged = &changed
						}
					}
					if replayedEdge != nil {
						fingerprintMatches := navigationmemory.Fingerprint(postSnapshot) == replayedEdge.To
						if fingerprintMatches {
							appendChapter(fmt.Sprintf("navigation-memory-verify-%d", iteration), "passed", "fresh semantics confirmed the replayed transition")
							if replayedPathLength == 1 {
								if verifyErr := verifyAgentGoalOutcome(goal, &postSnapshot, state, expectSelected, expectForegroundPackage, expectScreenState); verifyErr == nil {
									goalVerified, completed = true, true
									appendChapter(fmt.Sprintf("goal-%d", iteration), "passed", "final cached transition independently satisfied the typed terminal assertion")
								} else {
									iterationErr = fmt.Errorf("replayed terminal screen failed typed assertion: %w", verifyErr)
								}
							}
						} else {
							navigationMemoryDisabledForRun = true
							stageMetrics.NavigationMemoryHit = false
							appendChapter(fmt.Sprintf("navigation-memory-verify-%d", iteration), "failed", "fresh semantics did not match the cached transition; cached replay is disabled for this run and the next turn will replan directly")
						}
					}
					if from := navigationmemory.Fingerprint(*worldModel.Semantics); from != "" && replayedEdge == nil {
						if action, target, ok := navigationActionForPlan(plan); ok {
							to := navigationmemory.Fingerprint(postSnapshot)
							if to != "" && to != from {
								edge := navigationmemory.Transition{From: from, Action: action, Target: target, To: to, Evidence: result.RunID, Confirmed: true}
								if rememberErr := s.RememberNavigationTransition(agentCtx, deviceID, edge, time.Now().UTC()); rememberErr == nil {
									appendChapter(fmt.Sprintf("navigation-memory-record-%d", iteration), "passed", "recorded one reversible transition after fresh semantic change was observed")
								}
							}
						}
					}
				}
			}
			if replayedEdge != nil && observedAfter == nil {
				navigationMemoryDisabledForRun = true
				stageMetrics.NavigationMemoryHit = false
				appendChapter(fmt.Sprintf("navigation-memory-verify-%d", iteration), "failed", "fresh semantics were unavailable after a cached action; cached replay is disabled for this run and the next turn will replan directly")
			}
			stageMetrics.VerificationMS += time.Since(verificationStarted).Milliseconds()
			if iterationErr != nil {
				appendChapter(fmt.Sprintf("iteration-%d", iteration), "failed", fmt.Sprintf("proposed=%s verdict=accepted actuation=failed error=%v", plan.StepKind, iterationErr))
			}
			continueDirectSequence := false
			if iterationErr == nil && (usedDirectRoute || iteration == 1 && hasTypedTerminalAssertion || (semanticOptionAttempted || semanticOptionBypassed) && hasTypedTerminalAssertion) && !(replayedEdge != nil && replayedPathLength > 1) {
				verifyErr := verifyAgentGoalOutcome(goal, observedAfter, state, expectSelected, expectForegroundPackage, expectScreenState)
				if verifyErr != nil && usedDirectRoute && strings.EqualFold(strings.TrimSpace(goal), "open_wifi_settings") {
					wifiVerifyStarted := time.Now()
					for retry := 0; retry < 2 && verifyErr != nil; retry++ {
						timer := time.NewTimer(300 * time.Millisecond)
						select {
						case <-agentCtx.Done():
							timer.Stop()
							verifyErr = agentCtx.Err()
						case <-timer.C:
							state, iterationErr = readAgentState(expectForegroundPackage, expectScreenState)
							if iterationErr == nil {
								semanticObserveStarted := time.Now()
								snapshot, observeErr := s.ObserveSemanticsFresh(agentCtx, deviceID, actor, lease.LeaseToken, declaration.Transport)
								if observeErr == nil {
									recordSemanticObservation(&stageMetrics, snapshot, time.Since(semanticObserveStarted))
								}
								if observeErr == nil && len(snapshot.Elements) > 0 && !snapshot.Truncated {
									observedAfter = &snapshot
									reusedSemanticSnapshot = &snapshot
								}
							} else {
								verifyErr = iterationErr
							}
							if iterationErr == nil {
								verifyErr = verifyAgentGoalOutcome(goal, observedAfter, state, expectSelected, expectForegroundPackage, expectScreenState)
							}
						}
					}
					stageMetrics.VerificationMS += time.Since(wifiVerifyStarted).Milliseconds()
				}
				if verifyErr == nil && hasTypedTerminalAssertion {
					goalVerified, completed = true, true
					if expectSelected != "" {
						terminalObserved = selectedSemanticControlLabel(observedAfter)
					}
					message := "action independently satisfied the operator-specified terminal assertion"
					switch {
					case expectSelected != "":
						message = fmt.Sprintf("operator-specified selected control %q independently observed", expectSelected)
					case expectForegroundPackage != "":
						message = fmt.Sprintf("operator-specified foreground package %q independently observed", expectForegroundPackage)
					case expectScreenState != "":
						message = fmt.Sprintf("operator-specified screen state %q independently observed", expectScreenState)
					}
					appendChapter(fmt.Sprintf("goal-%d", iteration), "passed", message)
				} else if isDirectHomeIntermediateStep(plan, goal, expectForegroundPackage, hasTypedTerminalAssertion) {
					appendChapter(fmt.Sprintf("goal-check-%d", iteration), "passed", "explicit Home navigation completed; the requested semantic target still needs selection and terminal verification")
					continueDirectSequence = true
				} else if usedDirectRoute && hasTypedTerminalAssertion {
					if verifyErr == nil {
						verifyErr = fmt.Errorf("no typed terminal assertion was supplied")
					}
					appendChapter(fmt.Sprintf("goal-%d", iteration), "failed", "direct action did not satisfy the operator-specified terminal assertion: "+verifyErr.Error())
					iterationErr = verifyErr
				} else if usedDirectRoute {
					appendChapter(fmt.Sprintf("goal-check-%d", iteration), "unverified", "direct action completed, but no independent terminal outcome assertion was supplied")
					result.Disposition = "unverified"
				} else {
					appendChapter(fmt.Sprintf("goal-check-%d", iteration), "passed", "typed terminal assertion is not yet satisfied; continuing to the next verified step")
				}
				if observedAfter != nil {
					if goalVerified {
						_ = s.RememberVerifiedGoal(agentCtx, deviceID, goalKey, *observedAfter, result.RunID, time.Now().UTC())
					}
				}
			}
			if releaseLease {
				_, _ = s.ReleaseContext(agentCtx, lease.ID)
			}
			if iterationErr != nil {
				result.Disposition = "failed"
				break
			}
			if continueDirectSequence {
				// Home may settle asynchronously; take a new semantic observation
				// on the next turn before resolving the requested visible target.
				reusedSemanticSnapshot = nil
				continue
			}
			if completed {
				break
			}
			// The deterministic fallback is intentionally one-step. A real
			// planner must explicitly return goal_met or continue planning.
			if planner == nil {
				if dpadExpectedFocus != "" || replayedEdge != nil && replayedPathLength > 1 {
					continue
				}
				completed = true
				break
			}
		}
		if result.Disposition == "passed" && !completed {
			appendChapter("budget", "failed", fmt.Sprintf("agent step budget exhausted after %d iterations", iterationBudget))
			result.Disposition = "failed"
		}
	}
	if result.Disposition == "passed" && len(result.Chapters) == 0 {
		result.Disposition = "failed"
	}
	agentState := "completed"
	if result.Disposition == "unverified" {
		agentState = "unverified"
	} else if result.Disposition != "passed" {
		agentState = "failed"
	}
	if result.Disposition == "confirmation_required" {
		agentState = "awaiting_confirmation"
	}
	if result.Disposition == "planned" {
		agentState = "planned"
	}
	completedAt := time.Now().UTC()
	agent := AgentRun{ID: uuid.NewString(), Goal: goal, DeviceID: deviceID, Actor: actor, State: agentState, Skill: "prompt-manager/device-control", Result: result, CreatedAt: startedAt, CompletedAt: completedAt, DurationMS: completedAt.Sub(startedAt).Milliseconds(), PlannerCalls: plannerCalls, ActionAttempts: actionAttempts, ActionCompletions: actionCompletions, InferenceCalls: append([]internalflows.AgentInferenceEvidence{}, inferenceCalls...), InferenceSource: internalflows.InferenceSourceFromContext(ctx), DryRun: dryRun, GoalVerified: goalVerified, ExpectedSelectedControl: expectSelected, ExpectedForegroundPackage: expectForegroundPackage, ExpectedScreenState: expectScreenState, PlanningRole: internalflows.AgentPlanRole, PlanningMode: mode, StageMetrics: stageMetrics, PromptHash: promptHash, PolicyHash: policyHash, PlanHashes: append([]string(nil), planHashes...), PlannedSteps: plannedSteps, ProposedStep: proposedStep}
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

func verifyAgentForegroundPackage(state strategy.DeviceState, expected string) error {
	if unavailable := strings.TrimSpace(state.Unavailable["foreground_package"]); unavailable != "" {
		return fmt.Errorf("foreground package could not be independently observed: %s", unavailable)
	}
	observed := strings.TrimSpace(state.ForegroundPackage)
	if observed == "" {
		return fmt.Errorf("foreground package could not be independently observed")
	}
	if observed != expected {
		return fmt.Errorf("foreground package %q does not match expected package %q", observed, expected)
	}
	return nil
}

const (
	maxAgentIterations = 8
	maxAgentDuration   = 2 * time.Minute
)

func agentDispositionForContext(err error) string {
	if errors.Is(err, context.Canceled) {
		return "aborted"
	}
	return "failed"
}

// Keep a short local-only summary of the previous screen so the planner can
// distinguish an unproductive action from returning to an earlier surface.
func agentVisibleControls(snapshot *strategy.SemanticSnapshot) ([]string, bool) {
	if snapshot == nil {
		return nil, false
	}
	seen := map[string]bool{}
	var controls []string
	for _, element := range snapshot.Elements {
		if !element.Enabled || element.Editable || (!element.Clickable && !element.Focusable) {
			continue
		}
		label := element.Text
		if label == "" {
			label = element.Description
		}
		if label == "" {
			label = element.ResourceID
		}
		label = strings.TrimSpace(label)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		if len(controls) == 12 {
			return controls, true
		}
		controls = append(controls, label)
	}
	return controls, snapshot.Truncated
}

func shouldBlockRepeatedSemanticAction(history []internalflows.AgentHistory, plan internalflows.AgentPlan) bool {
	if len(history) == 0 || plan.StepKind != "semantic-target" {
		return false
	}
	last := history[len(history)-1]
	return last.StepKind == plan.StepKind && last.Target == plan.Action && last.SnapshotChanged != nil && !*last.SnapshotChanged
}

func validateAgentSemanticTarget(snapshot *strategy.SemanticSnapshot, target string) error {
	if snapshot == nil || snapshot.Truncated {
		return fmt.Errorf("complete semantic observation is unavailable")
	}
	matches := 0
	for _, item := range snapshot.Elements {
		if (item.Text == target || item.Description == target || item.ResourceID == target) && item.Enabled && !item.Editable && (item.Clickable || item.Focusable) {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("semantic target must match exactly one enabled actionable non-editable control")
	}
	return nil
}

func verifySelectedSemanticControl(snapshot *strategy.SemanticSnapshot, target string) error {
	if snapshot == nil || snapshot.Truncated {
		return fmt.Errorf("selected-control outcome cannot be verified without a complete semantic observation")
	}
	var matched *strategy.SemanticElement
	for i := range snapshot.Elements {
		item := &snapshot.Elements[i]
		if item.Text == target || item.Description == target || item.ResourceID == target {
			if matched != nil {
				return fmt.Errorf("selected-control outcome is ambiguous")
			}
			matched = item
		}
	}
	if matched == nil || matched.Selected == nil || !*matched.Selected {
		return fmt.Errorf("selected-control outcome was not observed")
	}
	return nil
}

func selectedSemanticControlLabel(snapshot *strategy.SemanticSnapshot) string {
	if snapshot == nil || snapshot.Truncated {
		return ""
	}
	labels := map[string]struct{}{}
	for _, item := range snapshot.Elements {
		if item.Selected == nil || !*item.Selected || !item.Enabled || item.Editable || (!item.Clickable && !item.Focusable) || item.TextRedacted {
			continue
		}
		label := strings.TrimSpace(item.Text)
		if label == "" {
			label = strings.TrimSpace(item.Description)
		}
		if label == "" {
			label = strings.TrimSpace(item.ResourceID)
		}
		if label != "" {
			labels[label] = struct{}{}
		}
	}
	if len(labels) != 1 {
		return ""
	}
	for label := range labels {
		return label
	}
	return ""
}

// Check every visible identifier on the selected control: a harmless resource
// ID must not hide an explicitly destructive or sensitive label.
func semanticTargetPolicyViolation(policy internalflows.AgentPolicy, snapshot *strategy.SemanticSnapshot, target string, confirmed bool) error {
	if err := validateAgentSemanticTarget(snapshot, target); err != nil {
		return err
	}
	for _, item := range snapshot.Elements {
		if (item.Text == target || item.Description == target || item.ResourceID == target) && item.Enabled && !item.Editable && (item.Clickable || item.Focusable) {
			for _, label := range []string{item.Text, item.Description, item.ResourceID} {
				if err := internalflows.AgentPolicyViolation(policy, internalflows.AgentPlan{StepKind: "semantic-target", Action: label}, confirmed); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func directActuationForAgentPlan(plan internalflows.AgentPlan, transport string) DirectActuation {
	direct := DirectActuation{Action: plan.Action, Value: plan.Value, Transport: transport}
	switch {
	case plan.StepKind == "key":
		direct.Key, direct.Action, direct.Value = fmt.Sprint(plan.Value), "", nil
	case strings.HasPrefix(plan.StepKind, "media-"):
		direct.Media = strings.TrimPrefix(plan.StepKind, "media-")
		direct.Action = ""
	case plan.StepKind == "property-set":
		direct.Property = plan.Action
		direct.Action = ""
	case plan.StepKind == "property-get":
		direct.Property = plan.Action
		direct.Action = ""
	case plan.StepKind == "settings-open":
		direct.Action, direct.Value = "settings-open", plan.Action
	}
	return direct
}

func isAgentAppLifecycleStep(stepKind string) bool {
	switch stepKind {
	case "install", "launch", "focus", "close", "minimize", "restore", "stop", "uninstall", "clear-data", "home-set", "package-state", "settings-open":
		return true
	default:
		return false
	}
}

func isAgentTVTarget(name, model string) bool {
	value := strings.ToLower(name + " " + model)
	tokens := strings.FieldsFunc(value, func(r rune) bool { return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) })
	for i, token := range tokens {
		if token == "tv" || token == "television" {
			return true
		}
		if token == "google" && i+1 < len(tokens) && tokens[i+1] == "tv" {
			return true
		}
		if token == "android" && i+1 < len(tokens) && tokens[i+1] == "tv" {
			return true
		}
	}
	return false
}

func agentSemanticLabel(element strategy.SemanticElement) string {
	if label := strings.TrimSpace(element.Text); label != "" && !element.TextRedacted {
		return label
	}
	if label := strings.TrimSpace(element.Description); label != "" {
		return label
	}
	return strings.TrimSpace(element.ResourceID)
}

func focusedSemanticLabel(snapshot strategy.SemanticSnapshot) string {
	focused := ""
	count := 0
	for _, element := range snapshot.Elements {
		if !element.Enabled || !element.Focusable {
			continue
		}
		label := agentSemanticLabel(element)
		if label == "" {
			continue
		}
		matches := 0
		for _, candidate := range snapshot.Elements {
			if candidate.Enabled && candidate.Focusable && agentSemanticLabel(candidate) == label {
				matches++
			}
		}
		if element.Focused {
			focused = label
			count++
		}
		if element.Focused && matches != 1 {
			return ""
		}
	}
	if count != 1 {
		return ""
	}
	return focused
}

func agentPlanForNavigationTransition(edge navigationmemory.Transition) (internalflows.AgentPlan, bool) {
	switch strings.ToLower(edge.Action) {
	case "click", "tap":
		if strings.TrimSpace(edge.Target) == "" {
			return internalflows.AgentPlan{}, false
		}
		return internalflows.AgentPlan{StepKind: "semantic-target", Action: edge.Target}, true
	case "back":
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_BACK"}, true
	case "home":
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, true
	default:
		return internalflows.AgentPlan{}, false
	}
}

func verifyAgentOutcomeAssertions(snapshot *strategy.SemanticSnapshot, state strategy.DeviceState, selected, foreground, screen string) error {
	switch {
	case selected != "":
		return verifySelectedSemanticControl(snapshot, selected)
	case foreground != "":
		return verifyAgentForegroundPackage(state, foreground)
	case screen != "":
		if state.ScreenState == "" || state.Unavailable["screen_state"] != "" || state.ScreenState != screen {
			return fmt.Errorf("observed screen state %q does not match required %q", state.ScreenState, screen)
		}
		return nil
	default:
		return fmt.Errorf("no independent terminal assertion is available")
	}
}

func verifyAgentGoalOutcome(goal string, snapshot *strategy.SemanticSnapshot, state strategy.DeviceState, selected, foreground, screen string) error {
	if err := verifyAgentOutcomeAssertions(snapshot, state, selected, foreground, screen); err != nil {
		return err
	}
	if strings.ToLower(strings.TrimSpace(goal)) == "open_wifi_settings" {
		return verifyAgentWiFiSettingsSurface(snapshot, state)
	}
	return nil
}

func verifyAgentWiFiSettingsSurface(snapshot *strategy.SemanticSnapshot, state strategy.DeviceState) error {
	if err := verifyAgentForegroundPackage(state, "com.android.settings"); err != nil {
		return err
	}
	if snapshot == nil || snapshot.Truncated || len(snapshot.Elements) == 0 {
		return fmt.Errorf("Wi-Fi settings semantics were not independently observed")
	}
	for _, element := range snapshot.Elements {
		if element.TextRedacted {
			continue
		}
		label := strings.ToLower(strings.TrimSpace(element.Text))
		if label == "wi-fi" || label == "wifi" || label == "wi-fi settings" || label == "wifi settings" {
			return nil
		}
	}
	return fmt.Errorf("the foreground app is Settings, but its Wi-Fi settings page was not independently identified")
}

func navigationActionForPlan(plan internalflows.AgentPlan) (action, target string, ok bool) {
	if plan.StepKind == "semantic-target" {
		return "click", strings.TrimSpace(plan.Action), strings.TrimSpace(plan.Action) != ""
	}
	if plan.StepKind != "key" {
		return "", "", false
	}
	key := strings.ToUpper(strings.TrimSpace(fmt.Sprint(plan.Value)))
	switch key {
	case "KEYCODE_BACK", "BACK":
		return "back", key, true
	case "KEYCODE_HOME", "HOME":
		return "home", key, true
	default:
		return "", "", false
	}
}

// agentPlannerCanExecute keeps the advertised action contract aligned with
// the owner paths that StartAgent can actually execute. Models never provide
// raw pointer coordinates; visible targets go through the semantic/vision
// resolver owned by the flow executor.
func agentPlannerCanExecute(stepKind string) bool {
	if isAgentAppLifecycleStep(stepKind) || stepKind == "semantic-target" || stepKind == "key" || stepKind == "observe" {
		return true
	}
	if strings.HasPrefix(stepKind, "media-") {
		return true
	}
	return stepKind == "property-get" || stepKind == "property-set" || stepKind == "scroll-to"
}

// directAgentGoalPlan handles an explicitly named, exact package launch with
// no inference. Other natural-language goals remain on the decision path.
func directAgentGoalPlan(goal string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	return directAgentGoalPlanForAssertion(goal, "", allowed)
}

func directAgentGoalPlanForAssertion(goal, expectedForeground string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	lowerGoal := strings.ToLower(strings.TrimSpace(goal))
	if lowerGoal == "return_home" && allowed["key"] {
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, true
	}
	if lowerGoal == "open_camera" && allowed["launch"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "launch", Action: strings.TrimSpace(expectedForeground)}, true
	}
	if lowerGoal == "open_wifi_settings" && allowed["settings-open"] && strings.TrimSpace(expectedForeground) == "com.android.settings" {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "wifi"}, true
	}
	if lowerGoal == "open_network_settings" && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "network"}, true
	}
	if lowerGoal == "open_display_settings" && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "display"}, true
	}
	if (lowerGoal == "open_accessibility" || lowerGoal == "open_accessibility_settings") && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "accessibility"}, true
	}
	if !allowed["launch"] {
		return internalflows.AgentPlan{}, false
	}
	value := strings.TrimSpace(goal)
	lower := strings.ToLower(value)
	var packageName string
	matched := false
	for _, prefix := range []string{"open package:", "launch package:", "start package:"} {
		if strings.HasPrefix(lower, prefix) {
			matched = true
			packageName = strings.TrimSpace(value[len(prefix):])
			break
		}
	}
	if !matched {
		return internalflows.AgentPlan{}, false
	}
	// Keep malformed explicit routes on the typed route so validation fails
	// closed instead of asking a model to reinterpret them.
	return internalflows.AgentPlan{StepKind: "launch", Action: packageName}, true
}

func directAgentHomeBeforeSemanticTarget(world internalflows.AgentWorld, expectedForeground string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	if !allowed["key"] || strings.TrimSpace(expectedForeground) == "" {
		return internalflows.AgentPlan{}, false
	}
	goal := normalizeAgentMatchText(world.Goal)
	if !strings.Contains(goal, "home screen") {
		return internalflows.AgentPlan{}, false
	}
	if agentHasCompletedHome(world.History) {
		return internalflows.AgentPlan{}, false
	}
	return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, true
}

func agentHasCompletedHome(history []internalflows.AgentHistory) bool {
	for _, entry := range history {
		if entry.StepKind == "key" && entry.Target == "KEYCODE_HOME" && entry.Outcome == "completed" {
			return true
		}
	}
	return false
}

func isDirectHomeIntermediateStep(plan internalflows.AgentPlan, goal, expectedForeground string, hasTypedAssertion bool) bool {
	return hasTypedAssertion && strings.TrimSpace(expectedForeground) != "" && plan.StepKind == "key" && fmt.Sprint(plan.Value) == "KEYCODE_HOME" && strings.Contains(normalizeAgentMatchText(goal), "home screen")
}

func exactVisibleLabel(snapshot strategy.SemanticSnapshot, target string) (string, bool) {
	if snapshot.Truncated || strings.TrimSpace(target) == "" {
		return "", false
	}
	match := ""
	for _, e := range snapshot.Elements {
		if !strings.EqualFold(strings.TrimSpace(e.Text), target) && !strings.EqualFold(strings.TrimSpace(e.Description), target) {
			continue
		}
		if match != "" || !e.Enabled || (!e.Clickable && !e.Focusable) || e.Editable || e.Checked != nil || e.TextRedacted {
			return "", false
		}
		match = strings.TrimSpace(e.Text)
		if !strings.EqualFold(match, target) {
			match = strings.TrimSpace(e.Description)
		}
	}
	return match, match != ""
}

func directAgentSemanticLabelPlan(goal string, snapshot strategy.SemanticSnapshot, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	if !allowed["semantic-target"] || snapshot.Truncated {
		return internalflows.AgentPlan{}, false
	}
	goalText := normalizeAgentMatchText(goal)
	if !directAgentSemanticGoalSafe(goalText) {
		return internalflows.AgentPlan{}, false
	}
	words := strings.Fields(goalText)
	if len(words) < 2 {
		return internalflows.AgentPlan{}, false
	}
	navigationIntent := false
	for _, verb := range []string{"open", "launch", "choose", "select", "tap", "click", "navigate"} {
		if containsAgentMatchPhrase(goalText, verb) {
			navigationIntent = true
			break
		}
	}
	if !navigationIntent {
		return internalflows.AgentPlan{}, false
	}
	matchText := normalizeAgentMatchText(directAgentSemanticTargetClause(goal))
	matches := map[string]int{}
	for _, element := range snapshot.Elements {
		if !element.Enabled || (!element.Clickable && !element.Focusable) || element.Editable || element.Checked != nil || element.TextRedacted {
			continue
		}
		label := strings.TrimSpace(element.Text)
		if label == "" {
			label = strings.TrimSpace(element.Description)
		}
		if label == "" {
			label = strings.TrimSpace(element.ResourceID)
		}
		labelText := normalizeAgentMatchText(label)
		if labelText == "" || len(strings.Fields(labelText)) > 5 {
			continue
		}
		if containsAgentMatchPhrase(matchText, labelText) {
			matches[label]++
		}
	}
	if len(matches) != 1 {
		return internalflows.AgentPlan{}, false
	}
	for label, occurrences := range matches {
		if occurrences == 1 {
			return internalflows.AgentPlan{StepKind: "semantic-target", Action: label}, true
		}
	}
	return internalflows.AgentPlan{}, false
}

// directAgentSemanticTargetClause excludes a named source app from a
// navigation request. Source and target controls can both be visible on a
// launcher; use the explicit target clause for either ordering.
func directAgentSemanticTargetClause(goal string) string {
	text := normalizeAgentMatchText(goal)
	from := strings.LastIndex(text, " from ")
	if from < 0 {
		return text
	}
	prefix := strings.TrimSpace(text[:from])
	remainder := text[from+len(" from "):]
	to := strings.Index(remainder, " to ")
	if to >= 0 {
		if prefix != "navigate" {
			// Two possible destinations are present in this compound wording.
			// Preserve the whole goal so the unique-label matcher fails closed.
			return text
		}
		target := remainder[to+len(" to "):]
		for _, boundary := range []string{" with ", " using ", " via ", " through ", " then "} {
			if end := strings.Index(target, boundary); end >= 0 {
				target = target[:end]
			}
		}
		return strings.TrimSpace(target)
	}
	// Also accept target-first requests such as "Open Gmail from Camera".
	// Keep this grammar deliberately narrow: a recognized safe navigation verb
	// must introduce the target clause before the source marker.
	for _, verb := range []string{"open", "launch", "choose", "select", "tap", "click", "navigate"} {
		if strings.HasPrefix(prefix, verb+" ") {
			candidate := strings.TrimSpace(strings.TrimPrefix(prefix, verb+" "))
			candidate = strings.TrimPrefix(candidate, "the ")
			if candidate != "" {
				return candidate
			}
		}
	}
	return text
}

func directAgentSemanticLabelIntent(goal string, allowed map[string]bool) bool {
	if !allowed["semantic-target"] {
		return false
	}
	text := normalizeAgentMatchText(goal)
	if strings.Contains(text, "package:") || text == "open wifi settings" || text == "open wi-fi settings" || !directAgentSemanticGoalSafe(text) {
		return false
	}
	for _, prefix := range []string{"open ", "launch ", "choose ", "select ", "tap ", "click ", "navigate "} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return strings.Contains(text, " choose ") || strings.Contains(text, " select ") || strings.Contains(text, " navigate ")
}

func directAgentSemanticGoalSafe(goal string) bool {
	for _, restricted := range []string{"accessibility", "accept", "allow", "agree", "consent", "permission", "pair", "install", "uninstall", "grant", "enable", "disable", "turn off", "turn on", "revoke", "delete", "remove", "purchase", "buy", "send", "share", "factory reset"} {
		if containsAgentMatchPhrase(goal, restricted) {
			return false
		}
	}
	return true
}

func normalizeAgentMatchText(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}

func containsAgentMatchPhrase(text, phrase string) bool {
	return strings.Contains(" "+text+" ", " "+phrase+" ")
}

func agentFlowStep(iteration int, plan internalflows.AgentPlan) Step {
	step := Step{ID: fmt.Sprintf("iteration-%d", iteration), Kind: plan.StepKind, RequiredCapabilities: []string{capabilityForAgentStep(plan.StepKind)}, Arguments: map[string]any{}}
	if plan.StepKind == "launch" {
		// AgentRun performs its own bounded foreground readback immediately
		// after this one-shot step; keep that readback under the agent stage
		// metric boundary rather than duplicating it inside Run.
		step.Arguments["outcome_managed_by_agent"] = true
	}
	switch {
	case plan.StepKind == "key":
		step.Target = fmt.Sprint(plan.Value)
	case plan.StepKind == "semantic-target":
		step.Target = plan.Action
	case plan.StepKind == "scroll-to":
		if direction, ok := plan.Value.(string); ok {
			step.Arguments["direction"] = direction
		}
	case plan.StepKind == "settings-open":
		step.Target = plan.Action
	case isAgentAppLifecycleStep(plan.StepKind):
		step.Target = plan.Action
	case strings.HasPrefix(plan.StepKind, "media-"):
		if plan.Value != nil {
			step.Arguments["value"] = plan.Value
		}
	case strings.HasPrefix(plan.StepKind, "property-"):
		step.Arguments["name"] = plan.Action
		if plan.Value != nil {
			step.Arguments["value"] = plan.Value
		}
	}
	if step.RequiredCapabilities[0] == "" {
		step.RequiredCapabilities = nil
	}
	return step
}

func capabilityForAgentStep(stepKind string) string {
	switch {
	case stepKind == "settings-open":
		return strategy.CapAppLifecycle
	case stepKind == "key", stepKind == "text", stepKind == "scroll-to":
		return strategy.CapInput
	case strings.HasPrefix(stepKind, "media-"):
		return strategy.CapMedia
	case strings.HasPrefix(stepKind, "property-"):
		return strategy.CapProperty
	case stepKind == "observe":
		return strategy.CapScreenshot
	case stepKind == "semantic-target":
		return ""
	default:
		return ""
	}
}

func chooseAgentStep(goal string, allowed map[string]bool) (kind, action string, value any) {
	lower := normalizeAgentMatchText(goal)
	if containsAgentMatchPhrase(lower, "pause") && allowed["media-pause"] {
		return "media-pause", "pause", nil
	}
	if containsAgentMatchPhrase(lower, "play") && allowed["media-play"] {
		return "media-play", "play", nil
	}
	if containsAgentMatchPhrase(lower, "next") && allowed["media-next"] {
		return "media-next", "next", nil
	}
	if containsAgentMatchPhrase(lower, "previous") && allowed["media-previous"] {
		return "media-previous", "previous", nil
	}
	if containsAgentMatchPhrase(lower, "volume") && allowed["media-volume"] {
		return "media-volume", "volume", valueFromGoal(lower)
	}
	if containsAgentMatchPhrase(lower, "down") && allowed["key"] {
		return "key", "", "DPAD_DOWN"
	}
	if allowed["observe"] {
		return "observe", "", nil
	}
	return "", "", nil
}

func valueFromGoal(goal string) any {
	for _, token := range strings.Fields(goal) {
		value, err := strconv.ParseFloat(strings.Trim(token, ",;:."), 64)
		if err == nil && value >= 0 && value <= 1 {
			return value
		}
	}
	return nil
}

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

func (s *Service) PromoteAgent(id string) (AgentRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[id]
	if !ok {
		return AgentRun{}, fmt.Errorf("agent run %q not found", id)
	}
	if a.State != "completed" || a.Result.Disposition != "passed" || a.Result.Incomplete {
		return AgentRun{}, fmt.Errorf("agent run %q is not eligible for promotion", id)
	}
	if a.DryRun {
		return AgentRun{}, fmt.Errorf("agent run %q was a dry-run and has no executable actuation history", id)
	}
	if len(a.PlannedSteps) == 0 {
		return AgentRun{}, fmt.Errorf("agent run %q has no executable steps to promote", id)
	}
	hasAction := false
	for _, step := range a.PlannedSteps {
		if !isTerminalOutcomeAssertion(step.Kind) {
			hasAction = true
			break
		}
	}
	if !hasAction {
		return AgentRun{}, fmt.Errorf("agent run %q has no executable action to promote", id)
	}
	flowID := "agent-flow-" + a.ID
	steps := append([]Step(nil), a.PlannedSteps...)
	terminalStep, terminalOK := promotedAgentTerminalAssertion(a)
	if !terminalOK {
		return AgentRun{}, fmt.Errorf("promotion requires a replayable foreground-package or selected-control terminal outcome assertion")
	}
	if len(steps) == 0 || !isTerminalOutcomeAssertion(steps[len(steps)-1].Kind) {
		steps = append(steps, terminalStep)
	} else if steps[len(steps)-1].Kind != terminalStep.Kind || steps[len(steps)-1].Target != terminalStep.Target {
		return AgentRun{}, fmt.Errorf("agent flow terminal assertion does not match the independently verified outcome")
	}
	flow := Flow{ID: flowID, Name: "Promoted agent goal: " + a.Goal, Steps: steps}
	if err := ValidatePromotionCandidate(flow); err != nil {
		return AgentRun{}, err
	}
	// Model completion and agent narrative chapters do not prove that a
	// reusable flow's assertions ran. Require actual matching flow chapters.
	for i, step := range flow.Steps {
		if i == len(flow.Steps)-1 && isTerminalOutcomeAssertion(step.Kind) {
			if !a.GoalVerified || a.Result.Disposition != "passed" {
				return AgentRun{}, fmt.Errorf("promotion requires independently verified goal completion")
			}
			continue
		}
		verified := false
		for _, chapter := range a.Result.Chapters {
			if chapter.ID == step.ID && chapter.Disposition == "passed" && strings.Contains(chapter.Message, "proposed="+step.Kind+" verdict=accepted actuation=completed") {
				verified = true
				break
			}
		}
		if !verified {
			return AgentRun{}, fmt.Errorf("promotion requires a verified flow chapter for step %q", step.ID)
		}
	}
	if !a.GoalVerified {
		return AgentRun{}, fmt.Errorf("promotion requires independently verified goal completion")
	}
	chapters := append([]Chapter(nil), a.Result.Chapters...)
	chapters = append(chapters, Chapter{ID: terminalStep.ID, Title: terminalStep.Kind, Disposition: "passed", Message: "terminal typed assertion was independently verified by this agent run and is included in the promoted replay flow"})
	s.runs[flowID] = RunResult{RunID: flowID, Disposition: "passed", Chapters: chapters}
	s.flowRuns[flowID] = flow
	a.PromotedFlowID = flowID
	a.State = "promoted"
	s.agents[id] = a
	return a, nil
}

func promotedAgentTerminalAssertion(agent AgentRun) (Step, bool) {
	const assertionID = "agent-terminal-assertion"
	switch {
	case agent.ExpectedForegroundPackage != "" && androidPackageName.MatchString(agent.ExpectedForegroundPackage):
		return Step{ID: assertionID, Kind: "assert-foreground", Target: agent.ExpectedForegroundPackage, RequiredCapabilities: []string{strategy.CapAppLifecycle}}, true
	case agent.ExpectedSelectedControl != "":
		return Step{ID: assertionID, Kind: "semantic-assert", Target: agent.ExpectedSelectedControl, RequiredCapabilities: []string{strategy.CapSemanticTree}}, true
	default:
		return Step{}, false
	}
}

func isTerminalOutcomeAssertion(kind string) bool {
	switch kind {
	case "assert-foreground", "semantic-assert", "assert-frame-different", "property-assert", "wireless-debugging-assert":
		return true
	default:
		return false
	}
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
