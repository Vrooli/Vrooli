package executor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	compiler "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/events"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/enginemocks"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestExecuteGraphReturnsNewSessionWhenItsFirstStepFails(t *testing.T) {
	t.Parallel()

	session := &enginemocks.Session{RunFunc: func(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		return contracts.StepOutcome{}, assert.AnError
	}}
	executor := NewSimpleExecutor(nil)
	plan := contracts.ExecutionPlan{
		ExecutionID: uuid.New(),
		WorkflowID:  uuid.New(),
		Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{{
			Index:  0,
			NodeID: "failing-navigate",
			Action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
			},
		}}},
	}
	_, returned, err := executor.executeGraph(
		context.Background(),
		Request{Plan: plan, Recorder: &stubExecutionWriter{}},
		executionContext{navigation: &navigationState{}},
		&failingAutomationEngine{session: session},
		engine.SessionSpec{},
		nil,
		state.NewFromStore(nil),
		engine.ReuseModeReuse,
		indexGraph(plan.Graph, false),
	)
	if err == nil {
		t.Fatal("expected first graph step to fail")
	}
	if returned == nil {
		t.Fatal("failed first step discarded the newly created session")
	}
	require.Same(t, session, returned)
}

func TestExecuteGraphCompletesWhenAFailedStepIsConfiguredToContinue(t *testing.T) {
	t.Parallel()

	continueOnError := true
	calls := 0
	session := &enginemocks.Session{RunFunc: func(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		calls++
		if calls == 1 {
			return contracts.StepOutcome{}, assert.AnError
		}
		return contracts.StepOutcome{Success: true}, nil
	}}
	plan := contracts.ExecutionPlan{
		ExecutionID: uuid.New(),
		WorkflowID:  uuid.New(),
		Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{
			{
				Index:    0,
				NodeID:   "recoverable-navigate",
				Context:  map[string]any{"continueOnError": continueOnError},
				Outgoing: []contracts.PlanEdge{{Target: "recovery-step"}},
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
				},
			},
			{
				Index:  1,
				NodeID: "recovery-step",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com/recovered"}},
				},
			},
		}},
	}

	_, returned, err := NewSimpleExecutor(nil).executeGraph(
		context.Background(),
		Request{Plan: plan, Recorder: &stubExecutionWriter{}},
		executionContext{navigation: &navigationState{}},
		&failingAutomationEngine{session: session},
		engine.SessionSpec{},
		nil,
		state.NewFromStore(nil),
		engine.ReuseModeReuse,
		indexGraph(plan.Graph, false),
	)
	require.NoError(t, err)
	require.Same(t, session, returned)
	require.Equal(t, 2, calls, "an explicit continue_on_error=true must allow the next graph node to run")
}

func TestExecuteGraphStopsImmediatelyWhenNodeExplicitlyDisablesContinueOnError(t *testing.T) {
	t.Parallel()

	calls := 0
	session := &enginemocks.Session{RunFunc: func(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		calls++
		return contracts.StepOutcome{Success: false, Failure: &contracts.StepFailure{Code: "assertion_failed", Message: "expected state"}}, nil
	}}
	plan := contracts.ExecutionPlan{
		ExecutionID: uuid.New(),
		WorkflowID:  uuid.New(),
		Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{
			{
				Index:    0,
				NodeID:   "critical-assertion",
				Context:  map[string]any{"continue_on_error": false},
				Outgoing: []contracts.PlanEdge{{Target: "must-not-run"}},
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
				},
			},
			{
				Index:  1,
				NodeID: "must-not-run",
				Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_WAIT},
			},
		}},
	}
	_, returned, err := NewSimpleExecutor(nil).executeGraph(
		context.Background(),
		Request{Plan: plan, Recorder: &stubExecutionWriter{}},
		executionContext{navigation: &navigationState{}},
		&failingAutomationEngine{session: session},
		engine.SessionSpec{},
		nil,
		state.NewFromStore(nil),
		engine.ReuseModeReuse,
		indexGraph(plan.Graph, false),
	)
	require.ErrorContains(t, err, "step 0 failed: expected state")
	require.Same(t, session, returned)
	require.Equal(t, 1, calls, "downstream nodes must not run after explicit continue_on_error=false")
}

