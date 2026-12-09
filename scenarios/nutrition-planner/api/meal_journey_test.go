package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	"github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog/catalog_v1connect"
	cookv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cooking"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cooking/cooking_v1connect"
	stockv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory/inventory_v1connect"
	nutritionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition/nutrition_v1connect"
	planv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	transfer "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability/portability_v1connect"
	profilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile/profile_v1connect"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/planning"
)

// [REQ:PLAN-003] [REQ:GROC-005] [REQ:COOK-001] [REQ:COOK-006] [REQ:NUT-005] [REQ:PORT-002] [REQ:PORT-006]
// This journey crosses the real scenario routes against one disposable database.
func TestMountedMealJourneyReconcilesPlanStockAndIntake(t *testing.T) {
	boottest.Run(t, boottest.Config{
		Service: "nutrition-planner-api",
		Variant: "meal-journey",
		Env:     []string{"TZ=UTC", "NUTRITION_FDC_API_KEY=", "AI_GATEWAY_URL=", "PERSONAL_PLANNER_UI_URL="},
		AfterHealthy: func(ctx context.Context, baseURL string) error {
			leaseID := "meal-journey"
			leaseDBPath := filepath.Join(t.TempDir(), "meal-journey.sqlite")
			leaseDB, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, Scenario: "nutrition-planner", DSN: leaseDBPath, MaxOpenConns: 1, MaxIdleConns: 1})
			if err != nil {
				return fmt.Errorf("open routed journey database: %w", err)
			}
			if err := modules.InitializeDatabase(ctx, leaseDB); err != nil {
				_ = leaseDB.Close()
				return fmt.Errorf("initialize routed journey database: %w", err)
			}
			if err := leaseDB.Close(); err != nil {
				return fmt.Errorf("close routed journey database: %w", err)
			}
			routingClient := routing_v1connect.NewRoutingServiceClient(http.DefaultClient, baseURL)
			if _, err := routingClient.InstallTestPool(ctx, connect.NewRequest(&routing_v1.InstallTestPoolRequest{Dsn: leaseDBPath, LeaseId: leaseID, EmptyConfig: true})); err != nil {
				return fmt.Errorf("install routed journey lease: %w", err)
			}
			defer func() {
				_, clearErr := routingClient.ClearTestPool(context.WithoutCancel(ctx), connect.NewRequest(&routing_v1.ClearTestPoolRequest{LeaseId: leaseID}))
				if clearErr != nil {
					t.Errorf("clear routed journey lease: %v", clearErr)
				}
			}()
			verifyMealJourney(t, ctx, baseURL)
			return nil
		},
	})
}

