package transport

import (
	"context"
	"deployment-manager/shared"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	agent "github.com/vrooli/vrooli/packages/agentmanager-client-go"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type endpoint string

func (e endpoint) ResolveBaseURL(context.Context) (string, error) { return string(e), nil }

type owner struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	saved *domain.Task
	deny  error
	reads int
}

func (o *owner) CreateTask(_ context.Context, req *connect.Request[api.CreateTaskRequest]) (*connect.Response[api.CreateTaskResponse], error) {
	if o.deny != nil {
		return nil, o.deny
	}
	if o.saved != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("duplicate"))
	}
	o.saved = req.Msg.GetTask()
	return connect.NewResponse(&api.CreateTaskResponse{Task: o.saved}), nil
}
func (o *owner) GetTask(_ context.Context, req *connect.Request[api.GetTaskRequest]) (*connect.Response[api.GetTaskResponse], error) {
	o.reads++
	return connect.NewResponse(&api.GetTaskResponse{Task: o.saved}), nil
}
func connectOwner(t *testing.T, o *owner) *agent.Client {
	_, handler := apiconnect.NewAgentManagerServiceHandler(o)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return agent.NewWithResolver(time.Second, endpoint(server.URL))
}

func TestRetryRecoversOnlyMatchingTask(t *testing.T) {
	o := new(owner)
	client := connectOwner(t, o)
	for range 2 {
		id, err := submit(t.Context(), client, &domain.Task{Id: "id", Description: "brief"})
		if err != nil || id != "id" {
			t.Fatalf("id=%s err=%v", id, err)
		}
	}
	if o.reads != 1 {
		t.Fatalf("readbacks %d", o.reads)
	}
	if _, err := submit(t.Context(), client, &domain.Task{Id: "id", Description: "other"}); err == nil {
		t.Fatal("accepted different task")
	}
}

func TestOwnerDecisionCannotBeReplacedWithAnOldReceipt(t *testing.T) {
	pending := connect.NewError(connect.CodeFailedPrecondition, errors.New("owner-only detail"))
	detail, err := connect.NewErrorDetail(&api.AuthorizationApprovalPending{Subject: "deployment-manager", Detail: "private"})
	if err != nil {
		t.Fatal(err)
	}
	pending.AddDetail(detail)
	for _, tc := range []struct{ deny, want error }{
		{pending, shared.ErrRepairApproval},
		{connect.NewError(connect.CodePermissionDenied, errors.New("denied")), shared.ErrRepairRefused},
		{connect.NewError(connect.CodeFailedPrecondition, errors.New("invalid")), shared.ErrRepairRefused},
	} {
		task := &domain.Task{Id: "id", Description: "brief"}
		o := &owner{saved: task, deny: tc.deny}
		id, err := submit(t.Context(), connectOwner(t, o), task)
		if !errors.Is(err, tc.want) || id != "" || o.reads != 0 {
			t.Fatalf("task=%q err=%v readbacks=%d", id, err, o.reads)
		}
	}
}
