package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type fieldFixture struct {
	tree                  *driver.AccessibilityTree
	observations, actions int
	action                ActRequest
	observeErr, actErr    error
}

func (f *fieldFixture) AccessibilityTree(_ context.Context, session string) (*driver.AccessibilityTreeResponse, error) {
	f.observations++
	return &driver.AccessibilityTreeResponse{SessionID: session, PageID: "page", Tree: f.tree}, f.observeErr
}
func (f *fieldFixture) Act(_ context.Context, session string, request ActRequest) (ActionResult, error) {
	f.actions++
	f.action = request
	return ActionResult{SessionID: session, Outcome: contracts.StepOutcome{Success: true}}, f.actErr
}
func fieldPage() *fieldFixture {
	return &fieldFixture{tree: &driver.AccessibilityTree{URL: "https://app.example", Root: driver.AccessibilityTreeNode{Children: []driver.AccessibilityTreeNode{
		{Role: "button", Name: "Message", Ref: "e9"},
		{Role: "textbox", Name: "Message", Ref: "e1"},
	}}}}
}
func TestFieldTaskReobservesAndNeverSubmits(t *testing.T) {
	f := fieldPage()
	request := browserinteraction.Task{Operation: "focus_field", Origin: f.tree.URL, Field: "  message "}
	receipt, err := runFieldTask(context.Background(), f, "session", request)
	focus := f.action.Instruction.Action.GetFocus()
	if err != nil || !receipt.Success || focus.GetSelector() != "@bas-field-focus:e1" || !instructionUsesEphemeralAccessibilityRef(f.action.Instruction) {
		t.Fatalf("focus %v %v", receipt, err)
	}
	request.Operation = "dictate"
	request.Value = " Send message. "
	f.tree.Root.Children[1].Ref = "e2"
	receipt, err = runFieldTask(context.Background(), f, "session", request)
	input := f.action.Instruction.Action.GetInput()
	if err != nil || !receipt.Success || input.GetSelector() != "@bas-field-dictate:e2" || input.GetValue() != request.Value || input.GetSubmit() || input.ClearFirst == nil || input.GetClearFirst() || f.observations != 2 || f.actions != 2 || !instructionUsesEphemeralAccessibilityRef(f.action.Instruction) {
		t.Fatalf("dictate %v %v", receipt, err)
	}
	redacted, _, err := redactInstruction(f.action.Instruction, 1)
	data, _ := json.Marshal([]any{receipt, redacted})
	if err != nil || strings.Contains(string(data), "Send message") {
		t.Fatal("transcript disclosed in receipt or trace")
	}
}
func TestFieldTaskRefusesChangedOrUncertainTargets(t *testing.T) {
	for name, change := range map[string]func(*fieldFixture, *browserinteraction.Task){
		"other origin":        func(f *fieldFixture, _ *browserinteraction.Task) { f.tree.URL = "https://other.example" },
		"truncated":           func(f *fieldFixture, _ *browserinteraction.Task) { f.tree.Truncated = true },
		"malformed reference": func(f *fieldFixture, _ *browserinteraction.Task) { f.tree.Root.Children[1].Ref = "e1 >> css=body" },
		"ambiguous even without ref": func(f *fieldFixture, _ *browserinteraction.Task) {
			f.tree.Root.Children = append(f.tree.Root.Children, driver.AccessibilityTreeNode{Role: "searchbox", Name: "Message"})
		},
		"denied":             func(f *fieldFixture, _ *browserinteraction.Task) { f.observeErr = sessionpermission.ErrDenied },
		"arbitrary selector": func(_ *fieldFixture, r *browserinteraction.Task) { r.Selector = "body" },
		"extra text":         func(_ *fieldFixture, r *browserinteraction.Task) { r.Value = "delete" },
		"authority in URL":   func(_ *fieldFixture, r *browserinteraction.Task) { r.Origin = "https://foo@app.example" },
		"no match":           func(_ *fieldFixture, r *browserinteraction.Task) { r.Field = "Other" },
	} {
		t.Run(name, func(t *testing.T) {
			f := fieldPage()
			request := browserinteraction.Task{Operation: "focus_field", Origin: f.tree.URL, Field: "Message"}
			change(f, &request)
			if _, err := runFieldTask(context.Background(), f, "session", request); err == nil || f.actions != 0 {
				t.Fatal("expected rejection before dispatch")
			}
		})
	}
}
func TestFieldTaskNoRetryOnLostResponse(t *testing.T) {
	f := fieldPage()
	f.actErr = errors.New("lost receipt")
	receipt, err := runFieldTask(context.Background(), f, "session", browserinteraction.Task{Operation: "dictate", Origin: f.tree.URL, Field: "Message", Value: "hello"})
	if !errors.Is(err, f.actErr) || receipt.Success || f.actions != 1 {
		t.Fatal("uncertain action must not be retried or claimed")
	}
}
