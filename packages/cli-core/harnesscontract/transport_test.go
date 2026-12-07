package harnesscontract

import (
	"strings"
	"testing"
)

func TestPlanTransportBuildsOpenCodeAPICommand(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanTransport("message", "", TransportInput{
		SessionID: "ses_123", Text: "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"opencode", "api", "POST", "/api/session/ses_123/prompt",
		"--data", `{"text":"hello"}`}
	if strings.Join(plan.Command, " ") != strings.Join(want, " ") {
		t.Fatalf("command = %v\nwant %v", plan.Command, want)
	}
}

func TestPlanTransportOmitsBodyWhenTheBindingHasNone(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanTransport("interrupt", "", TransportInput{SessionID: "ses_123"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(plan.Command, " "), "--data") {
		t.Fatalf("interrupt must not send a body: %v", plan.Command)
	}
}

func TestPlanTransportSendsAnEmptyObjectForCompact(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanTransport("compact", "", TransportInput{SessionID: "ses_123"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan.Command, " "), `--data {}`) {
		t.Fatalf("compact must send an empty body: %v", plan.Command)
	}
}

func TestPlanTransportParsesModelRefAndEventInput(t *testing.T) {
	contract := mustLoad(t)
	modelPlan, err := contract.PlanTransport("set_model", "", TransportInput{
		SessionID: "ses_123", Model: "openrouter/deepseek/deepseek-v4.1-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(modelPlan.Command, " "), `"providerID":"openrouter"`) ||
		!strings.Contains(strings.Join(modelPlan.Command, " "), `"id":"deepseek/deepseek-v4.1-flash"`) {
		t.Fatalf("model body = %v", modelPlan.Body)
	}
	grant, err := contract.PlanTransport("decide_permission", "permission_grant", TransportInput{
		SessionID: "ses_123", RequestID: "req_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Body["decision"] != "once" {
		t.Fatalf("grant decision = %v", grant.Body["decision"])
	}
	always, err := contract.PlanTransport("decide_permission", "permission_grant", TransportInput{
		SessionID: "ses_123", RequestID: "req_1", Decision: "always",
	})
	if err != nil {
		t.Fatal(err)
	}
	if always.Body["decision"] != "always" {
		t.Fatalf("explicit decision was not preserved: %v", always.Body["decision"])
	}
}

func TestPlanTransportRefusesUnsupportedAndIncompleteControls(t *testing.T) {
	contract := mustLoad(t)
	if _, err := contract.PlanTransport("set_sampling", "", TransportInput{SessionID: "ses"}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("set_sampling error = %v", err)
	}
	if _, err := contract.PlanTransport("message", "", TransportInput{SessionID: "ses"}); err == nil || !strings.Contains(err.Error(), "requires input") {
		t.Fatalf("missing text error = %v", err)
	}
	if _, err := contract.PlanTransport("set_model", "", TransportInput{SessionID: "ses", Model: "bare"}); err == nil || !strings.Contains(err.Error(), "provider/model") {
		t.Fatalf("bad model error = %v", err)
	}
}

func TestPlanTransportSubagentAgentAndTitleAreOptional(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanTransport("spawn_subagent", "", TransportInput{SessionID: "ses_parent"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Body["parentID"] != "ses_parent" {
		t.Fatalf("body = %v", plan.Body)
	}
	if _, ok := plan.Body["agent"]; ok {
		t.Fatalf("optional agent should be absent: %v", plan.Body)
	}
}
