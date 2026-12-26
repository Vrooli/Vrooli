package compiler

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/scenarioport"
)

func assertCompiledStepType(t testing.TB, step contracts.PlanStep, want basactions.ActionType) {
	t.Helper()
	assert.Equal(t, want, step.Action.GetType())
}

type compilerScenarioCLI struct {
	ports map[string]map[string]int
}

func (c *compilerScenarioCLI) LookupPort(_ context.Context, scenarioName, portName string) (int, error) {
	return c.lookupPort(scenarioName, portName)
}

func (c *compilerScenarioCLI) LookupPortAtPath(_ context.Context, scenarioName, portName, _ string) (int, error) {
	return c.lookupPort(scenarioName, portName)
}

func (c *compilerScenarioCLI) ListScenarios(context.Context) ([]scenarioport.ScenarioMetadata, error) {
	return nil, nil
}

func (c *compilerScenarioCLI) GetStatus(context.Context, string) (string, error) {
	return "unknown", nil
}

func (c *compilerScenarioCLI) lookupPort(scenarioName, portName string) (int, error) {
	if port, ok := c.ports[scenarioName][portName]; ok {
		return port, nil
	}
	return 0, fmt.Errorf("port %s not found for scenario %s", portName, scenarioName)
}

// Helper to create a test workflow with proto types
func makeTestWorkflow(id uuid.UUID, name string, nodes []*basworkflows.WorkflowNodeV2, edges []*basworkflows.WorkflowEdgeV2, settings ...*basworkflows.WorkflowSettingsV2) *basapi.WorkflowSummary {
	definition := &basworkflows.WorkflowDefinitionV2{Nodes: nodes, Edges: edges}
	if len(settings) > 0 {
		definition.Settings = settings[0]
	}
	return &basapi.WorkflowSummary{
		Id:             id.String(),
		Name:           name,
		FlowDefinition: definition,
	}
}

func TestCompileWorkflowSequential(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"test-flow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "node-1",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
			{
				Id: "node-2",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_WAIT,
					Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 1000}}},
				},
				Position: &basbase.NodePosition{X: 200, Y: 0},
			},
			{
				Id: "node-3",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_SCREENSHOT,
					Params: &basactions.ActionDefinition_Screenshot{Screenshot: &basactions.ScreenshotParams{}},
				},
				Position: &basbase.NodePosition{X: 400, Y: 0},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "edge-1", Source: "node-1", Target: "node-2"},
			{Id: "edge-2", Source: "node-2", Target: "node-3"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	if err != nil {
		t.Fatalf("compiled failed: %v", err)
	}

	if len(plan.Graph.Steps) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(plan.Graph.Steps))
	}

	if plan.Graph.Steps[0].NodeID != "node-1" || plan.Graph.Steps[1].NodeID != "node-2" || plan.Graph.Steps[2].NodeID != "node-3" {
		t.Fatalf("unexpected step order: %+v", plan.Graph.Steps)
	}

	assertCompiledStepType(t, plan.Graph.Steps[0], basactions.ActionType_ACTION_TYPE_NAVIGATE)

	if got := plan.Graph.Steps[0].Outgoing; len(got) != 1 || got[0].Target != "node-2" {
		t.Fatalf("unexpected outgoing edges: %+v", got)
	}
}

func TestCompileWorkflowWithScenarioRootResolvesGeneratedScenarioPort(t *testing.T) {
	cli := &compilerScenarioCLI{ports: map[string]map[string]int{"generated": {"API_PORT": 6123}}}
	restore := scenarioport.SetScenarioCLIForTests(cli)
	defer restore()

	route := "/notes"
	workflow := makeTestWorkflow(uuid.New(), "generated-flow", []*basworkflows.WorkflowNodeV2{{
		Id: "navigate",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{
				Scenario:     ptr("generated"),
				ScenarioPath: &route,
			}},
		},
	}}, nil)

	plan, err := Compile(t.Context(), workflow, Options{ProjectRoot: "/tmp/workspace/scenarios/generated/bas"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if got, want := plan.Graph.Steps[0].Action.GetNavigate().GetUrl(), "http://localhost:6123/notes"; got != want {
		t.Fatalf("resolved URL = %#v, want %q", got, want)
	}
}

func TestCompileWorkflowWithScenarioRootResolvesSelfScenarioPort(t *testing.T) {
	cli := &compilerScenarioCLI{ports: map[string]map[string]int{"device-control": {"API_PORT": 16465}}}
	restore := scenarioport.SetScenarioCLIForTests(cli)
	defer restore()

	route := "/flows"
	workflow := makeTestWorkflow(uuid.New(), "self-flow", []*basworkflows.WorkflowNodeV2{{
		Id: "navigate",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{
				DestinationType: ptr(basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO),
				Scenario:        ptr("@scenario/self"),
				ScenarioPath:    &route,
			}},
		},
	}}, nil)

	plan, err := Compile(t.Context(), workflow, Options{ProjectRoot: "/tmp/workspace/scenarios/device-control/bas"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if got, want := plan.Graph.Steps[0].Action.GetNavigate().GetUrl(), "http://localhost:16465/flows"; got != want {
		t.Fatalf("resolved self URL = %#v, want %q", got, want)
	}
}

func TestCompileWorkflowDefersTargetOwnedScenarioURLResolution(t *testing.T) {
	route := "/"
	workflow := makeTestWorkflow(uuid.New(), "android-flow", []*basworkflows.WorkflowNodeV2{{
		Id: "navigate",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{
				DestinationType: ptr(basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO),
				Scenario:        ptr("not-running"),
				ScenarioPath:    &route,
			}},
		},
	}}, nil)

	plan, err := Compile(t.Context(), workflow, Options{DeferScenarioURLResolution: true})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	navigate := plan.Graph.Steps[0].Action.GetNavigate()
	if navigate.GetUrl() != "" || navigate.GetScenario() != "not-running" {
		t.Fatalf("deferred navigate = %+v, want typed scenario destination without URL", navigate)
	}
}

