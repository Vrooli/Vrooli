package executor

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	authored "github.com/vrooli/api-core/workflows"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/enginemocks"
	"google.golang.org/protobuf/proto"
)

// A failed precondition is a normal driver outcome, not necessarily a Go
// error. Exercise the compiler and both graph runners with a guarded click.
func TestGraphFailedGuardRoutesOnlyAuthorizedSteps(t *testing.T) {
	for _, tc := range []struct {
		name          string
		node, request *bool
		recovery      bool
		calls         []string
		failed        bool
	}{
		{name: "default stop", calls: []string{"guard"}, failed: true},
		{name: "workflow stop", request: proto.Bool(false), calls: []string{"guard"}, failed: true},
		{name: "workflow continue", request: proto.Bool(true), calls: []string{"guard", "click"}},
		{name: "step continue overrides workflow", node: proto.Bool(true), request: proto.Bool(false), calls: []string{"guard", "click"}},
		{name: "step stop overrides workflow", node: proto.Bool(false), request: proto.Bool(true), calls: []string{"guard"}, failed: true},
		{name: "explicit failure edge", recovery: true, calls: []string{"guard", "recover"}, failed: true},
		{name: "explicit handled failure", recovery: true, node: proto.Bool(true), calls: []string{"guard", "recover"}},
		{name: "explicit stop takes precedence", recovery: true, node: proto.Bool(false), calls: []string{"guard"}, failed: true},
	} {
		for _, mode := range []string{"graph", "loop", "repeat"} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				flow := &workflows.WorkflowDefinitionV2{
					Nodes: []*workflows.WorkflowNodeV2{
						{Id: "guard", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{Wait: &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#available"}}}}},
						{Id: "click", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#submit"}}}},
					},
					Edges: []*workflows.WorkflowEdgeV2{{Id: "continue", Source: "guard", Target: "click"}},
				}
				if tc.node != nil {
					flow.Nodes[0].ExecutionSettings = &workflows.NodeExecutionSettings{ContinueOnError: tc.node}
				}
				if tc.recovery {
					flow.Nodes = append(flow.Nodes, &workflows.WorkflowNodeV2{Id: "recover", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{Wait: &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#message"}}}}})
					flow.Edges = append(flow.Edges, &workflows.WorkflowEdgeV2{Id: "recover-edge", Source: "guard", Target: "recover", Label: proto.String("failure")})
				}
				ctx := context.Background()
				plan, err := compiler.Compile(ctx, &api.WorkflowSummary{Id: uuid.NewString(), Name: "guarded action", FlowDefinition: flow}, compiler.Options{ExecutionID: uuid.New()})
				require.NoError(t, err)
				var seen []string
				session := &enginemocks.Session{RunFunc: func(_ context.Context, input contracts.CompiledInstruction) (contracts.StepOutcome, error) {
					seen = append(seen, input.NodeID)
					if input.NodeID == "guard" {
						return contracts.StepOutcome{Success: false, Failure: &contracts.StepFailure{Code: "timeout", Message: "element absent"}}, nil
					}
					return contracts.StepOutcome{Success: true}, nil
				}}
				eng := &failingAutomationEngine{session: session}
				req := Request{Plan: plan, Recorder: &stubExecutionWriter{}, ContinueOnError: tc.request}
				exec := NewSimpleExecutor(nil)
				current := executionContext{navigation: &navigationState{hasNavigated: true}}
				want := tc.calls
				switch mode {
				case "repeat":
					wrapper := contracts.PlanStep{
						NodeID: "repeat", Loop: plan.Graph,
						Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_LOOP, Params: &actions.ActionDefinition_Loop{Loop: &actions.LoopParams{LoopType: actions.LoopType_LOOP_TYPE_REPEAT, Count: proto.Int32(2)}}},
					}
					_, _, err = exec.executeLoop(ctx, req, current, eng, engine.SessionSpec{}, nil, wrapper, state.NewFromStore(nil), engine.ReuseModeReuse)
					if !tc.failed {
						want = append(append([]string{}, tc.calls...), tc.calls...)
					}
				case "loop":
					_, _, err = exec.executeGraph(ctx, req, current, eng, engine.SessionSpec{}, nil, state.NewFromStore(nil), engine.ReuseModeReuse, indexGraph(plan.Graph, true))
				default:
					_, _, err = exec.executeGraph(ctx, req, current, eng, engine.SessionSpec{}, nil, state.NewFromStore(nil), engine.ReuseModeReuse, indexGraph(plan.Graph, false))
				}
				require.Equal(t, want, seen, "a failed guard must not fall through to an unintended side effect")
				if tc.failed {
					require.ErrorContains(t, err, "element absent")
				} else {
					require.NoError(t, err)
				}
			})
		}
	}
}

func TestGraphNeverInventsSuccessOrRecovery(t *testing.T) {
	exec := NewSimpleExecutor(nil)
	failure := contracts.StepOutcome{Failure: &contracts.StepFailure{Message: "guard failed"}}
	step := contracts.PlanStep{Outgoing: []contracts.PlanEdge{{Condition: "success", Target: "effect"}}}
	target, err := exec.graphTransition(step, failure, proto.Bool(true))
	require.NoError(t, err)
	require.Empty(t, target, "continuation cannot take a success-only edge")
	step.Outgoing = []contracts.PlanEdge{{Condition: "failure", Target: "recover"}}
	target, err = exec.graphTransition(step, contracts.StepOutcome{Success: true}, nil)
	require.NoError(t, err)
	require.Empty(t, target, "success must not enter the only error handler")
	step.Action = &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CONDITIONAL}
	step.Outgoing = []contracts.PlanEdge{{Condition: "true", Target: "truth"}, {Condition: "false", Target: "opposite"}}
	target, err = exec.graphTransition(step, failure, proto.Bool(true))
	require.NoError(t, err)
	require.Empty(t, target, "an unsuccessful conditional cannot invent a boolean")
}

// The visual editor can wire either true or false as its primary path.
// Compilation must preserve the authored labels regardless of edge order.
func TestGraphFollowsAuthoredCondition(t *testing.T) {
	ctx := context.Background()
	branch := &actions.ActionDefinition{
		Type: actions.ActionType_ACTION_TYPE_CONDITIONAL,
		Params: &actions.ActionDefinition_Conditional{Conditional: &actions.ConditionalParams{
			ConditionType: actions.ConditionalType_CONDITIONAL_TYPE_ELEMENT, Selector: proto.String("#ready"),
		}},
	}
	click := func(id string) *workflows.WorkflowNodeV2 {
		return &workflows.WorkflowNodeV2{Id: id, Action: &actions.ActionDefinition{
			Type:   actions.ActionType_ACTION_TYPE_CLICK,
			Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#" + id}},
		}}
	}
	flow := &workflows.WorkflowDefinitionV2{
		Nodes: []*workflows.WorkflowNodeV2{{Id: "condition", Action: branch}, click("yes"), click("no")},
		Edges: []*workflows.WorkflowEdgeV2{
			{Id: "negative", Source: "condition", Target: "no", Label: proto.String("false")},
			{Id: "positive", Source: "condition", Target: "yes", Label: proto.String("true")},
		},
	}
	plan, err := compiler.Compile(ctx, &api.WorkflowSummary{Id: uuid.NewString(), Name: "authored branch", FlowDefinition: flow}, compiler.Options{ExecutionID: uuid.New()})
	require.NoError(t, err)
	for _, tc := range []struct {
		result bool
		want   string
	}{{true, "yes"}, {false, "no"}} {
		t.Run(tc.want, func(t *testing.T) {
			var seen []string
			session := &enginemocks.Session{RunFunc: func(_ context.Context, input contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				seen = append(seen, input.NodeID)
				if input.NodeID == "condition" {
					return contracts.StepOutcome{Success: true, Condition: &contracts.ConditionOutcome{Outcome: tc.result}}, nil
				}
				return contracts.StepOutcome{Success: true}, nil
			}}
			current := executionContext{navigation: &navigationState{hasNavigated: true}}
			req := Request{Plan: plan, Recorder: &stubExecutionWriter{}}
			_, _, runErr := NewSimpleExecutor(nil).executeGraph(ctx, req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, state.NewFromStore(nil), engine.ReuseModeReuse, indexGraph(plan.Graph, false))
			require.NoError(t, runErr)
			require.Equal(t, []string{"condition", tc.want}, seen)
		})
	}
}

// Only the original document can distinguish an omitted sequence from an
// explicitly empty graph. Once a program is typed, missing connections must
// never be guessed from array order, even if the next action looks harmless.
func TestGraphCanonicalSequenceRequiresAuthoredIntent(t *testing.T) {
	const nodes = `"nodes":[
        {"id":"visible","action":{"type":"ACTION_TYPE_WAIT","wait":{"selector":"#ready"}}},
        {"id":"submit","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#submit"}}},
        {"id":"receipt","action":{"type":"ACTION_TYPE_WAIT","wait":{"selector":"#done"}}}
    ]`
	for _, tc := range []struct {
		name, edges                    string
		typedDisconnected, failedGuard bool
		calls                          []string
	}{
		{name: "legacy ordered list", calls: []string{"visible", "submit", "receipt"}},
		{name: "legacy guard fails", failedGuard: true, calls: []string{"visible"}},
		{name: "empty edges are intentional", edges: `,"edges":[]`},
		{name: "partial edges cannot infer submit", edges: `,"edges":[{"source":"visible","target":"receipt"}]`},
		{name: "generated message has no raw omission", typedDisconnected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			session := &enginemocks.Session{RunFunc: func(_ context.Context, input contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				seen = append(seen, input.NodeID)
				if tc.failedGuard && input.NodeID == "visible" {
					return contracts.StepOutcome{Failure: &contracts.StepFailure{Code: "timeout", Message: "not ready"}}, nil
				}
				return contracts.StepOutcome{Success: true}, nil
			}}
			run := func() error {
				flow, err := authored.DecodeDefinitionJSON([]byte("{" + nodes + tc.edges + "}"))
				if err != nil {
					return err
				}
				if tc.typedDisconnected {
					flow.Edges = nil
				}
				plan, err := compiler.Compile(t.Context(), &api.WorkflowSummary{Id: uuid.NewString(), Name: "source graph", FlowDefinition: flow}, compiler.Options{ExecutionID: uuid.New()})
				if err != nil {
					return err
				}
				current := executionContext{navigation: &navigationState{hasNavigated: true}}
				req := Request{Plan: plan, Recorder: &stubExecutionWriter{}}
				_, _, err = NewSimpleExecutor(nil).executeGraph(t.Context(), req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, state.NewFromStore(nil), engine.ReuseModeReuse, indexGraph(plan.Graph, false))
				return err
			}
			err := run()
			if tc.calls == nil || tc.failedGuard {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.calls, seen, "no inferred click without an authored ordered list and successful guard")
		})
	}
}

