package execution

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api/apiconnect"
)

func TestExecutionServiceListExecutionsEndpointPagesPersistedSnapshot(t *testing.T) {
	root := t.TempDir()
	storePath := filepath.Join(root, ".vrooli", "execution-runs.json")
	agent := &snapshotAgentService{}
	service := NewService(ServiceConfig{
		TransitionRegistry: testTransitionRegistry(t),
		DataRoot:           root,
		StorePath:          storePath,
		PlanRenderer:       testPlanRenderer(),
		AgentService:       agent,
	})
	seed := []Record{
		{ExecutionID: "exec-a", BacklogKind: "fix", BacklogName: "older", Status: StatusFailed, Mode: ModeManual, CreatedAt: "2026-05-13T00:00:00Z", UpdatedAt: "2026-05-13T00:00:00Z"},
		{ExecutionID: "exec-b", BacklogKind: "fix", BacklogName: "same-time-b", Status: StatusRunning, Mode: ModeManual, CreatedAt: "2026-05-14T00:00:00Z", UpdatedAt: "2026-05-14T00:00:00Z"},
		{ExecutionID: "exec-c", BacklogKind: "idea", BacklogName: "same-time-c", Status: StatusNeedsReview, Mode: ModeYOLO, CreatedAt: "2026-05-14T00:00:00Z", UpdatedAt: "2026-05-14T00:00:00Z"},
	}
	if err := service.store.Save(seed); err != nil {
		t.Fatalf("seed executions: %v", err)
	}
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read seeded execution store: %v", err)
	}

	router := mux.NewRouter()
	NewHandlerFromService(service).RegisterRoutes(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := apiconnect.NewExecutionServiceClient(server.Client(), server.URL)

	first, err := client.ListExecutions(context.Background(), connect.NewRequest(&apipb.ListExecutionsRequest{Limit: 2}))
	if err != nil {
		t.Fatalf("ListExecutions first page: %v", err)
	}
	if got := first.Msg.GetItems(); len(got) != 2 || got[0].GetExecutionId() != "exec-c" || got[1].GetExecutionId() != "exec-b" {
		t.Fatalf("first page order/items = %+v", got)
	}
	if first.Msg.GetTotalCount() != 3 || first.Msg.GetLimit() != 2 || first.Msg.GetOffset() != 0 || !first.Msg.GetHasMore() {
		t.Fatalf("first page metadata = %+v", first.Msg)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.Msg.GetObservedAt()); err != nil {
		t.Fatalf("observed_at is not RFC3339Nano: %q: %v", first.Msg.GetObservedAt(), err)
	}

	second, err := client.ListExecutions(context.Background(), connect.NewRequest(&apipb.ListExecutionsRequest{Limit: 2, Offset: 2}))
	if err != nil {
		t.Fatalf("ListExecutions second page: %v", err)
	}
	if got := second.Msg.GetItems(); len(got) != 1 || got[0].GetExecutionId() != "exec-a" {
		t.Fatalf("second page items = %+v", got)
	}
	if second.Msg.GetTotalCount() != 3 || second.Msg.GetLimit() != 2 || second.Msg.GetOffset() != 2 || second.Msg.GetHasMore() {
		t.Fatalf("second page metadata = %+v", second.Msg)
	}

	after, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read execution store after list: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("ListExecutions mutated the persisted execution store")
	}
	if agent.runStateCalls != 0 {
		t.Fatalf("ListExecutions refreshed Agent Manager state %d times, want 0", agent.runStateCalls)
	}
}

func TestExecutionServiceListExecutionsRejectsOutOfRangeLimit(t *testing.T) {
	service := NewService(ServiceConfig{
		TransitionRegistry: testTransitionRegistry(t),
		DataRoot:           t.TempDir(),
		StorePath:          filepath.Join(t.TempDir(), "executions.json"),
		PlanRenderer:       testPlanRenderer(),
	})
	connectService := NewConnectService(service)
	for _, limit := range []uint32{0, 101} {
		_, err := connectService.ListExecutions(context.Background(), connect.NewRequest(&apipb.ListExecutionsRequest{Limit: limit}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("limit %d error code = %v, want InvalidArgument", limit, connect.CodeOf(err))
		}
	}
}