// ptr is a helper to create pointers to primitive values
func ptr[T any](v T) *T {
	return &v
}

func TestCompileWorkflowDetectsCycles(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"cycle",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			{Id: "b", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_WAIT, Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 1000}}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "ab", Source: "a", Target: "b"},
			{Id: "ba", Source: "b", Target: "a"},
		},
	)

	if _, err := Compile(t.Context(), workflow, Options{}); err == nil {
		t.Fatal("expected cycle detection error, got nil")
	}
}

func TestCompileWorkflowLoopExtractsBody(t *testing.T) {
	// Create a workflow with a loop node using proper V2 ActionDefinition.
	// The loop node connects to body nodes via edges with "loopbody" source handle.
	workflow := makeTestWorkflow(
		uuid.New(),
		"loop-test",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "loop-1",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_LOOP,
					Params: &basactions.ActionDefinition_Loop{
						Loop: &basactions.LoopParams{
							LoopType:      basactions.LoopType_LOOP_TYPE_FOREACH,
							ArraySource:   ptr("${items}"),
							ItemVariable:  ptr("item"),
							MaxIterations: ptr(int32(100)),
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
			{
				Id: "body-click",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_CLICK,
					Params: &basactions.ActionDefinition_Click{
						Click: &basactions.ClickParams{
							Selector: "#item-btn",
						},
					},
				},
				Position: &basbase.NodePosition{X: 100, Y: 100},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{
				Id:           "e-loop-body",
				Source:       "loop-1",
				Target:       "body-click",
				SourceHandle: ptr("loopbody"), // Special handle indicating loop body connection
			},
			{
				Id:           "e-body-continue",
				Source:       "body-click",
				Target:       "loop-1",
				TargetHandle: ptr("loopcontinue"), // Return to loop for next iteration
			},
		},
	)

	before := proto.Clone(workflow.FlowDefinition)
	entry, exits, boundaryErr := WorkflowBoundaries(workflow.FlowDefinition)
	require.NoError(t, boundaryErr)
	require.Equal(t, "loop-1", entry)
	require.Equal(t, []string{"loop-1"}, exits)
	require.True(t, proto.Equal(before, workflow.FlowDefinition))

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)

	// The main plan should have exactly 1 step (the loop itself)
	// because body nodes are extracted into the loop's sub-plan
	require.Len(t, plan.Graph.Steps, 1, "main plan should have 1 step (the loop)")

	loopStep := plan.Graph.Steps[0]
	assert.Equal(t, "loop-1", loopStep.NodeID)
	assertCompiledStepType(t, loopStep, basactions.ActionType_ACTION_TYPE_LOOP)

	// Verify loop body was extracted
	require.NotNil(t, loopStep.Loop, "loop step should have a body plan")
	require.Len(t, loopStep.Loop.Steps, 1, "loop body should have 1 step")
	assert.Equal(t, "body-click", loopStep.Loop.Steps[0].NodeID)
	assertCompiledStepType(t, loopStep.Loop.Steps[0], basactions.ActionType_ACTION_TYPE_CLICK)

	// Verify loop params were extracted
	assert.Equal(t, "${items}", loopStep.Action.GetLoop().GetArraySource())
	assert.Equal(t, "item", loopStep.Action.GetLoop().GetItemVariable())
}

func TestCompileWorkflowEntryMetadata(t *testing.T) {
	entrySelector := "[data-testid=app-ready]"
	entrySelectorTimeout := int32(1500)
	workflow := makeTestWorkflow(
		uuid.New(),
		"entry-flow",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{},
		&basworkflows.WorkflowSettingsV2{
			EntrySelector:          &entrySelector,
			EntrySelectorTimeoutMs: &entrySelectorTimeout,
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	if plan.Metadata == nil {
		t.Fatalf("expected metadata to be populated")
	}
	if got := plan.Metadata["entrySelector"]; got != "[data-testid=app-ready]" {
		t.Fatalf("unexpected entrySelector: %v", got)
	}
	switch v := plan.Metadata["entrySelectorTimeoutMs"].(type) {
	case int:
		if v != 1500 {
			t.Fatalf("unexpected entrySelectorTimeoutMs: %v (type %T)", v, v)
		}
	case float64:
		if int(v) != 1500 {
			t.Fatalf("unexpected entrySelectorTimeoutMs: %v (type %T)", v, v)
		}
	default:
		t.Fatalf("unexpected entrySelectorTimeoutMs: %v (type %T)", plan.Metadata["entrySelectorTimeoutMs"], plan.Metadata["entrySelectorTimeoutMs"])
	}
}

func TestCompileWorkflowExecutionTimeoutMetadata(t *testing.T) {
	timeoutMs := int32(3900000)
	workflow := makeTestWorkflow(
		uuid.New(),
		"long-running-flow",
		[]*basworkflows.WorkflowNodeV2{{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}}},
		[]*basworkflows.WorkflowEdgeV2{},
		&basworkflows.WorkflowSettingsV2{TimeoutMs: &timeoutMs},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Metadata)
	assert.Equal(t, 3900000, plan.Metadata["executionTimeoutMs"])
}

func TestCompileWorkflowMapsSessionReuseLabelToExecutionPolicy(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"isolated-validation",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "navigate", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)
	workflow.FlowDefinition.Metadata = &basworkflows.WorkflowMetadataV2{Labels: map[string]string{"session_reuse_mode": "fresh"}}

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	assert.Equal(t, "fresh", plan.Metadata["sessionReuseMode"])
}

