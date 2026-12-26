package executor

import (
	"strings"
	"testing"

	"github.com/vrooli/api-core/uiselectors"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
)

func TestRuntimeSelectorsEscapeWithoutMutatingPlan(t *testing.T) {
	manifest := map[string]interface{}{"dynamicSelectors": map[string]interface{}{"row": map[string]interface{}{"testIdPattern": "row-${id}", "params": []interface{}{map[string]interface{}{"name": "id", "type": "string"}}}}}
	frozen := uiselectors.ResolveReference(`@selector/row(id="${@params/id}")`, manifest)
	action := &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: frozen}}}
	for id, escaped := range map[string]string{`a"b`: `a\22 b`, `c\d`: `c\5c d`, `${@params/hidden}`: `${@params/hidden}`} {
		resolved, err := state.NewInterpolator(state.New(nil, map[string]any{"id": id, "hidden": "wrong"}, nil)).ResolveInstruction(contracts.CompiledInstruction{Action: action})
		if err != nil {
			t.Fatal(err)
		}
		want := `[data-testid="row-` + escaped + `"]`
		if resolved.Action.GetClick().Selector != want {
			t.Fatalf("got %q want %q", resolved.Action.GetClick().Selector, want)
		}
		if action.GetClick().Selector != frozen {
			t.Fatal("compiled plan mutated")
		}
	}
	if _, err := state.NewInterpolator(state.New(nil, nil, nil)).ResolveInstruction(contracts.CompiledInstruction{Action: action}); err == nil {
		t.Fatal("missing runtime argument accepted")
	}
	expression := uiselectors.EscapeExpressionSelector(frozen, '\'')
	got, err := uiselectors.ResolveDeferred(expression, func(string) (string, error) { return `a"b`, nil })
	if err != nil || !strings.Contains(got, `\\22 `) {
		t.Fatalf("deferred expression escaping: %q %v", got, err)
	}
}
