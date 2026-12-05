package work_test

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"

	"personal-planner/handlers/work"
	localdb "personal-planner/internal/database"
	internalwork "personal-planner/internal/work"
)

func TestModuleShape(t *testing.T) {
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalwork.Schema)))
	m := work.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0))
	require.Equal(t, "work", m.Name)
	paths := map[string]bool{}
	for _, endpoint := range m.Endpoints {
		paths[endpoint.Path] = true
	}
	require.True(t, paths[workconnect.WorkServiceCreateWorkItemProcedure])
	require.True(t, paths[workconnect.WorkServiceGetWorkPrerequisitesProcedure])
	require.True(t, paths[workconnect.WorkServiceSetWorkPrerequisitesProcedure])
	require.True(t, paths[workconnect.WorkServiceGetWorkSessionPolicyProcedure])
	require.True(t, paths[workconnect.WorkServiceSetWorkSessionPolicyProcedure])
}

func TestSessionPolicyWritesRequireActiveNativeWork(t *testing.T) {
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalwork.Schema)))
	router := mux.NewRouter()
	work.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0)).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	for _, status := range []string{"source_managed", "source_released", "complete", "cancelled", "archived"} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO work_items(id,title,status,remaining_minutes,created_at,updated_at)
			VALUES(?,?,?,30,'2026-12-02T10:00:00Z','2026-12-02T10:00:00Z')`, status, status, status)
		require.NoError(t, err)
		_, err = client.SetWorkSessionPolicy(t.Context(), connect.NewRequest(&workv1.SetWorkSessionPolicyRequest{
			WorkItemId: status, ExpectedRevision: proto.Int64(0),
			Change: &workv1.SetWorkSessionPolicyRequest_Policy{Policy: &workv1.SessionPolicy{MinimumMinutes: 25, PreferredMinutes: 60}},
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), status)
		state, err := client.GetWorkSessionPolicy(t.Context(), connect.NewRequest(&workv1.GetWorkSessionPolicyRequest{WorkItemId: status}))
		require.NoError(t, err)
		require.Zero(t, state.Msg.Revision)
		require.Nil(t, state.Msg.Policy)
	}
}

func TestListWorkItemsKeepsTheDefaultAndCapsExplicitCandidates(t *testing.T) {
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalwork.Schema)))
	_, err := db.ExecContext(t.Context(), `
		WITH RECURSIVE numbered(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM numbered WHERE i < 1005)
		INSERT INTO work_items(id,title,remaining_minutes,created_at,updated_at)
		SELECT printf('candidate-%04d',i), 'Candidate', 30, '2026-12-02T10:00:00Z', '2026-12-02T10:00:00Z' FROM numbered`)
	require.NoError(t, err)
	router := mux.NewRouter()
	work.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0)).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := workconnect.NewWorkServiceClient(server.Client(), server.URL)

	for _, tc := range []struct {
		limit int32
		want  int
	}{{0, 100}, {17, 17}, {200, 200}, {1000, 1000}, {2000, 1000}} {
		res, err := client.ListWorkItems(t.Context(), connect.NewRequest(&workv1.ListWorkItemsRequest{
			Scope: workv1.WorkItemListScope_WORK_ITEM_LIST_SCOPE_ACTIVE, Limit: tc.limit,
		}))
		require.NoError(t, err)
		require.Len(t, res.Msg.WorkItems, tc.want, "limit %d", tc.limit)
		require.Equal(t, "candidate-1005", res.Msg.WorkItems[0].Id)
	}
}

func TestCreateWorkItemReplaysOriginalReceiptAcrossConcurrentRequestsAndReopen(t *testing.T) {
	ctx := context.Background()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "workspace.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", dsn)
		require.NoError(t, err)
		require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(work.Schema)))
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	serve := func(db *sql.DB) (workconnect.WorkServiceClient, func()) {
		router := mux.NewRouter()
		work.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0)).Mount(router)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		return workconnect.NewWorkServiceClient(server.Client(), server.URL), server.Close
	}
	command := func(title, key string) *connect.Request[workv1.CreateWorkItemRequest] {
		return connect.NewRequest(&workv1.CreateWorkItemRequest{Title: title, RemainingMinutes: 30, IdempotencyKey: key})
	}
	db := open()
	client, closeServer := serve(db)

	_, err = db.Exec(`CREATE TRIGGER block_create BEFORE INSERT ON work_items
		WHEN NEW.title='Water plants' BEGIN SELECT RAISE(ABORT, 'injected insert failure'); END`)
	require.NoError(t, err)
	_, err = client.CreateWorkItem(ctx, command("Water plants", "capture-1"))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	_, err = db.Exec(`DROP TRIGGER block_create`)
	require.NoError(t, err)

	const attempts = 8
	type result struct {
		response *connect.Response[workv1.CreateWorkItemResponse]
		err      error
	}
	responses := make(chan result, attempts)
	for range attempts {
		go func() {
			response, err := client.CreateWorkItem(ctx, command("Water plants", "capture-1"))
			responses <- result{response, err}
		}()
	}
	var original *workv1.WorkItem
	for range attempts {
		outcome := <-responses
		require.NoError(t, outcome.err)
		if original == nil {
			original = outcome.response.Msg.WorkItem
		}
		require.True(t, proto.Equal(original, outcome.response.Msg.WorkItem), "concurrent replay changed the receipt")
	}
	require.NotEmpty(t, original.Id)
	list, err := client.ListWorkItems(ctx, connect.NewRequest(&workv1.ListWorkItemsRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.WorkItems, 1)

	service := internalwork.NewService(internalwork.NewSQLiteRepository(db, schedule.System()))
	require.NoError(t, service.UpdateEstimate(ctx, original.Id, 60, "corrected"))
	closeServer()
	require.NoError(t, db.Close())
	restarted, _ := serve(open())

	replay, err := restarted.CreateWorkItem(ctx, command("Water plants", "capture-1"))
	require.NoError(t, err)
	require.True(t, proto.Equal(original, replay.Msg.WorkItem), "replay changed the original result after a later edit")
	current, err := restarted.GetWorkItem(ctx, connect.NewRequest(&workv1.GetWorkItemRequest{Id: original.Id}))
	require.NoError(t, err)
	require.EqualValues(t, 60, current.Msg.WorkItem.RemainingMinutes)

	_, err = restarted.CreateWorkItem(ctx, command("Different task", "capture-1"))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	repeatedTitle, err := restarted.CreateWorkItem(ctx, command("Water plants", "capture-2"))
	require.NoError(t, err)
	require.NotEqual(t, original.Id, repeatedTitle.Msg.WorkItem.Id)
}

func TestWorkItemRefusesUnrepresentableStoredEffort(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(internalwork.Schema)))
	router := mux.NewRouter()
	work.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0)).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := workconnect.NewWorkServiceClient(server.Client(), server.URL)

	const maxMinutes = 1<<31 - 1
	created, err := client.CreateWorkItem(ctx, connect.NewRequest(&workv1.CreateWorkItemRequest{Title: "Valid bound", RemainingMinutes: maxMinutes}))
	require.NoError(t, err)
	id := created.Msg.GetWorkItem().GetId()
	require.EqualValues(t, maxMinutes, created.Msg.GetWorkItem().GetRemainingMinutes())

	updateEstimate := func(raw string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, server.URL+"/api/v1/work/"+id+"/estimate", strings.NewReader(raw))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}
	require.Equal(t, http.StatusBadRequest, updateEstimate(`{"remaining_minutes":2147483648}`))
	read := func() (*connect.Response[workv1.GetWorkItemResponse], error) {
		return client.GetWorkItem(ctx, connect.NewRequest(&workv1.GetWorkItemRequest{Id: id}))
	}
	valid, err := read()
	require.NoError(t, err)
	require.EqualValues(t, maxMinutes, valid.Msg.GetWorkItem().GetRemainingMinutes())

	_, err = db.ExecContext(ctx, `UPDATE work_items SET remaining_minutes=? WHERE id=?`, int64(maxMinutes)+1, id)
	require.NoError(t, err)
	_, err = read()
	require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))
	_, err = client.ListWorkItems(ctx, connect.NewRequest(&workv1.ListWorkItemsRequest{}))
	require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))

	require.Equal(t, http.StatusNoContent, updateEstimate(`{"remaining_minutes":30,"reason":"correct old estimate"}`))
	corrected, err := read()
	require.NoError(t, err)
	require.EqualValues(t, 30, corrected.Msg.GetWorkItem().GetRemainingMinutes())
}
