package atlas_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	workspace "tech-tree-designer/handlers/atlas"
	"tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/review"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
	graph "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	proposal "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"
)

type observedProviders struct{}

func (observedProviders) ListSystems(context.Context) (*graph.ListSystemsResponse, error) {
	return &graph.ListSystemsResponse{Systems: []*graph.SystemItem{{Id: "agent-manager", Kind: "scenario", Revision: "v1", Manifest: "scenarios/agent-manager/.vrooli/service.json"}}}, nil
}

// A user can read a proposal's exact selection digest. Submitting the same
// bytes to the generic workspace RPC must not stand in for ApplySelection.
func TestOnlyReviewCanApplyEvenWhenSelectionDigestIsKnown(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(atlas.Schema), database.SchemaProviderFunc(review.Schema)))
	owner := atlas.NewService(db)
	reviews := review.NewServiceWithInventory(db, owner, observedProviders{})
	router := mux.NewRouter()
	workspace.Module(owner).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := rpc.NewAtlasServiceClient(server.Client(), server.URL, connect.WithProtoJSON())
	created, err := client.CreateWorld(ctx, connect.NewRequest(&pb.CreateWorldRequest{Name: "Review test", RequestId: "world"}))
	require.NoError(t, err)
	id := created.Msg.World.Id
	draft := `{"id":"reuse","type":"assignment","status":"draft","target":"classroom","targetName":"Classroom","relation":"reuse","providers":["agent-manager"],"successors":[],"versions":{"agent-manager":"v1"},"rationale":"Manage the session","worldRevision":1,"author":"Operator","createdAt":"2026-12-31T12:00:00Z"}`
	_, err = client.CommitWorld(ctx, connect.NewRequest(&pb.CommitWorldRequest{WorldId: id, RequestId: "save", ExpectedRevision: 1, Message: "Save draft", Changes: []*pb.Change{
		{Kind: "tile", Id: "classroom", Json: `{"id":"classroom","parent":"","kind":"sector","name":"Classroom"}`},
		{Kind: "decision", Id: "reuse", Json: draft},
	}}))
	require.NoError(t, err)
	link := `{"id":"manager","target":"classroom","system":"agent-manager","status":"accepted","relation":"reuse","decision":"reuse","revision":"v1","rationale":"Manage the session","evidence":["scenarios/agent-manager/.vrooli/service.json"]}`
	decision := strings.Replace(draft, "draft", "accepted", 1)
	entries := []*proposal.EntryInput{
		{Path: "atlas/connection/manager", Text: proto.String(link)},
		{Path: "atlas/decision/reuse", Text: proto.String(decision)},
	}
	saved, err := reviews.ReviseProposal(ctx, &proposal.ReviseProposalRequest{Id: "reuse", Title: "Approve reuse", WorldId: id, WorldRevision: 2, RequestId: "propose", Entries: entries})
	require.NoError(t, err)
	selected, err := reviews.ReviewSelection(ctx, &proposal.ReviewSelectionRequest{Id: "reuse", Revision: 1, ManifestDigest: saved.Summary.ManifestDigest, RequestId: "review", Paths: []string{entries[0].Path, entries[1].Path}})
	require.NoError(t, err)
	_, err = client.CommitWorld(ctx, connect.NewRequest(&pb.CommitWorldRequest{WorldId: id, ExpectedRevision: 2, RequestId: "atlas-review-" + selected.Selection.Digest, Message: saved.Summary.Title, Changes: []*pb.Change{
		{Kind: "connection", Id: "manager", Json: link}, {Kind: "decision", Id: "reuse", Json: decision},
	}}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	read := connect.NewRequest(&pb.LoadWorldRequest{WorldId: id, Kind: "connection"})
	before, err := client.LoadWorld(ctx, read)
	require.NoError(t, err)
	require.Equal(t, uint32(2), before.Msg.World.Revision)
	require.Empty(t, before.Msg.Documents)
	applied, err := reviews.ApplySelection(ctx, &proposal.ApplySelectionRequest{Id: "reuse", Revision: 1, SelectionDigest: selected.Selection.Digest, RequestId: "apply", Action: proposal.ApplicationAction_APPLICATION_ACTION_ACCEPT_MAPPING})
	require.NoError(t, err)
	require.Equal(t, "applied", applied.Summary.State)
	after, err := client.LoadWorld(ctx, read)
	require.NoError(t, err)
	require.Equal(t, uint32(3), after.Msg.World.Revision)
	require.Len(t, after.Msg.Documents, 1)
	require.JSONEq(t, link, after.Msg.Documents[0].Json)
}