func TestExecuteGraphHonorsContinueOnErrorCompiledFromWorkflow(t *testing.T) {
	t.Parallel()

	continueOnError := true
	workflow := &basworkflows.WorkflowDefinitionV2{
		Nodes: []*basworkflows.WorkflowNodeV2{{
			Id: "recoverable-navigate",
			Action: &basactions.ActionDefinition{
				Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{
					Url: "https://example.com",
				}},
			},
			ExecutionSettings: &basworkflows.NodeExecutionSettings{ContinueOnError: &continueOnError},
		}},
	}
	plan, err := compiler.Compile(context.Background(), &basapi.WorkflowSummary{
		Id:             uuid.NewString(),
		Name:           "recoverable-compiled-flow",
		FlowDefinition: workflow,
	}, compiler.Options{ExecutionID: uuid.New()})
	require.NoError(t, err)

	session := &enginemocks.Session{RunFunc: func(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		return contracts.StepOutcome{}, assert.AnError
	}}
	_, returned, err := NewSimpleExecutor(nil).executeGraph(
		context.Background(),
		Request{Plan: plan, Recorder: &stubExecutionWriter{}},
		executionContext{navigation: &navigationState{}},
		&failingAutomationEngine{session: session},
		engine.SessionSpec{},
		nil,
		state.NewFromStore(nil),
		engine.ReuseModeReuse,
		indexGraph(plan.Graph, false),
	)
	require.NoError(t, err)
	require.Same(t, session, returned)
}

func TestExecuteGraphAcceptsPersistedSnakeCaseContinueOnError(t *testing.T) {
	t.Parallel()

	session := &enginemocks.Session{RunFunc: func(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		return contracts.StepOutcome{}, assert.AnError
	}}
	plan := contracts.ExecutionPlan{
		ExecutionID: uuid.New(),
		WorkflowID:  uuid.New(),
		Graph: &contracts.PlanGraph{Steps: []contracts.PlanStep{{
			Index:   0,
			NodeID:  "recoverable-persisted-navigate",
			Context: map[string]any{"continue_on_error": true},
			Action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
			},
		}}},
	}

	_, _, err := NewSimpleExecutor(nil).executeGraph(
		context.Background(),
		Request{Plan: plan, Recorder: &stubExecutionWriter{}},
		executionContext{navigation: &navigationState{}},
		&failingAutomationEngine{session: session},
		engine.SessionSpec{},
		nil,
		state.NewFromStore(nil),
		engine.ReuseModeReuse,
		indexGraph(plan.Graph, false),
	)
	require.NoError(t, err)
}

func TestExecutePlanStep_SubflowInterpolatesArgsBeforeExecution(t *testing.T) {
	t.Parallel()

	executionID := uuid.New()
	parentWorkflowID := uuid.New()
	childWorkflowID := uuid.New()

	parentStep := contracts.PlanStep{
		Index:  0,
		NodeID: "parent-subflow",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
			Params: &basactions.ActionDefinition_Subflow{
				Subflow: &basactions.SubflowParams{
					Target: &basactions.SubflowParams_WorkflowId{WorkflowId: childWorkflowID.String()},
					Args: contracts.ToJsonValueMap(map[string]any{
						"command": "${@params/command}",
					}),
				},
			},
		},
	}

	childWorkflow := &basapi.WorkflowSummary{
		Id:   childWorkflowID.String(),
		Name: "child-input",
		FlowDefinition: &basworkflows.WorkflowDefinitionV2{
			Nodes: []*basworkflows.WorkflowNodeV2{
				{
					Id: "type-command",
					Action: &basactions.ActionDefinition{
						Type: basactions.ActionType_ACTION_TYPE_INPUT,
						Params: &basactions.ActionDefinition_Input{
							Input: &basactions.InputParams{
								Selector: "#terminal-command",
								Value:    "${@params/command}",
							},
						},
					},
				},
			},
		},
	}

	root := t.TempDir()
	recorder := executionwriter.NewFileWriter(nil, nil, nil, executionwriter.NewStaticRoot(root))
	req := Request{
		Plan: contracts.ExecutionPlan{
			ExecutionID: executionID,
			WorkflowID:  parentWorkflowID,
			Graph: &contracts.PlanGraph{
				Steps: []contracts.PlanStep{parentStep},
			},
		},
		Recorder:         recorder,
		WorkflowResolver: &stubWorkflowResolver{workflows: map[uuid.UUID]*basapi.WorkflowSummary{childWorkflowID: childWorkflow}},
		StartURL:         "https://example.com",
	}

	execCtx := executionContext{

		maxDepth:   5,
		callStack:  []uuid.UUID{parentWorkflowID},
		navigation: &navigationState{},
	}

	expectedCommand := "printf 'BAS_E2E_TERMINAL_OK\\n'"
	execState := state.New(nil, map[string]any{
		"command": expectedCommand,
	}, nil)

	var lastInputValue string
	stubEngine := &stubAutomationEngine{session: &enginemocks.Session{RunFunc: func(_ context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		if input := instruction.Action.GetInput(); input != nil {
			lastInputValue = input.GetValue()
		}
		return contracts.StepOutcome{Success: true}, nil
	}}}
	executor := NewSimpleExecutor(nil)
	outcome, _, err := executor.executeInstruction(
		context.Background(),
		req,
		execCtx,
		stubEngine,
		engine.SessionSpec{},
		nil,
		planStepToInstruction(parentStep),
		parentStep.Loop,
		execState,
		engine.ReuseModeReuse,
	)
	require.NoError(t, err)
	assert.True(t, outcome.Success)
	assert.Equal(t, expectedCommand, lastInputValue)
	resultPath := filepath.Join(root, executionID.String(), "result.json")
	raw, err := os.ReadFile(resultPath)
	require.NoError(t, err)
	var result executionwriter.ExecutionResultData
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, parentWorkflowID.String(), result.WorkflowID)
	raw, err = os.ReadFile(filepath.Join(filepath.Dir(resultPath), "timeline.proto.json"))
	require.NoError(t, err)
	var timeline bastimeline.ExecutionTimeline
	require.NoError(t, protojson.Unmarshal(raw, &timeline))
	require.Len(t, timeline.Entries, 2)
	assert.Equal(t, "type-command", timeline.Entries[0].GetNodeId())
	assert.Equal(t, "parent-subflow", timeline.Entries[1].GetNodeId())
	checkpoint, err := executionwriter.ReadCheckpoint(resultPath, executionID, parentWorkflowID)
	require.NoError(t, err)
	require.NotNil(t, checkpoint)
	assert.Equal(t, "parent-subflow", checkpoint.NodeID)
}

