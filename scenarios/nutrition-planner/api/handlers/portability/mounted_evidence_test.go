package portability

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	portabilityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability/portability_v1connect"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/planning"
	internal "nutrition-planner/internal/portability"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

type transferFixture struct {
	client                     portabilityconnect.PortabilityServiceClient
	recipes                    recipe.Service
	plans                      planning.Repository
	shopping                   shopping.Repository
	source, target, restricted workspace.Workspace
}

func mountTransfer(t *testing.T) transferFixture {
	t.Helper()
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(workspace.Schema), database.SchemaProviderFunc(recipe.Schema),
		database.SchemaProviderFunc(planning.Schema), database.SchemaProviderFunc(shopping.Schema),
		database.SchemaProviderFunc(Schema)))
	clock := schedule.NewFake(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	createWorkspace := func(name, owner string) workspace.Workspace {
		t.Helper()
		ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: name, OwnerSubject: owner})
		require.NoError(t, err)
		return ws
	}
	f := transferFixture{
		recipes: recipe.NewService(recipe.NewSQLiteRepository(db, clock)),
		plans:   planning.NewSQLiteRepository(db, clock), shopping: shopping.NewSQLiteRepository(db, clock),
		source:     createWorkspace("Daily meals", workspace.LocalOwnerSubject),
		target:     createWorkspace("Demo", workspace.LocalOwnerSubject),
		restricted: createWorkspace("Foreign", "another-owner"),
	}
	router := mux.NewRouter()
	ModuleWithRestorer(f.recipes, workspaces, f.plans, f.shopping, nil, internal.NewSQLiteRestorer(db, clock), nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	f.client = portabilityconnect.NewPortabilityServiceClient(server.Client(), server.URL)
	return f
}

