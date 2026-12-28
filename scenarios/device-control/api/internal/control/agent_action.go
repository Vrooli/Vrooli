package control

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func agentFlowStep(iteration int, plan internalflows.AgentPlan) Step {
	op := strategy.Operation(plan.StepKind)
	step := Step{ID: fmt.Sprintf("iteration-%d", iteration), Kind: op.Kind, Arguments: map[string]any{}}
	if op.Capability != "" {
		step.RequiredCapabilities = []string{op.Capability}
	}
	switch op.Route {
	case strategy.RouteSemanticTarget, strategy.RouteSettings, strategy.RouteLifecycle:
		step.Target = plan.Action
	case strategy.RouteInput:
		switch op.Kind {
		case "key", "text":
			step.Target = fmt.Sprint(plan.Value)
		case "tap":
			if plan.Point != nil {
				step.Arguments["x"], step.Arguments["y"] = plan.Point.X, plan.Point.Y
			}
		default:
			if plan.Value != nil {
				step.Arguments["direction"] = plan.Value
			}
		}
	case strategy.RouteProperty:
		step.Arguments["name"] = plan.Action
		if plan.Value != nil {
			step.Arguments["value"] = plan.Value
		}
	case strategy.RouteMedia:
		if plan.Value != nil {
			step.Arguments["value"] = plan.Value
		}
	case strategy.RouteWait:
		if plan.Value != nil {
			step.Arguments["settle_ms"] = plan.Value
		}
	}
	return step
}

func (t *agentIteration) executeAction(ctx context.Context) {
	op := strategy.Operation(t.plan.StepKind)
	entry := internalflows.AgentHistory{StepKind: t.plan.StepKind, Outcome: "completed"}
	if t.plan.StepKind == "semantic-target" || op.Route == strategy.RouteProperty || op.Route == strategy.RouteMedia {
		entry.Target = t.plan.Action
	}
	if op.Route == strategy.RouteInput {
		switch t.plan.StepKind {
		case "key", "text":
			entry.Target = fmt.Sprint(t.plan.Value)
		}
	}
	if op.Route == strategy.RouteWait && t.plan.Value != nil {
		entry.Target = fmt.Sprint(t.plan.Value)
	}
	if t.worldModel.Semantics != nil {
		entry.BeforeSnapshotHash = internalflows.SemanticSnapshotFingerprint(t.worldModel.Semantics)
		entry.VisibleControls, entry.VisibleControlsTruncated = agentVisibleControls(t.worldModel.Semantics)
	}
	t.history = append(t.history, entry)

	if op.Agent == strategy.AgentObservation {
		t.observeAction(ctx)
		return
	}
	lease, release, err := t.service.agentIterationLease(ctx, t.run.DeviceID, t.run.Actor)
	if err != nil {
		t.fail("iteration", fmt.Errorf("proposed=%s verdict=accepted lease=%w", t.plan.StepKind, err))
		return
	}
	if release {
		defer t.service.ReleaseContext(ctx, lease.ID)
	}

	start := time.Now()
	t.run.ActionAttempts++
	var causation string
	switch op.Agent {
	case strategy.AgentFlow:
		err = t.executeFlow(ctx, lease)
	case strategy.AgentDirect:
		causation, err = t.executeDirect(ctx, lease)
	default:
		t.fail("iteration", fmt.Errorf("no agent action for %q", op.Kind))
		return
	}
	t.run.StageMetrics.ActionMS += time.Since(start).Milliseconds()
	if err == nil {
		t.presentInput(ctx, lease)
	}

	if err = t.verifyAction(ctx, lease, causation, err); err != nil {
		t.fail("iteration", fmt.Errorf("proposed=%s verdict=accepted actuation=%w", t.plan.StepKind, err))
		return
	}
	// Only a deterministic intermediate step or a verified multi-step route
	// can continue without a planner.
	if t.planner == nil && t.dpadExpectedFocus == "" && !(t.replayedEdge != nil && t.replayedPathLength > 1) {
		if isDirectHomeIntermediateStep(t.plan, t.run.Goal, t.run.ExpectedForegroundPackage, t.hasAssertion()) && !t.completed {
			t.observed = nil
			return
		}
		t.completed = true
	}
}

