package review

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	atlaspb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	atlasrpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
	graphpb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review/review_v1connect"
	"google.golang.org/protobuf/proto"

	workspace "tech-tree-designer/handlers/atlas"
	"tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/review"
)

type observedOwner struct{ item *graphpb.SystemItem }

func (o observedOwner) ListSystems(context.Context) (*graphpb.ListSystemsResponse, error) {
	return &graphpb.ListSystemsResponse{Systems: []*graphpb.SystemItem{o.item}}, nil
}

func TestConnectRequiresReviewedDecisionAndLiveManifestForAcceptance(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(atlas.Schema), database.SchemaProviderFunc(Schema)))
	worlds := atlas.NewService(db)
	provider := observedOwner{&graphpb.SystemItem{Id: "relay", Kind: "scenario", Manifest: "scenarios/relay/.vrooli/service.json", Revision: "current"}}
	router := mux.NewRouter()
	workspace.Module(worlds).Mount(router)
	Module(review.NewServiceWithInventory(db, worlds, provider)).Mount(router)
	client := &http.Client{Transport: roundTrip{router}}
	plan := atlasrpc.NewAtlasServiceClient(client, "http://review.test", connect.WithProtoJSON())
	service := rpc.NewReviewServiceClient(client, "http://review.test", connect.WithProtoJSON())
	created, err := plan.CreateWorld(ctx, connect.NewRequest(&atlaspb.CreateWorldRequest{RequestId: "create", Name: "Campus"}))
	require.NoError(t, err)
	world := created.Msg.World.Id
	const choice = `{"id":"choose","type":"assignment","status":"draft","target":"class","targetName":"Class","relation":"reuse","providers":["relay"],"successors":[],"rationale":"Existing owner","versions":{"relay":"current"},"author":"Review","worldRevision":1,"createdAt":"2026-12-31T19:00:00Z"}`
	const link = `{"id":"relay-link","target":"class","system":"relay","status":"accepted","decision":"choose","revision":"current","relation":"reuse","rationale":"Existing owner","evidence":["scenarios/relay/.vrooli/service.json"]}`
	_, err = plan.CommitWorld(ctx, connect.NewRequest(&atlaspb.CommitWorldRequest{WorldId: world, ExpectedRevision: 1, RequestId: "seed", Message: "Draft decision", Changes: []*atlaspb.Change{
		{Kind: "tile", Id: "class", Json: `{"id":"class","kind":"sector","name":"Class","parent":""}`},
		{Kind: "decision", Id: "choose", Json: choice},
	}}))
	require.NoError(t, err)
	_, err = plan.CommitWorld(ctx, connect.NewRequest(&atlaspb.CommitWorldRequest{WorldId: world, ExpectedRevision: 2, RequestId: "atlas-review-forged", Message: "Accept", Changes: []*atlaspb.Change{{Kind: "connection", Id: "relay-link", Json: link}}}))
	require.Error(t, err)
	draft, err := service.ReviseProposal(ctx, connect.NewRequest(&pb.ReviseProposalRequest{
		Id: "provider", RequestId: "new", Title: "Reuse relay", WorldId: world, WorldRevision: 2,
		Entries: []*pb.EntryInput{
			{Path: "atlas/decision/choose", Text: proto.String(strings.Replace(choice, "draft", "accepted", 1))},
			{Path: "atlas/connection/relay-link", Text: proto.String(link)},
		},
	}))
	require.NoError(t, err)
	reviewed, err := service.ReviewSelection(ctx, connect.NewRequest(&pb.ReviewSelectionRequest{Id: "provider", RequestId: "review", Revision: 1, ManifestDigest: draft.Msg.Summary.ManifestDigest, Paths: []string{"atlas/decision/choose", "atlas/connection/relay-link"}}))
	require.NoError(t, err)
	req := &pb.ApplySelectionRequest{Id: "provider", RequestId: "apply", Revision: 1, SelectionDigest: reviewed.Msg.Selection.Digest, Action: pb.ApplicationAction_APPLICATION_ACTION_ACCEPT_MAPPING}
	provider.item.Missing = true
	_, err = service.ApplySelection(ctx, connect.NewRequest(req))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	current, err := plan.LoadWorld(ctx, connect.NewRequest(&atlaspb.LoadWorldRequest{WorldId: world, Kind: "connection"}))
	require.NoError(t, err)
	require.Empty(t, current.Msg.Documents)
	provider.item.Missing = false
	result, err := service.ApplySelection(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	require.Equal(t, "applied", result.Msg.Summary.State)
	provider.item.Missing = true
	replay, err := service.ApplySelection(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	require.True(t, proto.Equal(result.Msg, replay.Msg))
	current, err = plan.LoadWorld(ctx, connect.NewRequest(&atlaspb.LoadWorldRequest{WorldId: world, Kind: "connection"}))
	require.NoError(t, err)
	require.Equal(t, uint32(3), current.Msg.World.Revision)
	require.Len(t, current.Msg.Documents, 1)
	require.Equal(t, link, current.Msg.Documents[0].Json)
}
