package state

import (
	"github.com/stretchr/testify/require"
	act "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"google.golang.org/protobuf/proto"
	"testing"
)

func TestResolveInstructionPreservesArgumentTypes(t *testing.T) {
	action := &act.ActionDefinition{Type: act.ActionType_ACTION_TYPE_SUBFLOW, Params: &act.ActionDefinition_Subflow{Subflow: &act.SubflowParams{
		Target: &act.SubflowParams_WorkflowPath{WorkflowPath: "actions/${@params/name}.json"},
		Args: contracts.ToJsonValueMap(map[string]any{
			"count": "${@params/count}", "flag": "{{@params/flag}}", "rows": "${@params/rows}",
			"nested": map[string]any{"fields": []any{"${@params/count}", "prefix-${@params/flag}"}},
			"fixed":  int64(9007199254740993), "literal": "${@params/literal}",
		}),
	}}}
	original := proto.CloneOf(action)
	source := contracts.CompiledInstruction{Action: action, Context: map[string]any{"index": "${@params/count}"}}
	params := map[string]any{"name": "use", "count": 42, "flag": false, "rows": []any{map[string]any{"value": true}}, "literal": "${@params/name}"}
	bound, err := NewInterpolator(New(nil, params, nil)).ResolveInstruction(source)
	require.NoError(t, err)
	child := bound.Action.GetSubflow()
	require.Equal(t, "actions/use.json", child.GetWorkflowPath())
	require.Equal(t, int64(42), child.Args["count"].GetIntValue())
	require.Equal(t, false, contracts.JsonValueToAny(child.Args["flag"]))
	require.Equal(t, "prefix-false", child.Args["nested"].GetObjectValue().GetFields()["fields"].GetListValue().GetValues()[1].GetStringValue())
	require.Equal(t, params["rows"], contracts.JsonValueToAny(child.Args["rows"]))
	require.Equal(t, int64(9007199254740993), child.Args["fixed"].GetIntValue())
	require.Equal(t, "${@params/name}", child.Args["literal"].GetStringValue())
	require.Equal(t, 42, bound.Context["index"])
	require.Equal(t, "${@params/count}", source.Context["index"])
	require.True(t, proto.Equal(original, source.Action))
}

func TestResolveInstructionKeepsTextFieldsStrings(t *testing.T) {
	action := &act.ActionDefinition{Type: act.ActionType_ACTION_TYPE_CLICK, Params: &act.ActionDefinition_Click{Click: &act.ClickParams{Selector: "${@params/id}"}}}
	bound, err := NewInterpolator(New(nil, map[string]any{"id": 12}, nil)).ResolveInstruction(contracts.CompiledInstruction{Action: action})
	require.NoError(t, err)
	require.Equal(t, "12", bound.Action.GetClick().Selector)
	require.Equal(t, "${@params/id}", action.GetClick().Selector)
}

func TestResolveReferenceRejectsUnterminatedLiteral(t *testing.T) {
	resolver := NewInterpolator(NewFromStore(nil))
	if _, ok := resolver.ResolveReference("${'}"); ok {
		t.Fatal("unterminated literal resolved")
	}
}
