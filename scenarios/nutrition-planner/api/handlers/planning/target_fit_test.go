package planning

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

func TestGeneratePlanSearchesStarterMealsAndRechecksRequiredBoundsOnApply(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "target-fit.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	today := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(today)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	_, err = starter.EnsureDemo(ctx, db, clock)
	require.NoError(t, err)
	id := starter.DemoWorkspaceID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspace.NewService(workspace.NewSQLiteRepository(db, clock)), recipes,
		profile.NewService(profile.NewSQLiteRepository(db, clock)), plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)
	testDay := today.AddDate(0, 0, 9)

	addTarget := func(idSuffix, nutrient, enforcement string, lower, upper decimalx.Decimal, date time.Time) {
		t.Helper()
		_, err := h.coverage.Targets.Create(ctx, nutrition.Target{ID: idSuffix, WorkspaceID: id, NutrientID: nutrient,
			Period: "local_day", Scope: "planned_day", Enforcement: enforcement, EffectiveFrom: date,
			Lower: lower, Upper: upper})
		require.NoError(t, err)
	}
	generate := func(date string, names ...string) (draftWithPrep, *v1.GeneratePlanResponse) {
		t.Helper()
		var slots []*v1.MealSlot
		for _, name := range names {
			slot := &v1.MealSlot{Date: date, SlotName: name, Mode: "flexible", Quantity: "1"}
			if name == "snack" {
				slot.Mode = "open"
			}
			slots = append(slots, slot)
		}
		response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id, MealSlots: slots, Seed: 1, EffortWeight: 1}))
		require.NoError(t, err)
		var draft draftWithPrep
		require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &draft))
		require.Len(t, draft.NutritionFit, 1)
		return draft, response.Msg
	}
	apply := func(response *v1.GeneratePlanResponse) (*v1.ApplyPlanResponse, error) {
		t.Helper()
		applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: id,
			ExpectedRevision: response.CurrentRevision, DraftJson: response.DraftJson}))
		if err != nil {
			return nil, err
		}
		return applied.Msg, nil
	}

	h.coverage.TargetSearchClock = &steppingTargetSearchClock{now: today}
	base, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	addTarget("test-protein", "protein", "required", decimalx.KnownInt(90), decimalx.KnownInt(100), testDay)
	timedOut, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, base.Occurrences, timedOut.Occurrences)
	require.Equal(t, "required_conflict", timedOut.NutritionFit[0].Status)
	require.True(t, timedOut.NutritionFit[0].SearchLimited)
	require.Equal(t, "timed_out", timedOut.NutritionFit[0].Search.Outcome)
	require.Equal(t, nutrition.PlanTargetSolverVersion, timedOut.NutritionFit[0].Search.SolverVersion)
	require.Equal(t, internal.ObjectiveVersion, timedOut.Evaluation.ObjectiveVersion)
	require.Contains(t, timedOut.InputReferences, "profile:1")
	require.True(t, strings.HasPrefix(timedOut.InputReferences[len(timedOut.InputReferences)-1], nutrition.PlanTargetReferencePrefix))
	require.Equal(t, 20, timedOut.NutritionFit[0].Search.ChoiceLimit)
	require.Equal(t, 24, timedOut.NutritionFit[0].Search.BeamWidth)
	require.Equal(t, 2, timedOut.NutritionFit[0].Search.Seconds)

	h.coverage.TargetSearchClock = clock
	fit, draft := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.NotEqual(t, base.Occurrences, fit.Occurrences)
	fittedMeals := map[string]string{}
	fittedIDs := map[string]string{}
	for _, meal := range fit.Occurrences {
		fittedMeals[meal.SlotName] = meal.RecipeName
		fittedIDs[meal.SlotName] = meal.RecipeID
	}
	require.Equal(t, map[string]string{"breakfast": "Chia pear pudding", "lunch": "Crispy tofu bowls", "dinner": "Sesame tofu bowl"}, fittedMeals)
	repeated, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, fit, repeated)
	for _, target := range fit.NutritionFit[0].Targets {
		if target.Enforcement == "required" {
			require.True(t, target.Complete)
			require.Equal(t, nutrition.Pass, target.Status)
			require.Equal(t, "90", target.Lower)
			require.Equal(t, "100", target.Upper)
			reported, err := strconv.ParseFloat(target.Known, 64)
			require.NoError(t, err)
			require.InDelta(t, independentUSDAProtein(t, ctx, id, recipes, fit.Occurrences), reported, 0.02,
				"final candidate protein must reconcile from pinned recipe amounts and independent USDA reference values")
		}
	}

	partial, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner", "snack")
	require.Equal(t, "incomplete", partial.NutritionFit[0].Status)
	if search := partial.NutritionFit[0].Search; search != nil {
		require.NotEqual(t, "infeasible", search.Outcome)
	}
	require.Empty(t, partial.Occurrences[3].RecipeID)
	for _, target := range partial.NutritionFit[0].Targets {
		if target.Enforcement == "required" {
			require.Equal(t, nutrition.Unknown, target.Status)
			require.False(t, target.Complete)
			require.Contains(t, strings.Join(target.Unresolved, " "), "snack")
			require.NotEqual(t, "unknown", target.Known)
		}
	}
	applied, err := apply(draft)
	require.NoError(t, err)
	require.NotContains(t, applied.PlanJson, nutrition.PlanTargetReferencePrefix)
	_, savedPlanJSON, err := plans.Get(ctx, id)
	require.NoError(t, err)
	var savedPlan internal.Draft
	require.NoError(t, json.Unmarshal([]byte(savedPlanJSON), &savedPlan))
	reopenedTargetDay := make([]internal.Occurrence, 0, 3)
	for _, occurrence := range savedPlan.Occurrences {
		if occurrence.Date == testDay.Format(time.DateOnly) {
			reopenedTargetDay = append(reopenedTargetDay, occurrence)
		}
	}
	require.Len(t, reopenedTargetDay, 3)
	reopenedProtein := independentUSDAProtein(t, ctx, id, recipes, reopenedTargetDay)
	require.GreaterOrEqual(t, reopenedProtein, 90.0)
	require.LessOrEqual(t, reopenedProtein, 100.0,
		"the applied and reopened recipe revisions must still meet the required protein window")
	old, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, fit.Occurrences, old.Occurrences)

	gapDay := testDay.AddDate(0, 0, 1)
	_, stale := generate(gapDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	addTarget("test-upper", "protein", "required", decimalx.Unknown, decimalx.KnownInt(1), gapDay)
	_, err = apply(stale)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	// Two slots are fixed by the request. Evaluate every eligible choice for
	// dinner before proving that the required upper bound cannot be met.
	response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id,
		MealSlots: []*v1.MealSlot{
			{Date: gapDay.Format(time.DateOnly), SlotName: "breakfast", Mode: "fixed", Quantity: "1", LockedRecipeId: fittedIDs["breakfast"]},
			{Date: gapDay.Format(time.DateOnly), SlotName: "lunch", Mode: "fixed", Quantity: "1", LockedRecipeId: fittedIDs["lunch"]},
			{Date: gapDay.Format(time.DateOnly), SlotName: "dinner", Mode: "flexible", Quantity: "1"},
		}, Seed: 1, EffortWeight: 1}))
	require.NoError(t, err)
	var incompatible draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &incompatible))
	require.Equal(t, "required_conflict", incompatible.NutritionFit[0].Status)
	require.False(t, incompatible.NutritionFit[0].SearchLimited)
	require.Equal(t, "infeasible", incompatible.NutritionFit[0].Search.Outcome)
	_, err = apply(response.Msg)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	// A recorded slot remains present and pinned, even when omitted in the request.
	history, _ := generate(today.Format(time.DateOnly), "dinner")
	var retained *internal.Occurrence
	for i, item := range history.Occurrences {
		if item.SlotName == "breakfast" {
			retained = &history.Occurrences[i]
		}
	}
	require.NotNil(t, retained)
	require.Equal(t, "Cinnamon pear oats", retained.RecipeName)
	require.EqualValues(t, 1, retained.RecipeRevision)
}

