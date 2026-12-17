package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	autocompiler "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
)

type loopControl struct {
	Break       bool
	LastOutcome contracts.StepOutcome
}

// The root graph and every loop body share the same execution, failure
// propagation and transition policy. Only a loop body may return to a loop.
func (e *SimpleExecutor) executeGraph(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, execState *state.ExecutionState, reuseMode engine.SessionReuseMode, path graphPath) (loopControl, engine.EngineSession, error) {
	current := path.first
	maxVisited := len(path.nodes) * 10
	var lastFailure error
	var control loopControl
	for visited := 0; current != nil; visited++ {
		if visited >= maxVisited {
			return control, session, fmt.Errorf("graph execution exceeded step budget (%d)", maxVisited)
		}
		instruction := planStepToInstruction(*current)
		if path.loopBody {
			instruction.Index = execState.NextVisit()
		}
		outcome, nextSession, err := e.executeInstruction(ctx, req, execCtx, eng, spec, session, instruction, current.Loop, execState, reuseMode)
		control.LastOutcome = outcome
		session = nextSession
		if err != nil {
			return control, session, err
		}
		nextID, failed := e.graphTransition(*current, outcome, req.ContinueOnError)
		if failed != nil {
			lastFailure = failed
		}
		if nextID == "" {
			break
		}
		if path.loopBody && (nextID == actions.LoopBreakTarget || nextID == actions.LoopContinueTarget) {
			control.Break = nextID == actions.LoopBreakTarget
			break
		}
		current = path.nodes[nextID]
		if current == nil {
			return control, session, fmt.Errorf("graph references missing node %s", nextID)
		}
	}
	return control, session, lastFailure
}

// A driver can report a failed action without a transport error. Both the
// main graph and loop bodies must stop there unless there is an authored
// recovery edge or continuation policy. Taking a recovery edge by itself
// does not turn the original failure into a successful run.
func (e *SimpleExecutor) graphTransition(step contracts.PlanStep, outcome contracts.StepOutcome, defaultContinue *bool) (string, error) {
	next := e.nextNodeID(step, outcome)
	if outcome.Success {
		if IsPlanStepActionType(step, basactions.ActionType_ACTION_TYPE_CONDITIONAL) && outcome.Condition == nil {
			return "", fmt.Errorf("step %d failed: conditional returned no boolean result", outcome.StepIndex)
		}
		return next, nil
	}
	instruction := planStepToInstruction(step)
	if shouldContinueOnError(instruction, defaultContinue) {
		if next == "" && !IsPlanStepActionType(step, basactions.ActionType_ACTION_TYPE_CONDITIONAL) {
			next = findEdgeTarget(step.Outgoing, []string{""})
		}
		return next, nil
	}
	if enabled, explicit := nodeContinueOnError(instruction); explicit && !enabled {
		next = ""
	}
	return next, fmt.Errorf("step %d failed: %s", outcome.StepIndex, e.failureMessage(outcome))
}

