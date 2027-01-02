package executor

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
)

// A graph is indexed once per invocation, including a repeated loop body.
type graphPath struct {
	first    *contracts.PlanStep
	nodes    map[string]*contracts.PlanStep
	loopBody bool
}

func indexGraph(graph *contracts.PlanGraph, loopBody bool) graphPath {
	if graph == nil || len(graph.Steps) == 0 {
		return graphPath{}
	}
	path := graphPath{nodes: make(map[string]*contracts.PlanStep, len(graph.Steps)), loopBody: loopBody}
	for i := range graph.Steps {
		step := &graph.Steps[i]
		path.nodes[step.NodeID] = step
		if path.first == nil || step.Index < path.first.Index {
			path.first = step
		}
	}
	return path
}

// resumeStart resolves a scalar checkpoint only where it identifies one exact
// continuation. Branches, loops and subflows need a persisted execution cursor.
func resumeStart(plan contracts.ExecutionPlan, checkpoint int) (int, *contracts.PlanStep, error) {
	missing := fmt.Errorf("resume checkpoint step %d is not in the executable path", checkpoint)
	if checkpoint < 0 {
		return 0, nil, missing
	}
	if plan.Graph == nil || len(plan.Graph.Steps) == 0 {
		offset := -1
		for position, instruction := range plan.Instructions {
			if instruction.Index == checkpoint {
				if offset >= 0 {
					return 0, nil, fmt.Errorf("resume checkpoint step %d is ambiguous", checkpoint)
				}
				offset = position + 1
			}
		}
		if offset >= 0 {
			return offset, nil, nil
		}
		return 0, nil, missing
	}
	path := indexGraph(plan.Graph, false)
	visited := make(map[string]bool)
	var continuation *contracts.PlanStep
	found := false
	for current := path.first; current != nil; {
		if visited[current.NodeID] || len(current.Outgoing) > 1 || current.Loop != nil || IsPlanStepActionType(*current, basactions.ActionType_ACTION_TYPE_SUBFLOW) || IsPlanStepActionType(*current, basactions.ActionType_ACTION_TYPE_LOOP) {
			return 0, nil, fmt.Errorf("resume checkpoint requires a persisted control-flow cursor at node %s; scalar step recovery cannot safely continue", current.NodeID)
		}
		visited[current.NodeID] = true
		var next *contracts.PlanStep
		if len(current.Outgoing) == 1 {
			next = path.nodes[current.Outgoing[0].Target]
			if next == nil {
				return 0, nil, fmt.Errorf("resume path references missing node %s", current.Outgoing[0].Target)
			}
		}
		if current.Index == checkpoint {
			if found {
				return 0, nil, fmt.Errorf("resume checkpoint step %d is ambiguous", checkpoint)
			}
			found, continuation = true, next
		}
		current = next
	}
	if !found {
		return 0, nil, missing
	}
	return 0, continuation, nil
}

func planStepToInstruction(step contracts.PlanStep) contracts.CompiledInstruction {
	return contracts.CompiledInstruction{
		Index:       step.Index,
		NodeID:      step.NodeID,
		PageID:      step.PageID,
		PreloadHTML: step.Preload,
		Context:     step.Context,
		Metadata:    step.Metadata,
		Action:      step.Action,
	}
}

func instructionStep(instr contracts.CompiledInstruction) contracts.PlanStep {
	return contracts.PlanStep{
		Index:    instr.Index,
		NodeID:   instr.NodeID,
		PageID:   instr.PageID,
		Metadata: instr.Metadata,
		Context:  instr.Context,
		Preload:  instr.PreloadHTML,
		Action:   instr.Action,
	}
}

func (e *SimpleExecutor) nextNodeID(step contracts.PlanStep, outcome contracts.StepOutcome) string {
	if len(step.Outgoing) == 0 {
		return ""
	}

	// A missing error route is terminal. Neither an unlabeled successor nor
	// the first branch of a conditional is an implicit failure handler.
	if !outcome.Success {
		return failureBranchTarget(step, outcome)
	}
	if IsPlanStepActionType(step, basactions.ActionType_ACTION_TYPE_CONDITIONAL) {
		return conditionalBranchTarget(step, outcome)
	}
	if next := successBranchTarget(step, outcome); next != "" {
		return next
	}
	// Preserve custom forward labels without entering a recovery-only path.
	for _, edge := range step.Outgoing {
		if !matchesCondition(edge.Condition, failureLabels) {
			return edge.Target
		}
	}
	return ""
}

func conditionalBranchTarget(step contracts.PlanStep, outcome contracts.StepOutcome) string {
	isConditional := step.Action != nil && step.Action.Type == basactions.ActionType_ACTION_TYPE_CONDITIONAL
	if !isConditional || outcome.Condition == nil {
		return ""
	}

	if outcome.Condition.Outcome {
		return findEdgeTarget(step.Outgoing, []string{"true", "if true", "if_true", "yes", "success", "ok", "pass"})
	}
	return findEdgeTarget(step.Outgoing, []string{"false", "if false", "if_false", "no", "fail", "failure"})
}

var failureLabels = []string{"failure", "error", "fail"}

func failureBranchTarget(step contracts.PlanStep, outcome contracts.StepOutcome) string {
	if outcome.Failure == nil {
		return ""
	}
	if IsPlanStepActionType(step, basactions.ActionType_ACTION_TYPE_CONDITIONAL) {
		// In a conditional, fail and failure are aliases for a false result.
		// An error evaluating the condition has no boolean result.
		return findEdgeTarget(step.Outgoing, []string{"error"})
	}
	return findEdgeTarget(step.Outgoing, failureLabels)
}