// =============================================================================
// Nil/Empty Input Tests
// =============================================================================

func TestCompileWorkflow_NilWorkflow(t *testing.T) {
	_, err := Compile(t.Context(), nil, Options{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nil")
}

func TestCompileWorkflow_NilFlowDefinition(t *testing.T) {
	workflow := &basapi.WorkflowSummary{
		Id:             uuid.New().String(),
		Name:           "no-definition",
		FlowDefinition: nil,
	}
	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flow_definition")
}

func TestCompileWorkflow_EmptyNodes(t *testing.T) {
	workflowID := uuid.New()
	workflow := makeTestWorkflow(workflowID, "empty-flow", []*basworkflows.WorkflowNodeV2{}, []*basworkflows.WorkflowEdgeV2{})

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	assert.NotNil(t, plan.Graph)
	assert.Empty(t, plan.Graph.Steps)
	assert.Equal(t, workflowID, plan.WorkflowID)
}

// =============================================================================
// Step Type Validation Tests
// =============================================================================

func TestCompileWorkflow_AllSupportedActionTypes(t *testing.T) {
	// Test all proto-supported action types
	testCases := []struct {
		name     string
		action   *basactions.ActionDefinition
		expected basactions.ActionType
	}{
		{
			name: "navigate",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_NAVIGATE,
		},
		{
			name: "click",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_CLICK,
				Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#btn"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_CLICK,
		},
		{
			name: "input",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_INPUT,
				Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "#input", Value: "test"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_INPUT,
		},
		{
			name: "wait",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_WAIT,
				Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 1000}}},
			},
			expected: basactions.ActionType_ACTION_TYPE_WAIT,
		},
		{
			name: "assert",
			action: &basactions.ActionDefinition{
				Type: basactions.ActionType_ACTION_TYPE_ASSERT,
				Params: &basactions.ActionDefinition_Assert{Assert: &basactions.AssertParams{
					Selector: "#el",
					Mode:     basbase.AssertionMode_ASSERTION_MODE_VISIBLE,
				}},
			},
			expected: basactions.ActionType_ACTION_TYPE_ASSERT,
		},
		{
			name: "scroll",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_SCROLL,
				Params: &basactions.ActionDefinition_Scroll{Scroll: &basactions.ScrollParams{}},
			},
			expected: basactions.ActionType_ACTION_TYPE_SCROLL,
		},
		{
			name: "screenshot",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_SCREENSHOT,
				Params: &basactions.ActionDefinition_Screenshot{Screenshot: &basactions.ScreenshotParams{}},
			},
			expected: basactions.ActionType_ACTION_TYPE_SCREENSHOT,
		},
		{
			name: "hover",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_HOVER,
				Params: &basactions.ActionDefinition_Hover{Hover: &basactions.HoverParams{Selector: "#btn"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_HOVER,
		},
		{
			name: "focus",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_FOCUS,
				Params: &basactions.ActionDefinition_Focus{Focus: &basactions.FocusParams{Selector: "#input"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_FOCUS,
		},
		{
			name: "blur",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_BLUR,
				Params: &basactions.ActionDefinition_Blur{Blur: &basactions.BlurParams{Selector: ptr("#input")}},
			},
			expected: basactions.ActionType_ACTION_TYPE_BLUR,
		},
		{
			name: "keyboard",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_KEYBOARD,
				Params: &basactions.ActionDefinition_Keyboard{Keyboard: &basactions.KeyboardParams{Key: ptr("Enter")}},
			},
			expected: basactions.ActionType_ACTION_TYPE_KEYBOARD,
		},
		{
			name: "evaluate",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_EVALUATE,
				Params: &basactions.ActionDefinition_Evaluate{Evaluate: &basactions.EvaluateParams{Expression: "document.title"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_EVALUATE,
		},
		{
			name: "extract",
			action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_EXTRACT,
				Params: &basactions.ActionDefinition_Extract{Extract: &basactions.ExtractParams{Selector: "#data"}},
			},
			expected: basactions.ActionType_ACTION_TYPE_EXTRACT,
		},
		{
			name: "gesture",
			action: &basactions.ActionDefinition{
				Type: basactions.ActionType_ACTION_TYPE_GESTURE,
				Params: &basactions.ActionDefinition_Gesture{Gesture: &basactions.GestureParams{
					GestureType: basactions.GestureType_GESTURE_TYPE_SWIPE,
					Selector:    ptr("[data-testid='graph-canvas']"),
				}},
			},
			expected: basactions.ActionType_ACTION_TYPE_GESTURE,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			workflow := makeTestWorkflow(
				uuid.New(),
				"test-"+tc.name,
				[]*basworkflows.WorkflowNodeV2{
					{
						Id:     "node-1",
						Action: tc.action,
					},
				},
				[]*basworkflows.WorkflowEdgeV2{},
			)

			plan, err := Compile(t.Context(), workflow, Options{})
			require.NoError(t, err, "action type %s should be supported", tc.name)
			require.Len(t, plan.Graph.Steps, 1)
			assertCompiledStepType(t, plan.Graph.Steps[0], tc.expected)
		})
	}
}