func TestMountedPlanExportsHonorPinnedRevisionsAndLeftovers(t *testing.T) {
	ctx := context.Background()
	f := mountTransfer(t)
	methods := []recipe.Method{{ID: "stove", Name: "Stove", Steps: []recipe.MethodStep{{ID: "cook", Instruction: "Cook the rice.", Inputs: []string{"rice"}}}}}
	original, err := f.recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: f.source.ID, Name: "Café rice bowl", CanonicalYield: "2", ServingUnit: "servings", Methods: methods,
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Brown rice", Amount: "120", Unit: "g"}},
	})
	require.NoError(t, err)
	_, err = f.recipes.Update(ctx, recipe.UpdateInput{
		WorkspaceID: f.source.ID, ID: original.ID, ExpectedRevision: original.Revision,
		Name: "Later rice bowl", CanonicalYield: "2", ServingUnit: "servings", Methods: methods,
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Brown rice", Amount: "240", Unit: "g"}},
	})
	require.NoError(t, err)
	dinner := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", Mode: "flexible", Quantity: "1.5", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name}
	lunch := dinner
	lunch.Date, lunch.SlotName, lunch.Quantity = "2026-12-02", "lunch", "0.5"
	lunch.LeftoverSourceDate, lunch.LeftoverSourceSlot = dinner.Date, dinner.SlotName
	plan := planning.Draft{ObjectiveVersion: "fixture-v1", Occurrences: []planning.Occurrence{dinner, lunch}}
	rev, err := f.plans.Apply(ctx, f.source.ID, 0, mustJSON(t, plan))
	require.NoError(t, err)
	require.NoError(t, f.shopping.SetChecked(ctx, f.source.ID, "ingredient:rice", true))
	require.NoError(t, f.shopping.AddManualItem(ctx, f.source.ID, shopping.ManualItem{Key: "manual:household", Label: "=household list", Amount: "2", Unit: "rolls", Aisle: "household"}))

	csvOut, err := f.client.ExportGroceriesCSV(ctx, connect.NewRequest(&v1.ExportGroceriesCSVRequest{WorkspaceId: f.source.ID, ExpectedRevision: rev}))
	require.NoError(t, err)
	require.Equal(t, "daily-groceries.csv", csvOut.Msg.Filename)
	require.Equal(t, rev, csvOut.Msg.Revision)
	rows, err := csv.NewReader(strings.NewReader(csvOut.Msg.ContentCsv)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"key", "label", "need", "stock", "missing", "package_count", "price", "checked", "planned_need", "unit", "stock_considered",
		"amount_to_buy", "package_size", "package_unit", "estimated_checkout_price", "currency", "price_date", "notes"}, rows[0])
	byKey := map[string][]string{rows[1][0]: rows[1], rows[2][0]: rows[2]}
	require.Equal(t, []string{"ingredient:rice", "Brown rice", "120 g", "unknown", "unknown", "unknown", "unknown", "true", "120", "g", "unknown",
		"unknown", "unknown", "unknown", "unknown", "unknown", "unknown", ""}, byKey["ingredient:rice"])
	manualRow := byKey["manual:household"]
	require.Len(t, manualRow, len(rows[0]))
	require.Equal(t, []string{"manual:household", "'=household list", "2 rolls"}, manualRow[:3])
	require.Equal(t, []string{"2", "rolls", "unknown", "2", "unknown", "unknown", "unknown", "unknown", "unknown", "Manually added"}, manualRow[8:])

	pdf, err := f.client.ExportWeeklyPDF(ctx, connect.NewRequest(&v1.ExportWeeklyPDFRequest{WorkspaceId: f.source.ID, ExpectedRevision: rev, PageSize: "LETTER"}))
	require.NoError(t, err)
	require.Equal(t, "weekly-nutrition-plan.pdf", pdf.Msg.Filename)
	require.Equal(t, rev, pdf.Msg.Revision)
	require.True(t, bytes.HasPrefix(pdf.Msg.Content, []byte("%PDF-")))
	require.Contains(t, string(pdf.Msg.Content), "/MediaBox [0 0 612.00 792.00]")
	t.Run("searchable plan and grocery evidence", func(t *testing.T) {
		extractor, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("Poppler PDF text extractor is unavailable")
		}
		cmd := exec.Command(extractor, "-layout", "-", "-")
		cmd.Stdin = bytes.NewReader(pdf.Msg.Content)
		content, err := cmd.Output()
		require.NoError(t, err)
		for _, expected := range []string{"Weekly nutrition plan", "Café rice bowl", "Leftovers from 2026-12-01", "Brown rice", "Need 120 g", "Package price: unknown"} {
			require.Contains(t, string(content), expected)
		}
		require.NotContains(t, string(content), "Later rice bowl")
	})

	for _, test := range []struct {
		name, workspaceID string
		revision          int64
		code              connect.Code
	}{
		{"stale plan", f.source.ID, rev - 1, connect.CodeAborted},
		{"revision from another workspace", f.target.ID, rev, connect.CodeAborted},
		{"owner mismatch", f.restricted.ID, rev, connect.CodePermissionDenied},
		{"unknown workspace", "missing", rev, connect.CodeNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := f.client.ExportGroceriesCSV(ctx, connect.NewRequest(&v1.ExportGroceriesCSVRequest{WorkspaceId: test.workspaceID, ExpectedRevision: test.revision}))
			require.Equal(t, test.code, connect.CodeOf(err))
			_, err = f.client.ExportWeeklyPDF(ctx, connect.NewRequest(&v1.ExportWeeklyPDFRequest{WorkspaceId: test.workspaceID, ExpectedRevision: test.revision}))
			require.Equal(t, test.code, connect.CodeOf(err))
		})
	}
}