func successBranchTarget(step contracts.PlanStep, outcome contracts.StepOutcome) string {
	if !outcome.Success {
		return ""
	}
	return findEdgeTarget(step.Outgoing, []string{"success", "ok", "pass", ""})
}

func findEdgeTarget(edges []contracts.PlanEdge, conditions []string) string {
	for _, edge := range edges {
		if matchesCondition(edge.Condition, conditions) {
			return edge.Target
		}
	}
	return ""
}

func matchesCondition(condition string, candidates []string) bool {
	normalized := normalizeEdgeCondition(condition)
	for _, candidate := range candidates {
		if normalized == candidate {
			return true
		}
	}
	return false
}

func normalizeEdgeCondition(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func uuidOrDefault(value, fallback uuid.UUID) uuid.UUID {
	if value != uuid.Nil {
		return value
	}
	return fallback
}

// =============================================================================
// ACTION-AWARE STEP TYPE HELPERS
// =============================================================================
// These helpers use the typed Action field directly. Workflow execution must
// never serialize ActionDefinition back to a legacy stringly-typed params map.

// InstructionStepType returns the step type string from a CompiledInstruction.
func InstructionStepType(instr contracts.CompiledInstruction) string {
	if instr.Action != nil && instr.Action.Type != basactions.ActionType_ACTION_TYPE_UNSPECIFIED {
		return actionTypeToString(instr.Action.Type)
	}
	return ""
}

// PlanStepType returns the step type string from a PlanStep.
func PlanStepType(step contracts.PlanStep) string {
	if step.Action != nil && step.Action.Type != basactions.ActionType_ACTION_TYPE_UNSPECIFIED {
		return actionTypeToString(step.Action.Type)
	}
	return ""
}

// IsActionType checks if an instruction matches the given action type.
func IsActionType(instr contracts.CompiledInstruction, actionType basactions.ActionType) bool {
	if instr.Action != nil {
		return instr.Action.Type == actionType
	}
	return false
}

// IsPlanStepActionType checks if a plan step matches the given action type.
func IsPlanStepActionType(step contracts.PlanStep, actionType basactions.ActionType) bool {
	if step.Action != nil {
		return step.Action.Type == actionType
	}
	return false
}

// Timeline entries use the recorded name "type" for inputs.
func actionTypeToString(at basactions.ActionType) string {
	if at == basactions.ActionType_ACTION_TYPE_INPUT {
		return "type"
	}
	if name := enums.ActionTypeToString(at); name != "unknown" {
		return name
	}
	return "custom"
}

// actionPrimarySelector returns the selector the executor should use for
// readiness checks. It deliberately enumerates the typed contract rather than
// searching a serialized params map, so adding an action requires an explicit
// decision about its readiness semantics.
func actionPrimarySelector(action *basactions.ActionDefinition) string {
	if action == nil {
		return ""
	}
	var selector string
	switch {
	case action.GetClick() != nil:
		selector = action.GetClick().GetSelector()
	case action.GetInput() != nil:
		selector = action.GetInput().GetSelector()
	case action.GetWait() != nil:
		selector = action.GetWait().GetSelector()
	case action.GetAssert() != nil:
		selector = action.GetAssert().GetSelector()
	case action.GetSelectOption() != nil:
		selector = action.GetSelectOption().GetSelector()
	case action.GetHover() != nil:
		selector = action.GetHover().GetSelector()
	case action.GetScreenshot() != nil:
		selector = action.GetScreenshot().GetSelector()
	case action.GetFocus() != nil:
		selector = action.GetFocus().GetSelector()
	case action.GetBlur() != nil:
		selector = action.GetBlur().GetSelector()
	case action.GetExtract() != nil:
		selector = action.GetExtract().GetSelector()
	case action.GetUploadFile() != nil:
		selector = action.GetUploadFile().GetSelector()
	case action.GetDownload() != nil:
		selector = action.GetDownload().GetSelector()
	case action.GetFrameSwitch() != nil:
		selector = action.GetFrameSwitch().GetSelector()
	case action.GetDragDrop() != nil:
		selector = action.GetDragDrop().GetSourceSelector()
	case action.GetGesture() != nil:
		selector = action.GetGesture().GetSelector()
	case action.GetConditional() != nil:
		selector = action.GetConditional().GetSelector()
	case action.GetNavigate() != nil:
		selector = action.GetNavigate().GetWaitForSelector()
	}
	return strings.TrimSpace(selector)
}

// storeActionResult applies the typed action's result contract once for graph
// and flat execution. Evaluate returns the script value inside a result envelope;
// extract retains its structured payload.
func storeActionResult(action *basactions.ActionDefinition, data map[string]any, execState *state.ExecutionState) {
	if action == nil || data == nil {
		return
	}
	var name string
	var value any = data
	if extract := action.GetExtract(); extract != nil {
		name = extract.GetStoreAs()
	} else if evaluate := action.GetEvaluate(); evaluate != nil {
		name = evaluate.GetStoreResult()
		value = data["result"]
	}
	if name = strings.TrimSpace(name); name != "" {
		execState.Set(name, value)
	}
}

func actionTimeoutMs(action *basactions.ActionDefinition) int {
	if action == nil {
		return 0
	}
	switch {
	case action.GetNavigate() != nil:
		return int(action.GetNavigate().GetTimeoutMs())
	case action.GetWait() != nil:
		return int(action.GetWait().GetTimeoutMs())
	case action.GetExtract() != nil:
		return int(action.GetExtract().GetTimeoutMs())
	case action.GetUploadFile() != nil:
		return int(action.GetUploadFile().GetTimeoutMs())
	case action.GetDownload() != nil:
		return int(action.GetDownload().GetTimeoutMs())
	case action.GetConditional() != nil:
		return int(action.GetConditional().GetTimeoutMs())
	}
	return 0
}