func TestBuildActionDefinition_Gesture(t *testing.T) {
	action, err := BuildActionDefinition("gesture", map[string]any{
		"gesture_type":  "GESTURE_TYPE_SWIPE",
		"selector":      "[data-testid='graph-canvas']",
		"direction":     "SWIPE_DIRECTION_RIGHT",
		"steps":         float64(40),
		"step_delay_ms": float64(25),
		"trace_label":   "graph-sustained-pan",
	})
	require.NoError(t, err)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_GESTURE, action.GetType())
	gesture := action.GetGesture()
	require.NotNil(t, gesture)
	assert.Equal(t, basactions.GestureType_GESTURE_TYPE_SWIPE, gesture.GetGestureType())
	assert.Equal(t, basactions.SwipeDirection_SWIPE_DIRECTION_RIGHT, gesture.GetDirection())
	assert.Equal(t, "[data-testid='graph-canvas']", gesture.GetSelector())
	assert.EqualValues(t, 40, gesture.GetSteps())
	assert.EqualValues(t, 25, gesture.GetStepDelayMs())
	assert.Equal(t, "graph-sustained-pan", gesture.GetTraceLabel())
}

func TestBuildActionDefinition_CoversEveryTypedActionBuilder(t *testing.T) {
	tests := []struct {
		stepType      string
		actionType    basactions.ActionType
		paramsVariant string
	}{
		{"navigate", basactions.ActionType_ACTION_TYPE_NAVIGATE, "ActionDefinition_Navigate"},
		{"click", basactions.ActionType_ACTION_TYPE_CLICK, "ActionDefinition_Click"},
		{"input", basactions.ActionType_ACTION_TYPE_INPUT, "ActionDefinition_Input"},
		{"wait", basactions.ActionType_ACTION_TYPE_WAIT, "ActionDefinition_Wait"},
		{"assert", basactions.ActionType_ACTION_TYPE_ASSERT, "ActionDefinition_Assert"},
		{"scroll", basactions.ActionType_ACTION_TYPE_SCROLL, "ActionDefinition_Scroll"},
		{"select", basactions.ActionType_ACTION_TYPE_SELECT, "ActionDefinition_SelectOption"},
		{"evaluate", basactions.ActionType_ACTION_TYPE_EVALUATE, "ActionDefinition_Evaluate"},
		{"keyboard", basactions.ActionType_ACTION_TYPE_KEYBOARD, "ActionDefinition_Keyboard"},
		{"dragDrop", basactions.ActionType_ACTION_TYPE_DRAG_DROP, "ActionDefinition_DragDrop"},
		{"hover", basactions.ActionType_ACTION_TYPE_HOVER, "ActionDefinition_Hover"},
		{"screenshot", basactions.ActionType_ACTION_TYPE_SCREENSHOT, "ActionDefinition_Screenshot"},
		{"focus", basactions.ActionType_ACTION_TYPE_FOCUS, "ActionDefinition_Focus"},
		{"blur", basactions.ActionType_ACTION_TYPE_BLUR, "ActionDefinition_Blur"},
		{"subflow", basactions.ActionType_ACTION_TYPE_SUBFLOW, "ActionDefinition_Subflow"},
		{"extract", basactions.ActionType_ACTION_TYPE_EXTRACT, "ActionDefinition_Extract"},
		{"shortcut", basactions.ActionType_ACTION_TYPE_SHORTCUT, "ActionDefinition_Shortcut"},
		{"gesture", basactions.ActionType_ACTION_TYPE_GESTURE, "ActionDefinition_Gesture"},
	}

	for _, tc := range tests {
		t.Run(tc.stepType, func(t *testing.T) {
			action, err := BuildActionDefinition(tc.stepType, map[string]any{})
			require.NoError(t, err)
			require.Equal(t, tc.actionType, action.Type)
			require.NotNil(t, action.Params)
			require.Equal(t, tc.paramsVariant, reflect.TypeOf(action.Params).Elem().Name())
		})
	}
}

func TestBuildActionDefinition_RejectsRecognizedActionsWithoutTypedBuilders(t *testing.T) {
	for _, stepType := range []string{"set_variable", "loop", "conditional"} {
		t.Run(stepType, func(t *testing.T) {
			action, err := BuildActionDefinition(stepType, map[string]any{})
			require.ErrorContains(t, err, "no params builder")
			require.Nil(t, action)
		})
	}
}

func TestBuildActionDefinition_RejectsUnknownAction(t *testing.T) {
	action, err := BuildActionDefinition("unknown", map[string]any{})
	require.ErrorContains(t, err, `unknown action type: "unknown"`)
	require.Nil(t, action)
}

func TestCompileWorkflow_EmptyStepTypeError(t *testing.T) {
	// Protojson omits default enum values (0), so an UNSPECIFIED action type ends up
	// missing `action.type` when marshalled. That should be treated as invalid.
	workflow := makeTestWorkflow(
		uuid.New(),
		"unspecified-type",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "node-1",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_UNSPECIFIED,
				},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unspecified action type")
}

func TestCompileWorkflow_MissingActionRejected(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"missing-action",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "node-1"},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "missing required action field")
}

// =============================================================================
// Branching and Conditional Workflow Tests
// =============================================================================