func TestSevenDayVeganProteinWindowReconcilesAfterReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "vegan-week.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	today := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(today)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	items, err := workspaces.List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, items, 1)
	workspaceID := items[0].ID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	initialProfileRevision := int64(0)
	_, err = profiles.Apply(ctx, profile.ApplyInput{
		WorkspaceID: workspaceID, Preset: "vegan", Appliances: []string{"stove", "oven"}, CompleteSetup: true,
		ExpectedRevision: &initialProfileRevision,
	})
	require.NoError(t, err)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)

	firstDate := today.AddDate(0, 0, 1)
	request := &v1.GeneratePlanRequest{WorkspaceId: workspaceID, Seed: 1, EffortWeight: 1}
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day)
		_, err := h.coverage.Targets.Create(ctx, nutrition.Target{
			ID: "week-protein-" + strconv.Itoa(day), WorkspaceID: workspaceID, NutrientID: "protein",
			Period: "local_day", Scope: "planned_day", Enforcement: "required", EffectiveFrom: date,
			Lower: decimalx.KnownInt(90), Upper: decimalx.KnownInt(100),
		})
		require.NoError(t, err)
		for _, nutrientID := range independentStarterNutrients {
			if nutrientID == "protein" {
				continue
			}
			_, err := h.coverage.Targets.Create(ctx, nutrition.Target{
				ID: "week-oracle-" + nutrientID + "-" + strconv.Itoa(day), WorkspaceID: workspaceID,
				NutrientID: nutrientID, Period: "local_day", Scope: "planned_day", Enforcement: "informational",
				EffectiveFrom: date, Lower: decimalx.KnownInt(0), Upper: decimalx.KnownInt(1_000_000_000),
			})
			require.NoError(t, err)
		}
		for _, slot := range []string{"breakfast", "lunch", "dinner"} {
			request.MealSlots = append(request.MealSlots, &v1.MealSlot{
				Date: date.Format(time.DateOnly), SlotName: slot, Mode: "flexible", Quantity: "1",
			})
		}
	}
	generated, err := h.GeneratePlan(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	var candidate draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(generated.Msg.DraftJson), &candidate))
	require.Empty(t, candidate.Unresolved)
	require.Len(t, candidate.Occurrences, 21)
	require.Len(t, candidate.NutritionFit, 7)
	weekAssignments := make(map[string]string, len(candidate.Occurrences))
	for _, occurrence := range candidate.Occurrences {
		weekAssignments[occurrence.Date+"/"+occurrence.SlotName] = occurrence.RecipeName
	}
	wantWeekAssignments := make(map[string]string, 21)
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day).Format(time.DateOnly)
		wantWeekAssignments[date+"/breakfast"] = "Chia pear pudding"
		wantWeekAssignments[date+"/lunch"] = "Crispy tofu bowls"
		wantWeekAssignments[date+"/dinner"] = "Sesame tofu bowl"
	}
	require.Equal(t, wantWeekAssignments, weekAssignments, "NP3 effort-only saved-vegan tight-protein baseline before variety tuning")
	defaultRequest := *request
	defaultRequest.EffortWeight = 0
	defaultRequest.RepetitionWeight = 0
	defaultRequest.CostWeight = 0
	defaultGenerated, err := h.GeneratePlan(ctx, connect.NewRequest(&defaultRequest))
	require.NoError(t, err)
	defaultRepeat, err := h.GeneratePlan(ctx, connect.NewRequest(&defaultRequest))
	require.NoError(t, err)
	require.Equal(t, defaultGenerated.Msg.DraftJson, defaultRepeat.Msg.DraftJson, "saved default priorities should be reproducible for the same seven-day inputs")
	var defaultDraft draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(defaultGenerated.Msg.DraftJson), &defaultDraft))
	require.Empty(t, defaultDraft.Unresolved)
	require.Len(t, defaultDraft.NutritionFit, 7)
	defaultRecipeIDs := make(map[string]bool)
	baselineRecipeIDsForVariety := make(map[string]bool)
	for _, occurrence := range defaultDraft.Occurrences {
		defaultRecipeIDs[occurrence.RecipeID] = true
	}
	for _, occurrence := range candidate.Occurrences {
		baselineRecipeIDsForVariety[occurrence.RecipeID] = true
	}
	require.Less(t, len(defaultDraft.Occurrences)-len(defaultRecipeIDs), len(candidate.Occurrences)-len(baselineRecipeIDsForVariety),
		"saved default priorities should reduce repeated recipes across the week")
	for _, dayFit := range defaultDraft.NutritionFit {
		dayMeals := occurrencesForDate(defaultDraft.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		require.Len(t, map[string]bool{dayMeals[0].RecipeID: true, dayMeals[1].RecipeID: true, dayMeals[2].RecipeID: true}, 3,
			"saved default priorities should avoid repeating the same recipe within %s", dayFit.Date)
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status)
		protein := independentUSDAProtein(t, ctx, workspaceID, recipes, dayMeals)
		require.GreaterOrEqual(t, protein, 90.0)
		require.LessOrEqual(t, protein, 100.0)
		oracle := independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals)
		for _, target := range dayFit.Targets {
			want, ok := oracle.values[target.NutrientID]
			require.Truef(t, ok, "independent oracle lacks %s", target.NutrientID)
			known, err := strconv.ParseFloat(target.Known, 64)
			require.NoError(t, err, "planner should expose the known %s subtotal", target.NutrientID)
			require.InDeltaf(t, want, known, 0.02, "%s known subtotal should reconcile from pinned USDA rows", target.NutrientID)
			require.Equalf(t, oracle.complete[target.NutrientID], target.Complete, "%s completeness should match pinned source cells", target.NutrientID)
			if target.Enforcement == "required" {
				require.Equal(t, "protein", target.NutrientID)
				require.Equal(t, nutrition.Pass, target.Status)
				require.True(t, target.Complete)
			}
		}
	}

	// Independently enumerate the small current slot-choice space. This pins
	// whether within-day meal variety is available under the same portion and
	// protein bounds, rather than misattributing a sparse catalog to ranking.
	savedRecipes, err := recipes.List(ctx, workspaceID)
	require.NoError(t, err)
	choicesBySlot := map[string][]recipe.Recipe{"breakfast": {}, "lunch": {}, "dinner": {}}
	for _, item := range savedRecipes {
		plant := false
		for _, group := range item.Groups {
			plant = plant || group == "plant"
		}
		if !plant {
			continue
		}
		for _, slot := range item.MealSlots {
			if _, tracked := choicesBySlot[slot]; tracked {
				choicesBySlot[slot] = append(choicesBySlot[slot], item)
			}
		}
	}
	dayProtein := func(slot string, item recipe.Recipe) float64 {
		return independentUSDAProtein(t, ctx, workspaceID, recipes, []internal.Occurrence{{
			Date: firstDate.Format(time.DateOnly), SlotName: slot, RecipeID: item.ID,
			RecipeRevision: item.Revision, Quantity: "1",
		}})
	}
	var distinctTripleFits bool
	for _, breakfast := range choicesBySlot["breakfast"] {
		for _, lunch := range choicesBySlot["lunch"] {
			for _, dinner := range choicesBySlot["dinner"] {
				if breakfast.ID == lunch.ID || breakfast.ID == dinner.ID || lunch.ID == dinner.ID {
					continue
				}
				protein := dayProtein("breakfast", breakfast) + dayProtein("lunch", lunch) + dayProtein("dinner", dinner)
				if protein >= 90 && protein <= 100 {
					distinctTripleFits = true
				}
			}
		}
	}
	require.True(t, distinctTripleFits, "current catalog should contain an all-distinct one-serving meal triple within the required protein range")
	varietyRequest := *request
	varietyRequest.EffortWeight = 0
	varietyRequest.RepetitionWeight = 1
	varietyGenerated, err := h.GeneratePlan(ctx, connect.NewRequest(&varietyRequest))
	require.NoError(t, err)
	varietyDraft := draftWithPrep{}
	require.NoError(t, json.Unmarshal([]byte(varietyGenerated.Msg.DraftJson), &varietyDraft))
	require.Empty(t, varietyDraft.Unresolved)
	require.Len(t, varietyDraft.NutritionFit, 7)
	weekRecipeCounts := make(map[string]int)
	for _, occurrence := range varietyDraft.Occurrences {
		weekRecipeCounts[occurrence.RecipeID]++
	}
	varietyRepeats := len(varietyDraft.Occurrences) - len(weekRecipeCounts)
	baselineRecipeIDs := make(map[string]bool)
	for _, occurrence := range candidate.Occurrences {
		baselineRecipeIDs[occurrence.RecipeID] = true
	}
	baselineRepeats := len(candidate.Occurrences) - len(baselineRecipeIDs)
	require.Less(t, varietyRepeats, baselineRepeats, "variety priority should reduce repeated recipe occurrences across the whole week")
	for _, dayFit := range varietyDraft.NutritionFit {
		dayMeals := occurrencesForDate(varietyDraft.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		require.Equal(t, 3, len(map[string]bool{
			dayMeals[0].RecipeID: true, dayMeals[1].RecipeID: true, dayMeals[2].RecipeID: true,
		}), "variety priority should select three distinct meals on %s", dayFit.Date)
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status)
		protein := independentUSDAProtein(t, ctx, workspaceID, recipes, dayMeals)
		require.GreaterOrEqual(t, protein, 90.0, "variety-ranked %s protein", dayFit.Date)
		require.LessOrEqual(t, protein, 100.0, "variety-ranked %s protein", dayFit.Date)
	}
	for _, dayFit := range candidate.NutritionFit {
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status, "daily target bounds must be met for %s", dayFit.Date)
		var required *nutrition.PlanTargetFit
		for i := range dayFit.Targets {
			if dayFit.Targets[i].Enforcement == "required" {
				required = &dayFit.Targets[i]
				break
			}
		}
		require.NotNil(t, required)
		require.Equal(t, nutrition.Pass, required.Status)
		known, err := strconv.ParseFloat(required.Known, 64)
		require.NoError(t, err)
		dayMeals := occurrencesForDate(candidate.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		require.InDelta(t, independentUSDAProtein(t, ctx, workspaceID, recipes, dayMeals), known, 0.02)
	}

	applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: workspaceID, ExpectedRevision: generated.Msg.CurrentRevision, DraftJson: generated.Msg.DraftJson,
	}))
	require.NoError(t, err)
	require.Equal(t, generated.Msg.CurrentRevision+1, applied.Msg.Revision)
	reopenedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopenedDB.Close() })
	reopenedRevision, reopenedJSON, err := internal.NewSQLiteRepository(reopenedDB, clock).Get(ctx, workspaceID)
	require.NoError(t, err)
	require.Equal(t, applied.Msg.Revision, reopenedRevision)
	var reopened internal.Draft
	require.NoError(t, json.Unmarshal([]byte(reopenedJSON), &reopened))
	require.Len(t, reopened.Occurrences, 21)
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day).Format(time.DateOnly)
		dayMeals := occurrencesForDate(reopened.Occurrences, date)
		require.Len(t, dayMeals, 3)
		protein := independentUSDAProtein(t, ctx, workspaceID, recipes, dayMeals)
		require.GreaterOrEqual(t, protein, 90.0, "reopened %s protein", date)
		require.LessOrEqual(t, protein, 100.0, "reopened %s protein", date)
		for _, occurrence := range dayMeals {
			pinned, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
			require.NoError(t, err)
			require.Contains(t, pinned.Groups, "plant")
			require.NotContains(t, pinned.Groups, "fish")
			require.NotContains(t, pinned.Groups, "milk")
		}
	}

}

