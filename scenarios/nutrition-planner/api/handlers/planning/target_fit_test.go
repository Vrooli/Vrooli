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
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/money"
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
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), cost.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	_, err = starter.EnsureDemo(ctx, db, clock)
	require.NoError(t, err)
	id := starter.DemoWorkspaceID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	prices := cost.NewSQLiteRepository(db)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspace.NewService(workspace.NewSQLiteRepository(db, clock)), recipes,
		profile.NewService(profile.NewSQLiteRepository(db, clock)), plans, nil, nil, nil, shopping.Evidence{Now: func() time.Time { return today.Add(24 * time.Hour) }, Costs: prices})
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
	// Timeout returns the original generated choices; unresolved nutrient
	// evidence keeps the day incomplete instead of claiming a confirmed conflict.
	require.Equal(t, "incomplete", timedOut.NutritionFit[0].Status)
	require.True(t, timedOut.NutritionFit[0].SearchLimited)
	require.Equal(t, "timed_out", timedOut.NutritionFit[0].Search.Outcome)
	require.Equal(t, nutrition.PlanTargetSolverVersion, timedOut.NutritionFit[0].Search.SolverVersion)
	require.Equal(t, internal.ObjectiveVersion, timedOut.Evaluation.ObjectiveVersion)
	require.Contains(t, timedOut.InputReferences, "profile:1")
	require.True(t, strings.HasPrefix(timedOut.InputReferences[len(timedOut.InputReferences)-1], nutrition.PlanTargetReferencePrefix))
	require.Equal(t, nutrition.PlanTargetVariantsPerSlot, timedOut.NutritionFit[0].Search.ChoiceLimit)
	require.Equal(t, 256, timedOut.NutritionFit[0].Search.BeamWidth)
	require.Equal(t, 2, timedOut.NutritionFit[0].Search.Seconds)

	h.coverage.TargetSearchClock = clock
	fit, draft := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	fittedMeals := map[string]string{}
	fittedIDs := map[string]string{}
	for _, meal := range fit.Occurrences {
		fittedMeals[meal.SlotName] = meal.RecipeName
		fittedIDs[meal.SlotName] = meal.RecipeID
	}
	require.Len(t, fittedMeals, 3)
	require.Len(t, fittedIDs, 3)
	repeated, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, fit, repeated)
	checkedTestProteinTarget := false
	for _, target := range fit.NutritionFit[0].Targets {
		if target.Enforcement == "required" && target.NutrientID == "protein" {
			require.True(t, target.Complete)
			require.Equal(t, nutrition.Pass, target.Status)
			if target.Lower == "90" && target.Upper == "100" {
				checkedTestProteinTarget = true
			}
			reported, err := strconv.ParseFloat(target.Known, 64)
			require.NoError(t, err)
			require.InDelta(t, independentSourceProtein(t, ctx, id, recipes, fit.Occurrences), reported, 0.02,
				"final candidate protein must reconcile from pinned recipe amounts and independent USDA reference values")
		}
	}
	require.True(t, checkedTestProteinTarget, "the explicitly added 90–100 g protein target must be included alongside the demo's 80 g minimum")

	partial, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner", "snack")
	require.Equal(t, "incomplete", partial.NutritionFit[0].Status)
	if search := partial.NutritionFit[0].Search; search != nil {
		require.NotEqual(t, "infeasible", search.Outcome)
	}
	require.Empty(t, partial.Occurrences[3].RecipeID)
	partialProteinTargetChecked := false
	for _, target := range partial.NutritionFit[0].Targets {
		if target.Enforcement == "required" && target.NutrientID == "protein" && target.Lower == "90" && target.Upper == "100" {
			partialProteinTargetChecked = true
			require.Equal(t, nutrition.Unknown, target.Status)
			require.False(t, target.Complete)
			require.Contains(t, strings.Join(target.Unresolved, " "), "snack")
			require.NotEqual(t, "unknown", target.Known)
		}
	}
	require.True(t, partialProteinTargetChecked, "the explicit protein target must remain visible when the snack choice is unresolved")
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
	reopenedProtein := independentSourceProtein(t, ctx, id, recipes, reopenedTargetDay)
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
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), cost.Schema()} {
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
	prices := cost.NewSQLiteRepository(db)
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	initialProfileRevision := int64(0)
	_, err = profiles.Apply(ctx, profile.ApplyInput{
		WorkspaceID: workspaceID, Preset: "vegan", Appliances: []string{"stove", "oven"}, CompleteSetup: true,
		ExpectedRevision: &initialProfileRevision,
	})
	require.NoError(t, err)
	profileRevision := int64(1)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: workspaceID, Preset: "vegan",
		Appliances: []string{"stove", "oven"}, CompleteSetup: true, ExpectedRevision: &profileRevision,
		CostWeight: 0, EffortWeight: 0, VarietyWeight: 0, UseNeutralRanking: true})
	require.NoError(t, err)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Now: func() time.Time { return today.Add(24 * time.Hour) }, Costs: prices})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)
	// Reconciliation needs a completed search regardless of host load. The
	// solver's timeout tests exercise the wall-clock fallback separately.
	h.coverage.TargetSearchClock = clock

	firstDate := today.AddDate(0, 0, 1)
	request := &v1.GeneratePlanRequest{WorkspaceId: workspaceID, Seed: 1, UseProfilePriorities: true}
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day)
		endDate := date
		for _, target := range []struct {
			nutrient string
			lower    int64
			upper    int64
		}{
			{nutrient: "protein", lower: 90, upper: 100},
			{nutrient: "energy_kcal", lower: 1600, upper: 2400},
		} {
			_, err := h.coverage.Targets.Create(ctx, nutrition.Target{
				ID: "week-" + target.nutrient + "-" + strconv.Itoa(day), WorkspaceID: workspaceID, NutrientID: target.nutrient,
				Period: "local_day", Scope: "planned_day", Enforcement: "required", EffectiveFrom: date, EffectiveTo: &endDate,
				Lower: decimalx.KnownInt(target.lower), Upper: decimalx.KnownInt(target.upper),
			})
			require.NoError(t, err)
		}
		for _, nutrientID := range independentStarterNutrients {
			if nutrientID == "protein" || nutrientID == "energy_kcal" {
				continue
			}
			_, err := h.coverage.Targets.Create(ctx, nutrition.Target{
				ID: "week-oracle-" + nutrientID + "-" + strconv.Itoa(day), WorkspaceID: workspaceID,
				NutrientID: nutrientID, Period: "local_day", Scope: "planned_day", Enforcement: "informational",
				EffectiveFrom: date, EffectiveTo: &endDate, Lower: decimalx.KnownInt(0), Upper: decimalx.KnownInt(1_000_000_000),
			})
			require.NoError(t, err)
		}
		for _, slot := range []string{"breakfast", "lunch", "dinner"} {
			request.MealSlots = append(request.MealSlots, &v1.MealSlot{
				Date: date.Format(time.DateOnly), SlotName: slot, Mode: "flexible", Quantity: "1",
			})
		}
	}
	// Give every ingredient the same current USD unit price so candidates can
	// be ranked by independently controlled, comparable portion costs.
	unitPrices := map[string]int64{"black-beans": 100, "edamame": 100, "quinoa-cooked": 100, "fresh-tomato": 100, "cucumber": 100, "broccoli": 100, "avocado": 100, "lemon-juice": 100, "olive-oil": 100, "chili-powder": 100, "iodized-salt": 100, "sunflower-seeds": 100, "silk-unsweet-soymilk": 100, "soy-milk": 100, "oats": 100, "chia": 100, "walnuts": 100, "pear": 100, "maple-syrup": 100, "cinnamon": 100, "tofu": 100, "brown-rice": 100, "sesame-seeds": 100, "tamari": 100, "spinach": 100, "garlic": 100, "carrot": 100, "onion": 100, "sweet-potato": 100, "lentils-cooked": 100, "lentils-dry": 100, "canned-tomatoes": 100, "pasta-whole-grain-dry": 100, "miso": 100, "shiitake-mushrooms": 100, "chickpeas": 100, "kidney-beans": 100, "corn-tortilla": 100, "apple": 100, "banana": 100, "black-pepper": 100, "curry-powder": 100, "paprika": 100, "parsley": 100, "rice-dry": 100}
	for itemID, cents := range unitPrices {
		unit := "g"
		if itemID == "silk-unsweet-soymilk" || itemID == "soy-milk" {
			unit = "ml"
		}
		price, err := money.New(cents, "USD", 2)
		require.NoError(t, err)
		_, err = prices.Create(ctx, cost.Observation{ID: "week-price-" + itemID, WorkspaceID: workspaceID, ItemID: itemID,
			PackageAmount: decimalx.KnownInt(100), PackageUnit: unit, Price: price,
			ObservedAt: today.Add(24 * time.Hour), Available: true, Source: "independent seven-day planning fixture"})
		require.NoError(t, err)
	}
	costProfileRevisionForBaseline := int64(2)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: workspaceID, Preset: "vegan",
		Appliances: []string{"stove", "oven"}, CompleteSetup: true, ExpectedRevision: &costProfileRevisionForBaseline,
		CostWeight: .34, EffortWeight: .33, VarietyWeight: .33})
	require.NoError(t, err)
	generated, err := h.GeneratePlan(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	var candidate draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(generated.Msg.DraftJson), &candidate))
	require.Empty(t, candidate.Unresolved)
	require.Len(t, candidate.Occurrences, 21)
	require.Len(t, candidate.NutritionFit, 7)
	var priceReference string
	for _, reference := range candidate.InputReferences {
		if strings.HasPrefix(reference, planningPriceImpact) {
			priceReference = reference
		}
	}
	require.NotEmpty(t, priceReference, "the week should pin the current ingredient-price evidence used by its objective")
	weekAssignments := make(map[string]string, len(candidate.Occurrences))
	neutralRecipeIDs := make(map[string]bool)
	var baselineCost float64
	for _, occurrence := range candidate.Occurrences {
		weekAssignments[occurrence.Date+"/"+occurrence.SlotName] = occurrence.RecipeName
		neutralRecipeIDs[occurrence.RecipeID] = true
		baselineCost += independentPortionCost(t, ctx, workspaceID, recipes, prices, occurrence)
	}
	require.NotEmpty(t, priceReference, "price evidence must be pinned for the current objective")
	require.Len(t, weekAssignments, 21, "each day and slot must have its own assignment")
	defaultRequest := *request
	defaultProfileRevision := int64(3)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: workspaceID, Preset: "vegan",
		Appliances: []string{"stove", "oven"}, CompleteSetup: true, ExpectedRevision: &defaultProfileRevision,
		CostWeight: .34, EffortWeight: .33, VarietyWeight: .33})
	require.NoError(t, err)
	defaultRequest.UseProfilePriorities = true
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
	for _, occurrence := range defaultDraft.Occurrences {
		defaultRecipeIDs[occurrence.RecipeID] = true
	}
	defaultRepeatCount := len(defaultDraft.Occurrences) - len(defaultRecipeIDs)
	neutralRepeatCount := len(candidate.Occurrences) - len(neutralRecipeIDs)
	for _, dayFit := range defaultDraft.NutritionFit {
		dayMeals := occurrencesForDate(defaultDraft.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		require.Len(t, map[string]bool{dayMeals[0].RecipeID: true, dayMeals[1].RecipeID: true, dayMeals[2].RecipeID: true}, 3,
			"saved default priorities should avoid repeating the same recipe within %s", dayFit.Date)
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status)
		protein := independentSourceProtein(t, ctx, workspaceID, recipes, dayMeals)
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
				require.Contains(t, []string{"energy_kcal", "protein"}, target.NutrientID)
				require.Equal(t, nutrition.Pass, target.Status)
				require.True(t, target.Complete)
			}
		}
		requireDualDailyTargets(t, dayFit, oracle)
	}

	// Independently enumerate the small current slot-choice space. This pins
	// whether an all-distinct one-serving day can satisfy both daily hard bounds,
	// rather than misattributing a sparse catalog to ranking.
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
	dayNutrients := make(map[string]independentNutrientTotals, len(savedRecipes))
	for _, item := range savedRecipes {
		dayNutrients[item.ID] = independentStarterNutrientOracle(t, ctx, recipes, workspaceID, []internal.Occurrence{{
			Date: firstDate.Format(time.DateOnly), SlotName: "breakfast", RecipeID: item.ID,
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
				if !completeDualTargetEvidence(dayNutrients[breakfast.ID]) || !completeDualTargetEvidence(dayNutrients[lunch.ID]) || !completeDualTargetEvidence(dayNutrients[dinner.ID]) {
					continue
				}
				protein := dayNutrients[breakfast.ID].values["protein"] + dayNutrients[lunch.ID].values["protein"] + dayNutrients[dinner.ID].values["protein"]
				calories := dayNutrients[breakfast.ID].values["energy_kcal"] + dayNutrients[lunch.ID].values["energy_kcal"] + dayNutrients[dinner.ID].values["energy_kcal"]
				if protein >= 90 && protein <= 100 && calories >= 1600 && calories <= 2400 {
					distinctTripleFits = true
				}
			}
		}
	}
	require.True(t, distinctTripleFits, "current catalog should contain an all-distinct one-serving meal triple within both required daily nutrient ranges")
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
	require.LessOrEqual(t, varietyRepeats, neutralRepeatCount, "variety priority should not increase repeated recipe occurrences across the whole week")
	for _, dayFit := range varietyDraft.NutritionFit {
		dayMeals := occurrencesForDate(varietyDraft.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		require.Equal(t, 3, len(map[string]bool{
			dayMeals[0].RecipeID: true, dayMeals[1].RecipeID: true, dayMeals[2].RecipeID: true,
		}), "variety priority should select three distinct meals on %s", dayFit.Date)
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status)
		protein := independentSourceProtein(t, ctx, workspaceID, recipes, dayMeals)
		require.GreaterOrEqual(t, protein, 90.0, "variety-ranked %s protein", dayFit.Date)
		require.LessOrEqual(t, protein, 100.0, "variety-ranked %s protein", dayFit.Date)
		requireDualDailyTargets(t, dayFit, independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals))
	}
	// When the same complete cost evidence is present, a cost-only plan must
	// keep all required daily protein bounds while reducing the independently
	// recalculated seven-day ingredient portion cost.
	costProfileRevision := int64(4)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: workspaceID, Preset: "vegan",
		Appliances: []string{"stove", "oven"}, CompleteSetup: true, ExpectedRevision: &costProfileRevision,
		CostWeight: 1, EffortWeight: 0, VarietyWeight: 0})
	require.NoError(t, err)
	costRequest := *request
	costRequest.UseProfilePriorities = true
	costGenerated, err := h.GeneratePlan(ctx, connect.NewRequest(&costRequest))
	require.NoError(t, err)
	var costDraft draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(costGenerated.Msg.DraftJson), &costDraft))
	require.Empty(t, costDraft.Unresolved)
	require.Len(t, costDraft.Occurrences, 21)
	var costPriceReference string
	for _, reference := range costDraft.InputReferences {
		if strings.HasPrefix(reference, planningPriceImpact) {
			costPriceReference = reference
		}
	}
	require.NotEmpty(t, costPriceReference)
	require.True(t, costDraft.Evaluation.Complete)
	var costOnlyTotal float64
	for _, dayFit := range costDraft.NutritionFit {
		dayMeals := occurrencesForDate(costDraft.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		protein := independentSourceProtein(t, ctx, workspaceID, recipes, dayMeals)
		require.GreaterOrEqual(t, protein, 90.0, "cost-ranked %s protein", dayFit.Date)
		require.LessOrEqual(t, protein, 100.0, "cost-ranked %s protein", dayFit.Date)
		requireStarterFitMatchesIndependentOracle(t, ctx, workspaceID, recipes, dayFit, dayMeals)
		requireDualDailyTargets(t, dayFit, independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals))
	}
	for _, occurrence := range costDraft.Occurrences {
		costOnlyTotal += independentPortionCost(t, ctx, workspaceID, recipes, prices, occurrence)
	}
	require.LessOrEqual(t, costOnlyTotal, baselineCost+0.0001,
		"cost preference must reduce or preserve independently recalculated USD cost across the full week")
	var defaultCost float64
	for _, occurrence := range defaultDraft.Occurrences {
		defaultCost += independentPortionCost(t, ctx, workspaceID, recipes, prices, occurrence)
	}
	if defaultCost+0.0001 < baselineCost {
		require.Less(t, defaultCost, baselineCost, "balanced profile priorities should select a lower independently priced week when one is available")
	} else {
		require.LessOrEqual(t, defaultRepeatCount, neutralRepeatCount,
			"balanced profile priorities should not increase repeated meals when nutrition and cost remain equivalent")
	}
	for _, dayFit := range candidate.NutritionFit {
		require.Contains(t, []string{"within_bounds", "incomplete"}, dayFit.Status, "daily target bounds must be met for %s", dayFit.Date)
		dayMeals := occurrencesForDate(candidate.Occurrences, dayFit.Date)
		require.Len(t, dayMeals, 3)
		requireStarterFitMatchesIndependentOracle(t, ctx, workspaceID, recipes, dayFit, dayMeals)
		requireDualDailyTargets(t, dayFit, independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals))
	}

	applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: workspaceID, ExpectedRevision: costGenerated.Msg.CurrentRevision, DraftJson: costGenerated.Msg.DraftJson,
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
	require.Equal(t, costDraft.Occurrences, reopened.Occurrences,
		"saved/reopened occurrences must retain the exact recipe revisions and quantities that were assessed")
	for day := range 7 {
		date := firstDate.AddDate(0, 0, day).Format(time.DateOnly)
		dayMeals := occurrencesForDate(reopened.Occurrences, date)
		require.Len(t, dayMeals, 3)
		var fit *nutrition.PlanDayFit
		for i := range costDraft.NutritionFit {
			if costDraft.NutritionFit[i].Date == date {
				fit = &costDraft.NutritionFit[i]
				break
			}
		}
		require.NotNil(t, fit, "generated nutrition assessment missing date %s", date)
		requireStarterFitMatchesIndependentOracle(t, ctx, workspaceID, recipes, *fit, dayMeals)
		requireDualDailyTargets(t, *fit, independentStarterNutrientOracle(t, ctx, recipes, workspaceID, dayMeals))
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
	// Reconciliation needs a completed search regardless of host load. The
	// solver's timeout tests exercise the wall-clock fallback separately.
	h.coverage.TargetSearchClock = clock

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

// independentSourceProtein intentionally uses literal per-100-unit protein
// values from pinned FoodData Central rows and the dated manufacturer-label
// row, not the production nutrition catalog aggregation. It independently
// reconciles immutable recipe revisions, canonical yield, and servings.
func independentSourceProtein(t *testing.T, ctx context.Context, workspaceID string, recipes recipe.Service, occurrences []internal.Occurrence) float64 {
	t.Helper()
	proteinPer100 := map[string]float64{
		"apple": 0.26, "black-pepper": 10.39, "broccoli": 2.82, "brown-rice": 2.74,
		"rice-dry": 7.13, "soy-sauce": 8.14, "sesame-seeds": 17.73, "curry-powder": 14.29,
		"canned-tomatoes": 0.79, "carrot": 0.93, "lentils-cooked": 9.02, "banana": 1.09,
		"lentils-dry": 24.63,
		"cucumber":    0.65, "olive-oil": 0, "tamari": 10.51, "lemon-juice": 0.35,
		"garlic": 6.36, "oats": 13.15, "soy-milk": 3.546875, "chia": 16.54,
		"pear": 0.36, "cinnamon": 3.99, "maple-syrup": 0.04, "kidney-beans": 8.12,
		"black-beans": 6.03, "corn-tortilla": 5.7, "avocado": 2,
		"pasta-whole-grain-dry": 13.51, "shiitake-mushrooms": 2.24, "miso": 12.79,
		"chickpeas": 7.04, "chili-powder": 13.46, "fresh-tomato": 0.88, "walnuts": 15.23,
		"onion": 1.1, "paprika": 14.14, "parsley": 2.97, "quinoa-cooked": 4.4,
		"salt": 0, "iodized-salt": 0, "spinach": 2.86, "edamame": 11.91, "sunflower-seeds": 20.78,
		"silk-unsweet-soymilk": 3.333333,
		"sweet-potato":         1.57, "tofu": 17.27,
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
			basisUnit := "g"
			if ingredient.ID == "silk-unsweet-soymilk" {
				basisUnit = "ml"
			}
			require.Equal(t, basisUnit, ingredient.Unit)
			per100, ok := proteinPer100[ingredient.ID]
			require.Truef(t, ok, "independent source oracle is missing ingredient %q", ingredient.ID)
			amount, err := strconv.ParseFloat(ingredient.Amount, 64)
			require.NoError(t, err)
			total += amount * servings * per100 / (100 * yield)
		}
	}
	return total
}

