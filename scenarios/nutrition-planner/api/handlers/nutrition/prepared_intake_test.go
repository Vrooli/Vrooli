package nutrition_test

import (
	"encoding/json"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

func TestPreparedIntakeMountedKeepsBatchNutritionAndIndividualHistory(t *testing.T) {
	ctx := t.Context()
	client, db, clock, home, _ := newNutritionClient(t)
	food, err := catalog.NewSQLiteRepository(db, clock).Create(ctx, catalog.Revision{
		WorkspaceID: home, ConceptID: "tofu", Name: "Firm tofu", ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
		Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: decimalx.KnownInt(12), Unit: "g",
			Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource}},
	})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: home, Name: "Tofu and rice", CanonicalYield: "2",
		Ingredients: []recipe.Ingredient{
			{ID: "tofu", Name: "Tofu", Amount: "400", Unit: "g", CatalogRevisionID: food.ID, CatalogRevision: food.Revision},
			{ID: "rice", Name: "Rice", Amount: "100", Unit: "g"},
		},
	})
	require.NoError(t, err)
	sourceMeal := planning.Occurrence{Date: testDate, SlotName: "dinner", RecipeID: meal.ID, RecipeName: meal.Name, RecipeRevision: meal.Revision, Quantity: "2"}
	futureMeal := planning.Occurrence{Date: "2026-12-01", SlotName: "lunch", RecipeID: meal.ID, RecipeName: meal.Name, RecipeRevision: meal.Revision,
		Quantity: "1", LeftoverSourceDate: testDate, LeftoverSourceSlot: "dinner"}
	wrongMeal := sourceMeal
	wrongMeal.SlotName = "breakfast"
	draft := planning.Draft{Occurrences: []planning.Occurrence{sourceMeal, futureMeal, wrongMeal}, Unresolved: []planning.Unresolved{{
		Date: futureMeal.Date, SlotName: futureMeal.SlotName, Code: planning.PreparedShortfallGap, Message: "One portion still needs a meal", Quantity: "1",
	}}}
	rawPlan, err := json.Marshal(draft)
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(db, clock)
	revision, err := plans.Apply(ctx, home, 0, string(rawPlan))
	require.NoError(t, err)
	_, savedBefore, err := plans.Get(ctx, home)
	require.NoError(t, err)

	stock := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	require.NoError(t, stock.Append(ctx, home, inventory.Event{ID: "buy-tofu", Kind: inventory.Purchase,
		ItemID: "tofu", Unit: "g", Amount: decimalx.KnownInt(900)}))
	const batchID = "cook-session:planned.2026-11-30.64696e6e6572.active"
	const unmeasuredBatchID = "cook-session:planned.2026-11-30.64696e6e6572.bowls"
	_, err = stock.PrepareBatch(ctx, home, "prepare", batchID, meal.ID, meal.Revision, decimalx.KnownInt(3), "serving",
		[]inventory.Event{{ItemID: "tofu", Amount: decimalx.KnownInt(800), Unit: "g"}})
	require.NoError(t, err)
	_, err = stock.PrepareBatch(ctx, home, "unmeasured", unmeasuredBatchID, meal.ID, meal.Revision, decimalx.KnownInt(4), "bowl", nil)
	require.NoError(t, err)

	monday := &v1.RecordPreparedIntakeRequest{WorkspaceId: home, OperationId: "intake.mon.1", Date: testDate, SlotName: "dinner",
		RecipeId: meal.ID, RecipeRevision: meal.Revision, ExpectedPlanRevision: revision, BatchId: batchID, Quantity: "1"}
	for _, check := range []struct {
		mutate func(*v1.RecordPreparedIntakeRequest)
		code   connect.Code
	}{
		{func(input *v1.RecordPreparedIntakeRequest) { input.SlotName = "breakfast" }, connect.CodeFailedPrecondition},
		{func(input *v1.RecordPreparedIntakeRequest) { input.BatchId = unmeasuredBatchID }, connect.CodeFailedPrecondition},
		{func(input *v1.RecordPreparedIntakeRequest) { input.ExpectedPlanRevision++ }, connect.CodeAborted},
		{func(input *v1.RecordPreparedIntakeRequest) { input.RecipeRevision++ }, connect.CodeAborted},
	} {
		bad := proto.CloneOf(monday)
		check.mutate(bad)
		_, err := client.RecordPreparedIntake(ctx, connect.NewRequest(bad))
		require.Equal(t, check.code, connect.CodeOf(err), "%v", err)
	}

	const parallel = 6
	var workers sync.WaitGroup
	receipts := make([]*v1.PreparedIntakeReceipt, parallel)
	errs := make([]error, parallel)
	for i := range parallel {
		workers.Add(1)
		go func() {
			defer workers.Done()
			response, err := client.RecordPreparedIntake(ctx, connect.NewRequest(proto.CloneOf(monday)))
			errs[i] = err
			if err == nil {
				receipts[i] = response.Msg.Receipt
			}
		}()
	}
	workers.Wait()
	for i := range parallel {
		require.NoError(t, errs[i])
		require.True(t, proto.Equal(receipts[0], receipts[i]))
	}

	second := proto.CloneOf(monday)
	second.OperationId = "intake.mon.2"
	secondResult, err := client.RecordPreparedIntake(ctx, connect.NewRequest(second))
	require.NoError(t, err)
	require.NotEqual(t, receipts[0].Id, secondResult.Msg.Receipt.Id)
	further := proto.CloneOf(monday)
	further.OperationId = "overbook"
	_, err = client.RecordPreparedIntake(ctx, connect.NewRequest(further))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	changed := proto.CloneOf(monday)
	changed.Quantity = "0.5"
	_, err = client.RecordPreparedIntake(ctx, connect.NewRequest(changed))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))

	genericMeal := &v1.SetMealIntakeRequest{WorkspaceId: home, Date: testDate, SlotName: "dinner",
		RecipeId: meal.ID, RecipeRevision: meal.Revision, ExpectedPlanRevision: revision, Quantity: "1", RemainingQuantity: "0"}
	_, err = client.SetMealIntake(ctx, connect.NewRequest(genericMeal))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	genericMeal.Undo = true
	_, err = client.SetMealIntake(ctx, connect.NewRequest(genericMeal))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = stock.ConsumeBatchPortion(ctx, home, "stock-only-undo", batchID, decimalx.KnownInt(1), "serving", meal.ID, true)
	require.ErrorContains(t, err, "stock-only portions")

	coverageInput := &v1.GetCoverageRequest{WorkspaceId: home, FromDate: testDate, ToDate: futureMeal.Date, LocalDate: testDate}
	getCoverage := func() *v1.DailyCoverage {
		t.Helper()
		result, err := client.GetCoverage(ctx, connect.NewRequest(coverageInput))
		require.NoError(t, err)
		require.Len(t, result.Msg.Days, 2)
		return result.Msg.Days[0]
	}
	assertState := func(available, dinnerEaten string) {
		t.Helper()
		snap, err := inventory.ReadSnapshot(ctx, db, home)
		require.NoError(t, err)
		batches, portions := inventory.PreparedPlanningInputs(snap.Batches, snap.Events)
		groups := planning.ProjectPreparedCoverage(draft.Occurrences, batches, portions)
		require.Len(t, groups, 1)
		for _, batch := range snap.Batches {
			if batch.ID == batchID {
				require.Equal(t, available, batch.Available.String())
			}
		}
		require.Equal(t, dinnerEaten, groups[0].Reservations[0].Consumed.String())
		require.Equal(t, "1", groups[0].Reservations[1].Reserved.String())
		require.Equal(t, "0", groups[0].Reservations[1].Shortfall.String())
		rawBalance := decimalx.KnownInt(0)
		for _, event := range snap.Events {
			if delta, raw := event.StockDelta(); raw && event.ItemID == "tofu" {
				rawBalance, _ = decimalx.Add(rawBalance, delta)
			}
		}
		require.Equal(t, "100", rawBalance.String())
	}
	recorded := getCoverage()
	require.Len(t, recorded.PreparedIntakes, 2)
	require.Equal(t, "64", proteinCoverage(t, recorded.Recorded).Known)
	require.False(t, proteinCoverage(t, recorded.Recorded).Complete)
	require.Contains(t, proteinCoverage(t, recorded.Recorded).Unresolved, "dinner · recorded prepared portion · Rice: measured batch ingredient quantity is unavailable")
	assertState("1", "2")

	correction := &v1.UndoPreparedIntakeRequest{WorkspaceId: home, OperationId: "correction.mon.2", IntakeId: second.OperationId}
	undo, err := client.UndoPreparedIntake(ctx, connect.NewRequest(correction))
	require.NoError(t, err)
	replayed, err := client.UndoPreparedIntake(ctx, connect.NewRequest(correction))
	require.NoError(t, err)
	require.True(t, proto.Equal(undo.Msg.Receipt, replayed.Msg.Receipt))
	another := proto.CloneOf(correction)
	another.OperationId = "duplicate-undo"
	_, err = client.UndoPreparedIntake(ctx, connect.NewRequest(another))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	another.IntakeId = correction.OperationId
	_, err = client.UndoPreparedIntake(ctx, connect.NewRequest(another))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	recorded = getCoverage()
	require.Equal(t, "32", proteinCoverage(t, recorded.Recorded).Known)
	require.Len(t, recorded.PreparedIntakes, 3)
	require.Equal(t, second.OperationId, recorded.PreparedIntakes[2].CorrectionOf)
	assertState("2", "1")
	revisionAfter, rawAfter, err := plans.Get(ctx, home)
	require.NoError(t, err)
	require.Equal(t, revision, revisionAfter)
	require.Equal(t, savedBefore, rawAfter)

	_, err = recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: home, ID: meal.ID,
		ExpectedRevision: meal.Revision, Name: "New recipe", CanonicalYield: "1", Ingredients: meal.Ingredients})
	require.NoError(t, err)
	require.Equal(t, "32", proteinCoverage(t, getCoverage().Recorded).Known)
	secondReplay, err := client.RecordPreparedIntake(ctx, connect.NewRequest(second))
	require.NoError(t, err)
	require.True(t, proto.Equal(secondResult.Msg.Receipt, secondReplay.Msg.Receipt))
	assertState("2", "1")
}

