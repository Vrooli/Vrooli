package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (t *agentIteration) choose(ctx context.Context) bool {
	start := time.Now()
	var err error
	if t.graphPlanner == nil {
		var selected bool
		selected, err = t.direct(ctx)
		if t.usedDirectRoute || selected && t.dpadExpectedFocus != "" {
			t.run.StageMetrics.DirectRouteSteps++
		}
		if !selected && err == nil {
			err = t.decide(ctx)
		}
	} else {
		err = t.decide(ctx)
	}
	t.run.StageMetrics.DecisionMS += time.Since(start).Milliseconds()
	if err != nil {
		t.fail("planning", err)
		return false
	}
	return true
}

func (t *agentIteration) direct(ctx context.Context) (bool, error) {
	if t.exactSelection {
		// A missing or ambiguous label must never fall through to a guessed action.
		if t.iteration != 1 || t.worldModel.Semantics == nil || !t.allowed["semantic-target"] {
			return false, fmt.Errorf("visible selection requires semantic input")
		}
		label, ok := exactVisibleLabel(*t.worldModel.Semantics, t.run.ExpectedSelectedControl)
		if !ok {
			return false, fmt.Errorf("expected one visible actionable label")
		}
		t.run.ExpectedSelectedControl = label
		if verifySelectedSemanticControl(t.worldModel.Semantics, label) == nil {
			t.plan.GoalMet = true
		} else {
			t.plan = internalflows.AgentPlan{StepKind: "semantic-target", Action: label}
		}
		t.usedDirectRoute = true
		t.run.StageMetrics.DirectSemanticLabelMatches++
		return true, nil
	}
	if t.dpadExpectedFocus != "" {
		// Rebuild the route after every key. TV reflow invalidates the prior focus prediction.
		if t.worldModel.Semantics == nil || focusedSemanticLabel(*t.worldModel.Semantics) != t.dpadExpectedFocus {
			return false, fmt.Errorf("the expected focus was not freshly observed after the prior key; D-pad replay stopped")
		}
		t.plan = internalflows.AgentPlan{StepKind: "semantic-target", Action: t.dpadTarget}
		t.usedDirectRoute = true
		t.dpadExpectedFocus, t.dpadTarget = "", ""
		if err := t.planDPad(); err != nil {
			return false, fmt.Errorf("fresh semantics no longer support a verifiable D-pad path: %w", err)
		}
		return true, nil
	}
	initial := t.iteration == 1 || t.memoryDisabled
	if initial && t.hasTypedDirectRoute {
		if t.directPlan.StepKind == "launch" && t.run.ExpectedForegroundPackage != "" && t.run.ExpectedForegroundPackage != t.directPlan.Action {
			return false, fmt.Errorf("direct package route %q conflicts with required foreground package %q", t.directPlan.Action, t.run.ExpectedForegroundPackage)
		}
		t.plan, t.usedDirectRoute = t.directPlan, true
		t.run.StageMetrics.DirectTypedRouteAttempts++
		t.appendChapter("direct-route-1", "passed", "resolved a supported direct goal to one typed action before model planning")
		return true, nil
	}
	if t.cachedRoute(ctx) {
		return true, nil
	}
	if initial {
		if plan, ok := directAgentHomeBeforeSemanticTarget(t.worldModel, t.run.ExpectedForegroundPackage, t.allowed); ok {
			t.plan, t.usedDirectRoute = plan, true
			t.run.StageMetrics.DirectHomeNavigationAttempts++
			t.appendChapter("direct-home-before-semantic-target", "passed", "goal explicitly requires returning to the home screen before choosing a visible target")

			return true, nil
		}
	}
	if t.declaredPlan.StepKind != "" {
		t.plan, t.usedDirectRoute = t.declaredPlan, true
		t.run.StageMetrics.DirectDeclaredStepAttempts++
		t.appendChapter("direct-declared-step-1", "passed", "resolved a declared media or key step without model planning")
		return true, nil
	}
	if (t.iteration == 1 || t.memoryDisabled || agentHasCompletedHome(t.history)) && t.worldModel.Semantics != nil {
		if semanticPlan, found := directAgentSemanticLabelPlan(t.run.Goal, *t.worldModel.Semantics, t.allowed); found {
			t.plan, t.usedDirectRoute = semanticPlan, true
			t.run.StageMetrics.DirectSemanticLabelMatches++
			t.appendChapter("direct-semantic-label-1", "passed", "matched one unique visible actionable label in the bounded goal text")

			_ = t.planDPad()
			return true, nil
		}
	}
	return false, nil
}

