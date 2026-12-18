package compiler

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestCompileWorkflowWithSubflowByID(t *testing.T) {
	childWorkflowID := uuid.New().String()

	workflow := makeTestWorkflow(
		uuid.New(),
		"parent-workflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "subflow-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: childWorkflowID,
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
		},
		nil,
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)

	step := plan.Graph.Steps[0]
	assertCompiledStepType(t, step, basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, "subflow-node", step.NodeID)

	assert.Equal(t, childWorkflowID, step.Action.GetSubflow().GetWorkflowId())
}

func TestCompileWorkflowWithSubflowByPath(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"parent-workflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "subflow-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowPath{
								WorkflowPath: "actions/login.json",
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
		},
		nil,
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)

	step := plan.Graph.Steps[0]
	assertCompiledStepType(t, step, basactions.ActionType_ACTION_TYPE_SUBFLOW)

	assert.Equal(t, "actions/login.json", step.Action.GetSubflow().GetWorkflowPath())
}

func TestCompileWorkflowWithSubflowVersioned(t *testing.T) {
	childWorkflowID := uuid.New().String()
	version := int32(3)

	workflow := makeTestWorkflow(
		uuid.New(),
		"parent-workflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "subflow-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: childWorkflowID,
							},
							WorkflowVersion: &version,
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
		},
		nil,
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)

	step := plan.Graph.Steps[0]
	assertCompiledStepType(t, step, basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, childWorkflowID, step.Action.GetSubflow().GetWorkflowId())

	assert.EqualValues(t, 3, step.Action.GetSubflow().GetWorkflowVersion())
}

func TestCompileWorkflowWithSubflowArgs(t *testing.T) {
	childWorkflowID := uuid.New().String()

	workflow := makeTestWorkflow(
		uuid.New(),
		"parent-workflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "subflow-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: childWorkflowID,
							},
							Args: map[string]*commonv1.JsonValue{
								"baseUrl": {Kind: &commonv1.JsonValue_StringValue{StringValue: "https://example.com"}},
								"timeout": {Kind: &commonv1.JsonValue_DoubleValue{DoubleValue: 5000}},
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
		},
		nil,
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)

	step := plan.Graph.Steps[0]
	assertCompiledStepType(t, step, basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, childWorkflowID, step.Action.GetSubflow().GetWorkflowId())

	assert.NotEmpty(t, step.Action.GetSubflow().GetArgs())
}

func TestCompileWorkflowWithSubflowInSequence(t *testing.T) {
	childWorkflowID := uuid.New().String()

	workflow := makeTestWorkflow(
		uuid.New(),
		"sequence-with-subflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "navigate-node",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
			{
				Id: "subflow-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: childWorkflowID,
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 200, Y: 0},
			},
			{
				Id: "screenshot-node",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_SCREENSHOT,
					Params: &basactions.ActionDefinition_Screenshot{Screenshot: &basactions.ScreenshotParams{}},
				},
				Position: &basbase.NodePosition{X: 400, Y: 0},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "edge-1", Source: "navigate-node", Target: "subflow-node"},
			{Id: "edge-2", Source: "subflow-node", Target: "screenshot-node"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 3)

	// Verify order: navigate -> subflow -> screenshot
	assertCompiledStepType(t, plan.Graph.Steps[0], basactions.ActionType_ACTION_TYPE_NAVIGATE)
	assert.Equal(t, "navigate-node", plan.Graph.Steps[0].NodeID)

	assertCompiledStepType(t, plan.Graph.Steps[1], basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, "subflow-node", plan.Graph.Steps[1].NodeID)
	assert.Equal(t, childWorkflowID, plan.Graph.Steps[1].Action.GetSubflow().GetWorkflowId())

	assertCompiledStepType(t, plan.Graph.Steps[2], basactions.ActionType_ACTION_TYPE_SCREENSHOT)
	assert.Equal(t, "screenshot-node", plan.Graph.Steps[2].NodeID)

	// Verify edges are preserved
	assert.Len(t, plan.Graph.Steps[0].Outgoing, 1)
	assert.Equal(t, "subflow-node", plan.Graph.Steps[0].Outgoing[0].Target)

	assert.Len(t, plan.Graph.Steps[1].Outgoing, 1)
	assert.Equal(t, "screenshot-node", plan.Graph.Steps[1].Outgoing[0].Target)
}

func TestCompileWorkflowWithMultipleSubflows(t *testing.T) {
	loginWorkflowID := uuid.New().String()
	logoutWorkflowID := uuid.New().String()

	workflow := makeTestWorkflow(
		uuid.New(),
		"multi-subflow-workflow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "login-subflow",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: loginWorkflowID,
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
			{
				Id: "main-action",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_CLICK,
					Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#dashboard"}},
				},
				Position: &basbase.NodePosition{X: 200, Y: 0},
			},
			{
				Id: "logout-subflow",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SUBFLOW,
					Params: &basactions.ActionDefinition_Subflow{
						Subflow: &basactions.SubflowParams{
							Target: &basactions.SubflowParams_WorkflowId{
								WorkflowId: logoutWorkflowID,
							},
						},
					},
				},
				Position: &basbase.NodePosition{X: 400, Y: 0},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "edge-1", Source: "login-subflow", Target: "main-action"},
			{Id: "edge-2", Source: "main-action", Target: "logout-subflow"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 3)

	// Verify order and types
	assertCompiledStepType(t, plan.Graph.Steps[0], basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, loginWorkflowID, plan.Graph.Steps[0].Action.GetSubflow().GetWorkflowId())

	assertCompiledStepType(t, plan.Graph.Steps[1], basactions.ActionType_ACTION_TYPE_CLICK)

	assertCompiledStepType(t, plan.Graph.Steps[2], basactions.ActionType_ACTION_TYPE_SUBFLOW)
	assert.Equal(t, logoutWorkflowID, plan.Graph.Steps[2].Action.GetSubflow().GetWorkflowId())
}