type stubWorkflowResolver struct {
	workflows map[uuid.UUID]*basapi.WorkflowSummary
}

func (s *stubWorkflowResolver) GetWorkflow(_ context.Context, workflowID uuid.UUID) (*basapi.WorkflowSummary, error) {
	if wf, ok := s.workflows[workflowID]; ok {
		return wf, nil
	}
	return nil, assert.AnError
}

func (s *stubWorkflowResolver) GetWorkflowVersion(ctx context.Context, workflowID uuid.UUID, _ int) (*basapi.WorkflowSummary, error) {
	return s.GetWorkflow(ctx, workflowID)
}

func (s *stubWorkflowResolver) GetWorkflowByProjectPath(_ context.Context, _ uuid.UUID, _ string, _ string) (*basapi.WorkflowSummary, error) {
	return nil, assert.AnError
}

type stubAutomationEngine struct {
	session *enginemocks.Session
}

type failingAutomationEngine struct {
	session *enginemocks.Session
}

func (e *failingAutomationEngine) Name() string { return "failing" }

func (e *failingAutomationEngine) Capabilities(context.Context) (contracts.EngineCapabilities, error) {
	return contracts.EngineCapabilities{}, nil
}

func (e *failingAutomationEngine) StartSession(context.Context, engine.SessionSpec) (engine.EngineSession, error) {
	return e.session, nil
}

func (s *stubAutomationEngine) Name() string { return "stub" }

func (s *stubAutomationEngine) Capabilities(context.Context) (contracts.EngineCapabilities, error) {
	return contracts.EngineCapabilities{}, nil
}

func (s *stubAutomationEngine) StartSession(context.Context, engine.SessionSpec) (engine.EngineSession, error) {
	if s.session == nil {
		s.session = &enginemocks.Session{}
	}
	return s.session, nil
}

type stubExecutionWriter struct{}

func (s *stubExecutionWriter) RecordStepOutcome(context.Context, contracts.ExecutionPlan, contracts.StepOutcome) (executionwriter.RecordResult, error) {
	return executionwriter.RecordResult{}, nil
}

func (s *stubExecutionWriter) RecordTelemetry(context.Context, contracts.ExecutionPlan, contracts.StepTelemetry) error {
	return nil
}

func (s *stubExecutionWriter) RecordCheckpoint(context.Context, executionwriter.Checkpoint) error {
	return nil
}

func (s *stubExecutionWriter) RecordExecutionArtifacts(context.Context, contracts.ExecutionPlan, []executionwriter.ExternalArtifact) error {
	return nil
}

func (s *stubExecutionWriter) SetArtifactConfig(*config.ArtifactCollectionSettings) {}

func (s *stubExecutionWriter) GetArtifactConfig() config.ArtifactCollectionSettings {
	return config.ArtifactCollectionSettings{}
}

func (s *stubExecutionWriter) SetArtifactConfigForExecution(uuid.UUID, *config.ArtifactCollectionSettings) {
}