func journeyCall[Input, Output any](t *testing.T, ctx context.Context, call func(context.Context, *connect.Request[Input]) (*connect.Response[Output], error), input *Input) *Output {
	t.Helper()
	result, err := call(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	return result.Msg
}

func verifyMealJourney(t *testing.T, ctx context.Context, baseURL string) {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second, Transport: testModeTransport{base: http.DefaultTransport}}
	workspaces := workspace_v1connect.NewWorkspaceServiceClient(client, baseURL)
	profiles := profile_v1connect.NewProfileServiceClient(client, baseURL)
	catalog := catalog_v1connect.NewCatalogServiceClient(client, baseURL)
	recipes := recipe_v1connect.NewRecipeServiceClient(client, baseURL)
	plans := planning_v1connect.NewPlanningServiceClient(client, baseURL)
	stock := inventory_v1connect.NewInventoryServiceClient(client, baseURL)
	cooking := cooking_v1connect.NewCookingServiceClient(client, baseURL)
	nutrition := nutrition_v1connect.NewNutritionServiceClient(client, baseURL)
	portability := portability_v1connect.NewPortabilityServiceClient(client, baseURL)

	day := time.Now().UTC()
	today, tomorrow := day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)
	home := journeyCall(t, ctx, workspaces.CreateWorkspace, &workspacev1.CreateWorkspaceRequest{Name: "Isolated meal journey", IdempotencyKey: "meal-journey"}).Workspace.Id
	devices := []*profilev1.KitchenDevice{{Id: "multicooker", Type: "multi_cooker", Capacity: "6 qt", Count: 1, Capabilities: []string{"pressure_cook"}}}
	profile := journeyCall(t, ctx, profiles.ApplyProfile, &profilev1.ApplyProfileRequest{
		WorkspaceId: home, Appliances: []string{"stove"}, Cookware: []string{"saucepan"}, Tools: []string{"spatula"},
		KitchenDevices: devices, ReplaceKitchenDevices: true,
	}).Profile
	require.Equal(t, "vegan", profile.Preset)
	require.Contains(t, profile.ActiveRules, "fish")
	require.Contains(t, profile.ActiveRules, "milk")
	food := journeyCall(t, ctx, catalog.CreateRevision, &catalogv1.CreateRevisionRequest{
		WorkspaceId: home, Name: "Firm tofu", ConceptId: "firm-tofu", ServingQuantity: "100", ServingUnit: "g",
		SourceType: "manual", SourceRef: "Synthetic package evidence for the meal journey",
		Nutrients: []*catalogv1.NutrientValue{{NutrientId: "protein", Amount: "10", Unit: "g", Basis: "100", BasisUnit: "g", Evidence: "source"}},
	}).Revision
	active, passive, reheat := int32(8), int32(0), int32(2)
	method := &recipev1.RecipeMethod{
		Id: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: []string{"stove"},
		Batchable: true, ReheatMinutes: &reheat, MaxBatchServings: "4",
		Steps: []*recipev1.RecipeStep{{Id: "brown", Title: "Brown the tofu", Instruction: "Brown the measured tofu on the stove.",
			Inputs: []string{"tofu"}, Outputs: []string{"ready-tofu"}, ActiveMinutes: &active, PassiveMinutes: &passive,
			Allocations: []*recipev1.RecipeIngredientAllocation{{IngredientId: "tofu", Amount: "400"}}}},
	}
	meal := journeyCall(t, ctx, recipes.CreateRecipe, &recipev1.CreateRecipeRequest{
		WorkspaceId: home, Name: "Sesame tofu fixture", CanonicalYield: "2", ServingUnit: "serving",
		MealSlots: []string{"dinner", "lunch"}, Methods: []*recipev1.RecipeMethod{method},
		Ingredients: []*recipev1.RecipeIngredient{{Id: "tofu", Name: "Firm tofu", Amount: "400", Unit: "g", CatalogRevisionId: food.Id, CatalogRevision: food.Revision}},
	}).Recipe
	require.Equal(t, int64(1), meal.Revision)

	proposal := journeyCall(t, ctx, plans.GeneratePlan, &planv1.GeneratePlanRequest{
		WorkspaceId: home, Seed: 17, MealSlots: []*planv1.MealSlot{
			{Date: today, SlotName: "dinner", Mode: "flexible", Quantity: "2"},
			{Date: tomorrow, SlotName: "lunch", Mode: "flexible", Quantity: "2"},
		},
	})
	readPlan := &planv1.GetPlanRequest{WorkspaceId: home, FromDate: today, ToDate: tomorrow}
	require.False(t, journeyCall(t, ctx, plans.GetPlan, readPlan).HasPlan, "generation is a preview")
	var draft planning.Draft
	require.NoError(t, json.Unmarshal([]byte(proposal.DraftJson), &draft))
	require.Len(t, draft.Occurrences, 2)
	for index := range draft.Occurrences {
		item := &draft.Occurrences[index]
		require.Equal(t, meal.Id, item.RecipeID)
		require.Equal(t, meal.Revision, item.RecipeRevision)
		if item.Date == tomorrow {
			item.LeftoverSourceDate, item.LeftoverSourceSlot = today, "dinner"
		}
	}
	reviewed, err := json.Marshal(draft)
	require.NoError(t, err)
	saved := journeyCall(t, ctx, plans.ApplyPlan, &planv1.ApplyPlanRequest{
		WorkspaceId: home, ExpectedRevision: proposal.CurrentRevision, DraftJson: string(reviewed),
	})
	require.Equal(t, saved.Revision, journeyCall(t, ctx, plans.GetPlan, readPlan).CurrentRevision)

	journeyCall(t, ctx, stock.RecordEvent, &stockv1.RecordEventRequest{
		WorkspaceId: home, Id: "starting-stock", Kind: "assertion", ItemId: "tofu", AmountMode: "exact", Amount: "100", Unit: "g",
	})
	groceries := &planv1.GetShoppingPreviewRequest{WorkspaceId: home, ExpectedRevision: saved.Revision, FromDate: today, ToDate: tomorrow}
	buy := journeyCall(t, ctx, plans.GetShoppingPreview, groceries)
	require.Len(t, buy.Lines, 1)
	require.Equal(t, "800 g", buy.Lines[0].Need)
	require.Equal(t, "700 g", buy.Lines[0].Missing)
	ledger := &stockv1.ListEventsRequest{WorkspaceId: home}
	for _, id := range []string{"first", "second"} {
		pickup := journeyCall(t, ctx, plans.SetShoppingPickup, &planv1.SetShoppingPickupRequest{
			WorkspaceId: home, LineKey: buy.Lines[0].Key, PickupId: id + "-pickup", Amount: "400", Unit: "g",
		}).Pickup
		purchase := &planv1.ConfirmShoppingPurchasesRequest{WorkspaceId: home, ReviewId: id + "-purchase",
			Lines: []*planv1.ShoppingPurchaseActual{{LineKey: buy.Lines[0].Key, ItemId: "tofu", Amount: pickup.Amount, Unit: pickup.Unit, PickupId: pickup.Id}}}
		journeyCall(t, ctx, plans.ConfirmShoppingPurchases, purchase)
		journeyCall(t, ctx, plans.ConfirmShoppingPurchases, purchase)
	}
	require.Len(t, journeyCall(t, ctx, stock.ListEvents, ledger).Events, 3, "retries post each purchase once")
	require.Equal(t, "900 g", journeyCall(t, ctx, plans.GetShoppingPreview, groceries).Lines[0].Stock)

	sessionID := "planned." + today + ".64696e6e6572.meal-journey"
	session := journeyCall(t, ctx, cooking.StartSession, &cookv1.StartSessionRequest{
		WorkspaceId: home, SessionId: sessionID, RecipeId: meal.Id, RecipeRevision: meal.Revision, MethodId: method.Id, Scale: "4",
	}).Session
	updatedMethod := proto.Clone(meal.Methods[0]).(*recipev1.RecipeMethod)
	updatedMethod.Name = "Updated stovetop"
	updatedMethod.Steps[0].Instruction = "Use the newer preparation for future cooks."
	updated := journeyCall(t, ctx, recipes.UpdateRecipe, &recipev1.UpdateRecipeRequest{
		WorkspaceId: home, Id: meal.Id, ExpectedRevision: meal.Revision, Name: "Updated sesame tofu fixture",
		Notes: meal.Notes, SourceUrl: meal.SourceUrl, SourceType: meal.SourceType, OriginalText: meal.OriginalText,
		Methods: []*recipev1.RecipeMethod{updatedMethod}, Groups: meal.Groups, RequiredAppliances: meal.RequiredAppliances,
		AllergenEvidence: meal.AllergenEvidence, CanonicalYield: meal.CanonicalYield, ServingUnit: meal.ServingUnit,
		Ingredients: meal.Ingredients, MealSlots: &recipev1.MealSlotSelection{Values: meal.MealSlots},
	}).Recipe
	require.Equal(t, meal.Revision+1, updated.Revision)
	oldRevision := journeyCall(t, ctx, recipes.GetRecipeRevision, &recipev1.GetRecipeRevisionRequest{WorkspaceId: home, Id: meal.Id, Revision: session.RecipeRevision}).Recipe
	require.Equal(t, "Sesame tofu fixture", oldRevision.Name)
	require.Equal(t, "Brown the measured tofu on the stove.", oldRevision.Methods[0].Steps[0].Instruction)
	newRevision := journeyCall(t, ctx, recipes.GetRecipeRevision, &recipev1.GetRecipeRevisionRequest{WorkspaceId: home, Id: meal.Id, Revision: updated.Revision}).Recipe
	require.Equal(t, "Updated sesame tofu fixture", newRevision.Name)
	require.Equal(t, "Use the newer preparation for future cooks.", newRevision.Methods[0].Steps[0].Instruction)
	reopenedSession := journeyCall(t, ctx, cooking.GetSession, &cookv1.GetSessionRequest{WorkspaceId: home, SessionId: session.Id}).Session
	require.Equal(t, meal.Revision, reopenedSession.RecipeRevision, "the active cook stays pinned after a persisted recipe edit")
	finished := journeyCall(t, ctx, cooking.SaveSession, &cookv1.SaveSessionRequest{
		WorkspaceId: home, SessionId: session.Id, EventId: "finish-once", ExpectedVersion: session.Version,
		CompletedSteps: []string{"brown"}, Finish: true, ActualYield: "3", YieldUnit: "serving",
	}).Session
	require.Equal(t, []string{"brown"}, finished.CompletedSteps)
	require.Equal(t, meal.Revision, finished.RecipeRevision)
	require.Empty(t, journeyCall(t, ctx, stock.ListBatches, ledger).Batches, "finishing does not post stock")

	prep := &stockv1.PrepareBatchRequest{WorkspaceId: home, EventId: "batch-once",
		BatchId: "cook-session:" + sessionID, RecipeId: meal.Id, RecipeRevision: meal.Revision, YieldAmount: "3", Unit: "serving",
		Requirements: []*stockv1.PrepareRequirement{{ItemId: "tofu", Amount: "800", Unit: "g"}}}
	preview := journeyCall(t, ctx, stock.PreviewBatchPreparation, prep)
	require.Equal(t, "1", preview.GetCoverage().GetShortfall())
	require.Equal(t, "100", preview.StockChanges[0].AfterAmount)
	require.Len(t, journeyCall(t, ctx, stock.ListEvents, ledger).Events, 3, "review does not post stock")
	prep.ReviewToken = preview.ReviewToken
	journeyCall(t, ctx, stock.PrepareBatch, prep)
	journeyCall(t, ctx, stock.PrepareBatch, prep)
	preparedEvents := journeyCall(t, ctx, stock.ListEvents, ledger).Events
	require.Len(t, preparedEvents, 4)

	coverageForDay := &nutritionv1.GetCoverageRequest{WorkspaceId: home, FromDate: today, ToDate: today, LocalDate: today}
	beforeIntake := journeyCall(t, ctx, nutrition.GetCoverage, coverageForDay).Days[0]
	require.Empty(t, beforeIntake.PreparedIntakes, "preparation does not record food eaten")
	intake := &nutritionv1.RecordPreparedIntakeRequest{WorkspaceId: home, OperationId: "eat-once",
		Date: today, SlotName: "dinner", RecipeId: meal.Id, RecipeRevision: meal.Revision, BatchId: prep.BatchId,
		Quantity: "1", ExpectedPlanRevision: journeyCall(t, ctx, plans.GetPlan, readPlan).CurrentRevision}
	eaten := journeyCall(t, ctx, nutrition.RecordPreparedIntake, intake).Receipt
	require.Equal(t, eaten.Id, journeyCall(t, ctx, nutrition.RecordPreparedIntake, intake).Receipt.Id)
	coverage := journeyCall(t, ctx, nutrition.GetCoverage, coverageForDay).Days[0]
	protein := func(scope *nutritionv1.CoverageSlice) *nutritionv1.CoverageNutrient {
		t.Helper()
		index := slices.IndexFunc(scope.Nutrients, func(value *nutritionv1.CoverageNutrient) bool { return value.NutrientId == "protein" })
		require.NotEqual(t, -1, index)
		return scope.Nutrients[index]
	}
	require.Equal(t, "40", protein(coverage.Planned).Known)
	// The measured batch contains 80 g of protein (800 g tofu × 10%).
	// One eaten portion takes one third of that actual batch.
	const measuredPortionProtein = "26.666667"
	require.Equal(t, measuredPortionProtein, protein(coverage.Recorded).Known)
	require.Equal(t, "g", protein(coverage.Recorded).Unit)
	require.NotEmpty(t, protein(coverage.Recorded).Sources)
	require.Len(t, coverage.PreparedIntakes, 1)
	batches := journeyCall(t, ctx, stock.ListBatches, ledger).Batches
	require.Len(t, batches, 1)
	require.Equal(t, "2", batches[0].AvailableAmount)
	afterIntakeEvents := journeyCall(t, ctx, stock.ListEvents, ledger).Events
	require.Len(t, afterIntakeEvents, 5)
	require.Equal(t, preparedEvents, afterIntakeEvents[:4], "eating prepared food does not deduct raw stock again")
	require.Equal(t, "prepared_eaten", afterIntakeEvents[4].Kind)

	// Exercise portability on the product of the same journey, rather than a separately seeded export.
	backup := journeyCall(t, ctx, portability.ExportWorkspace, &transfer.ExportWorkspaceRequest{WorkspaceId: home})
	destination := journeyCall(t, ctx, workspaces.CreateWorkspace, &workspacev1.CreateWorkspaceRequest{Name: "Empty restore destination", IdempotencyKey: "meal-journey-restore"}).Workspace.Id
	importPreview := journeyCall(t, ctx, portability.PreviewWorkspaceImport, &transfer.PreviewWorkspaceImportRequest{WorkspaceId: destination, ContentJson: backup.ContentJson})
	require.True(t, importPreview.Valid, "%v", importPreview.Errors)
	importedPlan := &planv1.GetPlanRequest{WorkspaceId: destination, FromDate: today, ToDate: tomorrow}
	require.False(t, journeyCall(t, ctx, plans.GetPlan, importedPlan).HasPlan, "review does not restore data")
	restored := journeyCall(t, ctx, portability.ApplyWorkspaceImport, &transfer.ApplyWorkspaceImportRequest{
		WorkspaceId: destination, ExpectedWorkspaceRevision: importPreview.WorkspaceRevision, ExpectedSnapshotToken: importPreview.SnapshotToken,
		ContentJson: backup.ContentJson, IdempotencyKey: "apply-meal-journey-restore",
	})
	require.Equal(t, int32(1), restored.RecipesApplied)
	restoredProfile := journeyCall(t, ctx, profiles.GetProfile, &profilev1.GetProfileRequest{WorkspaceId: destination}).Profile
	profile.WorkspaceId = destination
	require.True(t, proto.Equal(profile, restoredProfile), "restore preserves kitchen equipment and profile preferences")
	var restoredDraft planning.Draft
	require.NoError(t, json.Unmarshal([]byte(journeyCall(t, ctx, plans.GetPlan, importedPlan).DraftJson), &restoredDraft))
	require.Len(t, restoredDraft.Occurrences, 2)
	lunch := slices.IndexFunc(restoredDraft.Occurrences, func(item planning.Occurrence) bool { return item.Date == tomorrow })
	require.NotEqual(t, -1, lunch)
	require.Equal(t, today, restoredDraft.Occurrences[lunch].LeftoverSourceDate)
	require.Equal(t, meal.Revision, restoredDraft.Occurrences[lunch].RecipeRevision)
	restoredRecipeID := restoredDraft.Occurrences[lunch].RecipeID
	require.NotEqual(t, meal.Id, restoredRecipeID, "the source workspace retains its global recipe identity")
	require.Contains(t, restoredDraft.InputReferences, "workspace:"+destination)
	require.Contains(t, restoredDraft.InputReferences, fmt.Sprintf("recipe:%s:%d", restoredRecipeID, meal.Revision))
	coverageForDay.WorkspaceId = destination
	require.Equal(t, measuredPortionProtein, protein(journeyCall(t, ctx, nutrition.GetCoverage, coverageForDay).Days[0].Recorded).Known)
	require.Len(t, journeyCall(t, ctx, stock.ListEvents, &stockv1.ListEventsRequest{WorkspaceId: destination}).Events, 5)
}

// testModeTransport opts this mounted integration journey into its disposable
// database, so workspace fixtures cannot touch the operator's active dataset.
type testModeTransport struct{ base http.RoundTripper }

func (t testModeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header.Set("X-Vrooli-Test-Mode", "1")
	return t.base.RoundTrip(copy)
}
