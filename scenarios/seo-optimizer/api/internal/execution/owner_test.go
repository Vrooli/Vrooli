package execution

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	d "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type ownerFixture struct {
	rpc.AgentManagerServiceClient
	task    *d.Task
	run     *d.Run
	request *api.CreateRunRequest
	stops   int
}

func (f *ownerFixture) CreateTask(_ context.Context, req *connect.Request[api.CreateTaskRequest]) (*connect.Response[api.CreateTaskResponse], error) {
	f.task = req.Msg.Task
	// A lost create response still leaves the exact owner task behind.
	return nil, errors.New("reply lost")
}
func (f *ownerFixture) GetTask(_ context.Context, req *connect.Request[api.GetTaskRequest]) (*connect.Response[api.GetTaskResponse], error) {
	return connect.NewResponse(&api.GetTaskResponse{Task: f.task}), nil
}
func (f *ownerFixture) CreateRun(_ context.Context, req *connect.Request[api.CreateRunRequest]) (*connect.Response[api.CreateRunResponse], error) {
	f.request = req.Msg
	f.run = &d.Run{Id: uuid.NewString(), TaskId: req.Msg.TaskId, Tag: req.Msg.GetTag(), IdempotencyKey: req.Msg.GetIdempotencyKey(), RunMode: req.Msg.GetRunMode(), Status: d.RunStatus_RUN_STATUS_RUNNING}
	return nil, errors.New("reply lost")
}
func (f *ownerFixture) GetRunByTag(_ context.Context, req *connect.Request[api.GetRunByTagRequest]) (*connect.Response[api.GetRunByTagResponse], error) {
	return connect.NewResponse(&api.GetRunByTagResponse{Run: f.run}), nil
}
func (f *ownerFixture) GetRun(_ context.Context, req *connect.Request[api.GetRunRequest]) (*connect.Response[api.GetRunResponse], error) {
	return connect.NewResponse(&api.GetRunResponse{Run: f.run}), nil
}
func (f *ownerFixture) StopRun(_ context.Context, req *connect.Request[api.StopRunRequest]) (*connect.Response[api.StopRunResponse], error) {
	f.stops++
	return connect.NewResponse(&api.StopRunResponse{}), nil
}

// [REQ:SEO-EXECUTION]
func TestDelegationRecovery(t *testing.T) {
	ctx := context.Background()
	fixture := &ownerFixture{}
	owner := Owner{client: fixture, subject: "verified"}
	b := Batch{BatchID: uuid.NewString(), State: "queued"}
	owner.Sync(ctx, &b, Review{}, true)
	if b.State != "running" || b.RunID != fixture.run.Id || fixture.request.GetRequestedScopes().GetExpectedOwnerSubject() != "verified" {
		t.Fatal(b)
	}
	config := fixture.request.InlineConfig
	sandbox := config.SandboxConfig
	if sandbox.Mode != d.SandboxMode_SANDBOX_MODE_PROTECTED || sandbox.NetworkMode != d.NetworkAccess_NETWORK_ACCESS_NONE || config.GetNetworkAccess() != d.NetworkAccess_NETWORK_ACCESS_NONE || sandbox.WritePolicy == nil || len(sandbox.WritePolicy.Paths) > 0 || !sandbox.ManualReview || sandbox.GetAutoApply() || sandbox.GetApplyOnFailure() || !config.ClearMcpServers || !config.ClearExtraFlags || config.GetMaxTurns() != 8 || config.GetMaxWeightedTokens() != 30000 {
		t.Fatal("incomplete protection")
	}
	b.State = "stopping"
	fixture.run.IdempotencyKey = "wrong"
	owner.Sync(ctx, &b, Review{}, false)
	if fixture.stops != 0 || b.State != "stopping" {
		t.Fatal("stopped a different run")
	}
	fixture.run.IdempotencyKey = fixture.run.Tag
	owner.Sync(ctx, &b, Review{}, false)
	if fixture.stops != 1 || b.State != "stopping" || b.OwnerState == "stopped" {
		t.Fatal("acknowledgement was treated as cancellation")
	}
	fixture.run.Status = d.RunStatus_RUN_STATUS_CANCELLED
	owner.Sync(ctx, &b, Review{}, false)
	if b.OwnerState != "stopped" {
		t.Fatal(b)
	}
}
func TestNoAnonymousDelegation(t *testing.T) {
	req := httptest.NewRequest("POST", "http://localhost/api/v1/execution/start", nil)
	if owner, err := Supervised(req, authn.Config{}, "trusted-device", true, false); err == nil || owner != nil {
		t.Fatal("missing human proof")
	}
}

// [REQ:SEO-EXECUTION]
func TestOwnerCookieRemainsOneCredentialOnOneProcedure(t *testing.T) {
	const path = rpc.AgentManagerServiceCreateRunProcedure
	hits := 0
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("Cookie") != "vrooli_access_token=fixture" || r.Header.Get("Authorization") != "" || r.URL.Path != path {
			t.Errorf("wrong procedure or proof")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer peer.Close()
	client, err := authn.NewDesktopClient(nil, peer.URL, "unused-test-proof")
	if err != nil {
		t.Fatal(err)
	}
	c := bound{procedures: map[string]*authn.LocalClient{path: client}, session: &http.Cookie{Name: "vrooli_access_token", Value: "fixture"}}
	request := func(s string) *http.Request { r, _ := http.NewRequest(http.MethodPost, peer.URL+s, nil); return r }
	res, err := c.Do(request(path))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	other := request(path)
	other.Host = "example.org"
	ambiguous := request(path)
	ambiguous.Header.Set("Authorization", "Bearer conflicting")
	for _, r := range []*http.Request{request(path + "?redirect=true"), request("/other"), other, ambiguous} {
		if _, e := c.Do(r); !errors.Is(e, authn.ErrCapability) {
			t.Fatal("unbound credential accepted", e)
		}
	}
	if hits != 1 {
		t.Fatal(hits)
	}
	if (&Owner{subject: "one"}).Reviewer("review") == (&Owner{subject: "two"}).Reviewer("review") {
		t.Fatal("reviewer mismatch")
	}
}
