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

func TestPlanTransportWritesSessionInstruction(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanTransport("append_prompt", "", TransportInput{
		SessionID: "ses_1", Text: "be terse",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Method != "PUT" || !strings.HasSuffix(plan.Path, "/instructions/entries/vrooli.prompt") {
		t.Fatalf("instruction plan = %+v", plan)
	}
	if plan.Body["value"] != "be terse" {
		t.Fatalf("instruction body = %v", plan.Body)
	}
	named, err := contract.PlanTransport("append_prompt", "", TransportInput{
		SessionID: "ses_1", Text: "be terse", Key: "vrooli.tone",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(named.Path, "/instructions/entries/vrooli.tone") {
		t.Fatalf("named instruction path = %q", named.Path)
	}
}

func TestPlanTransportMCPAndInstructionRemoval(t *testing.T) {
	contract := mustLoad(t)
	upsert, err := contract.PlanTransport("upsert_mcp_server", "", TransportInput{
		ServerName: "context7", Config: `{"command":"npx","args":["-y","context7"]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if upsert.Method != "PUT" || upsert.Path != "/api/experimental/mcp/context7" {
		t.Fatalf("upsert plan = %+v", upsert)
	}
	config, ok := upsert.Body["config"].(map[string]any)
	if !ok || config["command"] != "npx" {
		t.Fatalf("mcp config = %#v", upsert.Body["config"])
	}
	connect, err := contract.PlanTransport("connect_mcp_server", "", TransportInput{ServerName: "context7"})
	if err != nil || connect.Path != "/api/experimental/mcp/context7/connect" {
		t.Fatalf("connect = %+v err=%v", connect, err)
	}
	clear, err := contract.PlanTransport("clear_prompt", "", TransportInput{SessionID: "ses_1"})
	if err != nil || clear.Method != "DELETE" || !strings.HasSuffix(clear.Path, "/entries/vrooli.prompt") {
		t.Fatalf("clear prompt = %+v err=%v", clear, err)
	}
}

func TestPlanTransportWaitGenerateAndInbox(t *testing.T) {
	contract := mustLoad(t)
	wait, err := contract.PlanTransport("wait_session", "", TransportInput{SessionID: "ses_1"})
	if err != nil || wait.Method != "POST" || !strings.HasSuffix(wait.Path, "/wait") {
		t.Fatalf("wait plan = %+v err=%v", wait, err)
	}
	generate, err := contract.PlanTransport("generate_text", "", TransportInput{SessionID: "ses_1", Text: "summarize"})
	if err != nil || generate.Body["prompt"] != "summarize" {
		t.Fatalf("generate plan = %+v err=%v", generate, err)
	}
	steer, err := contract.PlanTransport("steer_inbox", "", TransportInput{SessionID: "ses_1", InboxID: "in_1"})
	if err != nil || steer.Body["delivery"] != "steer" {
		t.Fatalf("steer plan = %+v err=%v", steer, err)
	}
	queue, err := contract.PlanTransport("queue_inbox", "", TransportInput{SessionID: "ses_1", InboxID: "in_1"})
	if err != nil || queue.Body["delivery"] != "queue" {
		t.Fatalf("queue plan = %+v err=%v", queue, err)
	}
	cancel, err := contract.PlanTransport("cancel_inbox", "", TransportInput{SessionID: "ses_1", InboxID: "in_1"})
	if err != nil || cancel.Method != "DELETE" || !strings.HasSuffix(cancel.Path, "/inbox/in_1") {
		t.Fatalf("cancel plan = %+v err=%v", cancel, err)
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

func TestPlanCreateSessionBuildsTheCreateStep(t *testing.T) {
	contract := mustLoad(t)
	plan, err := contract.PlanCreateSession("submit", TransportInput{
		Title: "New run", Agent: "build", Model: "opencode-go/deepseek-v4.1-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Method != "POST" || plan.Path != "/api/session" {
		t.Fatalf("create plan = %+v", plan)
	}
	if plan.Body["title"] != "New run" || plan.Body["agent"] != "build" {
		t.Fatalf("create body = %v", plan.Body)
	}
	command := strings.Join(plan.Command, " ")
	if !strings.Contains(command, "/api/session") || !strings.Contains(command, `"providerID":"opencode-go"`) {
		t.Fatalf("create command = %s", command)
	}
	optional, err := contract.PlanCreateSession("submit", TransportInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(optional.Body) != 0 {
		t.Fatalf("optional create body = %v", optional.Body)
	}
}

func TestPlanCreateSessionRejectsOperationsWithoutCreate(t *testing.T) {
	contract := mustLoad(t)
	if _, err := contract.PlanCreateSession("message", TransportInput{}); err == nil {
		t.Fatal("message must not create a session")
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