var independentStarterNutrients = []string{
	"energy_kcal", "protein", "fat", "carbohydrate", "fiber", "calcium", "iron", "magnesium",
	"potassium", "sodium", "vitamin_a", "vitamin_d", "vitamin_c", "vitamin_b12", "folate_equivalents",
}

// independentPortionCost recomputes recipe cost from the explicit dated price
// fixture and pinned recipe revision. It does not read the planner's candidate
// loss or shopping price aggregation result.
func independentPortionCost(t *testing.T, ctx context.Context, workspaceID string, recipes recipe.Service, prices cost.Repository, occurrence internal.Occurrence) float64 {
	t.Helper()
	meal, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
	require.NoError(t, err)
	yield, err := strconv.ParseFloat(meal.CanonicalYield, 64)
	require.NoError(t, err)
	servings, err := strconv.ParseFloat(occurrence.Quantity, 64)
	require.NoError(t, err)
	observations, err := prices.List(ctx, workspaceID, "")
	require.NoError(t, err)
	byItem := make(map[string]cost.Observation, len(observations))
	for _, observation := range observations {
		if observation.Available && observation.ValidThrough.IsZero() || observation.Available && !observation.ValidThrough.Before(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
			if prior, exists := byItem[observation.ItemID]; !exists || observation.ObservedAt.After(prior.ObservedAt) {
				byItem[observation.ItemID] = observation
			}
		}
	}
	total := 0.0
	for _, ingredient := range meal.Ingredients {
		observation, ok := byItem[ingredient.ID]
		require.Truef(t, ok, "independent USD price oracle missing ingredient %q", ingredient.ID)
		unit := ingredient.Unit
		if ingredient.ID == "silk-unsweet-soymilk" || ingredient.ID == "soy-milk" {
			unit = "ml"
		}
		require.Equal(t, unit, observation.PackageUnit)
		amount, err := strconv.ParseFloat(ingredient.Amount, 64)
		require.NoError(t, err)
		total += amount * servings * float64(observation.Price.Minor) / (100 * yield * 100)
	}
	return total
}