func (s *stubExecutionWriter) ForgetExecution(uuid.UUID) {}

var (
	_ executionwriter.ExecutionWriter = (*stubExecutionWriter)(nil)
	_ WorkflowResolver                = (*stubWorkflowResolver)(nil)
	_ engine.AutomationEngine         = (*stubAutomationEngine)(nil)
	_ engine.EngineSession            = (*enginemocks.Session)(nil)
)

type checkpointEffectSession struct {
	enginemocks.Session
	effects []string
}

func (s *checkpointEffectSession) Run(_ context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	s.effects = append(s.effects, instruction.NodeID)
	return contracts.StepOutcome{Success: true}, nil
}

func checkpointFixture(indices []int, graph bool) (Request, *checkpointEffectSession) {
	session := &checkpointEffectSession{}
	eng := &finalizationEngine{session: session}
	plan := contracts.ExecutionPlan{SchemaVersion: contracts.ExecutionPlanSchemaVersion, PayloadVersion: contracts.PayloadVersion, ExecutionID: uuid.New(), WorkflowID: uuid.New()}
	for _, index := range indices {
		id := "effect-" + strconv.Itoa(index)
		a := &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://fixture.invalid/" + id}}}
		plan.Instructions = append(plan.Instructions, contracts.CompiledInstruction{Index: index, NodeID: id, Action: a})
	}
	if graph {
		plan.Graph = &contracts.PlanGraph{}
		for position, instruction := range plan.Instructions {
			step := contracts.PlanStep{Index: instruction.Index, NodeID: instruction.NodeID, Action: instruction.Action}
			if position+1 < len(plan.Instructions) {
				step.Outgoing = []contracts.PlanEdge{{Target: plan.Instructions[position+1].NodeID}}
			}
			plan.Graph.Steps = append(plan.Graph.Steps, step)
		}
	}
	return Request{Plan: plan, EngineName: eng.Name(), EngineFactory: engine.NewStaticFactory(eng), Recorder: &stubExecutionWriter{}, EventSink: events.NewMemorySink(contracts.DefaultEventBufferLimits)}, session
}

// [REQ:BAS-RH-J07] Resume preserves completed effects, including checkpoint zero.
func TestResumeCheckpointDoesNotRepeatCompletedEffects(t *testing.T) {
	for _, shape := range []string{"linear", "graph"} {
		for _, tc := range []struct {
			name       string
			checkpoint int
			resumed    bool
			want       []string
		}{
			{"fresh", 0, false, []string{"effect-0", "effect-1"}},
			{"after_zero", 0, true, []string{"effect-1"}},
			{"after_one", 1, true, nil},
		} {
			t.Run(shape+"/"+tc.name, func(t *testing.T) {
				req, session := checkpointFixture([]int{0, 1}, shape == "graph")
				if tc.resumed {
					id := uuid.New()
					req.ResumedFromID = &id
					req.ResumeAfterStep = &tc.checkpoint
				}
				require.NoError(t, NewSimpleExecutor(nil).Execute(context.Background(), req))
				require.Equal(t, tc.want, session.effects, "completed effects must not repeat")
			})
		}
	}
}

func TestResumeCheckpointUsesExecutionOrder(t *testing.T) {
	for _, shape := range []string{"linear", "graph"} {
		t.Run(shape, func(t *testing.T) {
			req, session := checkpointFixture([]int{0, 7, 2}, shape == "graph")
			checkpoint := 7
			req.ResumeAfterStep = &checkpoint
			require.NoError(t, NewSimpleExecutor(nil).Execute(context.Background(), req))
			require.Equal(t, []string{"effect-2"}, session.effects, "numeric index filtering skipped the actual successor")
		})
	}
}