// [REQ:PLAN-001]
func TestSevenDayVeganSoyAllergyProfileKeepsEligibilityAfterReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "soy-avoidant-week.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	today := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(today)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	items, err := workspaces.List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, items, 1)
	workspaceID := items[0].ID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	initialProfileRevision := int64(0)
	_, err = profiles.Apply(ctx, profile.ApplyInput{
		WorkspaceID: workspaceID, Preset: "vegan", Allergies: []string{"soy"},
		Appliances: []string{"stove", "oven"}, CompleteSetup: true, ExpectedRevision: &initialProfileRevision,
	})
	require.NoError(t, err)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)

	firstDate := today.AddDate(0, 0, 1)
	request := &v1.GeneratePlanRequest{WorkspaceId: workspaceID, Seed: 17, EffortWeight: 1}
	for _, nutrientID := range independentStarterNutrients {
		_, err := h.coverage.Targets.Create(ctx, nutrition.Target{
			ID: "soy-week-oracle-" + nutrientID, WorkspaceID: workspaceID,
			NutrientID: nutrientID, Period: "local_day", Scope: "planned_day", Enforcement: "informational",
			EffectiveFrom: firstDate, Lower: decimalx.KnownInt(0), Upper: decimalx.KnownInt(1_000_000_000),
		})
		require.NoError(t, err)
	}
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day)
		for _, slot := range []string{"breakfast", "lunch", "dinner"} {
			request.MealSlots = append(request.MealSlots, &v1.MealSlot{
				Date: date.Format(time.DateOnly), SlotName: slot, Mode: "flexible", Quantity: "1",
			})
		}
	}
	generated, err := h.GeneratePlan(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	var candidate draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(generated.Msg.DraftJson), &candidate))
	require.Empty(t, candidate.Unresolved)
	require.Len(t, candidate.Occurrences, 21)
	require.Len(t, candidate.NutritionFit, 7)
	for _, dayFit := range candidate.NutritionFit {
		dayMeals := occurrencesForDate(candidate.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		oracle := independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals)
		require.Len(t, dayFit.Targets, len(independentStarterNutrients))
		for _, target := range dayFit.Targets {
			want, ok := oracle.values[target.NutrientID]
			require.Truef(t, ok, "independent oracle lacks %s", target.NutrientID)
			known, err := strconv.ParseFloat(target.Known, 64)
			require.NoError(t, err)
			require.InDeltaf(t, want, known, 0.02, "%s known subtotal should reconcile from pinned source rows", target.NutrientID)
			require.Equalf(t, oracle.complete[target.NutrientID], target.Complete, "%s completeness should match pinned source cells", target.NutrientID)
			require.Equal(t, "informational", target.Enforcement)
		}
	}
	for _, occurrence := range candidate.Occurrences {
		pinned, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		require.NoError(t, err)
		require.Contains(t, pinned.Groups, "plant")
		require.Equal(t, "declared-absent-within-scope", pinned.AllergenEvidence["soy"], pinned.Name)
	}
	_, err = h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: workspaceID, ExpectedRevision: generated.Msg.CurrentRevision, DraftJson: generated.Msg.DraftJson,
	}))
	require.NoError(t, err)

	reopenedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopenedDB.Close() })
	_, savedJSON, err := internal.NewSQLiteRepository(reopenedDB, clock).Get(ctx, workspaceID)
	require.NoError(t, err)
	var saved internal.Draft
	require.NoError(t, json.Unmarshal([]byte(savedJSON), &saved))
	require.Len(t, saved.Occurrences, 21)
	for _, dayFit := range candidate.NutritionFit {
		dayMeals := occurrencesForDate(saved.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		reopenedOracle := independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals)
		for _, target := range dayFit.Targets {
			known, err := strconv.ParseFloat(target.Known, 64)
			require.NoError(t, err)
			require.InDeltaf(t, reopenedOracle.values[target.NutrientID], known, 0.02,
				"reopened %s subtotal should reconcile from the same pinned revisions", target.NutrientID)
		}
	}
	for _, occurrence := range saved.Occurrences {
		pinned, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		require.NoError(t, err)
		require.Equal(t, "declared-absent-within-scope", pinned.AllergenEvidence["soy"], pinned.Name)
	}
}

