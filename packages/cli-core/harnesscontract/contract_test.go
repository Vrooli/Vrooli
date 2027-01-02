package harnesscontract

import (
	"strings"
	"testing"
)

func TestEmbeddedContractIsValidAndComplete(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatalf("embedded contract: %v", err)
	}
	if contract.Harness.ID != "opencode" {
		t.Fatalf("harness id = %q", contract.Harness.ID)
	}
	for _, name := range []string{"run", "tool_call", "provider_request", "model_lifecycle", "compaction", "subagent", "permission"} {
		if _, ok := contract.Machine(name); !ok {
			t.Fatalf("missing state machine %q", name)
		}
	}
	for _, id := range []string{"submit", "message", "interrupt", "compact", "set_sampling", "set_model", "append_prompt", "spawn_subagent", "decide_permission"} {
		if _, ok := contract.Operation(id); !ok {
			t.Fatalf("missing control %q", id)
		}
	}
	if contract.Measurement.MinTurns <= 0 {
		t.Fatal("measurement thresholds must be declared")
	}
	required := contract.RequiredProbes()
	for _, probe := range []string{"structured_call", "argument_fidelity", "multi_turn_result", "error_reporting", "no_silent_retry", "no_empty_completion"} {
		if !contains(required, probe) {
			t.Fatalf("required probes %v do not include %q", required, probe)
		}
	}
}

func TestValidateReportsAllGraphDefects(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	broken := *contract
	broken.Machines = map[string]*Machine{
		"broken": {
			Initial: "a",
			States: []State{
				{ID: "a"},
				{ID: "b"},
				{ID: "island"},
				{ID: "done", Terminal: true},
			},
			Events: []string{"go", "stop"},
			Transitions: []Transition{
				{From: "a", Event: "go", To: "b"},
				{From: "a", Event: "go", To: "done"},
				{From: "b", Event: "stop", To: "done"},
				{From: "done", Event: "go", To: "a"},
			},
		},
	}
	err = broken.Validate()
	if err == nil {
		t.Fatal("expected validation error")
	}
	message := err.Error()
	for _, want := range []string{"nondeterministic", "unreachable", "terminal state"} {
		if !strings.Contains(message, want) {
			t.Fatalf("validation error %q does not mention %q", message, want)
		}
	}
}

func TestWalkRejectsUndeclaredEvent(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	machine, _ := contract.Machine("run")
	result := machine.Walk([]string{"start", "tool_call", "teleport"})
	if result.Valid {
		t.Fatalf("walk with undeclared event should fail: %+v", result)
	}
	if !strings.Contains(result.Error, "teleport") {
		t.Fatalf("error = %q", result.Error)
	}
	if result.FinalState != "awaiting_tool" {
		t.Fatalf("final state = %q", result.FinalState)
	}
}

func TestWalkAcceptsCompleteRun(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	machine, _ := contract.Machine("run")
	result := machine.Walk([]string{"start", "tool_call", "permission_request", "permission_grant", "tool_result", "compact_start", "compact_done", "finish"})
	if !result.Valid {
		t.Fatalf("valid run rejected: %s", result.Error)
	}
	if result.FinalState != "completed" {
		t.Fatalf("final state = %q", result.FinalState)
	}
	if len(result.Steps) != 8 {
		t.Fatalf("steps = %d", len(result.Steps))
	}
}

func contains(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func TestEveryDeclaredMachineHasATerminalPath(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string][]string{
		"compaction": {"start", "summary", "finish"},
		"subagent":   {"admit", "start", "finish"},
		"permission": {"grant"},
	}
	for name, events := range paths {
		machine, ok := contract.Machine(name)
		if !ok {
			t.Fatalf("missing machine %q", name)
		}
		result := machine.Walk(events)
		if !result.Valid {
			t.Fatalf("%s trace %v invalid: %s", name, events, result.Error)
		}
		state, _ := machine.state(result.FinalState)
		if !state.Terminal {
			t.Fatalf("%s ended at non-terminal state %q", name, result.FinalState)
		}
	}
}

func TestControlsMustReferenceDeclaredRunStates(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	broken := *contract
	broken.Controls.Operations = append(append([]Operation(nil), contract.Controls.Operations...),
		Operation{ID: "teleport", Description: "impossible", Effect: "nowhere", RequiresState: []string{"hyperspace"}})
	err = broken.Validate()
	if err == nil || !containsSubstring(err.Error(), "undeclared run state") {
		t.Fatalf("expected an undeclared-state error, got %v", err)
	}
}

func TestMeasurementThresholdsMustBeRates(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	broken := *contract
	broken.Measurement.MaxEmptyCompletionRate = 1.5
	err = broken.Validate()
	if err == nil || !containsSubstring(err.Error(), "max_empty_completion_rate") {
		t.Fatalf("expected a threshold error, got %v", err)
	}
}

func containsSubstring(value, needle string) bool {
	for index := 0; index+len(needle) <= len(value); index++ {
		if value[index:index+len(needle)] == needle {
			return true
		}
	}
	return false
}
