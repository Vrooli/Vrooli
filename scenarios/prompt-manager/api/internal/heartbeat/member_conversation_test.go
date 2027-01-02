package heartbeat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prompt-manager/internal/paths"
	"prompt-manager/internal/store"

	"github.com/gorilla/mux"
)

func conversationFixture(t *testing.T) (*Handlers, *mockAgentClient, func(string) *httptest.ResponseRecorder) {
	t.Helper()
	fs := newFileStore(t, paths.RootsForTest(t))
	teams, agents := fs.Teams().(*store.FileTeamStore), fs.Agents().(*store.FileAgentStore)
	ctx := context.Background()
	if err := teams.Create(ctx, newIndependentTestTeam("team-1", "Team")); err != nil {
		t.Fatal(err)
	}
	if err := agents.Create(ctx, &store.Agent{ID: "agent-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	if err := fs.Relations().SetTeamMember(ctx, &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-1", Status: store.MemberStatusActive}); err != nil {
		t.Fatal(err)
	}
	if err := teams.SetResponsibilities(ctx, "team-1", "agent-1", "CARE_FOR_REFERENCE_GARDEN"); err != nil {
		t.Fatal(err)
	}
	if err := teams.SetHeartbeatInstructions(ctx, "team-1", "agent-1", "AUTOMATIC_TASK_MUST_NOT_RUN"); err != nil {
		t.Fatal(err)
	}
	if err := teams.SetHeartbeatConfig(ctx, "team-1", "agent-1", &store.HeartbeatConfig{ProfileKey: "member.test.profile"}); err != nil {
		t.Fatal(err)
	}
	client := newMockAgentClient().WithCreateRunResponse(&Run{ID: "run-1", Status: "running"})
	h := NewHandlers(HandlersDeps{RunCallerValidator: auth01ConversationVerifier{}, TeamStore: teams, AgentStore: agents, RelationStore: fs.Relations(), Executor: newTestExecutor(t, teams, agents, nil, "", nil, nil), AgentClient: client})
	return h, client, func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer fixture-owner")
		h.CreateRun(w, req)
		return w
	}
}

const conversationBody = `{"conversation":{"team_id":"team-1","agent_id":"agent-1","message":"How is the garden?","request_id":"7acf8d90-023b-4b1f-b39d-4c4b27756b7d"}}`

