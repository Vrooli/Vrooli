package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	site "deployment-manager/handlers/shops"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/releasedecision"
	"deployment-manager/internal/testutil"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
)

type fakeManager struct {
	rpc.UnimplementedAgentManagerServiceHandler
	task  *domain.Task
	req   *api.CreateRunRequest
	run   *domain.Run
	stops int
}

func (m *fakeManager) CreateTask(_ context.Context, r *connect.Request[api.CreateTaskRequest]) (*connect.Response[api.CreateTaskResponse], error) {
	if m.task != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("collision"))
	}
	m.task = r.Msg.Task
	return connect.NewResponse(&api.CreateTaskResponse{Task: m.task}), nil
}
func (m *fakeManager) GetTask(_ context.Context, r *connect.Request[api.GetTaskRequest]) (*connect.Response[api.GetTaskResponse], error) {
	if m.task == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("unknown task"))
	}
	return connect.NewResponse(&api.GetTaskResponse{Task: m.task}), nil
}
func (m *fakeManager) CreateRun(_ context.Context, r *connect.Request[api.CreateRunRequest]) (*connect.Response[api.CreateRunResponse], error) {
	if m.req == nil {
		m.req = r.Msg
		m.run = &domain.Run{Id: uuid.NewString(), TaskId: r.Msg.TaskId, Tag: r.Msg.GetTag(), IdempotencyKey: r.Msg.GetIdempotencyKey(), Status: domain.RunStatus_RUN_STATUS_RUNNING, ProgressPercent: 41, ErrorMsg: "private error", PromptPreview: "private preview"}
	} else if !proto.Equal(m.req, r.Msg) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("different task"))
	}
	return connect.NewResponse(&api.CreateRunResponse{Run: m.run}), nil
}
func (m *fakeManager) GetRunByTag(_ context.Context, r *connect.Request[api.GetRunByTagRequest]) (*connect.Response[api.GetRunByTagResponse], error) {
	if m.run == nil || m.run.Tag != r.Msg.Tag {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("private error"))
	}
	return connect.NewResponse(&api.GetRunByTagResponse{Run: &domain.Run{Id: m.run.Id, TaskId: m.run.TaskId, Tag: m.run.Tag}}), nil
}
func (m *fakeManager) GetRun(_ context.Context, r *connect.Request[api.GetRunRequest]) (*connect.Response[api.GetRunResponse], error) {
	if m.run.Id != r.Msg.RunId {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("private error"))
	}
	return connect.NewResponse(&api.GetRunResponse{Run: m.run}), nil
}
func (m *fakeManager) StopRun(_ context.Context, r *connect.Request[api.StopRunRequest]) (*connect.Response[api.StopRunResponse], error) {
	if m.run.Id != r.Msg.RunId {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("private error"))
	}
	m.stops++
	m.run.Status = domain.RunStatus_RUN_STATUS_CANCELLED
	return connect.NewResponse(&api.StopRunResponse{}), nil
}

const validBody = `{"app":"web-console","subject":"Linux · v1","issues":["Build failed"],"instructions":"Keep the launch command","draft":true,"minutes":7,"fee_limit_cents":0}`

