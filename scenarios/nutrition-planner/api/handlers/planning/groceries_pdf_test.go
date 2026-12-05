package planning

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func TestMountedGroceryPDFUsesSelectedDatesAndLiveChecklist(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "grocery-pdf.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{Schema(), recipe.Schema(), workspace.Schema(), inventory.Schema(), cost.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	recipeWithIngredient := func(id, name string) recipe.Recipe {
		t.Helper()
		item, err := recipes.Create(ctx, recipe.CreateInput{
			WorkspaceID: home.ID, Name: name, CanonicalYield: "1", ServingUnit: "serving",
			Ingredients: []recipe.Ingredient{{ID: id, Name: name, Amount: "100", Unit: "g"}},
			Methods: []recipe.Method{{ID: "serve", PreparationMode: "ready_to_eat",
				Steps: []recipe.MethodStep{{ID: "portion", Instruction: "Portion the ingredient.", Inputs: []string{id}}}}},
		})
		require.NoError(t, err)
		return item
	}
	rice, beans := recipeWithIngredient("rice", "Brown rice"), recipeWithIngredient("beans", "Black beans")
	draft, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{
		{Date: "2026-11-30", SlotName: "dinner", RecipeID: rice.ID, RecipeRevision: rice.Revision, Quantity: "2"},
		{Date: "2026-12-01", SlotName: "dinner", RecipeID: beans.ID, RecipeRevision: beans.Revision, Quantity: "1"},
	}})
	require.NoError(t, err)
	revision, err := internal.NewSQLiteRepository(db, clock).Apply(ctx, home.ID, 0, string(draft))
	require.NoError(t, err)
	require.NoError(t, inventory.NewSQLiteRepository(db).Append(ctx, home.ID, inventory.Event{
		ID: "remaining-rice", Kind: inventory.Purchase, ItemID: "rice", Amount: decimalx.KnownInt(50), Unit: "g",
	}))

	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), clock, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := planning_v1connect.NewPlanningServiceClient(server.Client(), server.URL)
	_, err = client.AddManualShoppingItem(ctx, connect.NewRequest(&v1.AddManualShoppingItemRequest{
		WorkspaceId: home.ID, LineKey: "manual:towels", Label: "Café towels ½ roll", Amount: "1", Unit: "pack", Aisle: "household",
	}))
	require.NoError(t, err)
	_, err = client.SetShoppingAisles(ctx, connect.NewRequest(&v1.SetShoppingAislesRequest{
		WorkspaceId: home.ID, AisleOrder: []string{"household", "produce", "bakery", "meat-seafood", "dairy-eggs", "pantry", "frozen", "other"},
	}))
	require.NoError(t, err)
	_, err = client.SetShoppingHaveThis(ctx, connect.NewRequest(&v1.SetShoppingHaveThisRequest{
		WorkspaceId: home.ID, LineKey: "ingredient:rice", HaveThis: true,
	}))
	require.NoError(t, err)
	request := &v1.ExportGroceriesPDFRequest{
		WorkspaceId: home.ID, ExpectedRevision: revision, FromDate: "2026-11-30", ToDate: "2026-11-30", PageSize: "LETTER",
	}
	output, err := client.ExportGroceriesPDF(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, revision, output.Msg.Revision)
	require.Equal(t, "nooch-groceries-2026-11-30-to-2026-11-30.pdf", output.Msg.Filename)
	require.True(t, bytes.HasPrefix(output.Msg.Content, []byte("%PDF-")))
	require.Contains(t, string(output.Msg.Content), "/MediaBox [0 0 612.00 792.00]")
	require.Contains(t, string(output.Msg.Content), "/FontFile2")

	stale := proto.CloneOf(request)
	stale.ExpectedRevision++
	_, err = client.ExportGroceriesPDF(ctx, connect.NewRequest(stale))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	invalid := proto.CloneOf(request)
	invalid.PageSize = "tabloid"
	_, err = client.ExportGroceriesPDF(ctx, connect.NewRequest(invalid))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	invalid = proto.CloneOf(request)
	invalid.FromDate = ""
	_, err = client.ExportGroceriesPDF(ctx, connect.NewRequest(invalid))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	extractor, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Log("pdftotext unavailable for PDF content assertions")
		return
	}
	cmd := exec.CommandContext(ctx, extractor, "-", "-")
	cmd.Stdin = bytes.NewReader(output.Msg.Content)
	decoded, err := cmd.Output()
	require.NoError(t, err)
	printed := string(decoded)
	require.Contains(t, printed, "2026-11-30 through 2026-11-30")
	require.Contains(t, printed, "Café towels ½ roll")
	require.Contains(t, printed, "Brown rice")
	require.Contains(t, printed, "Need 200 g")
	require.Contains(t, printed, "On hand 50 g")
	require.Contains(t, printed, "Remaining 150 g")
	require.Contains(t, printed, "Marked on hand")
	require.NotContains(t, printed, "Black beans")
	require.NotContains(t, printed, "2026-12-01")
}
