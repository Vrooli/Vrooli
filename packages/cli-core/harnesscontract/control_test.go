package harnesscontract

import (
	"strings"
	"testing"
)

func TestControlUsesMachineTransitions(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	allowed := contract.Control(ControlRequest{Operation: "submit"}, "queued")
	if !allowed.Allowed || allowed.From != "queued" || allowed.Event != "start" || allowed.To != "running" {
		t.Fatalf("submit from queued = %+v", allowed)
	}
	blocked := contract.Control(ControlRequest{Operation: "submit"}, "running")
	if blocked.Allowed {
		t.Fatalf("submit from running must be blocked: %+v", blocked)
	}
	if !strings.Contains(blocked.Reason, "not valid in state") {
		t.Fatalf("blocked reason = %q", blocked.Reason)
	}
}

func TestControlRequiresDeclaredCapabilities(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	blocked := contract.Control(ControlRequest{Operation: "compact"}, "running")
	if blocked.Allowed || len(blocked.MissingCapabilities) != 1 || blocked.MissingCapabilities[0] != "tools" {
		t.Fatalf("compact without tools = %+v", blocked)
	}
	allowed := contract.Control(ControlRequest{Operation: "compact", Capabilities: []string{"code", "tools"}}, "running")
	if !allowed.Allowed || allowed.To != "compacting" {
		t.Fatalf("compact with tools = %+v", allowed)
	}
}

func TestControlRequiresExplicitEventWhenAmbiguous(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := contract.Control(ControlRequest{Operation: "decide_permission"}, "awaiting_permission")
	if ambiguous.Allowed || !strings.Contains(ambiguous.Reason, "multiple outcomes") {
		t.Fatalf("ambiguous decision = %+v", ambiguous)
	}
	granted := contract.Control(ControlRequest{Operation: "decide_permission", Event: "permission_grant"}, "awaiting_permission")
	if !granted.Allowed || granted.To != "awaiting_tool" {
		t.Fatalf("grant = %+v", granted)
	}
	denied := contract.Control(ControlRequest{Operation: "decide_permission", Event: "permission_deny"}, "awaiting_permission")
	if !denied.Allowed || denied.To != "running" {
		t.Fatalf("deny = %+v", denied)
	}
}

func TestControlRejectsUnknownOrUnsupportedEvent(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	unknown := contract.Control(ControlRequest{Operation: "teleport"}, "running")
	if unknown.Allowed || !strings.Contains(unknown.Reason, "unknown operation") {
		t.Fatalf("unknown operation = %+v", unknown)
	}
	wrongEvent := contract.Control(ControlRequest{Operation: "compact", Event: "finish", Capabilities: []string{"tools"}}, "running")
	if wrongEvent.Allowed || !strings.Contains(wrongEvent.Reason, "offers events") {
		t.Fatalf("unsupported event = %+v", wrongEvent)
	}
}

func TestPlanPropagatesStateAndStopsAtBlockedStep(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	valid := contract.Plan([]ControlRequest{
		{Operation: "submit"},
		{Operation: "message"},
		{Operation: "set_model"},
		{Operation: "interrupt"},
	})
	if !valid.Valid || valid.RunState() != "cancelled" {
		t.Fatalf("valid plan = %+v", valid)
	}
	blocked := contract.Plan([]ControlRequest{{Operation: "submit"}, {Operation: "compact"}})
	if blocked.Valid || !strings.Contains(blocked.Error, "requires capabilities") {
		t.Fatalf("blocked plan = %+v", blocked)
	}
	if blocked.RunState() != "running" {
		t.Fatalf("blocked plan must keep the last valid state, got %q", blocked.RunState())
	}
}

func TestCancellationIsDistinctFromFailure(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, machineName := range []string{"tool_call", "provider_request", "permission"} {
		machine, ok := contract.Machine(machineName)
		if !ok {
			t.Fatalf("missing machine %q", machineName)
		}
		result := machine.Walk([]string{"cancel"})
		if !result.Valid || result.FinalState != "cancelled" {
			t.Fatalf("%s cancel = %+v", machineName, result)
		}
		if state, _ := machine.state("cancelled"); !state.Terminal {
			t.Fatalf("%s cancelled is not terminal", machineName)
		}
		if state, ok := machine.state("failed"); ok && !state.Terminal {
			t.Fatalf("%s failed is not terminal", machineName)
		}
	}
}

func TestRunCompactionFailureIsRecoverable(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	run, _ := contract.Machine("run")
	result := run.Walk([]string{"start", "compact_start", "compact_fail", "finish"})
	if !result.Valid {
		t.Fatalf("recoverable compaction walk = %+v", result)
	}
	if result.FinalState != "completed" {
		t.Fatalf("final state = %q, want completed", result.FinalState)
	}
	fatal := run.Walk([]string{"start", "compact_start", "fail"})
	if !fatal.Valid || fatal.FinalState != "failed" {
		t.Fatalf("fatal compaction walk = %+v", fatal)
	}
}
