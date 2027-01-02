package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// An acknowledged effect and an observed outcome are separate facts. Only
// an actual adapter attempt can be reconciled by a fresh typed observation.
// Missing grants, an expired lease and preflight failures remain failures.
func (t *agentIteration) verifyAction(ctx context.Context, lease Session, causation string, dispatchErr error) error {
	start := time.Now()
	defer func() { t.run.StageMetrics.VerificationMS += time.Since(start).Milliseconds() }()
	if dispatchErr != nil && (!t.uncertain || !t.usedDirectRoute || !t.hasAssertion()) {
		return dispatchErr
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	if err := t.service.checkLeaseAttachment(ctx, lease); err != nil {
		return err
	}
	foreground := t.run.ExpectedForegroundPackage
	if t.plan.StepKind == "launch" {
		foreground = t.plan.Action
	}
	state, err := t.readState(ctx, foreground, t.run.ExpectedScreenState)
	if err != nil {
		if dispatchErr != nil {
			return fmt.Errorf("%w; typed readback failed: %v", dispatchErr, err)
		}
		return err
	}
	t.state = state
	var after *strategy.SemanticSnapshot
	settingsProof, hasSettingsProof := agentSettingsSurfaceProofForGoal(t.run.Goal)
	needsSettingsPage := hasSettingsProof && strings.TrimSpace(t.run.ExpectedForegroundPackage) == settingsProof.Package
	if t.worldModel.Semantics != nil || t.run.ExpectedSelectedControl != "" || t.run.ExpectedVisibleText != "" || needsSettingsPage {
		after = t.freshSemantics(ctx, lease)
	}
	if dispatchErr != nil {
		if err := t.verifyOutcome(after); err != nil {
			return fmt.Errorf("%w; typed readback did not verify outcome: %v", dispatchErr, err)
		}
		t.run.ActionCompletions++
		t.appendChapter(fmt.Sprintf("iteration-%d-readback", t.iteration), "passed", "adapter returned an error; the typed terminal outcome was observed independently and the action was not replayed")
		t.recordVerifiedGoal(ctx, after)
		return nil
	}
	if t.plan.StepKind == "launch" {
		if err := verifyAgentForegroundPackage(state, t.plan.Action); err != nil {
			return fmt.Errorf("launched package %q was not observed in the foreground: %w", t.plan.Action, err)
		}
	}
	t.run.ActionCompletions++
	hash, _ := internalflows.HashAgentPayload(state)
	t.appendChapter(fmt.Sprintf("iteration-%d", t.iteration), "passed", fmt.Sprintf("proposed=%s verdict=accepted actuation=completed causation_id=%s observed_state_hash=%s", t.plan.StepKind, causation, hash))
	out := execution.NewOperationOutcome(t.plan.StepKind)
	out.DispatchStatus = "acknowledged"
	t.run.Result.Chapters[len(t.run.Result.Chapters)-1].Outcome = &out
	if err := t.verifyNavigation(ctx, after); err != nil {
		return err
	}
	if t.completed || t.replayedEdge != nil && t.replayedPathLength > 1 {
		return nil
	}
	// A graph planner owns completion: only its goal_met terminal condition can
	// satisfy the operator assertion. Auto-verifying after one graph action
	// would otherwise declare success from an assertion that was already true
	// before the action (for example a foreground package that never changed).
	if !t.usedDirectRoute && (t.graphPlanner != nil || !t.hasAssertion() || !(t.iteration == 1 || t.semanticOptionAttempted || t.semanticOptionBypassed)) {
		return nil
	}
	verifyErr := t.verifyOutcome(after)
	if verifyErr != nil && t.usedDirectRoute && needsSettingsPage {
		after, verifyErr = t.waitForSettings(ctx, lease)
	}
	switch {
	case verifyErr == nil:
		t.recordVerifiedGoal(ctx, after)
	case isDirectHomeIntermediateStep(t.plan, t.run.Goal, t.run.ExpectedForegroundPackage, t.hasAssertion()):
		t.appendChapter(fmt.Sprintf("goal-check-%d", t.iteration), "passed", "explicit Home navigation completed; the requested semantic target still needs selection and terminal verification")

	case t.usedDirectRoute && t.hasAssertion():
		return fmt.Errorf("direct action did not satisfy the operator-specified terminal assertion: %w", verifyErr)
	case t.usedDirectRoute:
		t.appendChapter(fmt.Sprintf("goal-check-%d", t.iteration), "unverified", "direct action completed, but no independent terminal outcome assertion was supplied")
		t.run.Result.Disposition = "unverified"

	default:
		t.appendChapter(fmt.Sprintf("goal-check-%d", t.iteration), "passed", "typed terminal assertion is not yet satisfied; continuing to the next verified step")

	}
	return nil
}

func (t *agentIteration) freshSemantics(ctx context.Context, lease Session) *strategy.SemanticSnapshot {
	if t.declaration.Capabilities[strategy.CapSemanticTree].Status != strategy.StatusAvailable {
		return nil
	}
	started := time.Now()
	snapshot, err := t.service.ObserveSemanticsFresh(ctx, t.run.DeviceID, t.run.Actor, lease.LeaseToken, t.declaration.Transport)
	if err != nil {
		return nil
	}
	recordSemanticObservation(&t.run.StageMetrics, snapshot, time.Since(started))
	if snapshot.Truncated || len(snapshot.Elements) == 0 {
		return &snapshot
	}
	t.terminalObserved = selectedSemanticControlLabel(&snapshot)
	t.observed = &snapshot
	t.recordObservation(snapshot)
	return &snapshot
}

func (t *agentIteration) waitForSettings(ctx context.Context, lease Session) (snapshot *strategy.SemanticSnapshot, err error) {
	// The settings activity can settle asynchronously. Retry only the readback.
	for range 2 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		t.state, err = t.readState(ctx, t.run.ExpectedForegroundPackage, t.run.ExpectedScreenState)
		if err != nil {
			continue
		}
		snapshot = t.freshSemantics(ctx, lease)
		if err = t.verifyOutcome(snapshot); err == nil {
			return snapshot, nil
		}
	}
	return nil, err
}