// executeInstruction owns one visit, whether authored as a graph or supplied
// as a sequence of direct browser actions. Traversal belongs to the caller.
func (e *SimpleExecutor) executeInstruction(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, instruction contracts.CompiledInstruction, loop *contracts.PlanGraph, execState *state.ExecutionState, reuseMode engine.SessionReuseMode) (contracts.StepOutcome, engine.EngineSession, error) {
	if ctx.Err() != nil {
		outcome, err := e.recordTerminatedStep(ctx, req, instruction, ctx.Err())
		return outcome, session, err
	}
	// A loop source is a typed store reference and its condition must be
	// read on each visit. Eager string interpolation would freeze both.
	if IsActionType(instruction, basactions.ActionType_ACTION_TYPE_LOOP) {
		step := instructionStep(instruction)
		step.Loop = loop
		return e.executeLoop(ctx, req, execCtx, eng, spec, session, step, execState, reuseMode)
	}
	instruction, err := state.NewInterpolator(execState).ResolveInstruction(instruction)
	if err != nil {
		return contracts.StepOutcome{}, session, err
	}
	if IsActionType(instruction, basactions.ActionType_ACTION_TYPE_SUBFLOW) {
		return e.executeSubflow(ctx, req, execCtx, eng, spec, session, instructionStep(instruction), execState, reuseMode)
	}
	if session == nil {
		session, err = eng.StartSession(ctx, spec)
		if err != nil {
			return contracts.StepOutcome{}, session, fmt.Errorf("start session: %w", err)
		}
	}
	if isWorkflowStateAction(instruction.Action) {
		outcome, err := e.executeWorkflowStateAction(ctx, req, instruction, execState)
		return outcome, session, err
	}
	instruction, err = rewriteAppTargetScenarioNavigation(instruction, spec.AppTarget)
	if err != nil {
		return contracts.StepOutcome{}, session, err
	}
	stepIndex := instruction.Index

	session, err = e.ensureNavigation(ctx, req, execCtx, eng, spec, session, instruction.NodeID, InstructionStepType(instruction))
	if err != nil {
		return contracts.StepOutcome{}, session, err
	}

	stepCtx, cancel := context.WithCancel(ctx)
	startedAt := time.Now().UTC()
	attempt := 1

	e.emitEvent(stepCtx, req, contracts.EventKindStepStarted, &stepIndex, &attempt, map[string]any{
		"node_id":   instruction.NodeID,
		"step_type": InstructionStepType(instruction),
	})

	stopHeartbeat := e.startHeartbeat(stepCtx, req, instruction.Index, attempt, startedAt)

	outcome, runErr := e.runWithRetries(stepCtx, req, session, instruction)
	if stopHeartbeat != nil {
		stopHeartbeat()
	}
	cancel()

	normalized := e.normalizeOutcome(req.Plan, instruction, attempt, startedAt, outcome, runErr)
	if req.EphemeralInputs && !normalized.Success {
		normalized = privateTranscript(normalized)
		if runErr != nil {
			runErr = privateStepError{runErr}
		}
	}
	if !normalized.Success {
		fields := logrus.Fields{
			"execution_id": normalized.ExecutionID,
			"node_id":      normalized.NodeID,
			"step_index":   normalized.StepIndex,
			"step_type":    normalized.StepType,
			"attempt":      normalized.Attempt,
			"duration_ms":  normalized.DurationMs,
		}
		if normalized.UsedSelector != "" {
			fields["used_selector"] = normalized.UsedSelector
		}
		if normalized.SelectorMatchCount > 0 {
			fields["selector_match_count"] = normalized.SelectorMatchCount
		}
		if normalized.Failure != nil {
			fields["failure_kind"] = normalized.Failure.Kind
			fields["failure_code"] = normalized.Failure.Code
			fields["failure_message"] = normalized.Failure.Message
			fields["failure_retryable"] = normalized.Failure.Retryable
			fields["failure_fatal"] = normalized.Failure.Fatal
		}
		logrus.WithFields(fields).Warn("Step failed")
	}

	if normalized.Success {
		storeActionResult(instruction.Action, normalized.ExtractedData, execState)
	}

	if recordErr := e.recordOutcome(ctx, req, normalized, execState); recordErr != nil {
		return normalized, session, errors.Join(runErr, recordErr)
	}

	if isNavigateInstruction(instruction) {
		if normalized.Success {
			markNavigation(execCtx.navigation)
		} else {
			recordFailedNavigate(execCtx.navigation, instruction, e.failureMessage(normalized))
		}
	}

	if decideLifecycle(reuseMode, betweenSteps, session != nil).ResetNavigation {
		resetNavigation(execCtx.navigation)
	}

	// Check if we should continue despite the error
	if runErr != nil {
		if shouldContinueOnError(instruction, req.ContinueOnError) {
			// Log the error but continue execution
			logrus.WithFields(logrus.Fields{
				"step_index": instruction.Index,
				"node_id":    instruction.NodeID,
				"error":      runErr,
			}).Warn("Step failed but continue_on_error is enabled, continuing execution")
			// Return normalized (with failure info) but no error to allow continuation
			return normalized, session, nil
		}
		return normalized, session, runErr
	}

	return normalized, session, nil
}

