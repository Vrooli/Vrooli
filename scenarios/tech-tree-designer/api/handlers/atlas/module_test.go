package atlas

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	domain "tech-tree-designer/internal/atlas"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
)

func TestConnectJSONAndBinaryShareOneWorkspace(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)))
	router := mux.NewRouter()
	Module(domain.NewService(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	browser := rpc.NewAtlasServiceClient(server.Client(), server.URL, connect.WithProtoJSON())
	cli := rpc.NewAtlasServiceClient(server.Client(), server.URL)
	created, err := browser.CreateWorld(ctx, connect.NewRequest(&pb.CreateWorldRequest{Name: "Example", RequestId: "new"}))
	require.NoError(t, err)
	id := created.Msg.World.Id
	body := `{"id":"a","text":"Can operators recover an interrupted turn?"}`
	req := &pb.CommitWorldRequest{WorldId: id, ExpectedRevision: 1, Message: "Capture an open question", RequestId: "one", Changes: []*pb.Change{{Kind: "thought", Id: "a", Json: body}}}
	_, err = cli.CommitWorld(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	replay, err := browser.CommitWorld(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	require.True(t, replay.Msg.Replayed)
	req.RequestId = "other"
	_, err = browser.CommitWorld(ctx, connect.NewRequest(req))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	page, err := browser.LoadWorld(ctx, connect.NewRequest(&pb.LoadWorldRequest{WorldId: id, Kind: "thought", Query: "interrupted"}))
	require.NoError(t, err)
	require.Len(t, page.Msg.Documents, 1)
	require.Equal(t, body, page.Msg.Documents[0].Json)
	history, err := cli.ListHistory(ctx, connect.NewRequest(&pb.ListHistoryRequest{WorldId: id}))
	require.NoError(t, err)
	require.Len(t, history.Msg.Commits, 2)
	_, err = cli.LoadWorld(ctx, connect.NewRequest(&pb.LoadWorldRequest{WorldId: id, Revision: 99}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = cli.LoadWorld(ctx, connect.NewRequest(&pb.LoadWorldRequest{WorldId: id, Cursor: "invalid"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = cli.LoadWorld(ctx, connect.NewRequest(&pb.LoadWorldRequest{WorldId: id, Limit: 501}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
}

func TestQueueRefusesSeventeenthRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 16)
	release := make(chan struct{})
	h := bounded(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ready <- struct{}{}; <-release }))
	server := httptest.NewServer(h)
	defer server.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(release)
	client := rpc.NewAtlasServiceClient(server.Client(), server.URL)
	for range 16 {
		wg.Go(func() { _, _ = client.ListWorlds(ctx, connect.NewRequest(&pb.ListWorldsRequest{})) })
	}
	for range 16 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("sixteen readers must be admitted before the seventeenth is refused")
		}
	}
	_, err := client.ListWorlds(ctx, connect.NewRequest(&pb.ListWorldsRequest{}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
}