func TestCompileWorkflow_DiamondPattern(t *testing.T) {
	// Diamond pattern: A -> B, A -> C, B -> D, C -> D
	workflow := makeTestWorkflow(
		uuid.New(),
		"diamond-flow",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			{Id: "b", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#btn-b"}}}},
			{Id: "c", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#btn-c"}}}},
			{Id: "d", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SCREENSHOT, Params: &basactions.ActionDefinition_Screenshot{Screenshot: &basactions.ScreenshotParams{}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "ab", Source: "a", Target: "b"},
			{Id: "ac", Source: "a", Target: "c"},
			{Id: "bd", Source: "b", Target: "d"},
			{Id: "cd", Source: "c", Target: "d"},
		},
	)

	// A plain action cannot choose between two equally valid successors.
	_, err := Compile(t.Context(), workflow, Options{})
	require.ErrorContains(t, err, "ambiguous success branch")

	workflow.FlowDefinition.Nodes[0].Action = &basactions.ActionDefinition{
		Type: basactions.ActionType_ACTION_TYPE_CONDITIONAL,
		Params: &basactions.ActionDefinition_Conditional{Conditional: &basactions.ConditionalParams{
			ConditionType: basactions.ConditionalType_CONDITIONAL_TYPE_ELEMENT, Selector: proto.String("#ready"),
		}},
	}
	workflow.FlowDefinition.Edges[0].Label = proto.String("true")
	workflow.FlowDefinition.Edges[1].Label = proto.String("false")
	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 4)

	// First step should be 'a' (entry point with no incoming edges)
	assert.Equal(t, "a", plan.Graph.Steps[0].NodeID)
	// Last step should be 'd' (has incoming edges from both b and c)
	assert.Equal(t, "d", plan.Graph.Steps[3].NodeID)
}

func TestCompileWorkflow_DisconnectedRoots(t *testing.T) {
	// Two disconnected chains
	workflow := makeTestWorkflow(
		uuid.New(),
		"multi-entry",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a1", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://a.com"}}}},
			{Id: "a2", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#a"}}}},
			{Id: "b1", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://b.com"}}}},
			{Id: "b2", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#b"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "a1a2", Source: "a1", Target: "a2"},
			{Id: "b1b2", Source: "b1", Target: "b2"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err, "only the first chain would run")
	require.Empty(t, plan)
	workflow.FlowDefinition.Edges = nil
	_, err = Compile(t.Context(), workflow, Options{ExecutionID: uuid.New()})
	require.Error(t, err, "compiled execution must not silently drop unconnected actions")

}

// =============================================================================
// Edge Cases and Error Handling
// =============================================================================

func TestCompileWorkflow_EdgeWithMissingSource(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"missing-source",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "e1", Source: "", Target: "a"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err, "an invalid endpoint must not silently discard an edge")
	require.Empty(t, plan)
}

func TestCompileWorkflow_EdgeWithMissingTarget(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"missing-target",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "e1", Source: "a", Target: ""},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err, "an invalid endpoint must not silently discard an edge")
	require.Empty(t, plan)
}

func TestCompileWorkflow_SelfLoopDetected(t *testing.T) {
	// A node that points to itself (without loop handle) should cause cycle detection
	workflow := makeTestWorkflow(
		uuid.New(),
		"self-loop",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "aa", Source: "a", Target: "a"},
		},
	)

	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err)
	assert.Contains(t, strings.ToLower(err.Error()), "cycle")
}

func TestCompileWorkflow_ThreeNodeCycle(t *testing.T) {
	// A -> B -> C -> A (without loop handles)
	workflow := makeTestWorkflow(
		uuid.New(),
		"three-cycle",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			{Id: "b", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#b"}}}},
			{Id: "c", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_WAIT, Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 1000}}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "ab", Source: "a", Target: "b"},
			{Id: "bc", Source: "b", Target: "c"},
			{Id: "ca", Source: "c", Target: "a"},
		},
	)

	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err)
}

// =============================================================================
// Viewport and Settings Tests
// =============================================================================

func TestCompileWorkflow_ViewportSettings(t *testing.T) {
	viewportWidth := int32(1920)
	viewportHeight := int32(1080)
	workflow := makeTestWorkflow(
		uuid.New(),
		"viewport-flow",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{},
		&basworkflows.WorkflowSettingsV2{
			ViewportWidth:  &viewportWidth,
			ViewportHeight: &viewportHeight,
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Metadata)

	viewport, ok := plan.Metadata["executionViewport"].(map[string]any)
	require.True(t, ok, "executionViewport should be a map")
	switch v := viewport["width"].(type) {
	case int:
		assert.Equal(t, 1920, v)
	case float64:
		assert.Equal(t, 1920, int(v))
	default:
		t.Fatalf("unexpected viewport.width type %T", viewport["width"])
	}
	switch v := viewport["height"].(type) {
	case int:
		assert.Equal(t, 1080, v)
	case float64:
		assert.Equal(t, 1080, int(v))
	default:
		t.Fatalf("unexpected viewport.height type %T", viewport["height"])
	}
}

func TestCompileWorkflow_NoSettingsRetainsWorkflowName(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"no-settings",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"workflowName": "no-settings"}, plan.Metadata)
}

func TestCompileWorkflow_InvalidViewportDimensions(t *testing.T) {
	t.Run("partial viewport dimensions", func(t *testing.T) {
		width := int32(1920)
		workflow := makeTestWorkflow(
			uuid.New(),
			"partial-viewport",
			[]*basworkflows.WorkflowNodeV2{
				{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			},
			[]*basworkflows.WorkflowEdgeV2{},
			&basworkflows.WorkflowSettingsV2{ViewportWidth: &width},
		)

		plan, err := Compile(t.Context(), workflow, Options{})
		require.NoError(t, err)
		if plan.Metadata != nil {
			_, hasViewport := plan.Metadata["executionViewport"]
			assert.False(t, hasViewport, "a width without a height must not create viewport metadata")
		}
	})

	t.Run("zero viewport dimensions", func(t *testing.T) {
		zeroVal := int32(0)
		workflow := makeTestWorkflow(
			uuid.New(),
			"zero-viewport",
			[]*basworkflows.WorkflowNodeV2{
				{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			},
			[]*basworkflows.WorkflowEdgeV2{},
			&basworkflows.WorkflowSettingsV2{
				ViewportWidth:  &zeroVal,
				ViewportHeight: &zeroVal,
			},
		)

		plan, err := Compile(t.Context(), workflow, Options{})
		require.NoError(t, err)
		// Zero dimensions should not create viewport metadata
		if plan.Metadata != nil {
			_, hasViewport := plan.Metadata["executionViewport"]
			assert.False(t, hasViewport)
		}
	})

	t.Run("negative viewport dimensions", func(t *testing.T) {
		negative := int32(-1)
		workflow := makeTestWorkflow(
			uuid.New(),
			"negative-viewport",
			[]*basworkflows.WorkflowNodeV2{
				{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
			},
			[]*basworkflows.WorkflowEdgeV2{},
			&basworkflows.WorkflowSettingsV2{ViewportWidth: &negative, ViewportHeight: &negative},
		)
		plan, err := Compile(t.Context(), workflow, Options{})
		require.NoError(t, err)
		if plan.Metadata != nil {
			_, hasViewport := plan.Metadata["executionViewport"]
			assert.False(t, hasViewport, "negative dimensions must not create viewport metadata")
		}
	})
}

// =============================================================================
// Position Handling Tests
// =============================================================================

func TestCompileWorkflow_NodePositions(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"positioned-flow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id:       "a",
				Action:   &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}},
				Position: &basbase.NodePosition{X: 100.5, Y: 200.75},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 1)
	require.NotNil(t, plan.Graph.Steps[0].SourcePos)
	assert.Equal(t, 100.5, plan.Graph.Steps[0].SourcePos["x"])
	assert.Equal(t, 200.75, plan.Graph.Steps[0].SourcePos["y"])
}

