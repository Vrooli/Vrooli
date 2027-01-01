package review

import (
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	atlaspb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review/review_v1connect"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"os"
	"tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/review"
	"testing"
)

// Use a routed request without ambient process credentials. No mutation test
// can contact a live service or inherit the operator's publication rights.
type roundTrip struct{ http.Handler }

func (rt roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	rt.ServeHTTP(w, req)
	return w.Result(), nil
}

func TestReviewConnectJSONAndBinaryAgreeOnUnqualifiedPublication(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("packages/proto/schemas", 0755))
	require.NoError(t, os.MkdirAll("scenarios/tech-tree-designer", 0755))
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(atlas.Schema), database.SchemaProviderFunc(Schema)))
	world := atlas.NewService(db)
	created, err := world.CreateWorld(ctx, &atlaspb.CreateWorldRequest{Name: "Drafts", RequestId: "new"})
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(review.NewService(db, world)).Mount(router)
	httpClient := &http.Client{Transport: roundTrip{router}}
	cli := rpc.NewReviewServiceClient(httpClient, "http://review.test")
	browser := rpc.NewReviewServiceClient(httpClient, "http://review.test", connect.WithProtoJSON())
	text := "Unpublished"
	draft, err := browser.ReviseProposal(ctx, connect.NewRequest(&pb.ReviseProposalRequest{
		Id: "local", RequestId: "revise", Title: "Private draft", WorldId: created.World.Id, WorldRevision: 1,
		Entries: []*pb.EntryInput{{Path: "atlas/decision/review", Text: proto.String(`{"id":"review"}`)}, {Path: "docs/atlas-unpublished-proposal-test.md", Text: &text}},
	}))
	require.NoError(t, err)
	read, err := cli.GetProposal(ctx, connect.NewRequest(&pb.GetProposalRequest{Id: "local", Revision: 1}))
	require.NoError(t, err)
	require.True(t, proto.Equal(read.Msg, draft.Msg))
	reviewed, err := cli.ReviewSelection(ctx, connect.NewRequest(&pb.ReviewSelectionRequest{
		Id: "local", Revision: 1, RequestId: "select", ManifestDigest: draft.Msg.Summary.ManifestDigest,
		Paths: []string{draft.Msg.Entries[1].Path},
	}))
	require.NoError(t, err)
	for _, client := range []rpc.ReviewServiceClient{cli, browser} {
		req := connect.NewRequest(&pb.ApplySelectionRequest{Id: "local", Revision: 1, RequestId: "dispatch", SelectionDigest: reviewed.Msg.Selection.Digest, Action: pb.ApplicationAction_APPLICATION_ACTION_DISPATCH, GrantRef: "owner@" + reviewed.Msg.Selection.Digest})
		req.Header().Set("X-Actor", "owner")
		_, err = client.ApplySelection(ctx, req)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.NoFileExists(t, "docs/atlas-unpublished-proposal-test.md")
	}
}
