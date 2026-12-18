package harnesscontract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateRejectsUnusedEvent(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.Machines["run"].Events = append(broken.Machines["run"].Events, "teleport")
	assertInvalid(t, broken, "declared but never used")
}

func TestValidateRejectsStateThatCannotTerminate(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	machine := broken.Machines["run"]
	machine.States = append(machine.States, State{ID: "loop_a"}, State{ID: "loop_b"})
	machine.Events = append(machine.Events, "spin")
	machine.Transitions = append(machine.Transitions,
		Transition{From: "loop_a", Event: "spin", To: "loop_b"},
		Transition{From: "loop_b", Event: "spin", To: "loop_a"},
		Transition{From: "running", Event: "spin", To: "loop_a"},
	)
	assertInvalid(t, broken, "cannot reach a terminal state")
}

func TestValidateRejectsControlWithoutTransition(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.Controls.Operations = append(broken.Controls.Operations, Operation{
		ID: "rewind", Description: "impossible", Machine: "run", Events: []string{"finish"},
		RequiresState: []string{"queued"}, Effect: "queued -> completed",
	})
	assertInvalid(t, broken, "has no declared transition from run state")
}

func TestValidateRejectsControlWithUndeclaredMachineOrEvent(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.Controls.Operations = append(broken.Controls.Operations, Operation{
		ID: "dream", Description: "no such machine", Machine: "dream", Events: []string{"sleep"},
		RequiresState: []string{"asleep"}, Effect: "asleep -> awake",
	})
	assertInvalid(t, broken, "references undeclared machine")

	broken = cloneContract(t, contract)
	broken.Controls.Operations = append(broken.Controls.Operations, Operation{
		ID: "bad_event", Description: "no such event", Machine: "run", Events: []string{"teleport"},
		RequiresState: []string{"running"}, Effect: "running -> nowhere",
	})
	assertInvalid(t, broken, "uses undeclared event")
}

func TestValidateRejectsObservedValueToUndeclaredState(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.ObservedValues.FinishReason["ghost"] = []string{"haunting"}
	assertInvalid(t, broken, "maps to undeclared state")
}

func TestValidateRejectsDuplicateObservedValue(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.ObservedValues.ToolStatus["failed"] = append(broken.ObservedValues.ToolStatus["failed"], "completed")
	assertInvalid(t, broken, "maps value \"completed\" more than once")
}

func TestValidateRejectsStructuredTypeOutsideTaxonomy(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.ErrorTaxonomy.StructuredTypes["mystery.event"] = "not_a_category"
	assertInvalid(t, broken, "maps to undeclared category")
}

func TestValidateRejectsUppercaseStructuredType(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.ErrorTaxonomy.StructuredTypes["Permission.Rejected"] = "permission_denied"
	assertInvalid(t, broken, "must be lower-case")
}

func TestValidateRejectsRetryCategoryOutsideTaxonomy(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.Behavior.Retry.MaxAttemptsByCategory["imaginary"] = 2
	assertInvalid(t, broken, "not a declared taxonomy category")
}

func TestValidateRejectsDeadTaxonomyCategory(t *testing.T) {
	contract := mustLoad(t)
	broken := cloneContract(t, contract)
	broken.ErrorTaxonomy.Categories = append(broken.ErrorTaxonomy.Categories, Category{
		ID: "orphan", Owner: "harness", Remediation: "nothing can produce this",
	})
	assertInvalid(t, broken, "has no signal and no structured error type")
}

func TestObservedStateUsesDeclaredVocabulary(t *testing.T) {
	contract := mustLoad(t)
	cases := []struct {
		kind, value, want string
		ok                bool
	}{
		{ObservedFinishReason, "tool-calls", "completed", true},
		{ObservedFinishReason, "error", "failed", true},
		{ObservedFinishReason, "unknown", "indeterminate", true},
		{ObservedFinishReason, "", "indeterminate", true},
		{ObservedToolStatus, "completed", "succeeded", true},
		{ObservedToolStatus, "running", "executing", true},
		{ObservedCompactionStatus, "cancelled", "cancelled", true},
		{ObservedFinishReason, "invented", "", false},
	}
	for _, tc := range cases {
		got, ok := contract.ObservedState(tc.kind, tc.value)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("ObservedState(%q,%q) = %q,%t; want %q,%t", tc.kind, tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNormalizeModelIDIsIdempotentAndProviderQualified(t *testing.T) {
	cases := []struct {
		id, provider, wantID, wantProvider string
	}{
		{"deepseek-v4.1-flash", "opencode-go", "opencode-go/deepseek-v4.1-flash", "opencode-go"},
		{"opencode-go/deepseek-v4.1-flash", "opencode-go", "opencode-go/deepseek-v4.1-flash", "opencode-go"},
		{"deepseek/deepseek-v4.1-flash", "openrouter", "openrouter/deepseek/deepseek-v4.1-flash", "openrouter"},
		{"", "ollama", "", "ollama"},
		{"gemma4:12b", "", "gemma4:12b", ""},
	}
	for _, tc := range cases {
		id, provider := NormalizeModelID(tc.id, tc.provider)
		if id != tc.wantID || provider != tc.wantProvider {
			t.Fatalf("NormalizeModelID(%q,%q) = %q,%q; want %q,%q", tc.id, tc.provider, id, provider, tc.wantID, tc.wantProvider)
		}
	}
}

func TestValidateRejectsTransportBindingDefects(t *testing.T) {
	contract := mustLoad(t)

	broken := cloneContract(t, contract)
	op := operationForTest(broken, "message")
	op.Transport.Params = nil
	assertInvalid(t, broken, "path placeholder")

	broken = cloneContract(t, contract)
	op = operationForTest(broken, "message")
	op.Transport.Supported = false
	op.Transport.Reason = ""
	assertInvalid(t, broken, "unsupported but has no reason")

	broken = cloneContract(t, contract)
	op = operationForTest(broken, "decide_permission")
	op.Transport.EventInputs = nil
	assertInvalid(t, broken, "multiple events but no input mapping")

	broken = cloneContract(t, contract)
	op = operationForTest(broken, "spawn_subagent")
	op.Transport.FollowUp.Operation = "teleport"
	assertInvalid(t, broken, "follow-up names unknown operation")

	broken = cloneContract(t, contract)
	op = operationForTest(broken, "submit")
	op.Transport.CreatePath = "session"
	assertInvalid(t, broken, "create path must start")

	broken = cloneContract(t, contract)
	op = operationForTest(broken, "submit")
	op.Transport.CreateBody["title"] = TransportField{From: "title", Type: "mystery"}
	assertInvalid(t, broken, "create field")
}

func operationForTest(contract *Contract, id string) *Operation {
	for index := range contract.Controls.Operations {
		if contract.Controls.Operations[index].ID == id {
			return &contract.Controls.Operations[index]
		}
	}
	return nil
}

func mustLoad(t *testing.T) *Contract {
	t.Helper()
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	return contract
}

func cloneContract(t *testing.T, contract *Contract) *Contract {
	t.Helper()
	data, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	var clone Contract
	if err := json.Unmarshal(data, &clone); err != nil {
		t.Fatal(err)
	}
	return &clone
}

func assertInvalid(t *testing.T, contract *Contract, want string) {
	t.Helper()
	err := contract.Validate()
	if err == nil {
		t.Fatalf("expected validation error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("validation error %q does not contain %q", err.Error(), want)
	}
}