func TestCompileWorkflow_MissingPosition(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"no-position",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id:     "a",
				Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}},
				// No position field
			},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 1)
	assert.Nil(t, plan.Graph.Steps[0].SourcePos)
}

// =============================================================================
// Edge Condition Tests
// =============================================================================

func TestCompileWorkflow_EdgeConditions(t *testing.T) {
	for _, label := range []string{"success", "failure", "true", "false", "  error  ", ""} {
		t.Run(label, func(t *testing.T) {
			workflow := makeTestWorkflow(uuid.New(), "edge-condition", []*basworkflows.WorkflowNodeV2{
				{Id: "first", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_EVALUATE, Params: &basactions.ActionDefinition_Evaluate{Evaluate: &basactions.EvaluateParams{Expression: "true"}}}},
				{Id: "last", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_EVALUATE, Params: &basactions.ActionDefinition_Evaluate{Evaluate: &basactions.EvaluateParams{Expression: "true"}}}},
			}, []*basworkflows.WorkflowEdgeV2{{Id: "edge", Source: "first", Target: "last", Label: ptr(label)}})
			plan, err := Compile(t.Context(), workflow, Options{})
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(label), plan.Graph.Steps[0].Outgoing[0].Condition)

		})
	}
}

// =============================================================================
// Helper Function Tests
// =============================================================================

func TestUniqueStrings(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected []string
	}{
		{
			name:     "no duplicates",
			input:    []string{"a", "b", "c"},
			expected: []string{"a", "b", "c"},
		},
		{
			name:     "with duplicates",
			input:    []string{"a", "b", "a", "c", "b"},
			expected: []string{"a", "b", "c"},
		},
		{
			name:     "empty strings filtered",
			input:    []string{"a", "", "b", "  ", "c"},
			expected: []string{"a", "b", "c"},
		},
		{
			name:     "all empty",
			input:    []string{"", "  ", ""},
			expected: []string{},
		},
		{
			name:     "empty input",
			input:    []string{},
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := uniqueStrings(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// =============================================================================
// Loop Node Edge Cases
// =============================================================================

func TestCompileWorkflow_LoopWithNoBody(t *testing.T) {
	// A loop node without any body connections should produce an error.
	// The compiler requires at least one edge with "loopbody" source handle.
	workflow := makeTestWorkflow(
		uuid.New(),
		"loop-no-body",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "loop-orphan",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_LOOP,
					Params: &basactions.ActionDefinition_Loop{
						Loop: &basactions.LoopParams{
							LoopType:      basactions.LoopType_LOOP_TYPE_REPEAT,
							Count:         ptr(int32(5)),
							MaxIterations: ptr(int32(10)),
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{}, // No edges - no body connection
	)

	_, err := Compile(t.Context(), workflow, Options{})
	require.Error(t, err, "loop without body should produce an error")
	assert.Contains(t, err.Error(), "requires at least one body connection")
}

func TestCompileWorkflow_LoopWithMultipleBodySteps(t *testing.T) {
	// A loop with multiple body steps chained together.
	// Loop → body-step-1 → body-step-2 → body-step-3 → (continue back to loop)
	workflow := makeTestWorkflow(
		uuid.New(),
		"loop-multi-body",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "loop-main",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_LOOP,
					Params: &basactions.ActionDefinition_Loop{
						Loop: &basactions.LoopParams{
							LoopType:      basactions.LoopType_LOOP_TYPE_FOREACH,
							ArraySource:   ptr("${users}"),
							ItemVariable:  ptr("user"),
							IndexVariable: ptr("idx"),
							MaxIterations: ptr(int32(50)),
						},
					},
				},
				Position: &basbase.NodePosition{X: 0, Y: 0},
			},
			{
				Id: "body-step-1",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_CLICK,
					Params: &basactions.ActionDefinition_Click{
						Click: &basactions.ClickParams{Selector: "#user-${idx}"},
					},
				},
				Position: &basbase.NodePosition{X: 100, Y: 100},
			},
			{
				Id: "body-step-2",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_WAIT,
					Params: &basactions.ActionDefinition_Wait{
						Wait: &basactions.WaitParams{
							WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 500},
						},
					},
				},
				Position: &basbase.NodePosition{X: 200, Y: 100},
			},
			{
				Id: "body-step-3",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_SCREENSHOT,
					Params: &basactions.ActionDefinition_Screenshot{
						Screenshot: &basactions.ScreenshotParams{},
					},
				},
				Position: &basbase.NodePosition{X: 300, Y: 100},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			// Loop to first body step
			{
				Id:           "e-loop-to-body1",
				Source:       "loop-main",
				Target:       "body-step-1",
				SourceHandle: ptr("loopbody"),
			},
			// Chain body steps together
			{
				Id:     "e-body1-to-body2",
				Source: "body-step-1",
				Target: "body-step-2",
			},
			{
				Id:     "e-body2-to-body3",
				Source: "body-step-2",
				Target: "body-step-3",
			},
			// Last body step returns to loop
			{
				Id:           "e-body3-continue",
				Source:       "body-step-3",
				Target:       "loop-main",
				TargetHandle: ptr("loopcontinue"),
			},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.NotNil(t, plan.Graph)

	// Main plan should have only the loop step
	require.Len(t, plan.Graph.Steps, 1, "main plan should have 1 step (the loop)")

	loopStep := plan.Graph.Steps[0]
	assert.Equal(t, "loop-main", loopStep.NodeID)
	assertCompiledStepType(t, loopStep, basactions.ActionType_ACTION_TYPE_LOOP)

	// Loop body should have all 3 steps in correct order
	require.NotNil(t, loopStep.Loop, "loop step should have a body plan")
	require.Len(t, loopStep.Loop.Steps, 3, "loop body should have 3 steps")

	// Verify step order (topological sort should maintain edge order)
	assert.Equal(t, "body-step-1", loopStep.Loop.Steps[0].NodeID)
	assertCompiledStepType(t, loopStep.Loop.Steps[0], basactions.ActionType_ACTION_TYPE_CLICK)

	assert.Equal(t, "body-step-2", loopStep.Loop.Steps[1].NodeID)
	assertCompiledStepType(t, loopStep.Loop.Steps[1], basactions.ActionType_ACTION_TYPE_WAIT)

	assert.Equal(t, "body-step-3", loopStep.Loop.Steps[2].NodeID)
	assertCompiledStepType(t, loopStep.Loop.Steps[2], basactions.ActionType_ACTION_TYPE_SCREENSHOT)

	// Verify loop params
	assert.Equal(t, "${users}", loopStep.Action.GetLoop().GetArraySource())
	assert.Equal(t, "user", loopStep.Action.GetLoop().GetItemVariable())
	assert.Equal(t, "idx", loopStep.Action.GetLoop().GetIndexVariable())
}

// =============================================================================
// Data Preservation Tests
// =============================================================================

func TestCompileWorkflow_ParamsPreserved(t *testing.T) {
	workflow := makeTestWorkflow(
		uuid.New(),
		"params-test",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "input-node",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_INPUT,
					Params: &basactions.ActionDefinition_Input{
						Input: &basactions.InputParams{
							Selector: "#input",
							Value:    "hello world",
							Submit:   ptr(true),
						},
					},
				},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 1)

	input := plan.Graph.Steps[0].Action.GetInput()
	assert.Equal(t, "#input", input.GetSelector())
	assert.Equal(t, "hello world", input.GetValue())
	assert.Equal(t, true, input.GetSubmit())
}