func (t *agentIteration) verifyNavigation(ctx context.Context, after *strategy.SemanticSnapshot) error {
	if t.replayedEdge != nil {
		if after == nil || navigationmemory.Fingerprint(*after) != t.replayedEdge.To {
			t.memoryDisabled = true
			t.run.StageMetrics.NavigationMemoryHit = false
			t.appendChapter(fmt.Sprintf("navigation-memory-verify-%d", t.iteration), "failed", "fresh semantics did not match the cached transition; cached replay is disabled for this run and the next turn will replan directly")
			return nil
		}
		t.appendChapter(fmt.Sprintf("navigation-memory-verify-%d", t.iteration), "passed", "fresh semantics confirmed the replayed transition")

		if t.replayedPathLength == 1 {
			if err := t.verifyOutcome(after); err != nil {
				return fmt.Errorf("replayed terminal screen failed typed assertion: %w", err)
			}
			t.run.GoalVerified, t.completed = true, true
			t.appendChapter(fmt.Sprintf("goal-%d", t.iteration), "passed", "final cached transition independently satisfied the typed terminal assertion")

		}
		return nil
	}
	if t.worldModel.Semantics == nil || after == nil {
		return nil
	}
	action, target, ok := navigationActionForPlan(t.plan)
	if !ok {
		return nil
	}
	from, to := navigationmemory.Fingerprint(*t.worldModel.Semantics), navigationmemory.Fingerprint(*after)
	if from != "" && to != "" && to != from {
		edge := navigationmemory.Transition{From: from, Action: action, Target: target, To: to, Evidence: t.run.Result.RunID, Confirmed: true}
		if rememberErr := t.service.RememberNavigationTransition(ctx, t.run.DeviceID, edge, time.Now().UTC()); rememberErr == nil {
			t.appendChapter(fmt.Sprintf("navigation-memory-record-%d", t.iteration), "passed", "recorded one reversible transition after fresh semantic change was observed")
		}

	}
	return nil
}