func (e *SimpleExecutor) executeSubflow(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, step contracts.PlanStep, execState *state.ExecutionState, reuseMode engine.SessionReuseMode) (contracts.StepOutcome, engine.EngineSession, error) {
	stepCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	startedAt := time.Now().UTC()
	attempt := 1
	stepIndex := step.Index
	stepTypeStr := PlanStepType(step)

	e.emitEvent(stepCtx, req, contracts.EventKindStepStarted, &stepIndex, &attempt, map[string]any{
		"node_id":   step.NodeID,
		"step_type": stepTypeStr,
	})
	stopHeartbeat := e.startHeartbeat(stepCtx, req, stepIndex, attempt, startedAt)

	outcome := contracts.StepOutcome{
		SchemaVersion:  contracts.StepOutcomeSchemaVersion,
		PayloadVersion: contracts.PayloadVersion,
		ExecutionID:    req.Plan.ExecutionID,
		StepIndex:      step.Index,
		Attempt:        attempt,
		NodeID:         step.NodeID,
		StepType:       stepTypeStr,
		Success:        true,
		StartedAt:      startedAt,
	}

	updatedSession, runErr := e.runSubflow(stepCtx, req, execCtx, eng, spec, session, step, execState, reuseMode)

	if stopHeartbeat != nil {
		stopHeartbeat()
	}

	normalized := e.normalizeOutcome(req.Plan, planStepToInstruction(step), attempt, startedAt, outcome, runErr)

	return normalized, updatedSession, errors.Join(runErr, e.recordOutcome(ctx, req, normalized, execState))
}

func (e *SimpleExecutor) runSubflow(ctx context.Context, req Request, execCtx executionContext, eng engine.AutomationEngine, spec engine.SessionSpec, session engine.EngineSession, step contracts.PlanStep, execState *state.ExecutionState, reuseMode engine.SessionReuseMode) (engine.EngineSession, error) {
	fields := logrus.Fields{
		"execution_id":  req.Plan.ExecutionID,
		"node_id":       step.NodeID,
		"current_depth": len(execCtx.callStack),
		"max_depth":     execCtx.maxDepth,
	}
	if deadline, ok := ctx.Deadline(); ok {
		fields["deadline"] = deadline
		fields["time_remaining"] = time.Until(deadline).String()
	}
	logrus.WithFields(fields).Debug("Entering subflow")

	if execCtx.maxDepth > 0 && len(execCtx.callStack) >= execCtx.maxDepth {
		return session, fmt.Errorf("subflow depth exceeded (max %d)", execCtx.maxDepth)
	}

	specData, err := parseSubflowSpec(step)
	if err != nil {
		return session, err
	}
	logrus.WithFields(logrus.Fields{
		"execution_id": req.Plan.ExecutionID,
		"node_id":      step.NodeID,
	}).Debug("Parsed subflow spec")

	// Detect reference loops.
	if specData.workflowID != nil {
		for _, id := range execCtx.callStack {
			if id == *specData.workflowID {
				return session, fmt.Errorf("subflow recursion detected for workflow %s", specData.workflowID.String())
			}
		}
	}

	childWorkflow, childWorkflowID, err := resolveSubflowWorkflow(ctx, req, specData)
	if err != nil {
		logrus.WithFields(logrus.Fields{
			"execution_id": req.Plan.ExecutionID,
			"node_id":      step.NodeID,
			"error":        err.Error(),
		}).Debug("Failed to resolve subflow workflow")
		return session, err
	}
	logrus.WithFields(logrus.Fields{
		"execution_id":      req.Plan.ExecutionID,
		"node_id":           step.NodeID,
		"child_workflow_id": childWorkflowID,
	}).Debug("Resolved subflow workflow")

	// Debug: Log workflow details before compilation
	logrus.WithFields(logrus.Fields{
		"execution_id":        req.Plan.ExecutionID,
		"child_workflow_id":   childWorkflowID,
		"has_flow_definition": childWorkflow.GetFlowDefinition() != nil,
		"workflow_name":       childWorkflow.GetName(),
	}).Debug("About to compile subflow")

	childPlan, err := autocompiler.Compile(ctx, childWorkflow, autocompiler.Options{
		ExecutionID: req.Plan.ExecutionID, ProjectRoot: req.ProjectRoot,
		DeferScenarioURLResolution: spec.AppTarget != nil,
	})
	if err != nil {
		logrus.WithFields(logrus.Fields{
			"execution_id":      req.Plan.ExecutionID,
			"child_workflow_id": childWorkflowID,
			"error":             err.Error(),
		}).Debug("Failed to compile subflow")
		return session, fmt.Errorf("compile subflow %s: %w", childWorkflowID.String(), err)
	}
	logrus.WithFields(logrus.Fields{
		"execution_id":      req.Plan.ExecutionID,
		"child_workflow_id": childWorkflowID,
		"step_count":        len(childPlan.Instructions),
	}).Debug("Compiled subflow plan")

	rebasePlanIndices(&childPlan, execState.ReservePlan(childPlan))
	childState := execState.Subflow(specData.params)

	childReq := req
	childReq.Plan = childPlan
	if childReq.rootRecordingPlan == nil {
		childReq.rootRecordingPlan = &req.Plan
	}
	childReq.SubflowStack = append(append([]uuid.UUID{}, execCtx.callStack...), childWorkflowID)
	childReq.EngineCaps = &execCtx.caps

	childCtx := execCtx
	childCtx.callStack = childReq.SubflowStack

	logrus.WithFields(logrus.Fields{
		"execution_id":      req.Plan.ExecutionID,
		"child_workflow_id": childWorkflowID,
	}).Debug("Executing subflow plan recursively")

	updatedSession, err := e.runPlan(ctx, childReq, childCtx, eng, spec, session, childState, reuseMode)

	logFields := logrus.Fields{
		"execution_id":      req.Plan.ExecutionID,
		"child_workflow_id": childWorkflowID,
		"success":           err == nil,
	}
	if err != nil {
		logFields["error"] = err.Error()
	}
	logrus.WithFields(logFields).Debug("Subflow execution completed")

	// Merge only @store/ back from child to parent (params and env are not propagated)
	execState.MergeSubflowStore(childState)
	return updatedSession, err
}

