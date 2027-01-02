package compiler

import (
	"context"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/proto"
)

func typedSequence(n int) *api.WorkflowSummary {
	def := &workflows.WorkflowDefinitionV2{
		Settings: &workflows.WorkflowSettingsV2{
			ViewportWidth: proto.Int32(412), ViewportHeight: proto.Int32(915),
			EntrySelector: proto.String("  #ready  "), EntrySelectorTimeoutMs: proto.Int32(850),
			TimeoutMs: proto.Int32(12500),
		},
		Metadata: &workflows.WorkflowMetadataV2{Labels: map[string]string{"session_reuse_mode": "fresh"}},
	}
	for index := 0; index < n; index++ {
		id := "wait-" + strconv.Itoa(index)
		def.Nodes = append(def.Nodes, &workflows.WorkflowNodeV2{
			Id:                id,
			ExecutionSettings: &workflows.NodeExecutionSettings{TimeoutMs: proto.Int32(2200), ContinueOnError: proto.Bool(false)},
			Action:            &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{Wait: &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#panel-" + id}}}},
		})
		if index > 0 {
			def.Edges = append(def.Edges, &workflows.WorkflowEdgeV2{Source: def.Nodes[index-1].Id, Target: id})
		}
	}
	return &api.WorkflowSummary{Id: uuid.NewString(), Name: "Typed sequence", FlowDefinition: def}
}

func BenchmarkTypedGraphCompilation(b *testing.B) {
	source := typedSequence(100)
	b.ReportAllocs()
	for b.Loop() {
		plan, err := Compile(b.Context(), source, Options{})
		if err != nil || len(plan.Graph.Steps) != 100 {
			b.Fatalf("unexpected plan: %v", err)
		}
	}
}

func TestTypedGraphPreservesNativeSettingsAndCallerData(t *testing.T) {
	source := typedSequence(3)
	original := proto.Clone(source)
	plan, err := Compile(t.Context(), source, Options{})
	require.NoError(t, err)
	require.Len(t, plan.Graph.Steps, 3)
	require.Equal(t, map[string]any{
		"workflowName": source.Name, "executionViewport": map[string]any{"width": 412, "height": 915},
		"entrySelector": "#ready", "entrySelectorTimeoutMs": 850, "executionTimeoutMs": 12500, "sessionReuseMode": "fresh",
	}, plan.Metadata)
	require.Equal(t, map[string]any{"timeoutMs": 2200, "continueOnError": false}, plan.Graph.Steps[0].Context)
	plan.Graph.Steps[1].Action.GetWait().WaitFor = &actions.WaitParams_Selector{Selector: "#new"}
	plan.Graph.Steps[1].Context["timeoutMs"] = 1
	require.True(t, proto.Equal(original, source), "execution plans cannot modify the caller's authored graph")
}

func BenchmarkSelectorWorkflowCompilation(b *testing.B) {
	source := typedSequence(100)
	root := b.TempDir()
	selectors := make(map[string]string)
	for i, node := range source.FlowDefinition.Nodes {
		name := "panel" + strconv.Itoa(i)
		selectors[name] = "#" + name
		node.Action.GetWait().WaitFor = &actions.WaitParams_Selector{Selector: "@selector/" + name}
	}
	writeSelectorManifest(b, root, selectors)
	b.ReportAllocs()
	for b.Loop() {
		plan, err := Compile(b.Context(), source, Options{ProjectRoot: root})
		if err != nil {
			b.Fatal(err)
		}
		if plan.Graph.Steps[99].Action.GetWait().GetSelector() != "#panel99" {
			b.Fatal("expected a resolved selector")
		}
	}
}

func TestTypedGraphSharesSelectorsOnlyWithinOneCompilation(t *testing.T) {
	root := t.TempDir()
	writeSelectorManifest(t, root, map[string]string{"field": "#old"})
	source := typedSequence(2)
	for _, node := range source.FlowDefinition.Nodes {
		node.Action.GetWait().WaitFor = &actions.WaitParams_Selector{Selector: "@selector/field"}
	}
	target := compileTarget{selectorRoot: root}
	before, err := target.compileFlow(t.Context(), flowFragment{definition: flowDefinition{Nodes: source.FlowDefinition.Nodes[:1]}})
	require.NoError(t, err)
	require.Equal(t, "#old", before.Steps[0].Action.GetWait().GetSelector())
	writeSelectorManifest(t, root, map[string]string{"field": "#updated"})
	child, err := target.compileFlow(t.Context(), flowFragment{definition: flowDefinition{Nodes: source.FlowDefinition.Nodes[1:]}})
	require.NoError(t, err)
	require.Equal(t, "#old", child.Steps[0].Action.GetWait().GetSelector())
	next, err := Compile(t.Context(), source, Options{ProjectRoot: root})
	require.NoError(t, err)
	for _, step := range next.Graph.Steps {
		require.Equal(t, "#updated", step.Action.GetWait().GetSelector())
	}
	require.Equal(t, "@selector/field", source.FlowDefinition.Nodes[0].Action.GetWait().GetSelector())
}

func TestCompileWorkflowRejectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	plan, err := Compile(ctx, typedSequence(2), Options{})
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, plan)
}