func TestGraphPreservesLoopExitCondition(t *testing.T) {
	for _, tc := range []struct {
		name   string
		handle string
		match  bool
		expect []string
	}{
		{"break immediately", "loopBreak", true, []string{"check", "receipt"}},
		{"break via canonical return", "break", true, []string{"check", "receipt"}},
		{"stored snake-case return", "loop_next", true, []string{"check", "receipt"}},
		{"skip this iteration", "loopContinue", true, []string{"check", "check", "receipt"}},
		{"jump to after loop", "loopAfter", true, []string{"check", "receipt"}},
		{"false branch executes body", "loopBreak", false, []string{"check", "touch", "check", "touch", "receipt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			click := func(id string) *workflows.WorkflowNodeV2 {
				return &workflows.WorkflowNodeV2{Id: id, Action: &actions.ActionDefinition{
					Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#" + id}},
				}}
			}
			flow := &workflows.WorkflowDefinitionV2{
				Nodes: []*workflows.WorkflowNodeV2{
					{Id: "repeat", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_LOOP, Params: &actions.ActionDefinition_Loop{Loop: &actions.LoopParams{
						LoopType: actions.LoopType_LOOP_TYPE_REPEAT, Count: proto.Int32(2),
					}}}},
					{Id: "check", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CONDITIONAL, Params: &actions.ActionDefinition_Conditional{Conditional: &actions.ConditionalParams{
						ConditionType: actions.ConditionalType_CONDITIONAL_TYPE_ELEMENT, Selector: proto.String("#stop"),
					}}}},
					click("touch"), click("receipt"),
				},
				Edges: []*workflows.WorkflowEdgeV2{
					{Source: "repeat", Target: "check", SourceHandle: proto.String("loopBody")},
					{Source: "repeat", Target: "receipt", SourceHandle: proto.String("loopAfter")},
					{Source: "check", Target: "repeat", Label: proto.String("true"), TargetHandle: proto.String(tc.handle)},
					{Source: "check", Target: "touch", Label: proto.String("false")},
					{Source: "touch", Target: "repeat", TargetHandle: proto.String("loopContinue")},
				},
			}
			plan, err := compiler.Compile(ctx, &api.WorkflowSummary{Id: uuid.NewString(), Name: "bounded conditional loop", FlowDefinition: flow}, compiler.Options{ExecutionID: uuid.New()})
			require.NoError(t, err)
			var seen []string
			session := &enginemocks.Session{RunFunc: func(_ context.Context, input contracts.CompiledInstruction) (contracts.StepOutcome, error) {
				seen = append(seen, input.NodeID)
				return contracts.StepOutcome{Success: true, Condition: &contracts.ConditionOutcome{Outcome: tc.match}}, nil
			}}
			current := executionContext{navigation: &navigationState{hasNavigated: true}}
			req := Request{Plan: plan, Recorder: &stubExecutionWriter{}}
			_, _, err = NewSimpleExecutor(nil).executeGraph(ctx, req, current, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, state.NewFromStore(nil), engine.ReuseModeReuse, indexGraph(plan.Graph, false))
			require.NoError(t, err)
			require.Equal(t, tc.expect, seen)
		})
	}
}

func TestGraphConditionalRequiresAnObservedOutcome(t *testing.T) {
	exec := NewSimpleExecutor(nil)
	step := contracts.PlanStep{
		Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CONDITIONAL},
		Outgoing: []contracts.PlanEdge{
			{Condition: "failure", Target: "false-branch"},
			{Condition: "true", Target: "true-branch"},
			{Condition: "error", Target: "exception"},
		},
	}
	next, err := exec.graphTransition(step, contracts.StepOutcome{Success: true}, nil)
	require.Empty(t, next)
	require.ErrorContains(t, err, "no boolean result")
	next, err = exec.graphTransition(step, contracts.StepOutcome{Failure: &contracts.StepFailure{Message: "browser disconnected"}}, nil)
	require.Equal(t, "exception", next)
	require.ErrorContains(t, err, "browser disconnected")
	next, err = exec.graphTransition(step, contracts.StepOutcome{Success: true, Condition: &contracts.ConditionOutcome{Outcome: false}}, nil)
	require.Equal(t, "false-branch", next)
	require.NoError(t, err)
}
