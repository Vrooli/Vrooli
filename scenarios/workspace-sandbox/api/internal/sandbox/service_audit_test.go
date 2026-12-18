package sandbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	amconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"

	"workspace-sandbox/internal/types"
)

type sandboxSyncCapture struct {
	amconnect.UnimplementedAgentManagerServiceHandler
	requests chan *ampb.SyncRunFromSandboxRequest
}

func (h *sandboxSyncCapture) SyncRunFromSandbox(_ context.Context, req *connect.Request[ampb.SyncRunFromSandboxRequest]) (*connect.Response[ampb.SyncRunFromSandboxResponse], error) {
	h.requests <- req.Msg
	return connect.NewResponse(&ampb.SyncRunFromSandboxResponse{Status: "synced"}), nil
}

func TestNotifyAgentManagerUsesGeneratedSandboxSyncContract(t *testing.T) {
	capture := &sandboxSyncCapture{requests: make(chan *ampb.SyncRunFromSandboxRequest, 1)}
	path, handler := amconnect.NewAgentManagerServiceHandler(capture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	sandboxID := uuid.New()
	svc := &Service{config: ServiceConfig{
		AgentManagerURL:         server.URL,
		AgentManagerSyncEnabled: true,
		AgentManagerSyncTimeout: time.Second,
	}}
	svc.notifyAgentManager(context.Background(), &types.Sandbox{
		ID: sandboxID,
		Metadata: map[string]interface{}{
			metadataAgentManagerRunID: "run-123",
		},
	}, "approved", "operator", &types.ApprovalResult{
		Applied:    3,
		Remaining:  2,
		IsPartial:  true,
		CommitHash: "deadbeef",
	})

	var req *ampb.SyncRunFromSandboxRequest
	select {
	case req = <-capture.requests:
	default:
		t.Fatal("SyncRunFromSandbox was not called")
	}
	if req.GetRunId() != "run-123" || req.GetSandboxId() != sandboxID.String() {
		t.Fatalf("run/sandbox identity = %q/%q, want run-123/%q", req.GetRunId(), req.GetSandboxId(), sandboxID)
	}
	if req.GetStatus() != "approved" || req.GetActor() != "operator" {
		t.Fatalf("status/actor = %q/%q, want approved/operator", req.GetStatus(), req.GetActor())
	}
	if req.GetApplied() != 3 || req.GetRemaining() != 2 || !req.GetIsPartial() || req.GetCommitHash() != "deadbeef" {
		t.Fatalf("approval result fields were not preserved: %+v", req)
	}
}

func TestNotifyAgentManagerSkipsWhenRunBindingIsMissing(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()
	svc := &Service{config: ServiceConfig{AgentManagerURL: server.URL, AgentManagerSyncEnabled: true}}
	svc.notifyAgentManager(context.Background(), &types.Sandbox{ID: uuid.New()}, "approved", "operator", nil)
	if called {
		t.Fatal("notification without the durable Agent Manager run binding must be skipped")
	}
}