func TestPreparedIntakeSerializesDistinctClaimsAndKeepsLegacyBasisUnknown(t *testing.T) {
	ctx := t.Context()
	client, db, clock, home, _ := newNutritionClient(t)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: home, Name: "Legacy dinner", CanonicalYield: "1",
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "200", Unit: "g"}}})
	require.NoError(t, err)
	draft := planning.Draft{Occurrences: []planning.Occurrence{{Date: testDate, SlotName: "dinner", RecipeID: meal.ID,
		RecipeName: meal.Name, RecipeRevision: meal.Revision, Quantity: "1"}}}
	raw, err := json.Marshal(draft)
	require.NoError(t, err)
	revision, err := planning.NewSQLiteRepository(db, clock).Apply(ctx, home, 0, string(raw))
	require.NoError(t, err)

	const batchID = "cook-session:planned.2026-11-30.64696e6e6572.legacy"
	_, err = db.ExecContext(ctx, `INSERT INTO inventory_batches(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit)
		VALUES(?,?,?,?,'1','1','serving')`, home, batchID, meal.ID, meal.Revision)
	require.NoError(t, err)
	generic := &v1.SetMealIntakeRequest{WorkspaceId: home, Date: testDate, SlotName: "dinner", RecipeId: meal.ID,
		RecipeRevision: meal.Revision, ExpectedPlanRevision: revision, Quantity: "1", RemainingQuantity: "0"}
	_, err = client.SetMealIntake(ctx, connect.NewRequest(generic))
	require.NoError(t, err)
	linked := &v1.RecordPreparedIntakeRequest{WorkspaceId: home, Date: testDate, SlotName: "dinner", RecipeId: meal.ID,
		RecipeRevision: meal.Revision, ExpectedPlanRevision: revision, BatchId: batchID, Quantity: "1", OperationId: "attempt-first"}
	_, err = client.RecordPreparedIntake(ctx, connect.NewRequest(linked))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	generic.Undo = true
	_, err = client.SetMealIntake(ctx, connect.NewRequest(generic))
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `CREATE TRIGGER reject_prepared_receipt BEFORE INSERT ON inventory_prepared_intakes
		WHEN NEW.event_id='prepared-intake:inject-failure' BEGIN SELECT RAISE(ABORT, 'test failure'); END`)
	require.NoError(t, err)
	failed := proto.CloneOf(linked)
	failed.OperationId = "inject-failure"
	_, err = client.RecordPreparedIntake(ctx, connect.NewRequest(failed))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	snapshot, err := inventory.ReadSnapshot(ctx, db, home)
	require.NoError(t, err)
	require.Empty(t, snapshot.Events)
	require.Equal(t, "1", snapshot.Batches[0].Available.String())

	outcomes := make(chan error, 2)
	for _, id := range []string{"attempt-first", "attempt-second"} {
		go func() {
			req := proto.CloneOf(linked)
			req.OperationId = id
			_, err := client.RecordPreparedIntake(ctx, connect.NewRequest(req))
			outcomes <- err
		}()
	}
	a, b := <-outcomes, <-outcomes
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(b))

	coverage, err := client.GetCoverage(ctx, connect.NewRequest(&v1.GetCoverageRequest{
		WorkspaceId: home, FromDate: testDate, ToDate: testDate, LocalDate: testDate,
	}))
	require.NoError(t, err)
	day := coverage.Msg.Days[0]
	require.Len(t, day.PreparedIntakes, 1)
	require.Empty(t, day.MealIntakes)
	require.Contains(t, day.Recorded.Unresolved, "dinner · recorded prepared portion: measured batch ingredient quantities are unavailable")
	require.False(t, proteinCoverage(t, day.Recorded).Complete)
}