// Workflow variables are owned by the executor, not the browser session.
func isWorkflowStateAction(action *basactions.ActionDefinition) bool {
	return action.GetType() == basactions.ActionType_ACTION_TYPE_SET_VARIABLE ||
		(action.GetType() == basactions.ActionType_ACTION_TYPE_CONDITIONAL &&
			action.GetConditional().GetConditionType() == basactions.ConditionalType_CONDITIONAL_TYPE_VARIABLE)
}

// executeWorkflowStateAction shares ordinary outcome/event/checkpoint ownership
// for mutations and predicates over the same execution store.
func (e *SimpleExecutor) executeWorkflowStateAction(ctx context.Context, req Request, instruction contracts.CompiledInstruction, execState *state.ExecutionState) (contracts.StepOutcome, error) {
	startedAt := time.Now().UTC()
	attempt := 1
	outcome := contracts.StepOutcome{Success: true}
	var runErr error
	if IsActionType(instruction, basactions.ActionType_ACTION_TYPE_SET_VARIABLE) {
		params := instruction.Action.GetSetVariable()
		name := strings.TrimSpace(params.GetName())
		if name == "" {
			runErr = fmt.Errorf("set_variable node %s requires a name", instruction.NodeID)
		} else {
			valueType := strings.TrimPrefix(strings.ToLower(params.GetValueType().String()), "set_variable_value_type_")
			execState.Set(name, state.NormalizeVariableValue(contracts.JsonValueToAny(params.GetValue()), valueType))
		}
	} else {
		outcome.Condition, runErr = evaluateVariableCondition(instruction.Action.GetConditional(), execState)
	}
	if runErr != nil {
		outcome.Failure = &contracts.StepFailure{Kind: contracts.FailureKindOrchestration, Code: "INVALID_WORKFLOW_STATE_ACTION", Message: runErr.Error(), Retryable: false}
	}
	outcome = e.normalizeOutcome(req.Plan, instruction, attempt, startedAt, outcome, runErr)
	if err := e.recordOutcome(ctx, req, outcome, execState); err != nil {
		return outcome, errors.Join(runErr, err)
	}
	if shouldContinueOnError(instruction, req.ContinueOnError) {
		runErr = nil
	}
	return outcome, runErr
}