func TestCompileWorkflow_WorkflowIDPreserved(t *testing.T) {
	workflowID := uuid.New()
	workflow := makeTestWorkflow(
		workflowID,
		"id-test",
		[]*basworkflows.WorkflowNodeV2{
			{Id: "a", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}}}},
		},
		[]*basworkflows.WorkflowEdgeV2{},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	assert.Equal(t, workflowID, plan.WorkflowID)
	assert.Equal(t, "id-test", plan.Metadata["workflowName"])
}

// Regression: wait durations were silently dropped and the driver fell back to
// its 1000ms default (scenario-qa knw-1784773788743993536).
func TestCompileWorkflow_WaitDurationPreserved(t *testing.T) {
	timeout := int32(20000)
	workflow := makeTestWorkflow(
		uuid.New(),
		"wait-duration-flow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "nav",
				Action: &basactions.ActionDefinition{
					Type:   basactions.ActionType_ACTION_TYPE_NAVIGATE,
					Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://example.com"}},
				},
			},
			{
				Id: "wait",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_WAIT,
					Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{
						WaitFor:   &basactions.WaitParams_DurationMs{DurationMs: 15000},
						TimeoutMs: &timeout,
					}},
				},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "e1", Source: "nav", Target: "wait"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 2)

	waitStep := plan.Graph.Steps[1]
	assertCompiledStepType(t, waitStep, basactions.ActionType_ACTION_TYPE_WAIT)

	waitParams := waitStep.Action.GetWait()
	require.NotNil(t, waitParams)
	assert.Equal(t, int32(15000), waitParams.GetDurationMs(), "wait duration must survive the snake_case marshal/compile roundtrip")
	assert.Equal(t, int32(20000), waitParams.GetTimeoutMs())
}

func TestCompileWorkflow_MultiWordParamsPreserved(t *testing.T) {
	clickCount := int32(2)
	delayMs := int32(250)
	clearFirst := true
	workflow := makeTestWorkflow(
		uuid.New(),
		"multi-word-params-flow",
		[]*basworkflows.WorkflowNodeV2{
			{
				Id: "click",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_CLICK,
					Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{
						Selector:   "#btn",
						ClickCount: &clickCount,
						DelayMs:    &delayMs,
					}},
				},
			},
			{
				Id: "input",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_INPUT,
					Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{
						Selector:   "#field",
						Value:      "hello",
						ClearFirst: &clearFirst,
					}},
				},
			},
		},
		[]*basworkflows.WorkflowEdgeV2{
			{Id: "e1", Source: "click", Target: "input"},
		},
	)

	plan, err := Compile(t.Context(), workflow, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 2)

	clickParams := plan.Graph.Steps[0].Action.GetClick()
	require.NotNil(t, clickParams)
	assert.Equal(t, int32(2), clickParams.GetClickCount())
	assert.Equal(t, int32(250), clickParams.GetDelayMs())

	inputParams := plan.Graph.Steps[1].Action.GetInput()
	require.NotNil(t, inputParams)
	assert.True(t, inputParams.GetClearFirst())
}

