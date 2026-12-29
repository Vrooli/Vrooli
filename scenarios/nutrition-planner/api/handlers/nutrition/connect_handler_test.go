package nutrition_test

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition/nutrition_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/handlers/nutrition"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

const testDate = "2026-11-30"

func newNutritionClient(t *testing.T) (nutrition_v1connect.NutritionServiceClient, *sql.DB, *schedule.Fake, string, string) {
	t.Helper()
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "nutrition.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), nutrition.Schema(), inventory.Schema(), planning.Schema(), recipe.Schema(), catalog.Schema(), routine.Schema(), supplement.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaceService := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaceService.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	demo, err := workspaceService.Create(ctx, workspace.CreateInput{Name: "Demo", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	router := mux.NewRouter()
	nutrition.Module(database.NewFromPrimary(db), clock, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return nutrition_v1connect.NewNutritionServiceClient(server.Client(), server.URL), db, clock, home.ID, demo.ID
}

func TestTargetBoundsAndIncompleteExpectedScopeThroughConnect(t *testing.T) {
	ctx := t.Context()
	client, _, _, home, demo := newNutritionClient(t)
	input := &v1.CreateTargetRequest{
		WorkspaceId: home, NutrientId: "protein", Lower: "6.5", Upper: "12",
		Scope: "expected_day", Period: "local_day", Enforcement: "preferred", Provenance: "Workspace goal",
		EffectiveFrom: "2026-11-30T00:00:00Z", EffectiveTo: "2026-12-31T00:00:00Z", Active: true,
	}
	badBound := proto.CloneOf(input)
	badBound.Lower = "six"
	_, err := client.CreateTarget(ctx, connect.NewRequest(badBound))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	badWindow := proto.CloneOf(input)
	badWindow.EffectiveTo = "2026-12-31"
	_, err = client.CreateTarget(ctx, connect.NewRequest(badWindow))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	created, err := client.CreateTarget(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	target := created.Msg.Target
	require.EqualValues(t, 1, target.Revision)
	require.True(t, target.Active)
	require.Equal(t, input.EffectiveTo, target.EffectiveTo)
	require.Equal(t, input.Provenance, target.Provenance)
	pin := &v1.GetTargetRequest{WorkspaceId: home, Id: target.Id, Revision: target.Revision}
	pinned, err := client.GetTarget(ctx, connect.NewRequest(pin))
	require.NoError(t, err)
	require.True(t, proto.Equal(target, pinned.Msg.Target))
	pin.WorkspaceId = demo
	_, err = client.GetTarget(ctx, connect.NewRequest(pin))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	list, err := client.ListTargets(ctx, connect.NewRequest(&v1.ListTargetsRequest{WorkspaceId: home}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Targets, 1)
	require.True(t, proto.Equal(target, list.Msg.Targets[0]))

	scope := &v1.EvaluateScopeRequest{
		WorkspaceId: home, TargetId: target.Id, TargetRevision: target.Revision, NutrientId: target.NutrientId, Scope: target.Scope,
		Intakes: []*v1.Intake{
			{Date: "2026-11-29", NutrientId: "protein", Planned: "9", Past: true},
			{Date: testDate, NutrientId: "protein", Planned: "4", Actual: "2.25", Recorded: true},
			{Date: testDate, NutrientId: "protein", Planned: "2.25"},
			{Date: testDate, NutrientId: "fiber", Planned: "30"},
		},
	}
	partial, err := client.EvaluateScope(ctx, connect.NewRequest(scope))
	require.NoError(t, err)
	require.Equal(t, "4.5", partial.Msg.Known)
	require.Equal(t, "unknown", partial.Msg.Status)
	require.False(t, partial.Msg.Complete)
	require.Equal(t, []string{"2026-11-29"}, partial.Msg.Unresolved)

	scope.Intakes[0].Actual = "3"
	scope.Intakes[0].Recorded = true
	complete, err := client.EvaluateScope(ctx, connect.NewRequest(scope))
	require.NoError(t, err)
	require.Equal(t, "7.5", complete.Msg.Known)
	require.True(t, complete.Msg.Complete)
	require.Equal(t, "pass", complete.Msg.Status)
	_, err = client.EvaluateScope(ctx, connect.NewRequest(&v1.EvaluateScopeRequest{WorkspaceId: home}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	scope.Intakes[0].Actual = "three"
	_, err = client.EvaluateScope(ctx, connect.NewRequest(scope))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = client.ListTargets(ctx, connect.NewRequest(&v1.ListTargetsRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = client.ListTargets(ctx, connect.NewRequest(&v1.ListTargetsRequest{WorkspaceId: "missing-workspace"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestIntakeCorrectionAndRetryThroughConnect(t *testing.T) {
	ctx := t.Context()
	client, _, clock, home, demo := newNutritionClient(t)
	original := &v1.RecordIntakeRequest{WorkspaceId: home, Id: "breakfast-protein", Date: testDate, NutrientId: "protein", Amount: "12", Unit: "g"}
	badAmount := proto.CloneOf(original)
	badAmount.Amount = "twelve"
	_, err := client.RecordIntake(ctx, connect.NewRequest(badAmount))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = client.RecordIntake(ctx, connect.NewRequest(original))
	require.NoError(t, err)
	originalTime := clock.Now().Format(time.RFC3339Nano)

	clock.Advance(time.Minute)
	correction := proto.CloneOf(original)
	correction.Id = "corrected-breakfast-protein"
	correction.Amount = "9.5"
	correction.CorrectionOf = original.Id
	correction.Reason = "Measured portion"
	receipt, err := client.RecordIntake(ctx, connect.NewRequest(correction))
	require.NoError(t, err)
	require.Equal(t, correction.Id, receipt.Msg.Event.Id)
	require.Equal(t, correction.Amount, receipt.Msg.Event.Amount)
	require.Equal(t, original.Id, receipt.Msg.Event.CorrectionOf)
	correctionTime := clock.Now().Format(time.RFC3339Nano)
	require.Equal(t, correctionTime, receipt.Msg.Event.RecordedAt)

	clock.Advance(time.Minute)
	retry, err := client.RecordIntake(ctx, connect.NewRequest(correction))
	require.NoError(t, err)
	require.True(t, proto.Equal(receipt.Msg.Event, retry.Msg.Event))
	conflictingRetry := proto.CloneOf(correction)
	conflictingRetry.Amount = "8.5"
	_, err = client.RecordIntake(ctx, connect.NewRequest(conflictingRetry))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	incorrectParent := proto.CloneOf(correction)
	incorrectParent.Id = "branch-correction"
	_, err = client.RecordIntake(ctx, connect.NewRequest(incorrectParent))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	incorrectParent.WorkspaceId = demo
	_, err = client.RecordIntake(ctx, connect.NewRequest(incorrectParent))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	history, err := client.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: home}))
	require.NoError(t, err)
	require.Len(t, history.Msg.Events, 2)
	require.Equal(t, original.Id, history.Msg.Events[0].Id)
	require.Equal(t, originalTime, history.Msg.Events[0].RecordedAt)
	require.Equal(t, correction.Id, history.Msg.Events[1].Id)
	require.Equal(t, correction.Amount, history.Msg.Events[1].Amount)
	require.Equal(t, correctionTime, history.Msg.Events[1].RecordedAt)
	demoHistory, err := client.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: demo}))
	require.NoError(t, err)
	require.Empty(t, demoHistory.Msg.Events)
}

func TestMealCoverageAndStaleUndoThroughConnect(t *testing.T) {
	ctx := t.Context()
	client, db, clock, home, _ := newNutritionClient(t)
	food, err := catalog.NewSQLiteRepository(db, clock).Create(ctx, catalog.Revision{
		WorkspaceID: home, ConceptID: "beans", Name: "Beans", ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
		Nutrients: []catalog.NutrientValue{{
			NutrientID: "protein", Amount: decimalx.KnownInt(10), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g",
			Evidence: catalog.EvidenceSource, SourceRef: "Reviewed beans nutrition label",
		}},
	})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: home, Name: "Beans", CanonicalYield: "2",
		Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g", CatalogRevisionID: food.ID, CatalogRevision: food.Revision}},
	})
	require.NoError(t, err)
	draft := planning.Draft{Occurrences: []planning.Occurrence{
		{Date: testDate, SlotName: "breakfast", RecipeID: meal.ID, RecipeName: meal.Name, RecipeRevision: meal.Revision, Quantity: "1"},
		{Date: testDate, SlotName: "lunch", RecipeID: meal.ID, RecipeName: meal.Name, RecipeRevision: meal.Revision, Quantity: "1"},
	}}
	raw, err := json.Marshal(draft)
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(db, clock)
	first, err := plans.Apply(ctx, home, 0, string(raw))
	require.NoError(t, err)
	draft.RunID = "reviewed-plan"
	raw, err = json.Marshal(draft)
	require.NoError(t, err)
	current, err := plans.Apply(ctx, home, first, string(raw))
	require.NoError(t, err)

	coverageInput := &v1.GetCoverageRequest{WorkspaceId: home, FromDate: testDate, ToDate: testDate, LocalDate: testDate}
	coverage := func(input *v1.GetCoverageRequest) *v1.DailyCoverage {
		t.Helper()
		result, err := client.GetCoverage(ctx, connect.NewRequest(input))
		require.NoError(t, err)
		require.Len(t, result.Msg.Days, 1)
		require.Equal(t, testDate, result.Msg.Days[0].Date)
		return result.Msg.Days[0]
	}
	require.Equal(t, "10", proteinCoverage(t, coverage(coverageInput).Planned).Known)
	explicitDraft := proto.CloneOf(coverageInput)
	explicitDraft.DraftJson = proto.String("")
	require.Empty(t, coverage(explicitDraft).Planned.Contributions)
	explicitDraft.DraftJson = proto.String("invalid JSON")
	_, err = client.GetCoverage(ctx, connect.NewRequest(explicitDraft))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	oversized := proto.CloneOf(coverageInput)
	oversized.ToDate = "2026-12-07"
	_, err = client.GetCoverage(ctx, connect.NewRequest(oversized))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	recipeInput := &v1.GetRecipeCoverageRequest{WorkspaceId: home, RecipeId: meal.ID, RecipeRevision: meal.Revision, Quantity: "1.5"}
	portion, err := client.GetRecipeCoverage(ctx, connect.NewRequest(recipeInput))
	require.NoError(t, err)
	protein := proteinCoverage(t, portion.Msg.Coverage)
	require.Equal(t, "7.5", protein.Known)
	require.Equal(t, "g", protein.Unit)
	require.True(t, protein.Complete)
	require.Len(t, protein.Sources, 1)
	require.Equal(t, "Reviewed beans nutrition label", protein.Sources[0].Reference)
	recipeInput.Quantity = "0"
	_, err = client.GetRecipeCoverage(ctx, connect.NewRequest(recipeInput))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	eaten := &v1.SetMealIntakeRequest{
		WorkspaceId: home, Date: testDate, SlotName: "breakfast", RecipeId: meal.ID, RecipeRevision: meal.Revision,
		ExpectedPlanRevision: first, Quantity: "0.5", RemainingQuantity: "0.25",
	}
	_, err = client.SetMealIntake(ctx, connect.NewRequest(eaten))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	eaten.ExpectedPlanRevision = current
	implicitRemainder := proto.CloneOf(eaten)
	implicitRemainder.RemainingQuantity = ""
	_, err = client.SetMealIntake(ctx, connect.NewRequest(implicitRemainder))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Empty(t, coverage(coverageInput).MealIntakes)
	saved, err := client.SetMealIntake(ctx, connect.NewRequest(eaten))
	require.NoError(t, err)
	after := coverage(coverageInput)
	require.Equal(t, "10", proteinCoverage(t, after.Planned).Known)
	require.Equal(t, "2.5", proteinCoverage(t, after.Recorded).Known)
	require.Equal(t, "8.75", proteinCoverage(t, after.Expected).Known)
	require.Len(t, after.MealIntakes, 1)
	require.True(t, proto.Equal(saved.Msg.Intake, after.MealIntakes[0]))

	undo := proto.CloneOf(eaten)
	undo.Undo = true
	undo.RemainingQuantity = "0"
	_, err = client.SetMealIntake(ctx, connect.NewRequest(undo))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Len(t, coverage(coverageInput).MealIntakes, 1)
	undo.RemainingQuantity = eaten.RemainingQuantity
	_, err = client.SetMealIntake(ctx, connect.NewRequest(undo))
	require.NoError(t, err)
	reloaded := coverage(coverageInput)
	require.Empty(t, reloaded.MealIntakes)
	require.Equal(t, "10", proteinCoverage(t, reloaded.Expected).Known)
}

func proteinCoverage(t *testing.T, coverage *v1.CoverageSlice) *v1.CoverageNutrient {
	t.Helper()
	for _, row := range coverage.Nutrients {
		if row.NutrientId == "protein" {
			return row
		}
	}
	t.Fatal("missing protein coverage")
	return nil
}

func TestActivityLogThroughConnect(t *testing.T) {
	ctx := t.Context()
	client, _, _, home, demo := newNutritionClient(t)
	input := &v1.RecordActivityRequest{WorkspaceId: home, Id: "walk-1", Date: testDate, Description: " Walk "}
	result, err := client.RecordActivity(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	require.Equal(t, "Walk", result.Msg.Activity.Description)
	require.Nil(t, result.Msg.Activity.EnergyKcal)
	input.EnergyKcal = proto.String("42.5")
	_, err = client.RecordActivity(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	for _, bad := range []string{"-1", "NaN", "1e12", "25 kcal"} {
		input.EnergyKcal = proto.String(bad)
		_, err = client.RecordActivity(ctx, connect.NewRequest(input))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	list := func(ws, date string) []*v1.Activity {
		res, err := client.ListActivities(ctx, connect.NewRequest(&v1.ListActivitiesRequest{WorkspaceId: ws, Date: date}))
		require.NoError(t, err)
		return res.Msg.Activities
	}
	require.Empty(t, list(demo, testDate))
	require.Empty(t, list(home, "2026-12-01"))
	items := list(home, testDate)
	require.Len(t, items, 1)
	require.Equal(t, "42.5", items[0].GetEnergyKcal())
	_, err = client.DeleteActivity(ctx, connect.NewRequest(&v1.DeleteActivityRequest{WorkspaceId: demo, Id: input.Id}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	deleted, err := client.DeleteActivity(ctx, connect.NewRequest(&v1.DeleteActivityRequest{WorkspaceId: home, Id: input.Id}))
	require.NoError(t, err)
	require.True(t, proto.Equal(items[0], deleted.Msg.Activity))
	require.Empty(t, list(home, testDate))
}

func TestEnsurePlannedTargetsPreservesUserChoicesOnRetryAndConcurrentSetup(t *testing.T) {
	ctx := t.Context()
	client, db, _, home, other := newNutritionClient(t)
	const from = "2026-11-30T00:00:00Z"
	create := func(workspace, nutrient, scope string) *v1.Target {
		res, err := client.CreateTarget(ctx, connect.NewRequest(&v1.CreateTargetRequest{
			WorkspaceId: workspace, NutrientId: nutrient, Lower: "6", Upper: "9",
			Scope: scope, Period: "local_day", Enforcement: "required", Provenance: "Edited goal", EffectiveFrom: from,
		}))
		require.NoError(t, err)
		return res.Msg.Target
	}
	edited := create(home, "protein", "planned_day")
	create(home, "fiber", "expected_day")
	create(other, "fiber", "planned_day")
	inactive := create(home, "iron", "planned_day")
	_, err := db.ExecContext(ctx, "UPDATE nutrition_targets SET active=0 WHERE id=?", inactive.Id)
	require.NoError(t, err)
	input := &v1.EnsurePlannedTargetsRequest{WorkspaceId: home, EffectiveFrom: from}
	for _, nutrient := range []string{"protein", "fiber", "iron"} {
		input.Defaults = append(input.Defaults, &v1.PlannedTargetDefault{
			NutrientId: nutrient, Lower: "3.5", Upper: "unknown", Enforcement: "preferred", Provenance: "Reference",
		})
	}
	type result struct {
		created int64
		err     error
	}
	results := make(chan result, 3)
	for i := 0; i < cap(results); i++ {
		go func() {
			response, err := client.EnsurePlannedTargets(ctx, connect.NewRequest(proto.CloneOf(input)))
			if err != nil {
				results <- result{err: err}
				return
			}
			results <- result{created: response.Msg.Created}
		}()
	}
	var created []int64
	for i := 0; i < cap(results); i++ {
		res := <-results
		require.NoError(t, res.err)
		created = append(created, res.created)
	}
	require.ElementsMatch(t, []int64{2, 0, 0}, created)
	list, err := client.ListTargets(ctx, connect.NewRequest(&v1.ListTargetsRequest{WorkspaceId: home}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Targets, 5)
	var refs []string
	for _, target := range list.Msg.Targets {
		if target.NutrientId == "protein" {
			require.True(t, proto.Equal(edited, target))
		}
		if target.Provenance == "Reference" {
			require.True(t, target.Active)
			require.Equal(t, "planned_day", target.Scope)
			require.Equal(t, "local_day", target.Period)
			require.Equal(t, "3.5", target.Lower)
			require.Equal(t, from, target.EffectiveFrom)
			refs = append(refs, target.NutrientId)
		}
	}
	require.ElementsMatch(t, []string{"fiber", "iron"}, refs)
}

func TestEnsurePlannedTargetsRejectsIncompleteSetsAtomically(t *testing.T) {
	ctx := t.Context()
	client, db, _, home, _ := newNutritionClient(t)
	input := &v1.EnsurePlannedTargetsRequest{
		WorkspaceId: home, EffectiveFrom: "2026-11-30T00:00:00Z",
		Defaults: []*v1.PlannedTargetDefault{
			{NutrientId: "protein", Lower: "3", Upper: "unknown", Enforcement: "preferred", Provenance: "Reference"},
			{NutrientId: "fiber", Lower: "4", Upper: "9", Enforcement: "preferred", Provenance: "Reference"},
		},
	}
	for _, mutate := range []func(*v1.EnsurePlannedTargetsRequest){
		func(in *v1.EnsurePlannedTargetsRequest) { in.Defaults = nil },
		func(in *v1.EnsurePlannedTargetsRequest) { in.Defaults[1].Lower = "typo" },
		func(in *v1.EnsurePlannedTargetsRequest) { in.Defaults[1].Lower = "15" },
		func(in *v1.EnsurePlannedTargetsRequest) { in.Defaults[1].NutrientId = "protein" },
		func(in *v1.EnsurePlannedTargetsRequest) { in.Defaults[1].Provenance = "" },
	} {
		invalid := proto.CloneOf(input)
		mutate(invalid)
		_, err := client.EnsurePlannedTargets(ctx, connect.NewRequest(invalid))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	missing := proto.CloneOf(input)
	missing.WorkspaceId = "missing-workspace"
	_, err := client.EnsurePlannedTargets(ctx, connect.NewRequest(missing))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_second BEFORE INSERT ON nutrition_targets
		WHEN NEW.nutrient_id='fiber' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
	require.NoError(t, err)
	_, err = client.EnsurePlannedTargets(ctx, connect.NewRequest(input))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	list, err := client.ListTargets(ctx, connect.NewRequest(&v1.ListTargetsRequest{WorkspaceId: home}))
	require.NoError(t, err)
	require.Empty(t, list.Msg.Targets)
}