func evaluateVariableCondition(params *basactions.ConditionalParams, execState *state.ExecutionState) (*contracts.ConditionOutcome, error) {
	name := strings.TrimSpace(params.GetVariable())
	actual, found := execState.Get(name)
	if name == "" || !found {
		return nil, fmt.Errorf("conditional variable %q is not defined", name)
	}
	operator := params.GetOperator()
	if params.Operator == nil {
		operator = basactions.ConditionalOperator_CONDITIONAL_OPERATOR_EQUALS
	}
	if operator < basactions.ConditionalOperator_CONDITIONAL_OPERATOR_EQUALS || operator > basactions.ConditionalOperator_CONDITIONAL_OPERATOR_LTE {
		return nil, fmt.Errorf("unsupported conditional operator %d", operator)
	}
	expected := contracts.JsonValueToAny(params.GetValue())
	if operator >= basactions.ConditionalOperator_CONDITIONAL_OPERATOR_GT {
		_, actualNumeric := state.ToFloat(actual)
		_, expectedNumeric := state.ToFloat(expected)
		if !actualNumeric || !expectedNumeric {
			return nil, fmt.Errorf("conditional numeric comparison requires numeric values")
		}
	}
	op := strings.ToLower(strings.TrimPrefix(operator.String(), "CONDITIONAL_OPERATOR_"))
	return &contracts.ConditionOutcome{
		Type: "variable", Variable: name, Operator: op, Actual: actual, Expected: expected,
		Negated: params.GetNegate(), Outcome: state.CompareValues(actual, expected, op) != params.GetNegate(),
	}, nil
}

type subflowSpec struct {
	workflowID      *uuid.UUID
	workflowVersion *int
	workflowPath    string
	params          map[string]any
}

func parseSubflowSpec(step contracts.PlanStep) (subflowSpec, error) {
	spec := subflowSpec{}
	sub := step.Action.GetSubflow()
	if sub == nil {
		return spec, fmt.Errorf("subflow %s is missing typed subflow parameters", step.NodeID)
	}
	if idStr := strings.TrimSpace(sub.GetWorkflowId()); idStr != "" {
		parsed, err := uuid.Parse(idStr)
		if err != nil {
			return spec, fmt.Errorf("subflow %s has invalid workflow_id: %w", step.NodeID, err)
		}
		spec.workflowID = &parsed
	}
	spec.workflowPath = strings.TrimSpace(sub.GetWorkflowPath())
	if version := sub.GetWorkflowVersion(); version > 0 {
		converted := int(version)
		spec.workflowVersion = &converted
	}
	spec.params = contracts.JsonValueMapToAny(sub.GetArgs())
	if spec.workflowID == nil && spec.workflowPath == "" {
		return spec, fmt.Errorf("subflow %s must define workflow_id or workflow_path", step.NodeID)
	}
	return spec, nil
}

func resolveSubflowWorkflow(ctx context.Context, req Request, spec subflowSpec) (*basapi.WorkflowSummary, uuid.UUID, error) {
	if spec.workflowID != nil {
		if req.WorkflowResolver == nil {
			return nil, uuid.Nil, fmt.Errorf("subflow requires workflow resolver to fetch %s", spec.workflowID.String())
		}
		var wf *basapi.WorkflowSummary
		var err error
		if spec.workflowVersion != nil {
			wf, err = req.WorkflowResolver.GetWorkflowVersion(ctx, *spec.workflowID, *spec.workflowVersion)
		} else {
			wf, err = req.WorkflowResolver.GetWorkflow(ctx, *spec.workflowID)
		}
		if err != nil {
			return nil, uuid.Nil, err
		}
		workflowID, _ := uuid.Parse(wf.GetId())
		return wf, workflowID, nil
	}

	if spec.workflowPath != "" {
		if req.WorkflowResolver == nil {
			return nil, uuid.Nil, fmt.Errorf("subflow requires workflow resolver to fetch %q", spec.workflowPath)
		}
		wf, err := req.WorkflowResolver.GetWorkflowByProjectPath(ctx, req.Plan.WorkflowID, spec.workflowPath, req.ProjectRoot)
		if err != nil {
			return nil, uuid.Nil, err
		}
		workflowID, _ := uuid.Parse(wf.GetId())
		return wf, workflowID, nil
	}

	return nil, uuid.Nil, fmt.Errorf("subflow must define workflow_id or workflow_path")
}

func rebasePlanIndices(plan *contracts.ExecutionPlan, base int) {
	if plan == nil || base == 0 {
		return
	}
	for i := range plan.Instructions {
		plan.Instructions[i].Index += base
	}
	if plan.Graph != nil {
		for i := range plan.Graph.Steps {
			plan.Graph.Steps[i].Index += base
		}
	}
}
