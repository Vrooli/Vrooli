package heartbeat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// agentManagerConnectFixture exposes only the owner operations a test needs;
// every other RPC retains the generated unimplemented response.
type agentManagerConnectFixture struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	createTask   func(context.Context, *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error)
	getTask      func(context.Context, *connect.Request[apipb.GetTaskRequest]) (*connect.Response[apipb.GetTaskResponse], error)
	continueRun  func(context.Context, *connect.Request[domainpb.ContinueRunRequest]) (*connect.Response[domainpb.ContinueRunResponse], error)
	createRun    func(context.Context, *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error)
	getRun       func(context.Context, *connect.Request[apipb.GetRunRequest]) (*connect.Response[apipb.GetRunResponse], error)
	getEvents    func(context.Context, *connect.Request[apipb.GetRunEventsRequest]) (*connect.Response[apipb.GetRunEventsResponse], error)
	health       func(context.Context, *connect.Request[apipb.HealthRequest]) (*connect.Response[apipb.HealthResponse], error)
	listRuns     func(context.Context, *connect.Request[apipb.ListRunsRequest]) (*connect.Response[apipb.ListRunsResponse], error)
	listProfiles func(context.Context, *connect.Request[apipb.ListProfilesRequest]) (*connect.Response[apipb.ListProfilesResponse], error)
}

func (f agentManagerConnectFixture) CreateTask(ctx context.Context, req *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
	if f.createTask != nil {
		return f.createTask(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.CreateTask(ctx, req)
}

func (f agentManagerConnectFixture) GetTask(ctx context.Context, req *connect.Request[apipb.GetTaskRequest]) (*connect.Response[apipb.GetTaskResponse], error) {
	if f.getTask != nil {
		return f.getTask(ctx, req)
	}
	// Most client tests start with an empty owner. Model an ordinary missing
	// task so CreateTask tests exercise the production preflight lookup.
	return nil, connect.NewError(connect.CodeNotFound, errors.New("task not found"))
}

func (f agentManagerConnectFixture) CreateRun(ctx context.Context, req *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
	if f.createRun != nil {
		return f.createRun(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.CreateRun(ctx, req)
}

func (f agentManagerConnectFixture) GetRun(ctx context.Context, req *connect.Request[apipb.GetRunRequest]) (*connect.Response[apipb.GetRunResponse], error) {
	if f.getRun != nil {
		return f.getRun(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.GetRun(ctx, req)
}

func (f agentManagerConnectFixture) GetRunEvents(ctx context.Context, req *connect.Request[apipb.GetRunEventsRequest]) (*connect.Response[apipb.GetRunEventsResponse], error) {
	if f.getEvents != nil {
		return f.getEvents(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.GetRunEvents(ctx, req)
}

func (f agentManagerConnectFixture) Health(ctx context.Context, req *connect.Request[apipb.HealthRequest]) (*connect.Response[apipb.HealthResponse], error) {
	if f.health != nil {
		return f.health(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.Health(ctx, req)
}

func (f agentManagerConnectFixture) ListRuns(ctx context.Context, req *connect.Request[apipb.ListRunsRequest]) (*connect.Response[apipb.ListRunsResponse], error) {
	if f.listRuns != nil {
		return f.listRuns(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.ListRuns(ctx, req)
}

func (f agentManagerConnectFixture) ListProfiles(ctx context.Context, req *connect.Request[apipb.ListProfilesRequest]) (*connect.Response[apipb.ListProfilesResponse], error) {
	if f.listProfiles != nil {
		return f.listProfiles(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.ListProfiles(ctx, req)
}

func newConnectTestClient(t *testing.T, fixture agentManagerConnectFixture) *AgentManagerClient {
	return newConnectTestClientWithRequestHook(t, fixture, nil)
}

func newConnectTestClientWithRequestHook(t *testing.T, fixture agentManagerConnectFixture, onRequest func(*http.Request)) *AgentManagerClient {
	return newConnectTestClientWithFallback(t, fixture, nil, onRequest)
}

// newConnectTestClientWithFallback serves the owner's typed Connect API and
// any still-supported REST endpoints from one test transport. Keep migrated
// owner calls in the typed fixture; the fallback is only for REST operations
// that have not moved to Connect.
func newConnectTestClientWithFallback(t *testing.T, fixture agentManagerConnectFixture, fallback http.Handler, onRequest func(*http.Request)) *AgentManagerClient {
	t.Helper()
	path, handler := apiconnect.NewAgentManagerServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	if fallback != nil {
		mux.Handle("/", fallback)
	}
	return &AgentManagerClient{
		httpClient:  &http.Client{Transport: localConnectRoundTripper{handler: mux, onRequest: onRequest}},
		sleep:       func(context.Context, time.Duration) error { return nil },
		testBaseURL: "http://agent-manager.test",
	}
}

type localConnectRoundTripper struct {
	handler   http.Handler
	onRequest func(*http.Request)
}

func (r localConnectRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	if r.onRequest != nil {
		r.onRequest(request)
	}
	response := httptest.NewRecorder()
	r.handler.ServeHTTP(response, request)
	return response.Result(), nil
}

func approvalPendingConnectError(t *testing.T, subject, detail string) error {
	t.Helper()
	message, err := connect.NewErrorDetail(&apipb.AuthorizationApprovalPending{Subject: subject, Detail: detail})
	if err != nil {
		t.Fatalf("create approval-pending detail: %v", err)
	}
	result := connect.NewError(connect.CodeFailedPrecondition, context.DeadlineExceeded)
	result.AddDetail(message)
	return result
}

func taskProto(id, title, description, scope string) *domainpb.Task {
	return &domainpb.Task{Id: id, Title: title, Description: description, ScopePath: scope}
}

func (f agentManagerConnectFixture) ContinueRun(ctx context.Context, req *connect.Request[domainpb.ContinueRunRequest]) (*connect.Response[domainpb.ContinueRunResponse], error) {
	if f.continueRun != nil {
		return f.continueRun(ctx, req)
	}
	return f.UnimplementedAgentManagerServiceHandler.ContinueRun(ctx, req)
}