func (t *agentIteration) planDPad() error {
	if !t.dpadEnabled || t.plan.StepKind != "semantic-target" || t.worldModel.Semantics == nil {
		return nil
	}
	path, err := internalflows.PlanDPadPath(*t.worldModel.Semantics, t.plan.Action)
	if err != nil {
		return err
	}
	if len(path) > 0 {
		t.dpadExpectedFocus, t.dpadTarget = path[0].ExpectedControl, t.plan.Action
		t.plan = internalflows.AgentPlan{StepKind: "key", Value: path[0].Key}
		t.usedDirectRoute = false
	}
	return nil
}

func (t *agentIteration) cachedRoute(ctx context.Context) bool {
	if t.memoryDisabled || t.run.PlanningMode == AgentPlanningDirect || t.worldModel.Semantics == nil || t.declaration.Capabilities[strategy.CapSemanticTree].Status != strategy.StatusAvailable {
		return false
	}
	start := time.Now()
	defer func() { t.run.StageMetrics.NavigationMemoryUS += time.Since(start).Microseconds() }()
	if !t.knownGoalPlannerLoaded {
		t.knownGoalPlanner, t.knownGoalPlannerAvailable, _ = t.service.LoadKnownGoalPlanner(ctx, t.run.DeviceID, t.goalKey)
		t.knownGoalPlannerLoaded = true
	}

	if !t.knownGoalPlannerAvailable {
		return false
	}
	path, found := t.knownGoalPlanner.Route(*t.worldModel.Semantics)
	if !found {
		return false
	}
	if len(path) == 0 {
		if verifyAgentOutcomeAssertions(t.worldModel.Semantics, t.state, t.run.ExpectedSelectedControl, t.run.ExpectedForegroundPackage, t.run.ExpectedScreenState, t.run.ExpectedVisibleText) != nil {
			return false
		}
		t.plan.GoalMet = true
		t.appendChapter(fmt.Sprintf("navigation-memory-%d", t.iteration), "passed", "cached terminal screen matched and its typed assertion was freshly verified without a model call")

	} else {
		replay, ok := agentPlanForNavigationTransition(path[0])
		if !ok {
			return false
		}
		t.plan = replay
		t.run.StageMetrics.NavigationMemoryReplayAttempts++
		if len(path) > t.run.StageMetrics.NavigationPathLength {
			t.run.StageMetrics.NavigationPathLength = len(path)
		}
		t.replayedEdge = &path[0]
		t.replayedPathLength = len(path)
		t.appendChapter(fmt.Sprintf("navigation-memory-%d", t.iteration), "passed", "replaying one confirmed reversible transition for this exact goal; fresh semantic verification is required after the action")

	}
	t.run.StageMetrics.NavigationMemoryHit = true
	return true
}

