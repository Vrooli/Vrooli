package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

type noFleet struct{}

func (noFleet) Nodes(context.Context) ([]tasks.Node, error) {
	return []tasks.Node{{ID: "here", Name: "here", Local: true, Online: true}}, nil
}

func (f noFleet) Node(ctx context.Context, id string) (tasks.Node, bool, error) {
	nodes, err := f.Nodes(ctx)
	n, ok := tasks.FindNode(nodes, id)
	return n, ok, err
}

func (noFleet) Call(context.Context, string, string, proto.Message, proto.Message) error {
	return &tasks.Refusal{Detail: "nothing runs in this test"}
}

// A call that carries an agent's token is the agent's, whoever else signed it.
func TestAnAgentsCallNeverCountsAsAPersons(t *testing.T) {
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "tasks.db"), storage.SQLiteTuning{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(context.Background(), db.Primary(), database.SchemaProviderFunc(tasks.Schema)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(NewTasksHandler(tasks.New(tasks.Options{DB: db, Fleet: noFleet{}, Kinds: capacityapp.Service{}})).Mount())
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := tasksconnect.NewTaskServiceClient(server.Client(), server.URL)
	plan := func(key, agentToken string) (*tasksv1.Task, error) {
		// Without a computer it waits for one, so only the rental needs a person.
		req := connect.NewRequest(&tasksv1.PlanTaskRequest{IdempotencyKey: key, Spec: &tasksv1.TaskSpec{Command: &tasksv1.Command{Argv: []string{"true"}}, When: &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}, Need: &tasksv1.Need{MemoryBytes: 1 << 20, Expected: durationpb.New(time.Minute)}}})
		if agentToken != "" {
			req.Header().Set("X-Agent-Identity-Token", agentToken)
		}
		resp, err := client.PlanTask(context.Background(), req)
		if err != nil {
			return nil, err
		}
		return resp.Msg.Task, nil
	}
	mine, err := plan("person", "")
	if err != nil || mine.Who.Kind != "person" || mine.Who.Id != "" || mine.Who.Name != "Someone at this computer" {
		t.Fatalf("a person's task = %v, %v", mine, err)
	}
	if theirs, err := plan("agent", "forged"); err == nil && theirs.Who.Kind != "agent" {
		t.Fatalf("an agent's task is recorded as a %s's", theirs.Who.Kind)
	}
	cancel := connect.NewRequest(&tasksv1.UpdateTaskRequest{Id: mine.Id, IdempotencyKey: "cancel", Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	cancel.Header().Set("X-Agent-Identity-Token", "forged")
	if _, err := client.UpdateTask(context.Background(), cancel); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("an agent changed a person's task: %v", err)
	}
}

// Setting a price or a rental is never allowed at the level of looking.
func TestTheRelayAsksForWriteWhereItChangesSomething(t *testing.T) {
	relay := NewAppRelay(authn.Config{}, nil, nil)
	if len(relay.Routes) == 0 {
		t.Fatal("no routes")
	}
	for _, route := range relay.Routes {
		_, method, _ := strings.Cut(strings.TrimPrefix(route.Procedure, "/"), "/")
		changes := false
		for _, verb := range []string{"Apply", "Update", "Remove", "SetUp", "Cancel", "Answer", "Set", "Issue", "Approve"} {
			changes = changes || strings.HasPrefix(method, verb)
		}
		if changes == route.Look || changes != strings.HasSuffix(route.Capability, ":write") {
			t.Errorf("%s: look=%t capability=%s", method, route.Look, route.Capability)
		}
	}
}

// Someone who has not signed in sees the computers, and spends nothing. That
// this app treats them as its person proves nothing to Compute Manager.
func TestWithoutProofTheRelayOnlyLooks(t *testing.T) {
	var reached []string
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = append(reached, r.URL.Path)
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Vrooli-Local-Session") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("proof was made up: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(owner.Close)
	relay := NewAppRelay(authn.Config{}, func(context.Context, string) (string, error) { return owner.URL, nil }, func(*http.Request) bool { return true })
	page := authn.UIAvailabilityFallback(relay)
	call := func(procedure string) int {
		r := httptest.NewRequest(http.MethodPost, procedure, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		page.ServeHTTP(w, r)
		return w.Code
	}
	for _, route := range relay.Routes {
		reached = nil
		code := call(route.Procedure)
		if route.Look && (code != http.StatusOK || len(reached) != 1) {
			t.Errorf("%s: %d, and it reached %v", route.Procedure, code, reached)
		}
		if !route.Look && (code != http.StatusUnauthorized || len(reached) != 0) {
			t.Errorf("%s changed something without proof: %d, and it reached %v", route.Procedure, code, reached)
		}
	}
}