func TestCompileWorkflowToContractsUsesCompiledTypedActions(t *testing.T) {
	executionID := uuid.New()
	workflow := makeTestWorkflow(
		uuid.New(),
		"typed-contract-flow",
		[]*basworkflows.WorkflowNodeV2{{
			Id: "wait",
			Action: &basactions.ActionDefinition{
				Type: basactions.ActionType_ACTION_TYPE_WAIT,
				Params: &basactions.ActionDefinition_Wait{Wait: &basactions.WaitParams{
					WaitFor: &basactions.WaitParams_DurationMs{DurationMs: 4321},
				}},
			},
		}},
		nil,
	)

	plan, err := Compile(context.Background(), workflow, Options{ExecutionID: executionID})
	require.NoError(t, err)
	require.Len(t, plan.Instructions, 1)
	require.NotNil(t, plan.Instructions[0].Action)
	assert.Equal(t, contracts.ExecutionPlanSchemaVersionV2, plan.SchemaVersion)
	require.Len(t, plan.Pages, 1)
	assert.True(t, plan.Pages[0].IsInitial)
	require.NotNil(t, plan.Instructions[0].PageID)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)
	require.NotNil(t, plan.Graph.Steps[0].PageID)
	assert.Equal(t, plan.Pages[0].ID, *plan.Instructions[0].PageID)
	assert.Equal(t, plan.Pages[0].ID, *plan.Graph.Steps[0].PageID)
	assert.Equal(t, int32(4321), plan.Instructions[0].Action.GetWait().GetDurationMs())
	require.NotNil(t, plan.Graph.Steps[0].Action)
	assert.Equal(t, int32(4321), plan.Graph.Steps[0].Action.GetWait().GetDurationMs())
}

func TestCompileWorkflowToContractsPreservesNodeExecutionSettings(t *testing.T) {
	continueOnError := true
	workflow := makeTestWorkflow(
		uuid.New(),
		"recoverable-contract-flow",
		[]*basworkflows.WorkflowNodeV2{{
			Id: "recoverable-click",
			Action: &basactions.ActionDefinition{
				Type:   basactions.ActionType_ACTION_TYPE_CLICK,
				Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: ".missing"}},
			},
			ExecutionSettings: &basworkflows.NodeExecutionSettings{ContinueOnError: &continueOnError},
		}},
		nil,
	)

	plan, err := Compile(context.Background(), workflow, Options{ExecutionID: uuid.New()})
	require.NoError(t, err)
	require.Len(t, plan.Instructions, 1)
	require.NotNil(t, plan.Graph)
	require.Len(t, plan.Graph.Steps, 1)
	assert.Equal(t, true, plan.Instructions[0].Context["continueOnError"])
	assert.Equal(t, true, plan.Graph.Steps[0].Context["continueOnError"])
}

func TestWorkflowBoundariesRejectMalformedGraphs(t *testing.T) {
	node := func(id string) *basworkflows.WorkflowNodeV2 {
		return &basworkflows.WorkflowNodeV2{Id: id, Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_EVALUATE, Params: &basactions.ActionDefinition_Evaluate{Evaluate: &basactions.EvaluateParams{Expression: "true"}}}}
	}
	for name, flow := range map[string]*basworkflows.WorkflowDefinitionV2{
		"nil": nil, "empty": {}, "empty ID": {Nodes: []*basworkflows.WorkflowNodeV2{node("")}},
		"duplicate ID":   {Nodes: []*basworkflows.WorkflowNodeV2{node("a"), node("a")}},
		"missing action": {Nodes: []*basworkflows.WorkflowNodeV2{{Id: "a"}}},
		"missing target": {Nodes: []*basworkflows.WorkflowNodeV2{node("a")}, Edges: []*basworkflows.WorkflowEdgeV2{{Source: "a", Target: "missing"}}},
		"missing source": {Nodes: []*basworkflows.WorkflowNodeV2{node("a")}, Edges: []*basworkflows.WorkflowEdgeV2{{Source: "missing", Target: "a"}}},
		"cycle":          {Nodes: []*basworkflows.WorkflowNodeV2{node("a")}, Edges: []*basworkflows.WorkflowEdgeV2{{Source: "a", Target: "a"}}},
		"disconnected":   {Nodes: []*basworkflows.WorkflowNodeV2{node("a"), node("b")}},
	} {
		t.Run(name, func(t *testing.T) {
			entry, exits, err := WorkflowBoundaries(flow)
			require.Error(t, err)
			require.Empty(t, entry)
			require.Nil(t, exits)
		})
	}
}

func TestWorkflowBoundariesUsesTopologyWithoutResolvingTargets(t *testing.T) {
	flow := &basworkflows.WorkflowDefinitionV2{Nodes: []*basworkflows.WorkflowNodeV2{
		{Id: "click", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "@selector/not-resolved-by-topology"}}}},
		{Id: "navigate", Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{DestinationType: ptr(basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO), Scenario: ptr("not-resolved-by-topology")}}}},
	}, Edges: []*basworkflows.WorkflowEdgeV2{{Source: "navigate", Target: "click"}}}
	before := proto.Clone(flow)
	entry, exits, err := WorkflowBoundaries(flow)
	require.NoError(t, err)
	require.Equal(t, "navigate", entry)
	require.Equal(t, []string{"click"}, exits)
	require.True(t, proto.Equal(before, flow), "topology queries must preserve caller action and edge definitions")
}
