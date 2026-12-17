package executor

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
)

// executeLoop binds the array once, evaluates a while guard before each
// iteration and records the number of completed visits, including a break.
func (e *SimpleExecutor) executeLoop(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, step contracts.PlanStep, execState *state.ExecutionState, reuseMode engine.SessionReuseMode) (outcome contracts.StepOutcome, active engine.EngineSession, runErr error) {
	startedAt := time.Now().UTC()
	completed := 0
	active = session
	defer func() {
		outcome.Success = runErr == nil && outcome.Failure == nil
		outcome.Notes = map[string]string{"iterations": strconv.Itoa(completed)}
		outcome = e.normalizeOutcome(req.Plan, planStepToInstruction(step), 1, startedAt, outcome, runErr)
		runErr = errors.Join(runErr, e.recordOutcome(ctx, req, outcome, execState))
	}()
	loop := step.Action.GetLoop()
	body := indexGraph(step.Loop, true)
	if loop == nil || body.first == nil {
		return outcome, active, fmt.Errorf("loop node %s requires typed loop parameters and a body", step.NodeID)
	}
	limit := int(loop.GetMaxIterations())
	if limit <= 0 {
		limit = 100
	}
	vars := state.NewInterpolator(execState)
	var items reflect.Value
	var itemKey, indexKey string
	switch loop.GetLoopType() {
	case basactions.LoopType_LOOP_TYPE_REPEAT:
		if loop.GetCount() <= 0 {
			return outcome, active, fmt.Errorf("loop node %s repeat requires count > 0", step.NodeID)
		}
		limit = min(limit, int(loop.GetCount()))
	case basactions.LoopType_LOOP_TYPE_FOREACH:
		values, ok := vars.ResolveReference(loop.GetArraySource())
		items = reflect.ValueOf(values)
		if !ok || (items.Kind() != reflect.Slice && items.Kind() != reflect.Array) {
			return outcome, active, fmt.Errorf("loop node %s requires an array source", step.NodeID)
		}
		limit = min(limit, items.Len())
		itemKey = valueOrDefault(strings.TrimSpace(loop.GetItemVariable()), "loop.item")
		indexKey = valueOrDefault(strings.TrimSpace(loop.GetIndexVariable()), "loop.index")
	case basactions.LoopType_LOOP_TYPE_WHILE:
		if loop.GetCondition() == nil {
			return outcome, active, fmt.Errorf("loop node %s requires a condition", step.NodeID)
		}
	default:
		return outcome, active, fmt.Errorf("loop node %s uses unsupported loop type %d", step.NodeID, loop.GetLoopType())
	}
	loopCtx := ctx
	if ms := loop.GetTotalTimeoutMs(); ms > 0 {
		var cancel context.CancelFunc
		loopCtx, cancel = context.WithTimeout(ctx, time.Duration(ms)*time.Millisecond)
		defer cancel()
	}
	bodyReq := req
	if bodyReq.rootRecordingPlan == nil {
		bodyReq.rootRecordingPlan = &req.Plan
	}
	for completed < limit {
		if err := loopCtx.Err(); err != nil {
			return outcome, active, err
		}
		switch loop.GetLoopType() {
		case basactions.LoopType_LOOP_TYPE_FOREACH:
			execState.Set(itemKey, items.Index(completed).Interface())
			execState.Set(indexKey, completed)
		case basactions.LoopType_LOOP_TYPE_WHILE:
			keepGoing, ok := vars.EvaluateLoopCondition(loop.GetCondition())
			if !ok {
				return outcome, active, fmt.Errorf("loop node %s cannot evaluate its condition", step.NodeID)
			}
			if !keepGoing {
				return outcome, active, nil
			}
		}
		iterationCtx := loopCtx
		var cancel context.CancelFunc
		if ms := loop.GetIterationTimeoutMs(); ms > 0 {
			iterationCtx, cancel = context.WithTimeout(loopCtx, time.Duration(ms)*time.Millisecond)
		}
		var control loopControl
		control, active, runErr = e.executeGraph(iterationCtx, bodyReq, execCtx, eng, spec, active, execState, reuseMode, body)
		if runErr == nil {
			runErr = iterationCtx.Err()
		}
		if cancel != nil {
			cancel()
		}
		if runErr != nil {
			outcome.Failure = control.LastOutcome.Failure
			return outcome, active, runErr
		}
		completed++
		if control.Break {
			break
		}
	}
	return outcome, active, nil
}