func TestResumeCheckpointRejectsAmbiguousRecoveryBeforeEffects(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*Request)
	}{
		{"missing", func(r *Request) { index := 99; r.ResumeAfterStep = &index }},
		{"negative", func(r *Request) { index := -1; r.ResumeAfterStep = &index }},
		{"branch", func(r *Request) {
			r.Plan.Graph.Steps[0].Outgoing = append(r.Plan.Graph.Steps[0].Outgoing, contracts.PlanEdge{Target: "effect-2"})
		}},
		{"cycle", func(r *Request) { r.Plan.Graph.Steps[2].Outgoing = []contracts.PlanEdge{{Target: "effect-0"}} }},
		{"missing_edge", func(r *Request) { r.Plan.Graph.Steps[0].Outgoing[0].Target = "absent" }},
		{"loop", func(r *Request) {
			r.Plan.Graph.Steps[1].Loop = &contracts.PlanGraph{Steps: []contracts.PlanStep{{Index: 3, NodeID: "body", Action: r.Plan.Instructions[0].Action}}}
		}},
		{"subflow", func(r *Request) {
			r.Plan.Graph.Steps[1].Action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SUBFLOW}
		}},
		{"duplicate_graph_index", func(r *Request) { r.Plan.Graph.Steps[1].Index = 0 }},
		{"duplicate_linear_index", func(r *Request) { r.Plan.Graph = nil; r.Plan.Instructions[1].Index = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, session := checkpointFixture([]int{0, 1, 2}, true)
			checkpoint := 0
			req.ResumeAfterStep = &checkpoint
			req.StartURL = "https://fixture.invalid/setup-must-not-run"
			tc.alter(&req)
			err := NewSimpleExecutor(nil).Execute(context.Background(), req)
			require.Error(t, err)
			require.Contains(t, err.Error(), "resume")
			require.Empty(t, session.effects, "invalid recovery must fail before entrypoint or action effects")
		})
	}
}

func TestFreshBranchExecutionRemainsSupported(t *testing.T) {
	req, session := checkpointFixture([]int{0, 1, 2}, true)
	req.Plan.Graph.Steps[0].Outgoing = []contracts.PlanEdge{{Target: "effect-2", Condition: "success"}, {Target: "effect-1", Condition: "failure"}}
	require.NoError(t, NewSimpleExecutor(nil).Execute(context.Background(), req))
	require.Equal(t, []string{"effect-0", "effect-2"}, session.effects)
}

// A nested execution shares the root evidence sequence. A sibling cannot
// reuse a step number already emitted by a completed grandchild.
func TestSubflowNestedRoutesHaveDistinctEvidenceIndices(t *testing.T) {
	root, child, leaf, sibling := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	call := func(name string, id uuid.UUID) *basworkflows.WorkflowNodeV2 {
		return &basworkflows.WorkflowNodeV2{Id: name, Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SUBFLOW, Params: &basactions.ActionDefinition_Subflow{Subflow: &basactions.SubflowParams{Target: &basactions.SubflowParams_WorkflowId{WorkflowId: id.String()}}}}}
	}
	input := func(name string) *basworkflows.WorkflowNodeV2 {
		return &basworkflows.WorkflowNodeV2{Id: name, Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_INPUT, Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "#result", Value: "${@params/prefix} " + name}}}}
	}
	workflow := func(id uuid.UUID, nodes ...*basworkflows.WorkflowNodeV2) *basapi.WorkflowSummary {
		flow := &basworkflows.WorkflowDefinitionV2{Nodes: nodes}
		for i := 1; i < len(nodes); i++ {
			flow.Edges = append(flow.Edges, &basworkflows.WorkflowEdgeV2{Source: nodes[i-1].Id, Target: nodes[i].Id})
		}
		return &basapi.WorkflowSummary{Id: id.String(), Name: "subflow", FlowDefinition: flow}
	}
	source := workflow(root, call("child", child), call("sibling", sibling))
	plan, err := compiler.Compile(t.Context(), source, compiler.Options{ExecutionID: uuid.New()})
	require.NoError(t, err)
	req := Request{Plan: plan, Recorder: &stubExecutionWriter{}, WorkflowResolver: &stubWorkflowResolver{workflows: map[uuid.UUID]*basapi.WorkflowSummary{
		child:   workflow(child, call("grandchild", leaf)),
		leaf:    workflow(leaf, input("leaf-action")),
		sibling: workflow(sibling, input("sibling-action")),
	}}}
	execCtx := executionContext{maxDepth: 5, callStack: []uuid.UUID{root}, navigation: &navigationState{hasNavigated: true}}
	store := state.New(nil, map[string]any{"prefix": "fresh"}, nil)
	store.ReservePlan(plan)
	var indices []int
	var values []string
	session := &enginemocks.Session{RunFunc: func(_ context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
		if instruction.Index < 0 {
			require.NotNil(t, instruction.Action.GetWait())
			return contracts.StepOutcome{Success: true}, nil
		}
		indices = append(indices, instruction.Index)
		values = append(values, instruction.Action.GetInput().GetValue())
		return contracts.StepOutcome{Success: true}, nil
	}}
	_, err = NewSimpleExecutor(nil).runPlan(t.Context(), req, execCtx, &failingAutomationEngine{session: session}, engine.SessionSpec{}, nil, store, engine.ReuseModeReuse)
	require.NoError(t, err)
	require.Equal(t, []string{"fresh leaf-action", "fresh sibling-action"}, values)
	require.Equal(t, []int{3, 4}, indices)
}
