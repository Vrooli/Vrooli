package starter_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

// [REQ:ELIG-002] Starter allergen evidence is scoped to each recipe's listed ingredients.
func TestStarterAndDemoRemainIsolatedAndRepeatSafe(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nutrition.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clock := schedule.NewFake(time.Date(2026, time.November, 30, 12, 0, 0, 0, time.Local))
	for _, schema := range []string{
		workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(),
	} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	if err := starter.EnsureDefault(ctx, db, clock); err != nil {
		t.Fatal(err)
	}
	items, err := workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	if err != nil || len(items) != 1 {
		t.Fatalf("first-run workspaces: %#v, %v", items, err)
	}
	personalID := items[0].ID
	recipes := recipe.NewSQLiteRepository(db, clock)
	meals, err := recipes.List(ctx, personalID)
	if err != nil || len(meals) != 103 {
		t.Fatalf("first-run starter library should install 103 current recipes, got %d, %v", len(meals), err)
	}
	allergens := []string{"eggs", "fish", "gluten", "milk", "peanut", "peanuts", "sesame", "shellfish", "soy", "tree_nuts", "wheat"}
	presentByRecipe := map[string][]string{
		"Miso mushroom noodles":                   {"gluten", "soy", "wheat"},
		"Apple walnut baked oats":                 {"soy", "tree_nuts"},
		"Sesame tofu bowl":                        {"gluten", "sesame", "soy", "wheat"},
		"Lemon salmon plate":                      {"fish"},
		"Crispy tofu bowls":                       {"soy"},
		"Cinnamon pear oats":                      {"soy"},
		"Savory tofu scramble":                    {"soy"},
		"Lentil tomato pasta":                     {"gluten", "wheat"},
		"Apple & walnut yogurt":                   {"milk", "tree_nuts"},
		"Banana walnut oatmeal":                   {"tree_nuts"},
		"Chia pear pudding":                       {"soy"},
		"Edamame brown rice salad":                {"sesame", "soy"},
		"Tofu edamame crunch bowl":                {"sesame", "soy"},
		"Black bean edamame quinoa bowl":          {"soy"},
		"Savory tofu edamame breakfast bowl":      {"sesame", "soy"},
		"Soy oat protein overnight jars":          {"soy", "tree_nuts"},
		"Tomato spinach tofu breakfast wraps":     {"soy"},
		"Tomato lentil whole-wheat pasta thermos": {"gluten", "wheat"},
		"Tomato broccoli and chickpea pasta":      {"gluten", "wheat"},
	}
	for _, meal := range meals {
		if len(meal.AllergenEvidence) == 0 {
			t.Fatalf("starter %q has an unmapped ingredient and cannot make scoped allergen claims", meal.Name)
		}
		for allergen, evidence := range meal.AllergenEvidence {
			if !containsString(allergens, allergen) || (evidence != "declared-present" && evidence != "declared-absent-within-scope") {
				t.Fatalf("starter %q has invalid scoped allergen evidence %q=%q", meal.Name, allergen, evidence)
			}
		}
		if expectedPresent, reviewed := presentByRecipe[meal.Name]; reviewed {
			for _, allergen := range expectedPresent {
				if meal.AllergenEvidence[allergen] != "declared-present" {
					t.Fatalf("starter %q allergen %q: got %q want declared-present", meal.Name, allergen, meal.AllergenEvidence[allergen])
				}
			}
		}
	}
	var lentilQuinoaSalad *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Lemon lentil quinoa salad" {
			lentilQuinoaSalad = &meals[i]
		}
	}
	if lentilQuinoaSalad == nil || lentilQuinoaSalad.CanonicalYield != "2" || len(lentilQuinoaSalad.Ingredients) != 10 || len(lentilQuinoaSalad.Methods) != 1 || len(lentilQuinoaSalad.Methods[0].Steps) != 3 || !containsString(lentilQuinoaSalad.Groups, "plant") || lentilQuinoaSalad.AllergenEvidence["soy"] != "declared-absent-within-scope" || lentilQuinoaSalad.Methods[0].PreparationMode != "assembly" {
		t.Fatalf("Lemon lentil quinoa salad should preserve its quick vegan assembly and scoped soy evidence: %+v", lentilQuinoaSalad)
	}
	var bakedOats *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Apple walnut baked oats" {
			bakedOats = &meals[i]
		}
	}
	if bakedOats == nil || bakedOats.CanonicalYield != "2" || len(bakedOats.Ingredients) != 7 || len(bakedOats.Methods) != 1 || len(bakedOats.Methods[0].Steps) != 4 || !containsString(bakedOats.Groups, "plant") || bakedOats.AllergenEvidence["soy"] != "declared-present" || bakedOats.AllergenEvidence["tree_nuts"] != "declared-present" {
		t.Fatalf("Apple walnut baked oats should preserve its make-ahead vegan recipe and allergen evidence: %+v", bakedOats)
	}
	if bakedOats.Methods[0].PreparationMode != "cooking" || !containsString(bakedOats.Methods[0].RequiredAppliances, "oven") {
		t.Fatalf("Apple walnut baked oats should advertise its oven method: %+v", bakedOats.Methods[0])
	}
	var misoNoodles *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Miso mushroom noodles" {
			misoNoodles = &meals[i]
		}
	}
	if misoNoodles == nil || misoNoodles.CanonicalYield != "2" || len(misoNoodles.Ingredients) != 8 || len(misoNoodles.Methods) != 1 || len(misoNoodles.Methods[0].Steps) != 4 || misoNoodles.AllergenEvidence["soy"] != "declared-present" || misoNoodles.AllergenEvidence["wheat"] != "declared-present" {
		t.Fatalf("Miso mushroom noodles should preserve the four-step vegan method and allergen evidence: %+v", misoNoodles)
	}
	var tacos *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Black bean tacos" {
			tacos = &meals[i]
		}
	}
	if tacos == nil || tacos.CanonicalYield != "2" || len(tacos.Ingredients) != 9 || len(tacos.Methods) != 1 || len(tacos.Methods[0].Steps) != 4 || !containsString(tacos.Groups, "plant") {
		t.Fatalf("Black bean tacos should be a fully authored vegan lunch and dinner: %+v", tacos)
	}
	var chiaPudding *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Chia pear pudding" {
			chiaPudding = &meals[i]
		}
	}
	if chiaPudding == nil || chiaPudding.CanonicalYield != "2" || len(chiaPudding.MealSlots) != 2 || chiaPudding.MealSlots[0] != "breakfast" || chiaPudding.MealSlots[1] != "snack" || len(chiaPudding.Methods) != 1 || len(chiaPudding.Methods[0].Steps) != 3 {
		t.Fatalf("Chia pear pudding should be a make-ahead vegan breakfast and snack: %+v", chiaPudding)
	}
	var curry *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Tomato chickpea curry" {
			curry = &meals[i]
		}
	}
	if curry == nil || curry.CanonicalYield != "4" || !containsString(curry.Groups, "plant") || len(curry.Ingredients) != 8 || len(curry.Methods) != 1 || len(curry.Methods[0].Steps) != 4 || !curry.Methods[0].Batchable {
		t.Fatalf("Tomato chickpea curry should be a batchable, fully authored vegan meal: %+v", curry)
	}
	var scramble *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Savory tofu scramble" {
			scramble = &meals[i]
		}
	}
	if scramble == nil || scramble.CanonicalYield != "2" || len(scramble.MealSlots) != 2 || scramble.MealSlots[0] != "breakfast" || scramble.MealSlots[1] != "lunch" || len(scramble.Methods) != 1 || len(scramble.Methods[0].Steps) != 4 {
		t.Fatalf("new vegan breakfast should be a scalable, fully authored recipe: %+v", scramble)
	}
	var hash *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Black bean sweet potato hash" {
			hash = &meals[i]
		}
	}
	if hash == nil || hash.CanonicalYield != "2" || len(hash.MealSlots) != 2 || hash.MealSlots[0] != "breakfast" || hash.MealSlots[1] != "lunch" || len(hash.Ingredients) != 10 || len(hash.Methods) != 1 || len(hash.Methods[0].Steps) != 4 || !containsString(hash.Groups, "plant") || hash.AllergenEvidence["soy"] != "declared-absent-within-scope" {
		t.Fatalf("black bean sweet potato hash should be a soy-free, four-step vegan breakfast and lunch: %+v", hash)
	}
	var roastedBowls *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Roasted chickpea and sweet potato bowls" {
			roastedBowls = &meals[i]
		}
	}
	if roastedBowls == nil || roastedBowls.CanonicalYield != "4" || len(roastedBowls.MealSlots) != 2 || roastedBowls.MealSlots[0] != "lunch" || roastedBowls.MealSlots[1] != "dinner" || len(roastedBowls.Ingredients) != 11 || len(roastedBowls.Methods) != 1 || len(roastedBowls.Methods[0].Steps) != 5 || !containsString(roastedBowls.Groups, "plant") || roastedBowls.AllergenEvidence["soy"] != "declared-absent-within-scope" || !roastedBowls.Methods[0].Batchable || roastedBowls.Methods[0].ReheatMinutes == nil || *roastedBowls.Methods[0].ReheatMinutes != 4 || !containsString(roastedBowls.Methods[0].RequiredAppliances, "oven") {
		t.Fatalf("roasted chickpea bowls should be a batchable, soy-free oven meal for four: %+v", roastedBowls)
	}
	var pilaf *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Lentil quinoa spinach pilaf" {
			pilaf = &meals[i]
		}
	}
	if pilaf == nil || pilaf.CanonicalYield != "2" || len(pilaf.MealSlots) != 2 || pilaf.MealSlots[0] != "lunch" || pilaf.MealSlots[1] != "dinner" || len(pilaf.Methods) != 1 || len(pilaf.Methods[0].Steps) != 5 {
		t.Fatalf("new lentil-quinoa meal should be a scalable, fully authored recipe: %+v", pilaf)
	}
	var chickpeaQuinoa *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Tomato spinach chickpeas over quinoa" {
			chickpeaQuinoa = &meals[i]
		}
	}
	if chickpeaQuinoa == nil || chickpeaQuinoa.CanonicalYield != "2" || len(chickpeaQuinoa.MealSlots) != 2 || chickpeaQuinoa.MealSlots[0] != "lunch" || chickpeaQuinoa.MealSlots[1] != "dinner" || len(chickpeaQuinoa.Ingredients) != 9 || len(chickpeaQuinoa.Methods) != 1 || len(chickpeaQuinoa.Methods[0].Steps) != 4 || chickpeaQuinoa.AllergenEvidence["soy"] != "declared-absent-within-scope" || !containsString(chickpeaQuinoa.Methods[0].RequiredAppliances, "stove") {
		t.Fatalf("Tomato spinach chickpeas over quinoa should preserve its soy-scope evidence and four-step stove method: %+v", chickpeaQuinoa)
	}
	var lentilPasta *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Lentil tomato pasta" {
			lentilPasta = &meals[i]
		}
	}
	if lentilPasta == nil || lentilPasta.CanonicalYield != "2" || len(lentilPasta.MealSlots) != 2 || lentilPasta.MealSlots[0] != "lunch" || lentilPasta.MealSlots[1] != "dinner" || len(lentilPasta.Ingredients) != 10 || len(lentilPasta.Methods) != 1 || len(lentilPasta.Methods[0].Steps) != 4 || !containsString(lentilPasta.Groups, "plant") || lentilPasta.AllergenEvidence["soy"] != "declared-absent-within-scope" || lentilPasta.AllergenEvidence["wheat"] != "declared-present" {
		t.Fatalf("Lentil tomato pasta should be a four-step vegan meal with explicit wheat evidence: %+v", lentilPasta)
	}
	var sesame *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Sesame tofu bowl" {
			sesame = &meals[i]
		}
	}
	if sesame == nil || sesame.CanonicalYield != "2" || len(sesame.Methods) != 1 || len(sesame.Methods[0].Steps) != 4 || sesame.Methods[0].Steps[0].ID != "cook-rice" || sesame.Methods[0].Steps[1].ID != "prep-tofu-broccoli" {
		t.Fatalf("Sesame tofu bowl should preserve the reviewed four-step fixture: %+v", sesame)
	}
	if sesame.AllergenEvidence["soy"] != "declared-present" || sesame.AllergenEvidence["wheat"] != "declared-present" || sesame.AllergenEvidence["sesame"] != "declared-present" {
		t.Fatalf("Sesame tofu bowl should disclose soy, wheat, and sesame: %+v", sesame.AllergenEvidence)
	}
	var edamameSalad *recipe.Recipe
	for i := range meals {
		if meals[i].Name == "Edamame brown rice salad" {
			edamameSalad = &meals[i]
		}
	}
	if edamameSalad == nil || edamameSalad.CanonicalYield != "2" || len(edamameSalad.Ingredients) != 10 || len(edamameSalad.Methods) != 1 || len(edamameSalad.Methods[0].Steps) != 4 || edamameSalad.Methods[0].PreparationMode != "assembly" || edamameSalad.AllergenEvidence["soy"] != "declared-present" || edamameSalad.AllergenEvidence["sesame"] != "declared-present" {
		t.Fatalf("Edamame brown rice salad should preserve its two-serving assembly method and soy/sesame evidence: %+v", edamameSalad)
	}
	active, elapsed, timed := planning.RecipeMethodTiming(*sesame, sesame.Methods[0], nil)
	if !timed || active != 15 || elapsed != 30 {
		t.Fatalf("Sesame tofu bowl timing = %d active / %d elapsed (known=%t), want 15 / 30", active, elapsed, timed)
	}
	foods := catalog.NewSQLiteRepository(db, clock)
	for _, meal := range meals {
		for _, ingredient := range meal.Ingredients {
			food, err := foods.Get(ctx, ingredient.CatalogRevisionID, personalID, ingredient.CatalogRevision)
			wantSource := "usda_fdc"
			if ingredient.ID == "silk-unsweet-soymilk" {
				wantSource = "manufacturer_label"
			}
			if err != nil || food.SourceType != wantSource || food.SourceRef == "" {
				t.Fatalf("recipe %q ingredient %q needs pinned source evidence: %v", meal.Name, ingredient.ID, err)
			}
			if ingredient.ID == "silk-unsweet-soymilk" && food.SourceRef != "https://www.silk.com/plant-based-products/soymilk/unsweet-soymilk" {
				t.Fatalf("recipe %q ingredient %q lost its manufacturer label source: %+v", meal.Name, ingredient.ID, food)
			}
		}
	}
	chia, err := foods.Get(ctx, "nooch-food-"+personalID+"-chia", personalID, 15)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range chia.Nutrients {
		if value.NutrientID == "vitamin_d" {
			t.Fatal("missing USDA vitamin D value for chia must remain unreported")
		}
	}
	edamame, err := foods.Get(ctx, "nooch-food-"+personalID+"-edamame", personalID, 15)
	if err != nil || edamame.SourceRef != "https://fdc.nal.usda.gov/food-details/168411/nutrients" {
		t.Fatalf("edamame should retain its exact USDA FoodData Central pin: %+v %v", edamame, err)
	}
	for nutrientID, want := range map[string]string{"energy_kcal": "121", "protein": "11.91", "vitamin_d": "0", "vitamin_b12": "0", "folate_equivalents": "311"} {
		found := false
		for _, value := range edamame.Nutrients {
			if value.NutrientID == nutrientID {
				found = value.Amount.String() == want
			}
		}
		if !found {
			t.Fatalf("edamame USDA nutrient %s should be reported as %s", nutrientID, want)
		}
	}
	// Iodine evidence on this nutrient must retain the Release 4 source rather
	// than inheriting the FDC food identity's source URL.
	iodizedSalt, err := foods.Get(ctx, "nooch-food-"+personalID+"-iodized-salt", personalID, 15)
	if err != nil {
		t.Fatal(err)
	}
	var saltIodine *catalog.NutrientValue
	for i := range iodizedSalt.Nutrients {
		if iodizedSalt.Nutrients[i].NutrientID == "iodine" {
			saltIodine = &iodizedSalt.Nutrients[i]
			break
		}
	}
	if iodizedSalt.Revision != 15 || saltIodine == nil || saltIodine.Amount.String() != "5213" || saltIodine.Unit != "ug" || saltIodine.Basis.String() != "100" || saltIodine.BasisUnit != "g" || saltIodine.Evidence != catalog.EvidenceEstimate || saltIodine.SourceRef != "https://www.ars.usda.gov/ARSUserFiles/80400535/Data/Iodine/IODINE_DATABASE_RELEASE_4_PER_100G.pdf" {
		t.Fatalf("iodized table salt should retain its labeled Release 4 population mean as an estimate: %+v", saltIodine)
	}

	// An interrupted install rolls back starter recipes, targets, and the plan together.
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_demo_intake BEFORE INSERT ON nutrition_meal_intakes BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if created, err := starter.EnsureDemo(ctx, db, clock); err == nil || created {
		t.Fatalf("injected failure should abort the install: created=%t, %v", created, err)
	}
	items, err = workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	if err != nil || len(items) != 1 {
		t.Fatalf("failed demo left a partial workspace: %#v, %v", items, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_demo_intake`); err != nil {
		t.Fatal(err)
	}

	created, err := starter.EnsureDemo(ctx, db, clock)
	if err != nil || !created {
		t.Fatalf("seed demo: created=%t, %v", created, err)
	}
	plans := planning.NewSQLiteRepository(db, clock)
	revision, raw, err := plans.Get(ctx, starter.DemoWorkspaceID)
	if err != nil || revision != 1 {
		t.Fatalf("initial demo plan revision=%d: %v", revision, err)
	}
	var week planning.Draft
	if err := json.Unmarshal([]byte(raw), &week); err != nil {
		t.Fatal(err)
	}
	demoProfile, err := profile.NewSQLiteRepository(db, clock).Get(ctx, starter.DemoWorkspaceID)
	if err != nil || demoProfile.Preset != "vegan" {
		t.Fatalf("demo profile preset=%q, want vegan: %v", demoProfile.Preset, err)
	}
	yields, err := planning.BatchYields(week.Occurrences)
	if err != nil || len(week.Occurrences) != 26 || len(yields) != 2 {
		t.Fatalf("demo meal counts=%d, batches=%d: %v", len(week.Occurrences), len(yields), err)
	}
	coverage := nutrition.NewSQLiteCoverageService(db, clock, recipe.NewService(recipes))
	fits, _, err := coverage.FitPlan(ctx, starter.DemoWorkspaceID, &week, nil, clock.Now().Format(time.DateOnly))
	if err != nil || len(fits) != 7 {
		t.Fatalf("evaluate seven-day demo nutrition: fits=%d, err=%v", len(fits), err)
	}
	for _, fit := range fits {
		if fit.Status != "incomplete" {
			t.Errorf("demo day %s should preserve unresolved nutrition evidence, got %s", fit.Date, fit.Status)
		}
		for _, target := range fit.Targets {
			if target.NutrientID != "energy_kcal" && target.NutrientID != "protein" {
				continue
			}
			if target.Enforcement != "required" {
				t.Errorf("demo day %s target %s enforcement=%s, want required", fit.Date, target.NutrientID, target.Enforcement)
			}
			if !target.Complete || target.Status != nutrition.Pass {
				t.Errorf("demo day %s target %s=%s complete=%t status=%s, want complete and passing", fit.Date, target.NutrientID, target.Known, target.Complete, target.Status)
			}
		}
	}
	for _, meal := range week.Occurrences {
		revision, err := recipes.GetRevision(ctx, meal.RecipeID, starter.DemoWorkspaceID, meal.RecipeRevision)
		if err != nil {
			t.Fatalf("demo plan has unavailable pinned recipe: %v", err)
		}
		for _, group := range revision.Groups {
			if group == "fish" || group == "milk" || group == "meat" || group == "eggs" || group == "shellfish" {
				t.Errorf("vegan demo plan includes restricted group %q in %q", group, revision.Name)
			}
		}
		for _, ingredient := range revision.Ingredients {
			if ingredient.ID == "salmon" || ingredient.ID == "milk" || ingredient.ID == "greek-yogurt" {
				t.Errorf("vegan demo plan includes animal ingredient %q in %q", ingredient.ID, revision.Name)
			}
		}
	}

	week.Occurrences[0].Reason = "User edited breakfast"
	payload, err := json.Marshal(week)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plans.Apply(ctx, starter.DemoWorkspaceID, 1, string(payload)); err != nil {
		t.Fatal(err)
	}
	clock.Advance(24 * time.Hour)
	if created, err := starter.EnsureDemo(ctx, db, clock); err != nil || created {
		t.Fatalf("repeat demo: created=%t, %v", created, err)
	}
	revision, persisted, err := plans.Get(ctx, starter.DemoWorkspaceID)
	if err != nil || revision != 2 {
		t.Fatalf("edited demo plan revision=%d: %v", revision, err)
	}
	if err := json.Unmarshal([]byte(persisted), &week); err != nil || week.Occurrences[0].Reason != "User edited breakfast" {
		t.Fatalf("repeat seed lost a demo edit: %v", err)
	}
	stock := inventory.NewSQLiteRepository(db)
	for id, want := range map[string]int{starter.DemoWorkspaceID: 7, personalID: 0} {
		events, err := stock.List(ctx, id)
		if err != nil || len(events) != want {
			t.Fatalf("workspace %s has %d inventory events, want %d: %v", id, len(events), want, err)
		}
	}
	intake := nutrition.NewMealIntakeRepository(db)
	events, err := intake.List(ctx, starter.DemoWorkspaceID, week.Occurrences[0].Date, week.Occurrences[0].Date)
	if err != nil || len(events) != 1 || events[0].SlotName != "breakfast" || events[0].RecipeID != week.Occurrences[0].RecipeID {
		t.Fatalf("demo intake is missing: %v", err)
	}
	events, err = intake.List(ctx, personalID, week.Occurrences[0].Date, week.Occurrences[0].Date)
	if err != nil || len(events) != 0 {
		t.Fatalf("first-run workspace contains demo intake: %v", err)
	}
}

func TestEnsureDefaultBackfillsAnExistingWorkspaceWithoutOverwritingMeals(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clock := schedule.NewFake(time.Date(2026, time.December, 9, 12, 0, 0, 0, time.Local))
	for _, schema := range []string{
		workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(),
	} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	const workspaceID = "existing-nooch"
	if _, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{
		ID: workspaceID, Name: "Existing Nooch", OwnerSubject: workspace.LocalOwnerSubject,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := starter.SaveRecipe(ctx, db, clock, workspaceID, "lemon-lentil-rice-pilaf", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE recipe_revisions SET name='My edited lentil pilaf' WHERE recipe_id=? AND revision=1`,
		"nooch-starter-"+workspaceID+"-lemon-lentil-rice-pilaf"); err != nil {
		t.Fatal(err)
	}
	manual, err := recipe.NewService(recipe.NewSQLiteRepository(db, clock)).Create(ctx, recipe.CreateInput{
		WorkspaceID: workspaceID, Name: "My own meal", SourceType: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := starter.EnsureDefault(ctx, db, clock); err != nil {
		t.Fatal(err)
	}
	items, err := recipe.NewSQLiteRepository(db, clock).List(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 104 {
		t.Fatalf("existing workspace should contain the 103 starter meals plus its own meal, got %d", len(items))
	}
	byID := make(map[string]recipe.Recipe, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	if byID[manual.ID].Name != "My own meal" {
		t.Fatalf("manual recipe changed during starter backfill: %+v", byID[manual.ID])
	}
	const editedID = "nooch-starter-" + workspaceID + "-lemon-lentil-rice-pilaf"
	if byID[editedID].Name != "My edited lentil pilaf" {
		t.Fatalf("existing starter copy was overwritten: %+v", byID[editedID])
	}
	if err := starter.EnsureDefault(ctx, db, clock); err != nil {
		t.Fatal(err)
	}
	items, err = recipe.NewSQLiteRepository(db, clock).List(ctx, workspaceID)
	if err != nil || len(items) != 104 {
		t.Fatalf("repeated startup should not duplicate meals, got %d recipes: %v", len(items), err)
	}
}