func TestMountedRecipeImportPreviewsThenCopiesHistoryWithScopedReplay(t *testing.T) {
	ctx := context.Background()
	f := mountTransfer(t)
	first, err := f.recipes.Create(ctx, recipe.CreateInput{WorkspaceID: f.source.ID, Name: "Oat bowl", MealSlots: []string{"breakfast"}})
	require.NoError(t, err)
	current, err := f.recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: f.source.ID, ID: first.ID, ExpectedRevision: first.Revision, Name: "Apple oat bowl", MealSlots: []string{"breakfast", "snack"}})
	require.NoError(t, err)
	export, err := f.client.ExportRecipes(ctx, connect.NewRequest(&v1.ExportRecipesRequest{WorkspaceId: f.source.ID}))
	require.NoError(t, err)

	previewInput := &v1.PreviewRecipesImportRequest{WorkspaceId: f.target.ID, ContentJson: export.Msg.ContentJson}
	preview, err := f.client.PreviewRecipesImport(ctx, connect.NewRequest(previewInput))
	require.NoError(t, err)
	require.True(t, preview.Msg.Valid)
	require.Equal(t, "daily.recipes", preview.Msg.Format)
	require.EqualValues(t, 2, preview.Msg.SchemaVersion)
	require.EqualValues(t, 1, preview.Msg.RecipeCount)
	require.Zero(t, preview.Msg.ConflictCount)
	require.Zero(t, preview.Msg.DuplicateCount)
	before, err := f.recipes.List(ctx, f.target.ID)
	require.NoError(t, err)
	require.Empty(t, before, "preview should not write recipes")

	invalidPreview, err := f.client.PreviewRecipesImport(ctx, connect.NewRequest(&v1.PreviewRecipesImportRequest{WorkspaceId: f.target.ID, ContentJson: "{not archive}"}))
	require.NoError(t, err)
	require.False(t, invalidPreview.Msg.Valid)
	require.NotEmpty(t, invalidPreview.Msg.Errors)
	_, err = f.client.PreviewRecipesImport(ctx, connect.NewRequest(&v1.PreviewRecipesImportRequest{WorkspaceId: f.restricted.ID, ContentJson: export.Msg.ContentJson}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	apply := &v1.ApplyRecipesImportRequest{
		WorkspaceId: f.target.ID, ExpectedWorkspaceRevision: f.target.Revision, ContentJson: export.Msg.ContentJson,
		IdempotencyKey: "archive-copy", ConflictPolicy: "copy_incoming",
	}
	stale := proto.CloneOf(apply)
	stale.ExpectedWorkspaceRevision--
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(stale))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	inaccessible := proto.CloneOf(apply)
	inaccessible.WorkspaceId = f.restricted.ID
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(inaccessible))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	invalid := proto.CloneOf(apply)
	invalid.ContentJson = "{not archive}"
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(invalid))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	imported, err := f.client.ApplyRecipesImport(ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.Equal(t, f.target.Revision+1, imported.Msg.WorkspaceRevision)
	require.EqualValues(t, 1, imported.Msg.RecipesApplied)
	require.Zero(t, imported.Msg.RecipesSkipped)
	require.Len(t, imported.Msg.RemappedIds, 1)
	replay, err := f.client.ApplyRecipesImport(ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.True(t, proto.Equal(imported.Msg, replay.Msg))
	freshKey := proto.CloneOf(apply)
	freshKey.IdempotencyKey = "archive-copy-after-stale-preview"
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(freshKey))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	copies, err := f.recipes.List(ctx, f.target.ID)
	require.NoError(t, err)
	require.Len(t, copies, 1)
	copyID := copies[0].ID
	require.NotEqual(t, first.ID, copyID)
	require.Equal(t, first.ID+"="+copyID, imported.Msg.RemappedIds[0])
	require.Equal(t, current.Name, copies[0].Name)
	require.Equal(t, current.Revision, copies[0].Revision)
	require.Equal(t, []string{"breakfast", "snack"}, copies[0].MealSlots)
	prior, err := f.recipes.GetRevision(ctx, copyID, f.target.ID, first.Revision)
	require.NoError(t, err)
	require.Equal(t, first.Name, prior.Name)
	require.Equal(t, []string{"breakfast"}, prior.MealSlots)
	unmodified, err := f.recipes.Get(ctx, first.ID, f.source.ID)
	require.NoError(t, err)
	require.Equal(t, current, unmodified)
}