type independentNutrientTotals struct {
	values   map[string]float64
	complete map[string]bool
}

// independentStarterNutrientOracle calculates every exposed nutrient directly
// from pinned per-100-unit source rows and recipe revisions. It handles the
// dated manufacturer milk label in milliliters and avoids the production
// catalog and nutrition aggregation path.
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
			basisUnit := "g"
			if ingredient.ID == "silk-unsweet-soymilk" {
				basisUnit = "ml"
			}
			// Some starter drafts weigh milk in grams, but its label only
			// supplies volume evidence. Never assume a density for these meals.
			if ingredient.ID == "silk-unsweet-soymilk" && ingredient.Unit == "g" {
				for nutrient := range totals.complete {
					totals.complete[nutrient] = false
				}
				continue
			}
			require.Equal(t, basisUnit, ingredient.Unit)
			amount, err := strconv.ParseFloat(ingredient.Amount, 64)
			require.NoError(t, err)
			row, ok := foods[ingredient.ID]
			require.Truef(t, ok, "pinned source row missing ingredient %q", ingredient.ID)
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
				totals.values[nutrientID] += amount * servings * per100 / (100 * yield)
			}
		}
	}
	return totals
}

func requireStarterFitMatchesIndependentOracle(t *testing.T, ctx context.Context, workspaceID string, recipes recipe.Service, fit nutrition.PlanDayFit, occurrences []internal.Occurrence) {
	t.Helper()
	oracle := independentStarterNutrientOracle(t, ctx, recipes, workspaceID, occurrences)
	require.Len(t, fit.Targets, len(independentStarterNutrients), "target count on %s", fit.Date)
	for _, target := range fit.Targets {
		want, ok := oracle.values[target.NutrientID]
		require.Truef(t, ok, "independent oracle lacks %s on %s", target.NutrientID, fit.Date)
		known, err := strconv.ParseFloat(target.Known, 64)
		require.NoError(t, err, "known %s subtotal on %s", target.NutrientID, fit.Date)
		require.InDeltaf(t, want, known, 0.02, "%s subtotal should reconcile from reopened pinned revisions on %s", target.NutrientID, fit.Date)
		require.Equalf(t, oracle.complete[target.NutrientID], target.Complete, "%s completeness on %s", target.NutrientID, fit.Date)
	}
}