func (t *agentIteration) observeAction(ctx context.Context) {
	message := ""
	switch t.plan.StepKind {
	case "observe":
		session, err := t.service.agentExecutionSession(ctx, t.run.DeviceID)
		if err == nil {
			err = t.executeFlow(ctx, session)
		}
		if err != nil {
			t.fail("iteration", fmt.Errorf("proposed=observe verdict=accepted observation=%w", err))
			return
		}
		message = "actuation=observation completed"
	case "property-get":
		property, ok := t.state.Properties[t.plan.Action]
		if !ok || property.Status != strategy.StatusAvailable {
			t.fail("iteration", fmt.Errorf("proposed=property-get verdict=accepted property=%q is unavailable", t.plan.Action))
			return
		}
		message = fmt.Sprintf("observed=%s", fmt.Sprint(property.Value))
	default:
		t.fail("iteration", fmt.Errorf("unsupported agent observation %q", t.plan.StepKind))
		return
	}
	t.appendChapter(fmt.Sprintf("iteration-%d", t.iteration), "passed", fmt.Sprintf("proposed=%s verdict=accepted %s", t.plan.StepKind, message))
	t.completed = t.planner == nil
}

func (t *agentIteration) executeFlow(ctx context.Context, lease Session) error {
	step := t.run.PlannedSteps[len(t.run.PlannedSteps)-1]
	if step.Kind == "observe" {
		step.TimeoutMS = 5000
	}
	flow := Flow{ID: uuid.NewString(), Transport: t.declaration.Transport, Steps: []Step{step}}
	if step.Kind == "semantic-target" && t.worldModel.Semantics != nil {
		ctx = withAgentSemanticSnapshot(ctx, *t.worldModel.Semantics)
	}
	// Only this private call can delegate launch readback to verifyAction.
	flowResult, err := t.service.executeWithBinding(ctx, flow, t.run.DeviceID, t.run.Actor, lease, false, flowOptions{agentLaunchReadback: step.Kind == "launch"})
	for _, resolution := range flowResult.Resolutions {
		// Retain how the action was located for promotion. Labels can include
		// text from a private screen and need not enter the agent report.
		t.run.Result.Resolutions = append(t.run.Result.Resolutions, Resolution{Rung: resolution.Rung, Confidence: resolution.Confidence})
		switch resolution.Rung {
		case "semantic-snapshot-reuse", "semantic-ref-reuse":
			t.run.StageMetrics.SemanticSnapshotFlowReuses++
		case "semantic-snapshot-observation", "semantic-ref-observation":
			recordSemanticObservation(&t.run.StageMetrics, strategy.SemanticSnapshot{Source: resolution.Source, FreshnessMS: resolution.FreshnessMS}, time.Duration(resolution.ObservationUS)*time.Microsecond)
			t.run.StageMetrics.ObservationMS += resolution.ObservationMS
		}
	}

	if err != nil {
		return err
	}
	if flowResult.Disposition != "passed" {
		detail := ""
		if n := len(flowResult.Chapters); n > 0 {
			chapter := flowResult.Chapters[n-1]
			detail = chapter.Message
			t.uncertain = chapter.Outcome != nil && chapter.Outcome.DispatchStatus == "adapter_error"
		}
		return fmt.Errorf("agent flow action did not pass: %s: %s", flowResult.Disposition, detail)
	}
	return nil
}

func (t *agentIteration) executeDirect(ctx context.Context, lease Session) (string, error) {
	// No untrusted action string is forwarded as an adapter command.
	direct := DirectActuation{Transport: t.declaration.Transport}
	switch strategy.Operation(t.plan.StepKind).Route {
	case strategy.RouteInput:
		direct.Key, _ = t.plan.Value.(string)
	case strategy.RouteProperty:
		direct.Property, direct.Value = t.plan.Action, t.plan.Value
	case strategy.RouteMedia:
		cmd, err := t.declaration.MediaCommandFor(t.plan.StepKind, t.plan.Value)
		if err != nil {
			return "", err
		}
		if err = t.service.checkMediaVolume(ctx, t.adapter, cmd); err != nil {
			return "", err
		}
		direct.Media, direct.Value = cmd.Action, cmd.Value
	default:
		return "", fmt.Errorf("unsupported direct action %q", t.plan.StepKind)
	}
	audit, err := t.service.actuate(ctx, lease, t.run.Actor, direct)
	t.uncertain = err != nil && audit.CausationID != ""
	return audit.CausationID, err
}