func TestMemberConversationContextAndIdentity(t *testing.T) {
	_, client, send := conversationFixture(t)
	w := send(conversationBody)
	if w.Code != 200 {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	if len(client.createTaskCalls) != 1 || len(client.createRunCalls) != 1 {
		t.Fatal("expected one task and run")
	}
	task, run := client.createTaskCalls[0], client.createRunCalls[0]
	for _, want := range []string{"CARE_FOR_REFERENCE_GARDEN", "How is the garden?", "Ada"} {
		if !strings.Contains(task.Description, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(task.Description, "AUTOMATIC_TASK_MUST_NOT_RUN") {
		t.Fatal("conversation executes heartbeat")
	}
	if run.TaskID != task.ID || run.ProfileRef.ProfileKey != "member.test.profile" || run.IdempotencyKey == "" {
		t.Fatalf("wrong run binding: %+v", run)
	}
	encoded := run.Environment[attributionEnvVar]
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var info store.AttributionInfo
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatal(err)
	}
	if info.SpawnOrigin != store.SpawnOriginConversation || info.TeamID == nil || *info.TeamID != "team-1" || info.MemberID == nil || *info.MemberID != "agent-1" {
		t.Fatalf("wrong attribution: %+v", info)
	}
	if err := validateAttribution(info, "team-1"); err != nil {
		t.Fatal(err)
	}
}

func TestMemberConversationRetryAndConflict(t *testing.T) {
	_, client, send := conversationFixture(t)
	if w := send(conversationBody); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	task, run := client.createTaskCalls[0], client.createRunCalls[0]
	client.getTasks = map[string]*Task{task.ID: task}
	client.listRunsResp = &ListRunsResponse{Runs: []*Run{{ID: "run-1", TaskID: task.ID, Tag: *run.Tag}}}
	if w := send(conversationBody); w.Code != 200 || !strings.Contains(w.Body.String(), "run-1") {
		t.Fatal(w.Body.String())
	}
	if len(client.createRunCalls) != 2 || len(client.createTaskCalls) != 1 {
		t.Fatal("replay must requalify with owner without another task")
	}
	if w := send(strings.Replace(conversationBody, "How is the garden?", "Different message", 1)); w.Code != 409 {
		t.Fatalf("expected conflict: %d %s", w.Code, w.Body.String())
	}
}

func TestMemberConversationUnassignedPersona(t *testing.T) {
	_, client, send := conversationFixture(t)
	w := send(strings.Replace(conversationBody, `"team_id":"team-1",`, "", 1))
	if w.Code != http.StatusOK {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	if len(client.createRunCalls) != 1 {
		t.Fatal("expected one conversation")
	}
	if len(client.createRunCalls[0].Environment) != 0 {
		t.Fatal("unassigned persona must not inherit team authority")
	}
	if strings.Contains(client.createTaskCalls[0].Description, "CARE_FOR_REFERENCE_GARDEN") {
		t.Fatal("unassigned conversation inherited team responsibilities")
	}
}

// continueConversation issues a continue request against the fixture handlers
// with the path variable the router normally supplies.
func continueConversation(h *Handlers, client *mockAgentClient, runID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/runs/"+runID+"/continue", bytes.NewBufferString(body))
	req = mux.SetURLVars(req, map[string]string{"runId": runID})
	w := httptest.NewRecorder()
	h.ContinueRun(w, req)
	return w
}

func TestMemberConversationContinueIdentity(t *testing.T) {
	h, client, _ := conversationFixture(t)
	client.getRuns["run-1"] = &Run{ID: "run-1", Tag: "conversation-abc123"}

	// A conversation turn without a stable request identity is refused so a
	// retry cannot advance the same conversation twice.
	w := continueConversation(h, client, "run-1", `{"message":"second turn"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected conversation turn to require request_id: %d %s", w.Code, w.Body.String())
	}
	if len(client.continueRunCalls) != 0 {
		t.Fatal("refused turn reached the owner")
	}

	// An invalid identity is refused rather than forwarded.
	if w := continueConversation(h, client, "run-1", `{"message":"second turn","request_id":"invalid"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid request_id refusal: %d %s", w.Code, w.Body.String())
	}
	if len(client.continueRunCalls) != 0 {
		t.Fatal("invalid identity reached the owner")
	}

	// A stable identity is forwarded as the owner-visible idempotency key so the
	// owner can deduplicate a retried or reloaded turn.
	const turnID = "0f8fad5b-d9cb-469f-a165-70867728950e"
	if w := continueConversation(h, client, "run-1", `{"message":"second turn","request_id":"`+turnID+`"}`); w.Code != http.StatusOK {
		t.Fatalf("expected accepted turn: %d %s", w.Code, w.Body.String())
	}
	if len(client.continueRunCalls) != 1 {
		t.Fatalf("expected one forwarded turn, got %d", len(client.continueRunCalls))
	}
	call := client.continueRunCalls[0]
	if call.RunID != "run-1" || call.Message != "second turn" || call.IdempotencyKey != "prompt-manager-conversation-turn:"+turnID {
		t.Fatalf("wrong continuation binding: %+v", call)
	}

	// Non-conversation continues keep working without a request identity.
	client.getRuns["run-2"] = &Run{ID: "run-2"}
	if w := continueConversation(h, client, "run-2", `{"message":"resume"}`); w.Code != http.StatusOK {
		t.Fatalf("expected non-conversation continue: %d %s", w.Code, w.Body.String())
	}
	if got := client.continueRunCalls[1].IdempotencyKey; got != "" {
		t.Fatalf("non-conversation continue invented an idempotency key: %q", got)
	}
}

func TestMemberConversationValidationAndOutage(t *testing.T) {
	for name, body := range map[string]string{
		"missing member":         strings.Replace(conversationBody, "agent-1", "missing", 1),
		"wrong team":             strings.Replace(conversationBody, "team-1", "missing", 1),
		"empty message":          strings.Replace(conversationBody, "How is the garden?", " ", 1),
		"invalid retry identity": strings.Replace(conversationBody, "7acf8d90-023b-4b1f-b39d-4c4b27756b7d", "invalid", 1),
		"profile injection":      strings.Replace(conversationBody, `{"conversation":`, `{"profile_ref":{"profile_key":"other"},"conversation":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, client, send := conversationFixture(t)
			w := send(body)
			if w.Code < 400 || len(client.createTaskCalls) > 0 || len(client.createRunCalls) > 0 {
				t.Fatalf("accepted invalid request: %d", w.Code)
			}
		})
	}
	_, client, send := conversationFixture(t)
	client.getTaskErr = fmt.Errorf("upstream unavailable")
	if w := send(conversationBody); w.Code != 502 || len(client.createTaskCalls) > 0 {
		t.Fatal("outage treated as missing task")
	}
}

func TestUnkeyedContinuationRequiresKnownRun(t *testing.T) {
	h, client, _ := conversationFixture(t)
	client.getRuns["missing"] = nil
	if w := continueConversation(h, client, "missing", `{"message":"resume"}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing run: %d", w.Code)
	}
	client.getRunErr = fmt.Errorf("owner unavailable")
	if w := continueConversation(h, client, "unavailable", `{"message":"resume"}`); w.Code != http.StatusBadGateway {
		t.Fatalf("lookup failed: %d", w.Code)
	}
	if len(client.continueRunCalls) != 0 {
		t.Fatal("unverified unkeyed turn reached owner")
	}
}

func TestSavedConversationTarget(t *testing.T) {
	h, client, send := conversationFixture(t)
	quoted, _ := json.Marshal("Before " + conversationBoundary + "after")
	if w := send(strings.Replace(conversationBody, `"How is the garden?"`, string(quoted), 1)); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	task := client.createTaskCalls[0]
	client.getTasks = map[string]*Task{task.ID: task}
	client.getRuns["run-1"] = &Run{ID: "run-1", TaskID: task.ID, Tag: "conversation-" + task.ID}
	client.WithGetRunEventsData([]byte(`{"events":[],"has_more":true}`))
	const first = "7acf8d90-023b-4b1f-b39d-4c4b27756b7d"
	for _, tc := range []struct {
		team, agent, request string
		status               int
	}{
		{"team-1", "agent-1", first, 200}, {"", "agent-1", first, 409}, {"team-1", "agent-2", first, 409}, {"team-1", "agent-1", "bad", 400}, {"team-1", "agent-1", "0f8fad5b-d9cb-469f-a165-70867728950e", 409},
	} {
		req := httptest.NewRequest("GET", "/runs/run-1/events?team_id="+tc.team+"&agent_id="+tc.agent+"&first_request_id="+tc.request, nil)
		w := httptest.NewRecorder()
		h.GetRunEvents(w, mux.SetURLVars(req, map[string]string{"runId": "run-1"}))
		if w.Code == 200 && (!strings.Contains(w.Body.String(), "verified_conversation") || !strings.Contains(w.Body.String(), "has_more")) {
			t.Fatal(w.Body.String())
		}
		if w.Code != tc.status {
			t.Fatalf("read %+v: %d %s", tc, w.Code, w.Body.String())
		}
		body := fmt.Sprintf(`{"message":"next","request_id":"0f8fad5b-d9cb-469f-a165-70867728950e","conversation":{"team_id":%q,"agent_id":%q,"first_request_id":%q}}`, tc.team, tc.agent, tc.request)
		if w := continueConversation(h, client, "run-1", body); w.Code != tc.status {
			t.Fatalf("continue %+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	if len(client.continueRunCalls) != 1 {
		t.Fatal("mismatched conversation reached owner")
	}
}

func TestConversationVerificationOnlyDoesNotReturnEvents(t *testing.T) {
	h, client, send := conversationFixture(t)
	if w := send(conversationBody); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	task := client.createTaskCalls[0]
	client.getTasks = map[string]*Task{task.ID: task}
	client.getRuns["run-1"] = &Run{ID: "run-1", TaskID: task.ID, Tag: "conversation-" + task.ID}
	client.WithGetRunEventsError(fmt.Errorf("events must not be requested"))
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"verify_only=true", 400},
		{"verify_only=true&first_request_id=7acf8d90-023b-4b1f-b39d-4c4b27756b7d&team_id=team-1&agent_id=agent-1", 200},
	} {
		req := httptest.NewRequest("GET", "/runs/run-1/events?"+tc.query, nil)
		w := httptest.NewRecorder()
		h.GetRunEvents(w, mux.SetURLVars(req, map[string]string{"runId": "run-1"}))
		if w.Code != tc.status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if w.Code == 200 && (!strings.Contains(w.Body.String(), `"run_id":"run-1"`) || strings.Contains(w.Body.String(), "events")) {
			t.Fatal(w.Body.String())
		}
	}
}
