package executor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	autocompiler "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

func TestSelectorResolutionRequiresProjectRootContext(t *testing.T) {
	t.Parallel()

	projectRoot := t.TempDir()
	manifestPath := filepath.Join(projectRoot, "ui", "src", "consts", "selectors.manifest.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatalf("mkdir manifest dir: %v", err)
	}
	manifest := []byte(`{"selectors":{"workspace.newTerminalButton":{"selector":"[data-testid=\"new-terminal-button\"]"}}}`)
	if err := os.WriteFile(manifestPath, manifest, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	workflow := &basapi.WorkflowSummary{
		Id:             uuid.NewString(),
		Name:           "selector-resolution",
		FlowDefinition: waitSelectorFlow("@selector/workspace.newTerminalButton"),
	}

	noRoot, err := autocompiler.Compile(context.Background(), workflow, autocompiler.Options{ExecutionID: uuid.New()})
	if err != nil {
		t.Fatalf("compile without project root: %v", err)
	}
	noRootSelector := instructionSelector(noRoot.Instructions[0])
	if noRootSelector != "@selector/workspace.newTerminalButton" {
		t.Fatalf("expected unresolved selector without project root, got %q", noRootSelector)
	}

	withRoot, err := autocompiler.Compile(context.Background(), workflow, autocompiler.Options{ExecutionID: uuid.New(), ProjectRoot: projectRoot})
	if err != nil {
		t.Fatalf("compile with project root: %v", err)
	}
	withRootSelector := instructionSelector(withRoot.Instructions[0])
	if withRootSelector != "[data-testid=\"new-terminal-button\"]" {
		t.Fatalf("expected resolved selector with project root, got %q", withRootSelector)
	}
}

func waitSelectorFlow(selector string) *basworkflows.WorkflowDefinitionV2 {
	state := basactions.WaitState_WAIT_STATE_VISIBLE
	return &basworkflows.WorkflowDefinitionV2{
		Nodes: []*basworkflows.WorkflowNodeV2{
			{
				Id: "wait",
				Action: &basactions.ActionDefinition{
					Type: basactions.ActionType_ACTION_TYPE_WAIT,
					Params: &basactions.ActionDefinition_Wait{
						Wait: &basactions.WaitParams{
							WaitFor: &basactions.WaitParams_Selector{Selector: selector},
							State:   &state,
						},
					},
				},
			},
		},
		Edges: []*basworkflows.WorkflowEdgeV2{},
	}
}

func instructionSelector(instr contracts.CompiledInstruction) string {
	if instr.Action == nil {
		return ""
	}
	wait := instr.Action.GetWait()
	if wait == nil {
		return ""
	}
	return wait.GetSelector()
}
