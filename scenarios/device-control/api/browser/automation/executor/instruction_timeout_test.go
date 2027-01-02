package executor

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
)

func TestInstructionTimeoutHonorsCompiledNodeSettings(t *testing.T) {
	budget, actionBudget := int32(275), int32(400)
	node := &workflows.WorkflowNodeV2{
		Id: "observe", ExecutionSettings: &workflows.NodeExecutionSettings{TimeoutMs: &budget},
		Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{
			Wait: &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#ready"}},
		}},
	}
	plan, err := compiler.Compile(t.Context(), &api.WorkflowSummary{
		Id: uuid.NewString(), FlowDefinition: &workflows.WorkflowDefinitionV2{Nodes: []*workflows.WorkflowNodeV2{node}},
	}, compiler.Options{ExecutionID: uuid.New()})
	if err != nil || len(plan.Instructions) != 1 {
		t.Fatalf("compile one native step: %v", err)
	}
	step := plan.Instructions[0]
	plan.Metadata = map[string]any{"defaultTimeoutMs": float64(600)}
	check := func(want time.Duration) {
		t.Helper()
		if got := instructionTimeout(plan, step); got != want {
			t.Fatalf("timeout %s, want %s", got, want)
		}
	}
	check(275 * time.Millisecond)
	step.Action.GetWait().TimeoutMs = &actionBudget
	check(400 * time.Millisecond)
	step.Action.GetWait().TimeoutMs = nil
	step.Context["timeoutMs"] = float64(156)
	check(156 * time.Millisecond)
	step.Context["timeoutMs"] = float64(2.5)
	check(600 * time.Millisecond)
	step.Context = nil
	check(600 * time.Millisecond)
	plan.Metadata = nil
	check(0)
}
