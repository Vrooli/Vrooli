package executor

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/enginemocks"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestLoopBindsTypedInputs(t *testing.T) {
	foreach := actions.LoopType_LOOP_TYPE_FOREACH
	while := actions.LoopType_LOOP_TYPE_WHILE
	expression := actions.LoopConditionType_LOOP_CONDITION_TYPE_EXPRESSION
	for _, tc := range []struct {
		name    string
		loop    *actions.LoopParams
		value   string
		exit    string
		want    []string
		invalid bool
	}{
		{name: "bare store key", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("list")}, value: "${loop.item}", want: []string{"one", "two"}},
		{name: "documented source and custom names", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("${list}"), ItemVariable: proto.String("row"), IndexVariable: proto.String("n")}, value: "${n} ${row}", want: []string{"0 one", "1 two"}},
		{name: "namespaced objects and default variable", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("${@params/rows}")}, value: "${@store/loop.index} ${loop.item.name}", want: []string{"0 Amy", "1 Ben"}},
		{name: "empty list", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("empty")}},
		{name: "undefined source", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("absent")}, invalid: true},
		{name: "non-array", loop: &actions.LoopParams{LoopType: foreach, ArraySource: proto.String("count")}, invalid: true},
		{name: "fresh while expression", loop: &actions.LoopParams{LoopType: while, Condition: &actions.LoopCondition{Type: expression, Expression: proto.String("${count} < ${@params/limit}")}, MaxIterations: proto.Int32(4)}, value: "${count}", want: []string{"0", "1"}},
		{name: "fresh while boolean", loop: &actions.LoopParams{LoopType: while, Condition: &actions.LoopCondition{Type: actions.LoopConditionType_LOOP_CONDITION_TYPE_VARIABLE, Variable: proto.String("more"), Operator: actions.LoopConditionOperator_LOOP_CONDITION_OPERATOR_TRUTHY.Enum()}, MaxIterations: proto.Int32(4)}, value: "${count}", want: []string{"0", "1"}},
		{name: "unsupported expression", loop: &actions.LoopParams{LoopType: while, Condition: &actions.LoopCondition{Type: expression, Expression: proto.String("unrecognized()")}}, invalid: true},
		{name: "break records actual iterations", loop: &actions.LoopParams{LoopType: actions.LoopType_LOOP_TYPE_REPEAT, Count: proto.Int32(10)}, exit: "loopBreak", value: "${count}", want: []string{"0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exit := tc.exit
			if exit == "" {
				exit = "loopContinue"
			}
			flow := &workflows.WorkflowDefinitionV2{
				Nodes: []*workflows.WorkflowNodeV2{
					{Id: "for", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_LOOP, Params: &actions.ActionDefinition_Loop{Loop: tc.loop}}},
					{Id: "body", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: &actions.InputParams{Selector: "#entry", Value: tc.value}}}},
				},
				Edges: []*workflows.WorkflowEdgeV2{
					{Source: "for", Target: "body", SourceHandle: proto.String("loopBody")},
					{Source: "body", Target: "for", TargetHandle: proto.String(exit)},
				},
			}
			plan, err := compiler.Compile(t.Context(), &api.WorkflowSummary{Id: uuid.NewString(), Name: "typed loop", FlowDefinition: flow}, compiler.Options{ExecutionID: uuid.New()})
			require.NoError(t, err)
			bindings := state.New(map[string]any{"count": 0, "more": true, "list": []string{"one", "two"}, "empty": []any{}}, map[string]any{"rows": []any{map[string]any{"name": "Amy"}, map[string]any{"name": "Ben"}}, "limit": 2}, nil)
			var seen []string
			session := &enginemocks.Session{RunFunc: func(_ context.Context, input contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				seen = append(seen, input.Action.GetInput().GetValue())
				bindings.Set("count", len(seen))
				bindings.Set("more", len(seen) < 2)
				return contracts.StepOutcome{Success: true}, nil
			}}
			current := executionContext{navigation: &navigationState{hasNavigated: true}}
			req := Request{Plan: plan, Recorder: &stubExecutionWriter{}}
			step := plan.Graph.Steps[0]
			outcome, _, err := NewSimpleExecutor(nil).executeInstruction(t.Context(), req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, planStepToInstruction(step), step.Loop, bindings, engine.ReuseModeReuse)
			require.Equal(t, tc.want, seen)
			if tc.invalid {
				require.Error(t, err)
				require.False(t, outcome.Success)
				return
			}
			require.NoError(t, err)
			require.True(t, outcome.Success)
			require.Equal(t, strconv.Itoa(len(seen)), outcome.Notes["iterations"])
		})
	}
}

func TestLoopHonorsTotalAndIterationDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name             string
		total, iteration int32
	}{
		{"iteration", 5000, 50},
		{"total", 50, 5000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &contracts.PlanGraph{Steps: []contracts.PlanStep{{Index: 1, NodeID: "body", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{Wait: &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#ready"}}}}}}}
			step := contracts.PlanStep{NodeID: "loop", Loop: body, Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_LOOP, Params: &actions.ActionDefinition_Loop{Loop: &actions.LoopParams{LoopType: actions.LoopType_LOOP_TYPE_REPEAT, Count: proto.Int32(4), IterationTimeoutMs: &tc.iteration, TotalTimeoutMs: &tc.total}}}}
			visits := 0
			session := &enginemocks.Session{RunFunc: func(ctx context.Context, _ contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				visits++
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 50*time.Millisecond)
				<-ctx.Done()
				return contracts.StepOutcome{}, ctx.Err()
			}}
			req := Request{Plan: contracts.ExecutionPlan{ExecutionID: uuid.New()}, Recorder: &stubExecutionWriter{}}
			current := executionContext{navigation: &navigationState{hasNavigated: true}}
			outcome, returned, err := NewSimpleExecutor(nil).executeLoop(t.Context(), req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, step, state.NewFromStore(nil), engine.ReuseModeReuse)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.Same(t, session, returned)
			require.Equal(t, 1, visits)
			require.False(t, outcome.Success)
			require.Equal(t, "0", outcome.Notes["iterations"])
		})
	}
}

type checkpointRecorder struct {
	*executionwriter.FileWriter
	nodes []string
}

func (w *checkpointRecorder) RecordCheckpoint(ctx context.Context, check executionwriter.Checkpoint) error {
	w.nodes = append(w.nodes, check.NodeID)
	return w.FileWriter.RecordCheckpoint(ctx, check)
}

// The durable writer keys timeline entries by (run, step, attempt). Every
// visit to a loop body is a separate invocation, not a retry of its owner.
func TestLoopEvidenceKeepsEveryVisitAndCheckpointsOnlyTheOuterStep(t *testing.T) {
	body := &contracts.PlanGraph{Steps: []contracts.PlanStep{{Index: 0, NodeID: "visit", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#button"}}}}}}
	owner := contracts.PlanStep{NodeID: "loop", Index: 0, Loop: body, Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_LOOP, Params: &actions.ActionDefinition_Loop{Loop: &actions.LoopParams{LoopType: actions.LoopType_LOOP_TYPE_REPEAT, Count: proto.Int32(2)}}}}
	plan := contracts.ExecutionPlan{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{owner}}}
	dir := t.TempDir()
	recorder := &checkpointRecorder{FileWriter: executionwriter.NewFileWriter(nil, nil, nil, executionwriter.NewStaticRoot(dir))}
	req := Request{Plan: plan, Recorder: recorder}
	session := &enginemocks.Session{RunFunc: func(_ context.Context, _ contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		return contracts.StepOutcome{Success: true}, nil
	}}
	current := executionContext{navigation: &navigationState{hasNavigated: true}}
	store := state.NewFromStore(nil)
	store.ReservePlan(plan)
	_, err := NewSimpleExecutor(nil).runPlan(t.Context(), req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, store, engine.ReuseModeReuse)
	require.NoError(t, err)
	dir = filepath.Join(dir, plan.ExecutionID.String())
	raw, err := os.ReadFile(filepath.Join(dir, "timeline.proto.json"))
	require.NoError(t, err)
	var result timeline.ExecutionTimeline
	require.NoError(t, protojson.Unmarshal(raw, &result))
	require.Len(t, result.Entries, 3)
	ids := map[string]bool{}
	for _, entry := range result.Entries {
		require.False(t, ids[entry.GetId()], "two invocations share one evidence ID")
		ids[entry.GetId()] = true
	}
	require.Equal(t, 0, body.Steps[0].Index, "mutated the authored loop body")
	snapshot, err := executionwriter.ReadCheckpoint(filepath.Join(dir, "result.json"), plan.ExecutionID, plan.WorkflowID)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	require.Equal(t, []string{"loop"}, recorder.nodes)
	require.Equal(t, "loop", snapshot.NodeID)
	require.Equal(t, 0, snapshot.LastStepIndex)
}