func TestDelegation(t *testing.T) {
	manager := new(fakeManager)
	_, service := rpc.NewAgentManagerServiceHandler(manager)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Local-Session") != "test-session" || r.Header.Get("Cookie") != "" {
			t.Error("verified session missing or other proof leaked")
		}
		service.ServeHTTP(w, r)
	}))
	t.Cleanup(peer.Close)
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("test-session", authz.ReadCapability, authz.WriteCapability, "agent-manager:write", "agent-manager:read")}}
	checks := 0
	o := owner{auth: auth, observe: func(_ context.Context, domain string) site.AgentObservation {
		checks++
		return site.AgentObservation{Domain: domain, CheckedAt: time.Now().UTC(), Homepage: 200, UI: 200, API: 503, UIReady: true}
	}, review: func(*http.Request) (string, error) { return "https://owner.example", nil }, resolve: func(context.Context, string) (string, error) { return peer.URL, nil }}
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(releasedecision.Schema()); err != nil {
		t.Fatal(err)
	}
	notifications := new(inbox)
	o.setup = NewSetup(releasedecision.NewSQLStore(db), notifications)
	router := mux.NewRouter()
	o.register(router)
	path := "/api/v1/agent/tasks/" + uuid.NewString()
	send := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "127.0.0.1:8765"
		if want != 403 {
			r.Header.Set("X-Vrooli-Local-Session", "test-session")
		}
		r.Header.Set("Cookie", "unrelated=value")
		w := httptest.NewRecorder()
		authn.Middleware(auth)(router).ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "Keep the launch") {
			t.Fatalf("unexpected %d response %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	send("POST", path, validBody, 403)
	for _, body := range []string{
		validBody + "{}",
		strings.Replace(validBody, `"minutes":7`, `"minutes":31`, 1),
		strings.Replace(validBody, `"fee_limit_cents":0`, `"fee_limit_cents":10`, 1),
		strings.Replace(validBody, `"draft":true`, `"grants":["email"]`, 1),
		strings.Replace(validBody, "web-console", "../outside", 1),
		strings.Replace(validBody, "Build failed", "password=example", 1),
		strings.Replace(validBody, `["Build failed"]`, `[]`, 1),
	} {
		send("POST", path, body, 400)
	}
	if manager.task != nil {
		t.Fatal("invalid request created a task")
	}
	review := strings.Replace(validBody, `"fee_limit_cents":0`, `"setup_requests":["browser","fee"],"reviewed_fee_cents":2499,"fee_limit_cents":2500`, 1)
	send("POST", path, strings.Replace(review, "2499", "2501", 1), 400)
	send("POST", path, strings.Replace(review, "2499", "0", 1), 400)
	if len(notifications.events) > 0 {
		t.Fatal("unexpected setup handoff")
	}
	first := send("POST", path, review, 200)
	if !strings.Contains(first, `"progress":41`) || !strings.Contains(first, manager.run.Id) {
		t.Fatal(first)
	}
	if send("POST", path, review, 200) != first || send("GET", path, "", 200) != first {
		t.Fatal("lost receipt on replay")
	}
	if len(notifications.events) != 1 || !strings.Contains(first, `"authorized_fee_cents":0`) || !strings.Contains(first, `"granted":[]`) || !strings.Contains(first, `"reviewed_fee_cents":2499`) {
		t.Fatalf("handoff %s", first)
	}
	send("POST", path, strings.Replace(review, "2499", "2498", 1), 503)
	if len(notifications.events) != 1 {
		t.Fatal("changed quote resubmitted")
	}
	req := manager.req
	cfg := req.InlineConfig
	box := cfg.SandboxConfig
	if manager.task.ScopePath != "scenarios/web-console" || manager.task.ProjectRoot == "" || !strings.Contains(manager.task.Description, "Keep the launch command") || !strings.HasPrefix(manager.task.Description, req.GetPrompt()) || strings.Contains(req.GetPrompt(), "2499") {
		t.Fatal("approved task scope or instructions missing")
	}
	if req.Force || req.RequestedScopes == nil || req.RequestedScopes.ExpectedOwnerSubject == "" || len(req.RequestedScopes.Scopes) != 0 {
		t.Fatal("unexpected authority")
	}
	if cfg.Timeout.AsDuration() != 7*time.Minute || cfg.GetMaxWeightedTokens() != 100000 || cfg.GetMaxTurns() != 20 {
		t.Fatal("run limits missing")
	}
	if cfg.GetNetworkAccess() != domain.NetworkAccess_NETWORK_ACCESS_NONE || box.Mode != domain.SandboxMode_SANDBOX_MODE_PROTECTED || box.NetworkMode != domain.NetworkAccess_NETWORK_ACCESS_NONE {
		t.Fatal("sandbox permissions widened")
	}
	if !box.ManualReview || box.AutoApply == nil || box.GetAutoApply() || box.ApplyOnFailure == nil || box.GetApplyOnFailure() {
		t.Fatal("automatic apply enabled")
	}
	if len(box.WritePolicy.Paths) != 1 || box.WritePolicy.Paths[0] != manager.task.ScopePath {
		t.Fatal("draft writes escaped selected app")
	}
	send("POST", path, strings.Replace(review, "true", "false", 1), 503)
	send("DELETE", "/api/v1/agent/tasks/"+uuid.NewString(), "", 404)
	manager.run.TaskId = "foreign"
	send("DELETE", path, "", 503)
	if manager.stops != 0 {
		t.Fatal("stopped unrelated run")
	}
	manager.run.TaskId = req.TaskId
	stop := send("DELETE", path, "", 200)
	if !strings.Contains(stop, "cancelled") || !strings.Contains(stop, "https://owner.example/runs/"+manager.run.Id) || manager.stops != 1 || !strings.Contains(stop, `"status":"closed"`) {
		t.Fatal("stop not confirmed")
	}
	if checks != 0 {
		t.Fatal("manual handoff probed a website")
	}
	*manager = fakeManager{}
	path = "/api/v1/agent/tasks/" + uuid.NewString()
	const siteBody = `{"app":"landing-page-business-suite","subject":"shop.example","issues":["Check availability"],"check_website":true,"minutes":5}`
	for _, bad := range []string{"http://shop.example", "*.example", "127.0.0.1", "shop.example/private", "name@shop.example"} {
		send("POST", path, strings.Replace(siteBody, "shop.example", bad, 1), 400)
	}
	send("POST", path, strings.Replace(siteBody, "landing-page-business-suite", "web-console", 1), 400)
	if checks != 0 {
		t.Fatal("invalid probe")
	}
	proof := send("POST", path, siteBody, 200)
	if !strings.Contains(proof, `"api":503`) || !strings.Contains(manager.req.GetPrompt(), `"api":503`) || !strings.Contains(manager.task.GetDescription(), `"api":503`) {
		t.Fatal("missing probe", proof)
	}
	if send("POST", path, siteBody, 200) != proof || checks != 1 {
		t.Fatal("retried an accepted observation")
	}
	send("POST", path, strings.Replace(siteBody, "shop.example", "other.example", 1), 503)
	if checks != 1 || len(manager.req.RequestedScopes.Scopes) != 0 || manager.req.InlineConfig.GetNetworkAccess() != domain.NetworkAccess_NETWORK_ACCESS_NONE || manager.req.InlineConfig.Features.GetBrowserCapabilityJson() != "" {
		t.Fatal("observation widened permissions or reused approval")
	}

}

func TestReadOnlyIsExplicitAndActorBound(t *testing.T) {
	approval := uuid.NewString()
	id := taskID("owner", approval)
	if taskID("different", approval) == id {
		t.Fatal("actor collision")
	}
	_, req := (plan{App: "web-console", Minutes: 5}).build(id, "owner")
	policy := req.InlineConfig.SandboxConfig.WritePolicy
	if policy == nil || len(policy.Paths) != 0 {
		t.Fatal("read-only task has writes")
	}
}