func occurrencesForDate(occurrences []internal.Occurrence, date string) []internal.Occurrence {
	var matches []internal.Occurrence
	for _, occurrence := range occurrences {
		if occurrence.Date == date {
			matches = append(matches, occurrence)
		}
	}
	return matches
}

// independentUSDAProtein intentionally uses literal per-100 g protein values
// from the pinned FoodData Central rows, not the production nutrition catalog
// aggregation. It independently reconciles each selected immutable recipe
// revision, canonical yield, and requested servings.
func independentUSDAProtein(t *testing.T, ctx context.Context, workspaceID string, recipes recipe.Service, occurrences []internal.Occurrence) float64 {
	t.Helper()
	proteinPer100g := map[string]float64{
		"apple": 0.26, "black-pepper": 10.39, "broccoli": 2.82, "brown-rice": 2.74,
		"rice-dry": 7.13, "soy-sauce": 8.14, "sesame-seeds": 17.73, "curry-powder": 14.29,
		"canned-tomatoes": 0.79, "carrot": 0.93, "lentils-cooked": 9.02,
		"cucumber": 0.65, "olive-oil": 0, "tamari": 10.51, "lemon-juice": 0.35,
		"garlic": 6.36, "oats": 13.15, "soy-milk": 3.546875, "chia": 16.54,
		"pear": 0.36, "cinnamon": 3.99, "maple-syrup": 0.04, "kidney-beans": 8.12,
		"black-beans": 6.03, "corn-tortilla": 5.7, "avocado": 2,
		"pasta-whole-grain-dry": 13.51, "shiitake-mushrooms": 2.24, "miso": 12.79,
		"chickpeas": 7.04, "chili-powder": 13.46, "fresh-tomato": 0.88, "walnuts": 15.23,
		"onion": 1.1, "paprika": 14.14, "parsley": 2.97, "quinoa-cooked": 4.4,
		"salt": 0, "spinach": 2.86, "edamame": 11.91,
		"sweet-potato": 1.57, "tofu": 17.27,
	}
	total := 0.0
	for _, occurrence := range occurrences {
		if occurrence.RecipeID == "" {
			continue
		}
		meal, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		require.NoError(t, err)
		yield, err := strconv.ParseFloat(meal.CanonicalYield, 64)
		require.NoError(t, err)
		servings, err := strconv.ParseFloat(occurrence.Quantity, 64)
		require.NoError(t, err)
		for _, ingredient := range meal.Ingredients {
			per100, ok := proteinPer100g[ingredient.ID]
			require.Truef(t, ok, "independent USDA oracle is missing ingredient %q", ingredient.ID)
			require.Equal(t, "g", ingredient.Unit)
			grams, err := strconv.ParseFloat(ingredient.Amount, 64)
			require.NoError(t, err)
			total += grams * servings * per100 / (100 * yield)
		}
	}
	return total
}