func (t *agentIteration) decide(ctx context.Context) error {
	var planningErr error
	var semanticOptionEvidence *internalflows.AgentInferenceEvidence
	semanticDecisionUsed := false
	semanticOptionsAvailable := t.semanticOptions != nil && t.worldModel.Semantics != nil && t.declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable
	if semanticOptionsAvailable && internalflows.InferenceSourceFromContext(ctx) == internalflows.InferenceSourceVrooliCredit {
		// Gateway Decide refuses Vrooli-credit inference before provider
		// dispatch. Go directly to the bounded planner Run instead of paying
		// its network/deadline cost on every iteration.
		t.semanticOptionBypassed = true
		t.run.StageMetrics.SemanticDecisionBypassReason = "vrooli_credits_requires_bounded_run"
	}
	if semanticOptionsAvailable && !t.semanticOptionBypassed {
		t.semanticOptionAttempted = true
		t.run.StageMetrics.DecisionCalls++
		if planningErr = authorizeAgentRunOperation(ctx); planningErr == nil {
			t.plan, semanticOptionEvidence, semanticDecisionUsed, planningErr = t.semanticOptions.Choose(ctx, t.worldModel)
		}
		if semanticOptionEvidence != nil {
			t.run.InferenceCalls = append(t.run.InferenceCalls, *semanticOptionEvidence)
			if semanticOptionEvidence.Role == internalflows.SemanticOptionRole {
				t.run.StageMetrics.SemanticDecisionMS += semanticOptionEvidence.LatencyMS
			}
		}

		if semanticDecisionUsed && planningErr == nil {
			_ = t.planDPad()
		}
	}
	if !semanticDecisionUsed && planningErr == nil && t.planner != nil && semanticDecisionAllowsImageFallback(semanticOptionEvidence) && t.observationPlan.ImageFallback && t.canObserveImage() && !t.worldModel.FrameAvailable {
		reason := "semantic decision did not select an executable action"
		if semanticOptionEvidence.Outcome != "" {
			reason += ": " + semanticOptionEvidence.Outcome
		}
		t.capturePlannerFrame(ctx, true, reason)
	}

	if planningErr != nil || semanticDecisionUsed {
		return planningErr
	}
	if t.planner == nil {
		t.plan.StepKind, t.plan.Action, t.plan.Value = chooseAgentStep(t.run.Goal, t.allowed)
		return nil
	}
	t.run.PlannerCalls++
	fallbackStarted := time.Now()
	fallbackCtx := ctx
	fallbackCancel := func() {}
	if semanticOptionEvidence != nil && semanticOptionEvidence.Outcome == "deadline_exceeded" {
		// A second local-only gateway request must not add the full
		// planner timeout after the semantic decision has already
		// exhausted its deadline. Keep one bounded recovery attempt.
		fallbackTimeout := t.semanticOptions.FallbackTimeout
		if fallbackTimeout <= 0 {
			fallbackTimeout = 2500 * time.Millisecond
		}
		fallbackCtx, fallbackCancel = context.WithTimeout(ctx, fallbackTimeout)
		t.run.StageMetrics.FallbackDeadlineMS = fallbackTimeout.Milliseconds()
	}
	fallbackOutcome := "completed"
	planningErr = authorizeAgentRunOperation(ctx)
	if planningErr != nil {
		fallbackOutcome = "refused"
	} else if measured, ok := t.planner.(internalflows.AgentPlannerWithEvidence); ok {
		var evidence *internalflows.AgentInferenceEvidence
		t.plan, evidence, planningErr = measured.PlanWithEvidence(fallbackCtx, t.worldModel)
		if evidence != nil {
			t.run.InferenceCalls = append(t.run.InferenceCalls, *evidence)
		}
	} else {
		t.plan, planningErr = t.planner.Plan(fallbackCtx, t.worldModel)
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
	if t.semanticOptionAttempted || t.semanticOptionBypassed {
		t.run.StageMetrics.FallbackPlannerMS += time.Since(fallbackStarted).Milliseconds()
		t.run.StageMetrics.FallbackOutcome = fallbackOutcome
	}

	return planningErr
}

// semanticDecisionAllowsImageFallback reports whether a semantic decision
// actually evaluated the visible options and abstained, rather than never
// reaching a model because of a residency, gateway or deadline refusal.
// Infrastructure refusals fall through to the semantic planner without
// switching to the visual-plan role, which would add a frame round trip and
// hide the working semantic route behind an unrelated model outage.
func semanticDecisionAllowsImageFallback(evidence *internalflows.AgentInferenceEvidence) bool {
	return evidence != nil && evidence.Role == internalflows.SemanticOptionRole && evidence.ProviderCallsMade > 0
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
