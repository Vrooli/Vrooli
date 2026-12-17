package validator

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/workflows"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	flow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	actiondefs "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestV2RejectsMalformedActions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action *actions.ActionDefinition
		code   string
	}{
		{"no action", nil, "WF_V2_ACTION_MISSING"},
		{"no type", &actions.ActionDefinition{}, "WF_V2_ACTION_TYPE_MISSING"},
		{"unknown type", &actions.ActionDefinition{Type: 999}, "WF_V2_ACTION_PARAMS"},
		{"missing params", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_EVALUATE}, "WF_V2_ACTION_PARAMS"},
		{"missing typed message", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{}}, "WF_V2_ACTION_PARAMS"},
		{"mismatched payload", &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#go"}}}, "WF_V2_ACTION_PARAMS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := (&Validator{}).ValidateV2(&flow.WorkflowDefinitionV2{Nodes: []*flow.WorkflowNodeV2{{Id: "guard", Action: tc.action}}})
			require.False(t, result.Valid)
			require.Len(t, result.Errors, 1)
			require.Equal(t, tc.code, result.Errors[0].Code)
			require.Equal(t, "guard", result.Errors[0].NodeID)
		})
	}
}

func TestV2ElementActionsRequireSelectors(t *testing.T) {
	for _, kind := range []actions.ActionType{actions.ActionType_ACTION_TYPE_CLICK, actions.ActionType_ACTION_TYPE_HOVER, actions.ActionType_ACTION_TYPE_FOCUS, actions.ActionType_ACTION_TYPE_BLUR, actions.ActionType_ACTION_TYPE_SELECT, actions.ActionType_ACTION_TYPE_INPUT, actions.ActionType_ACTION_TYPE_EXTRACT, actions.ActionType_ACTION_TYPE_ASSERT} {
		t.Run(kind.String(), func(t *testing.T) {
			a := &actions.ActionDefinition{Type: kind}
			field := actiondefs.ParamsField(kind)
			require.NotNil(t, field)
			params := a.ProtoReflect().Mutable(field).Message()
			def := &flow.WorkflowDefinitionV2{Nodes: []*flow.WorkflowNodeV2{{Id: "target", Action: a}}}
			result := (&Validator{}).ValidateV2(def)
			require.False(t, result.Valid)
			require.Equal(t, "WF_V2_SELECTOR_REQUIRED", result.Errors[0].Code)
			selector := params.Descriptor().Fields().ByName("selector")
			params.Set(selector, protoreflect.ValueOfString("@selector/pages.target"))
			require.True(t, (&Validator{}).ValidateV2(def).Valid)
		})
	}
}

func TestV2RejectsEditorOnlyNodeShape(t *testing.T) {
	_, err := workflows.DecodeDefinitionJSON([]byte(`{"nodes":[{"id":"click","type":"click","data":{"selector":"button"}}]}`))
	require.Error(t, err)
}
