package workflows

import (
	"testing"

	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

func TestCheckObserverDefinition(t *testing.T) {
	fresh := func() *workflowv1.WorkflowDefinitionV2 {
		return &workflowv1.WorkflowDefinitionV2{
			Metadata: &workflowv1.WorkflowMetadataV2{Labels: map[string]string{}},
			Nodes: []*workflowv1.WorkflowNodeV2{{Id: "watch", Action: &actions.ActionDefinition{
				Type:   actions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: "https://example.invalid/path"}},
			}}},
		}
	}
	if err := CheckObserverDefinition(fresh()); err != nil {
		t.Fatal(err)
	}
	if err := CheckObserverDefinition(nil); err == nil {
		t.Error("nil observer accepted")
	}
	for name, alter := range map[string]func(*workflowv1.WorkflowDefinitionV2){
		"empty": func(d *workflowv1.WorkflowDefinitionV2) { d.Nodes = nil },
		"nil":   func(d *workflowv1.WorkflowDefinitionV2) { d.Nodes[0] = nil },
		"click": func(d *workflowv1.WorkflowDefinitionV2) {
			d.Nodes[0].Action.Type = actions.ActionType_ACTION_TYPE_CLICK
		},
		"mismatch": func(d *workflowv1.WorkflowDefinitionV2) {
			d.Nodes[0].Action.Params = &actions.ActionDefinition_Click{Click: &actions.ClickParams{}}
		},
		"missing": func(d *workflowv1.WorkflowDefinitionV2) {
			d.Nodes[0].Action.Params = &actions.ActionDefinition_Navigate{}
		},
		"mode": func(d *workflowv1.WorkflowDefinitionV2) {
			d.Metadata.ExecutionMode = workflowv1.ExecutionMode_EXECUTION_MODE_MUTATING
		},
		"unknown mode": func(d *workflowv1.WorkflowDefinitionV2) { d.Metadata.ExecutionMode = 123 },
		"scheme":       func(d *workflowv1.WorkflowDefinitionV2) { d.Nodes[0].Action.GetNavigate().Url = "javascript:alert(1)" },
		"userinfo": func(d *workflowv1.WorkflowDefinitionV2) {
			d.Nodes[0].Action.GetNavigate().Url = "https://token@example.invalid"
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := fresh()
			alter(d)
			if err := CheckObserverDefinition(d); err == nil {
				t.Error("unsafe observer accepted")
			}
		})
	}
	for key, value := range map[string]string{"seed": "run", "reset": "database", "requires_confirmation": "yes", "routed_isolation": "routed", "execution_mode": "destructive"} {
		d := fresh()
		d.Metadata.Labels[key] = value
		if err := CheckObserverDefinition(d); err == nil {
			t.Errorf("unsafe label %s accepted", key)
		}
	}
}