var independentStarterNutrients = []string{
	"energy_kcal", "protein", "fat", "carbohydrate", "fiber", "calcium", "iron", "magnesium",
	"potassium", "sodium", "vitamin_a", "vitamin_d", "vitamin_c", "vitamin_b12", "folate_equivalents",
}

type independentNutrientTotals struct {
	values   map[string]float64
	complete map[string]bool
}

// independentStarterNutrientOracle calculates every exposed nutrient directly
// from the pinned USDA per-100 g starter source rows and recipe revisions. It
// deliberately avoids the production catalog and nutrition aggregation path.
func independentStarterNutrientOracle(t *testing.T, ctx context.Context, recipes recipe.Service, workspaceID string, occurrences []internal.Occurrence) independentNutrientTotals {
	t.Helper()
	_, testFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	sourcePath := filepath.Join(filepath.Dir(testFile), "../../internal/starter/foods.csv")
	source, err := os.Open(sourcePath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	rows, err := csv.NewReader(source).ReadAll()
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	header := make(map[string]int)
	for index, value := range rows[0] {
		header[value] = index
	}
	ingredientColumn, ok := header["ingredient"]
	require.True(t, ok)
	nutrientColumns := make(map[string]int, len(independentStarterNutrients))
	for _, nutrientID := range independentStarterNutrients {
		for _, unit := range []string{"kcal", "g", "mg", "ug"} {
			if index, found := header[nutrientID+":"+unit]; found {
				nutrientColumns[nutrientID] = index
				break
			}
		}
		require.Contains(t, nutrientColumns, nutrientID, "pinned source header for %s", nutrientID)
	}
	foods := make(map[string][]string, len(rows)-1)
	for _, row := range rows[1:] {
		require.Greater(t, len(row), ingredientColumn)
		foods[row[ingredientColumn]] = row
	}
	totals := independentNutrientTotals{values: make(map[string]float64, len(independentStarterNutrients)), complete: make(map[string]bool, len(independentStarterNutrients))}
	for _, nutrientID := range independentStarterNutrients {
		totals.complete[nutrientID] = true
	}
	for _, occurrence := range occurrences {
		if occurrence.RecipeID == "" {
			continue
		}
		meal, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		require.NoError(t, err)
		yield, err := strconv.ParseFloat(meal.CanonicalYield, 64)
		require.NoError(t, err)
		servings, err := strconv.ParseFloat(occurrence.Quantity, 64)
		require.NoError(t, err)
		for _, ingredient := range meal.Ingredients {
			require.Equal(t, "g", ingredient.Unit)
			grams, err := strconv.ParseFloat(ingredient.Amount, 64)
			require.NoError(t, err)
			row, ok := foods[ingredient.ID]
			require.Truef(t, ok, "pinned USDA source missing ingredient %q", ingredient.ID)
			for _, nutrientID := range independentStarterNutrients {
				index := nutrientColumns[nutrientID]
				require.Greater(t, len(row), index)
				cell := strings.TrimSpace(row[index])
				if cell == "" {
					totals.complete[nutrientID] = false
					continue
				}
				per100, err := strconv.ParseFloat(cell, 64)
				require.NoError(t, err)
				totals.values[nutrientID] += grams * servings * per100 / (100 * yield)
			}
		}
	}
	return totals
}

type steppingTargetSearchClock struct{ now time.Time }

func (c *steppingTargetSearchClock) Now() time.Time {
	current := c.now
	c.now = c.now.Add(time.Minute)
	return current
}