func completeDualTargetEvidence(totals independentNutrientTotals) bool {
	return totals.complete["energy_kcal"] && totals.complete["protein"]
}

func requireDualDailyTargets(t *testing.T, fit nutrition.PlanDayFit, oracle independentNutrientTotals) {
	t.Helper()
	expected := map[string][2]float64{
		"energy_kcal": {1600, 2400},
		"protein":     {90, 100},
	}
	observed := make(map[string]nutrition.PlanTargetFit, len(expected))
	for _, target := range fit.Targets {
		if target.Enforcement != "required" {
			continue
		}
		bounds, knownTarget := expected[target.NutrientID]
		require.Truef(t, knownTarget, "unexpected required %s target on %s", target.NutrientID, fit.Date)
		require.NotContainsf(t, observed, target.NutrientID, "duplicate required %s target on %s", target.NutrientID, fit.Date)
		require.Equalf(t, strconv.FormatFloat(bounds[0], 'f', -1, 64), target.Lower, "%s lower bound on %s", target.NutrientID, fit.Date)
		require.Equalf(t, strconv.FormatFloat(bounds[1], 'f', -1, 64), target.Upper, "%s upper bound on %s", target.NutrientID, fit.Date)
		require.Equalf(t, nutrition.Pass, target.Status, "%s required target on %s", target.NutrientID, fit.Date)
		require.Truef(t, target.Complete, "%s source coverage on %s", target.NutrientID, fit.Date)
		known, err := strconv.ParseFloat(target.Known, 64)
		require.NoError(t, err)
		want, exists := oracle.values[target.NutrientID]
		require.Truef(t, exists && oracle.complete[target.NutrientID], "independent %s source total must be complete on %s", target.NutrientID, fit.Date)
		require.InDeltaf(t, want, known, 0.02, "%s must reconcile independently on %s", target.NutrientID, fit.Date)
		require.GreaterOrEqualf(t, known, bounds[0], "%s must meet its lower bound on %s", target.NutrientID, fit.Date)
		require.LessOrEqualf(t, known, bounds[1], "%s must meet its upper bound on %s", target.NutrientID, fit.Date)
		observed[target.NutrientID] = target
	}
	require.Equalf(t, len(expected), len(observed), "both calorie and protein constraints must be present on %s", fit.Date)
}

type steppingTargetSearchClock struct{ now time.Time }

func (c *steppingTargetSearchClock) Now() time.Time {
	current := c.now
	c.now = c.now.Add(time.Minute)
	return current
}
