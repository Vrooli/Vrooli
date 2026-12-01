package catalog

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog/catalog_v1connect"
	"google.golang.org/protobuf/proto"

	internal "nutrition-planner/internal/catalog"
	"nutrition-planner/internal/workspace"
)

func TestCatalogRevisionPreservesLabelEvidenceWithinWorkspace(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	for _, schema := range []string{workspace.Schema(), Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	createWorkspace := func(name, owner string) string {
		t.Helper()
		ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: name, OwnerSubject: owner})
		require.NoError(t, err)
		return ws.ID
	}
	primary := createWorkspace("Home", workspace.LocalOwnerSubject)
	other := createWorkspace("Demo", workspace.LocalOwnerSubject)
	restricted := createWorkspace("Foreign", "another-owner")

	router := mux.NewRouter()
	ModuleWithRepository(internal.NewSQLiteRepository(db, clock), workspaces, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := catalogconnect.NewCatalogServiceClient(server.Client(), server.URL)

	input := &v1.CreateRevisionRequest{
		WorkspaceId: primary, ConceptId: "tofu", Name: "Firm tofu", ProductName: "Calcium-set tofu",
		Preparation: "drained", ServingQuantity: "85.5", ServingUnit: "g",
		SourceType: "package_label", SourceRef: "label:lot-42",
		AllergenEvidence: map[string]string{"soy": "declared-present"},
		Nutrients: []*v1.NutrientValue{
			{NutrientId: "protein", Amount: "9.25", Unit: "g", Basis: "85.5", BasisUnit: "g", Evidence: "label", SourceRef: "label:lot-42"},
			{NutrientId: "vitamin_d", Amount: "unknown", Basis: "unknown", Evidence: "label", SourceRef: "label:lot-42"},
		},
	}
	created, err := client.CreateRevision(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	saved := created.Msg.Revision
	require.NotEmpty(t, saved.Id)
	require.EqualValues(t, 1, saved.Revision)
	require.Equal(t, "2026-11-30T17:00:00Z", saved.CreatedAt)
	require.Equal(t, input.ProductName, saved.ProductName)
	require.Equal(t, input.Preparation, saved.Preparation)
	require.Equal(t, input.ServingQuantity, saved.ServingQuantity)
	require.Equal(t, input.SourceRef, saved.SourceRef)
	require.Equal(t, input.AllergenEvidence, saved.AllergenEvidence)
	require.Len(t, saved.Nutrients, 2)
	require.True(t, proto.Equal(input.Nutrients[0], saved.Nutrients[0]))
	require.True(t, proto.Equal(input.Nutrients[1], saved.Nutrients[1]))

	list, err := client.ListCatalog(ctx, connect.NewRequest(&v1.ListCatalogRequest{WorkspaceId: primary}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Revisions, 1)
	require.True(t, proto.Equal(saved, list.Msg.Revisions[0]))
	get, err := client.GetRevision(ctx, connect.NewRequest(&v1.GetRevisionRequest{WorkspaceId: primary, Id: saved.Id, Revision: saved.Revision}))
	require.NoError(t, err)
	require.True(t, proto.Equal(saved, get.Msg.Revision))

	otherList, err := client.ListCatalog(ctx, connect.NewRequest(&v1.ListCatalogRequest{WorkspaceId: other}))
	require.NoError(t, err)
	require.Empty(t, otherList.Msg.Revisions)
	_, err = client.GetRevision(ctx, connect.NewRequest(&v1.GetRevisionRequest{WorkspaceId: other, Id: saved.Id, Revision: saved.Revision}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = client.GetRevision(ctx, connect.NewRequest(&v1.GetRevisionRequest{WorkspaceId: primary, Id: saved.Id, Revision: saved.Revision + 1}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	for _, test := range []struct {
		workspace string
		code      connect.Code
	}{{"", connect.CodeInvalidArgument}, {"missing", connect.CodeNotFound}, {restricted, connect.CodePermissionDenied}} {
		_, err = client.ListCatalog(ctx, connect.NewRequest(&v1.ListCatalogRequest{WorkspaceId: test.workspace}))
		require.Equal(t, test.code, connect.CodeOf(err))
	}
	for _, test := range []struct {
		name    string
		mutate  func(*v1.CreateRevisionRequest)
		message string
	}{
		{"invalid serving quantity", func(req *v1.CreateRevisionRequest) { req.ServingQuantity = "a handful" }, "serving_quantity"},
		{"invalid nutrient amount", func(req *v1.CreateRevisionRequest) { req.Nutrients[0].Amount = "many" }, "nutrient amount"},
		{"invalid nutrient basis", func(req *v1.CreateRevisionRequest) { req.Nutrients[0].Basis = "many" }, "nutrient basis"},
		{"missing concept identity", func(req *v1.CreateRevisionRequest) { req.ConceptId = "" }, "concept_id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := proto.CloneOf(input)
			test.mutate(in)
			_, err := client.CreateRevision(ctx, connect.NewRequest(in))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.ErrorContains(t, err, test.message)
		})
	}
	list, err = client.ListCatalog(ctx, connect.NewRequest(&v1.ListCatalogRequest{WorkspaceId: primary}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Revisions, 1)
}
