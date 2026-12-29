package agents

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	clitest "prompt-manager/cli/internal/testutil"
)

func TestCommandsRegistersAgentCommand(t *testing.T) {
	group := Commands(nil)
	if group.Title != "Agents" || len(group.Commands) != 2 || group.Commands[1].Name != "agent-folder" {
		t.Fatalf("unexpected command group: %+v", group)
	}
	command := group.Commands[0]
	if command.Name != "agent" || !command.NeedsAPI {
		t.Fatalf("unexpected command metadata: %+v", command)
	}
}

func TestUsageTextDocumentsSearch(t *testing.T) {
	if !strings.Contains(usageText(), "search, find") {
		t.Fatalf("usage text missing search command: %s", usageText())
	}
}

func TestListPrintsAgentsFromAPI(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("GET", "/agents", []Agent{
		{ID: "agent-1", DisplayName: "Planner", Status: "active"},
		{ID: "agent-2", DisplayName: "Reviewer", Status: "inactive"},
	})

	stdout, _, err := clitest.Output(t, func() error {
		return route(ctx, []string{"list"})
	})
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}

	if !strings.Contains(stdout, "Planner [agent-1] (active)") || !strings.Contains(stdout, "Reviewer [agent-2] (inactive)") {
		t.Fatalf("list output missing agents:\n%s", stdout)
	}
	req := ctx.LastRequest()
	if req.Method != "GET" || req.Path != "/agents" {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestCreateRequiresNameBeforeAPI(t *testing.T) {
	ctx := clitest.NewContext(t)

	err := route(ctx, []string{"create"})
	if err == nil || !strings.Contains(err.Error(), "usage: agent create <name>") {
		t.Fatalf("expected create usage error, got %v", err)
	}
	ctx.RequireNoRequests()
}

func TestCreateSendsPayloadAndPrintsCreatedAgent(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("POST", "/agents", Agent{ID: "agent-7", DisplayName: "Builder", Status: "active"})

	stdout, _, err := clitest.Output(t, func() error {
		return route(ctx, []string{
			"create", "Builder",
			"--description", "Builds plans",
			"--tags", "planning, review",
			"--body-color", "#111111",
		})
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	if !strings.Contains(stdout, "Created agent: Builder [agent-7]") {
		t.Fatalf("unexpected output:\n%s", stdout)
	}

	req := ctx.LastRequest()
	if req.Method != "POST" || req.Path != "/agents" {
		t.Fatalf("unexpected request: %+v", req)
	}
	payload, ok := req.Payload.(CreateAgentRequest)
	if !ok {
		t.Fatalf("unexpected payload type %T", req.Payload)
	}
	if payload.DisplayName != "Builder" || payload.Description != "Builds plans" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if payload.Appearance == nil || payload.Appearance.Body != "#111111" || payload.Appearance.Head == "" {
		t.Fatalf("unexpected appearance payload: %+v", payload.Appearance)
	}
	if got := strings.Join(payload.Tags, ","); got != "planning,review" {
		t.Fatalf("unexpected tags %q", got)
	}
}

func TestSearchAIFallbackUsesTextSearch(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Fail("POST", "/search/agents/ai", errors.New("ollama unavailable"))
	ctx.Respond("GET", "/search/agents", AgentSearchResponse{
		Total: 1,
		Query: "planner",
		Results: []AgentSearchResult{{
			ID:          "agent-1",
			DisplayName: "Planner",
			Status:      "active",
			Score:       0.9,
			Highlight:   "planner match",
		}},
	})

	stdout, stderr, err := clitest.Output(t, func() error {
		return route(ctx, []string{"search", "planner"})
	})
	if err != nil {
		t.Fatalf("search agents: %v", err)
	}
	if !strings.Contains(stderr, "AI search unavailable") {
		t.Fatalf("expected fallback warning, got %q", stderr)
	}
	if !strings.Contains(stdout, "Agent Search Results (1 found, text search)") || !strings.Contains(stdout, "Planner") {
		t.Fatalf("unexpected output:\n%s", stdout)
	}

	requests := ctx.Requests()
	if len(requests) != 2 {
		t.Fatalf("expected AI then text requests, got %+v", requests)
	}
	if requests[0].Method != "POST" || requests[0].Path != "/search/agents/ai" {
		t.Fatalf("unexpected AI request: %+v", requests[0])
	}
	if requests[1].Method != "GET" || requests[1].Path != "/search/agents" {
		t.Fatalf("unexpected text request: %+v", requests[1])
	}
	want := url.Values{"q": []string{"planner"}}
	if requests[1].Query.Encode() != want.Encode() {
		t.Fatalf("unexpected search query: %v", requests[1].Query)
	}
}

func TestVerifyConversation(t *testing.T) {
	const first = "7acf8d90-023b-4b1f-b39d-4c4b27756b7d"
	for _, team := range []string{"", "garden", "other"} {
		ctx := clitest.NewContext(t)
		ctx.Respond("GET", "/runs/run-1/events", map[string]any{"run_id": "run-1", "verified_conversation": conversationTarget{"ada", team, first}, "events": []string{"private transcript"}})
		out, _, err := clitest.Output(t, func() error {
			return route(ctx, []string{"verify-conversation", "ada", "--run", "run-1", "--first-request", first, "--team", "garden", "--json"})
		})
		if (err == nil) != (team == "garden") || strings.Contains(out, "private") || (err == nil && !strings.Contains(out, first)) {
			t.Fatalf("team %q output %s error %v", team, out, err)
		}
		r := ctx.LastRequest()
		if r.Method != "GET" || r.Query.Get("verify_only") != "true" || r.Query.Get("first_request_id") != first || r.Query.Get("agent_id") != "ada" || r.Query.Get("team_id") != "garden" {
			t.Fatalf("wrong request: %+v", r)
		}
	}
	ctx := clitest.NewContext(t)
	if route(ctx, []string{"verify-conversation", "ada", "--run", "run-1"}) == nil {
		t.Fatal("missing first request accepted")
	}
	ctx.RequireNoRequests()
}

func TestListConversations(t *testing.T) {
	for _, team := range []string{"", "garden"} {
		ctx := clitest.NewContext(t)
		args := []string{"conversations", "ada"}
		if team != "" {
			args = append(args, "--team", team, "--json")
		}
		ctx.Respond("GET", "/conversation-threads", []map[string]string{
			{"agentId": "ada", "teamId": team, "firstRequestId": "first", "runId": "run-1", "createdAt": "2026-12-14", "message": "private"},
			{"agentId": "ada", "teamId": team, "firstRequestId": "second"},
		})
		out, _, err := clitest.Output(t, func() error { return route(ctx, args) })
		if err != nil || !strings.Contains(out, "run-1") || !strings.Contains(out, "second") || strings.Contains(out, "private") {
			t.Fatalf("output %q error %v", out, err)
		}
		if team == "" && !strings.Contains(out, "(pending)") || team != "" && !strings.Contains(out, `"runId":""`) {
			t.Fatalf("pending thread missing in %s", out)
		}
		r := ctx.LastRequest()
		if len(ctx.Requests()) != 1 || r.Method != "GET" || r.Query.Get("agent_id") != "ada" || !r.Query.Has("team_id") || r.Query.Get("team_id") != team {
			t.Fatalf("unexpected request: %+v", r)
		}
	}
}
func TestListConversationsRejectsMismatchedThreads(t *testing.T) {
	ctx := clitest.NewContext(t)
	if route(ctx, []string{"conversations"}) == nil {
		t.Fatal("missing agent accepted")
	}
	ctx.RequireNoRequests()
	ctx.Respond("GET", "/conversation-threads", []conversationThread{{AgentID: "ada", FirstRequestID: "first"}, {AgentID: "ada", TeamID: "garden", FirstRequestID: "second"}})
	out, _, err := clitest.Output(t, func() error { return route(ctx, []string{"conversations", "ada", "--json"}) })
	if err == nil || out != "" {
		t.Fatalf("output %q error %v", out, err)
	}
}

func TestRunTask(t *testing.T) {
	const run = "ab000000-0000-4000-8000-000000000001"
	const task = "ab000000-0000-4000-8000-000000000002"
	const current = "ab000000-0000-4000-8000-000000000003"
	for _, args := range [][]string{{"run-task", run}, {"run-task", "--json", run}} {
		ctx := clitest.NewContext(t)
		ctx.Respond("GET", "/runs/"+run+"/task", map[string]string{"runId": run, "taskId": task, "currentRunId": current, "title": "Report", "status": "running", "prompt": "private"})
		out, _, err := clitest.Output(t, func() error { return route(ctx, args) })
		if err != nil || len(ctx.Requests()) != 1 || strings.Contains(out, "private") {
			t.Fatalf("output %q error %v", out, err)
		}
		for _, want := range []string{run, task, current, "Report", "running"} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %s in %q", want, out)
			}
		}
	}
	ctx := clitest.NewContext(t)
	for _, invalid := range []string{"", "../runs", "00000000-0000-0000-0000-000000000000", strings.ToUpper(run), strings.ReplaceAll(run, "-", ""), run + " "} {
		if route(ctx, []string{"run-task", invalid}) == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	ctx.RequireNoRequests()
	for _, bad := range []map[string]string{{"runId": current, "taskId": task}, {"runId": run, "taskId": strings.ToUpper(task)}, {"runId": run, "taskId": task, "currentRunId": "bad"}} {
		ctx := clitest.NewContext(t)
		ctx.Respond("GET", "/runs/"+run+"/task", bad)
		out, _, err := clitest.Output(t, func() error { return route(ctx, []string{"run-task", run, "--json"}) })
		if err == nil || out != "" {
			t.Fatalf("output %q error %v", out, err)
		}
	}
}

func TestRunTaskBatchesRuns(t *testing.T) {
	const runA = "ab000000-0000-4000-8000-000000000011"
	const runB = "ab000000-0000-4000-8000-000000000012"
	const taskA = "ab000000-0000-4000-8000-000000000021"
	const taskB = "ab000000-0000-4000-8000-000000000022"
	ctx := clitest.NewContext(t)
	ctx.Respond("GET", "/runs/"+runA+"/task", map[string]string{"runId": runA, "taskId": taskA, "title": "First", "status": "complete"})
	ctx.Respond("GET", "/runs/"+runB+"/task", map[string]string{"runId": runB, "taskId": taskB, "title": "Second", "status": "running"})
	out, _, err := clitest.Output(t, func() error { return route(ctx, []string{"run-task", runA, runB, "--json"}) })
	if err != nil || len(ctx.Requests()) != 2 || !strings.Contains(out, `"title":"First"`) || !strings.Contains(out, `"title":"Second"`) {
		t.Fatalf("output %q requests %+v error %v", out, ctx.Requests(), err)
	}
	for _, args := range [][]string{{"run-task"}, {"run-task", runA, runA}, {"run-task", runA, "bad"}} {
		ctx := clitest.NewContext(t)
		if err := route(ctx, args); err == nil {
			t.Fatalf("accepted invalid args %v", args)
		}
		ctx.RequireNoRequests()
	}
}

func TestPreviewConversationBindsMemberWithoutSendingContent(t *testing.T) {
	for _, team := range []string{"garden", "other"} {
		ctx := clitest.NewContext(t)
		ctx.Respond("GET", "/conversation-preview", map[string]any{"teamId": team, "agentId": "ada", "profileKey": "garden.profile", "maxTurns": 12, "secret": "private"})
		out, _, err := clitest.Output(t, func() error { return route(ctx, []string{"preview-conversation", "ada", "--team", "garden", "--json"}) })
		if team == "garden" && (err != nil || !strings.Contains(out, "garden.profile") || strings.Contains(out, "private")) {
			t.Fatalf("preview %s %v", out, err)
		}
		if team != "garden" && (err == nil || out != "") {
			t.Fatalf("unexpected preview %s", out)
		}
		r := ctx.LastRequest()
		if len(ctx.Requests()) != 1 || r.Method != "GET" || len(r.Query) != 2 || r.Query.Get("agent_id") != "ada" || r.Query.Get("team_id") != "garden" {
			t.Fatalf("request: %+v", r)
		}
	}
}
