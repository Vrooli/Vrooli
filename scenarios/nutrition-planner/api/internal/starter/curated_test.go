package starter_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func TestAvailableSurfacesNewStarterToExistingWorkspace(t *testing.T) {
	const workspaceID = "existing-local-dataset"
	keys := []string{
		"lemon-salmon-plate", "crispy-tofu-bowls", "smoky-bean-chili",
		"cinnamon-pear-oats", "apple-walnut-yogurt", "lemon-chickpea-salad",
	}
	saved := make([]recipe.Recipe, 0, len(keys))
	for _, key := range keys {
		item, err := starter.PreviewRecipe(workspaceID, key, 1)
		if err != nil {
			t.Fatalf("preview existing starter %s: %v", key, err)
		}
		saved = append(saved, item)
	}
	available := starter.Available(workspaceID, saved)
	if len(available) != 97 {
		t.Fatalf("existing workspace should discover every unsaved starter revision: got %d candidates", len(available))
	}
	want := map[string]string{"Apple walnut baked oats": "apple-walnut-baked-oats", "Banana walnut oatmeal": "banana-walnut-oatmeal", "Black bean sweet potato hash": "black-bean-sweet-potato-hash", "Black bean tacos": "black-bean-tacos", "Chia pear pudding": "chia-pear-pudding", "Edamame brown rice salad": "edamame-brown-rice-salad", "Lemon lentil quinoa salad": "lemon-lentil-quinoa-salad", "Lentil quinoa spinach pilaf": "lentil-quinoa-spinach-pilaf", "Lentil tomato pasta": "lentil-tomato-pasta", "Lemon lentil rice pilaf": "lemon-lentil-rice-pilaf", "Tomato carrot lentil stew": "tomato-carrot-lentil-stew", "Miso mushroom noodles": "miso-mushroom-noodles", "Roasted chickpea and sweet potato bowls": "roasted-chickpea-sweet-potato-bowls", "Sesame tofu bowl": "sesame-tofu-bowl", "Tomato chickpea curry": "tomato-chickpea-curry", "Tomato spinach chickpeas over quinoa": "tomato-spinach-chickpeas-over-quinoa", "Savory tofu scramble": "savory-tofu-scramble", "Tofu edamame crunch bowl": "tofu-edamame-crunch-bowl", "Black bean edamame quinoa bowl": "black-bean-edamame-quinoa-bowl", "Savory tofu edamame breakfast bowl": "savory-tofu-edamame-breakfast", "Soy oat protein overnight jars": "soy-oat-protein-overnight", "Potato and red pepper kidney bean skillet": "potato-red-pepper-kidney-bean-skillet", "Eggplant and walnut tomato rice bowls": "eggplant-red-pepper-rice-bowl", "Red cabbage apple and lentil crunch salad": "red-cabbage-apple-lentil-slaw"}
	seen := make(map[string]bool, len(available))
	for _, item := range available {
		if item.CuratedSource == nil || item.CuratedSource.Key == "" || item.CuratedSource.Revision != 1 || !containsString(item.Groups, "plant") {
			t.Fatalf("existing workspace discovered an unpinned or non-vegan starter: %s", item.Name)
		}
		if seen[item.CuratedSource.Key] {
			t.Fatalf("starter candidate %s appeared more than once", item.CuratedSource.Key)
		}
		seen[item.CuratedSource.Key] = true
		if expected, tracked := want[item.Name]; tracked {
			if item.CuratedSource.Key != expected {
				t.Fatalf("starter %s resolved to %s, want %s", item.Name, item.CuratedSource.Key, expected)
			}
			delete(want, item.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("existing workspace did not discover each new starter: %+v", want)
	}
}

func TestUSDAAuthoredVegetableChiliHasScopedFederalWorkRights(t *testing.T) {
	item, err := starter.PreviewRecipe("rights-review", "np2-usda-vegetable-chili", 1)
	if err != nil {
		t.Fatal(err)
	}
	if item.CuratedSource == nil || item.CuratedSource.Rights != "public_domain_us_federal_work" || item.CuratedSource.Attribution != "Adapted from USDA Center for Nutrition Policy and Promotion; federal-work public-domain evidence recorded for U.S. use" {
		t.Fatalf("vegetable chili should carry its recipe-specific rights determination: %+v", item.CuratedSource)
	}
	for _, key := range []string{"np2-usda-3-can-chili", "np2-usda-caribbean-bean-salad", "np2-usda-beets-beans-greens", "np2-usda-white-bean-bruschetta"} {
		other, err := starter.PreviewRecipe("rights-review", key, 1)
		if err != nil {
			t.Fatal(err)
		}
		if other.CuratedSource == nil || other.CuratedSource.Rights != "source_rights_review_required" {
			t.Fatalf("partner-authored candidate %s must retain pending rights review: %+v", key, other.CuratedSource)
		}
	}
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func TestSaveStarterIsAtomicAndPinnedToTheReviewedOriginal(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(), nutrition.Schema(), inventory.Schema(), profile.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	const id = "private-empty"
	clock := schedule.System()
	if _, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{ID: id, Name: "Empty", OwnerSubject: workspace.LocalOwnerSubject}); err != nil {
		t.Fatal(err)
	}
	const key = "crispy-tofu-bowls"
	preview, err := starter.PreviewRecipe(id, key, 1)
	if err != nil || preview.CuratedSource == nil {
		t.Fatalf("source provenance missing: %+v %v", preview, err)
	}
	if _, err := starter.SaveRecipe(ctx, db, clock, id, key, 2); !errors.Is(err, starter.ErrStarterSourceUnavailable) {
		t.Fatalf("saved a different revision than the review pinned: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_recipe BEFORE INSERT ON recipe_revisions
		WHEN NEW.source_type='starter' BEGIN SELECT RAISE(ABORT,'injected recipe failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := starter.SaveRecipe(ctx, db, clock, id, key, 1); err == nil {
		t.Fatal("expected the recipe failure after food evidence had been staged")
	}
	repo := recipe.NewSQLiteRepository(db, clock)
	ingredientRepo := catalog.NewSQLiteRepository(db, clock)
	unwrittenRecipes, err := repo.List(ctx, id)
	if err != nil || len(unwrittenRecipes) != 0 {
		t.Fatalf("partial recipe escaped rollback: %+v, %v", unwrittenRecipes, err)
	}
	unwrittenFood, err := ingredientRepo.List(ctx, id)
	if err != nil || len(unwrittenFood) != 0 {
		t.Fatalf("partial food evidence escaped rollback: %+v, %v", unwrittenFood, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER reject_recipe`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		saved, err := starter.SaveRecipe(ctx, db, clock, id, key, 1)
		if err != nil || saved.ID != preview.ID || saved.Revision != 1 || saved.Status != "ready" || saved.CuratedSource == nil || *saved.CuratedSource != *preview.CuratedSource {
			t.Fatalf("review and saved path diverged: %+v %v", saved, err)
		}
	}
	items, err := repo.List(ctx, id)
	if err != nil || len(items) != 1 {
		t.Fatalf("repeat save created another private copy: %+v %v", items, err)
	}
	for _, ingredient := range items[0].Ingredients {
		evidence, err := ingredientRepo.Get(ctx, ingredient.CatalogRevisionID, id, ingredient.CatalogRevision)
		if err != nil || evidence.SourceType != "usda_fdc" || evidence.SourceRef == "" {
			t.Fatalf("unlinked source evidence (%+v): %v", ingredient, err)
		}
	}

	original, err := starter.PreviewRecipe(id, "potato-red-pepper-kidney-bean-skillet", 1)
	if err != nil || original.CuratedSource == nil || original.CuratedSource.Rights != "original_recipe_owner_review_required" {
		t.Fatalf("new original recipe should disclose its owner-review status: %+v %v", original, err)
	}
	savedOriginal, err := starter.SaveRecipe(ctx, db, clock, id, "potato-red-pepper-kidney-bean-skillet", 1)
	if err != nil || savedOriginal.ID != original.ID || savedOriginal.CuratedSource == nil || *savedOriginal.CuratedSource != *original.CuratedSource {
		t.Fatalf("new recipe preview and import should retain the same provenance: %+v %v", savedOriginal, err)
	}
	var potato *catalog.Revision
	for _, ingredient := range savedOriginal.Ingredients {
		if ingredient.ID != "potato-raw" {
			continue
		}
		food, err := ingredientRepo.Get(ctx, ingredient.CatalogRevisionID, id, ingredient.CatalogRevision)
		if err != nil || food.SourceType != "usda_fdc" || food.SourceRef != "https://fdc.nal.usda.gov/food-details/170026/nutrients" {
			t.Fatalf("raw potato should import with its USDA SR Legacy identity: %+v %v", food, err)
		}
		potato = &food
	}
	if potato == nil {
		t.Fatal("imported skillet omitted its potato evidence")
	}
	foundPotatoEnergy := false
	for _, value := range potato.Nutrients {
		if value.NutrientID == "energy_kcal" {
			foundPotatoEnergy = value.Amount.String() == "77" && value.Evidence == catalog.EvidenceSource
		}
	}
	if !foundPotatoEnergy {
		t.Fatalf("raw potato should retain USDA energy evidence: %+v", potato.Nutrients)
	}
}

func TestSaveLentilRicePilafPinsRawRiceAndCookedLentilEvidence(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "lentil-rice.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema()} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	const workspaceID = "lentil-rice-review"
	clock := schedule.System()
	if _, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{ID: workspaceID, Name: "Review", OwnerSubject: workspace.LocalOwnerSubject}); err != nil {
		t.Fatal(err)
	}
	saved, err := starter.SaveRecipe(ctx, db, clock, workspaceID, "lemon-lentil-rice-pilaf", 1)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Lemon lentil rice pilaf" || saved.CanonicalYield != "2" || !containsString(saved.Groups, "plant") || len(saved.Methods) != 1 || len(saved.Methods[0].Steps) != 6 || !saved.Methods[0].Batchable || saved.Methods[0].MaxBatchServings != "4" || saved.Methods[0].ReheatMinutes == nil || *saved.Methods[0].ReheatMinutes != 4 {
		t.Fatalf("saved pilaf should retain its two-serving vegan method: %+v", saved)
	}
	wantFoods := map[string]struct{ fdc, amount string }{
		"lentils-cooked": {"172421", "300"},
		"rice-dry":       {"169756", "120"},
	}
	for _, ingredient := range saved.Ingredients {
		want, ok := wantFoods[ingredient.ID]
		if !ok {
			continue
		}
		if ingredient.Amount != want.amount {
			t.Fatalf("%s amount = %s, want %s", ingredient.ID, ingredient.Amount, want.amount)
		}
		food, err := catalog.NewSQLiteRepository(db, clock).Get(ctx, ingredient.CatalogRevisionID, workspaceID, ingredient.CatalogRevision)
		if err != nil || food.SourceRef != "https://fdc.nal.usda.gov/food-details/"+want.fdc+"/nutrients" {
			t.Fatalf("%s should pin FDC %s evidence: %+v %v", ingredient.ID, want.fdc, food, err)
		}
		delete(wantFoods, ingredient.ID)
	}
	if len(wantFoods) != 0 {
		t.Fatalf("saved pilaf is missing nutrient-pinned ingredients: %+v", wantFoods)
	}
	coverage := nutrition.NewSQLiteCoverageService(db, clock, recipe.NewService(recipe.NewSQLiteRepository(db, clock)))
	oneServing := decimalx.KnownInt(1)
	slice, err := coverage.RecipeCoverage(ctx, workspaceID, saved.ID, saved.Revision, oneServing)
	if err != nil {
		t.Fatal(err)
	}
	byNutrient := map[string]nutrition.CoverageNutrient{}
	for _, item := range slice.Nutrients {
		byNutrient[item.NutrientID] = item
	}
	if item := byNutrient["energy_kcal"]; item.Known != "489.8025" || !item.Complete {
		t.Fatalf("one-portion energy = %s complete=%t, want 489.8025 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["protein"]; item.Known != "19.108925" || !item.Complete {
		t.Fatalf("one-portion protein = %s complete=%t, want 19.108925 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["iodine"]; item.Complete {
		t.Fatalf("unreported iodine sources must keep recipe iodine incomplete: %+v", item)
	}
	for _, nutrientID := range []string{"energy_kcal", "protein"} {
		sources := map[string]bool{}
		for _, source := range byNutrient[nutrientID].Sources {
			sources[source.Reference] = true
		}
		for _, fdcID := range []string{"172421", "169756"} {
			if !sources["https://fdc.nal.usda.gov/food-details/"+fdcID+"/nutrients"] {
				t.Fatalf("%s coverage should retain FDC %s provenance: %+v", nutrientID, fdcID, byNutrient[nutrientID].Sources)
			}
		}
	}
}

func TestSaveUSDALentilStewImportsDryLentilEvidenceAndServings(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "dry-lentil-stew.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(), nutrition.Schema(), inventory.Schema(), profile.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	const workspaceID = "dry-lentil-stew-review"
	clock := schedule.System()
	if _, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{ID: workspaceID, Name: "Review", OwnerSubject: workspace.LocalOwnerSubject}); err != nil {
		t.Fatal(err)
	}
	saved, err := starter.SaveRecipe(ctx, db, clock, workspaceID, "tomato-carrot-lentil-stew", 1)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Tomato carrot lentil stew" || saved.CanonicalYield != "4" || !containsString(saved.Groups, "plant") || len(saved.Methods) != 1 || len(saved.Methods[0].Steps) != 4 || !saved.Methods[0].Batchable || saved.Methods[0].MaxBatchServings != "8" {
		t.Fatalf("saved stew should preserve its four-serving plant method and batch contract: %+v", saved)
	}
	want := map[string]string{"lentils-dry": "181.4", "carrot": "181.4", "canned-tomatoes": "493.2"}
	for _, ingredient := range saved.Ingredients {
		if amount, ok := want[ingredient.ID]; ok {
			if ingredient.Amount != amount {
				t.Fatalf("%s amount = %s, want %s", ingredient.ID, ingredient.Amount, amount)
			}
			food, err := catalog.NewSQLiteRepository(db, clock).Get(ctx, ingredient.CatalogRevisionID, workspaceID, ingredient.CatalogRevision)
			if err != nil || food.SourceRef == "" {
				t.Fatalf("%s should pin USDA food evidence: %+v %v", ingredient.ID, food, err)
			}
			delete(want, ingredient.ID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("saved stew omitted a source ingredient: %+v", want)
	}
	if saved.SourceURL != "https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=19" || saved.CuratedSource == nil || saved.CuratedSource.Attribution != "Source adaptation; source and rights review required" || saved.CuratedSource.Rights != "source_rights_review_required" {
		t.Fatalf("saved USDA adaptation should retain its source URL and disclose pending rights review: %+v", saved)
	}
	coverage := nutrition.NewSQLiteCoverageService(db, clock, recipe.NewService(recipe.NewSQLiteRepository(db, clock)))
	oneServing := decimalx.KnownInt(1)
	slice, err := coverage.RecipeCoverage(ctx, workspaceID, saved.ID, saved.Revision, oneServing)
	if err != nil {
		t.Fatal(err)
	}
	byNutrient := map[string]nutrition.CoverageNutrient{}
	for _, item := range slice.Nutrients {
		byNutrient[item.NutrientID] = item
	}
	if item := byNutrient["energy_kcal"]; item.Known != "219.967" || !item.Complete {
		t.Fatalf("one-serving stew energy = %s complete=%t, want 219.967 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["protein"]; item.Known != "12.90111" || !item.Complete {
		t.Fatalf("one-serving stew protein = %s complete=%t, want 12.90111 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["iodine"]; item.Complete {
		t.Fatalf("stew iodine should remain incomplete without food-specific source data: %+v", item)
	}
}

func TestSaveUSDBananaWalnutOatmealImportsVeganWaterOptionAndNutrition(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "banana-walnut-oatmeal.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(), nutrition.Schema(), inventory.Schema(), profile.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	const workspaceID = "banana-walnut-oatmeal-review"
	clock := schedule.System()
	if _, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{ID: workspaceID, Name: "Review", OwnerSubject: workspace.LocalOwnerSubject}); err != nil {
		t.Fatal(err)
	}
	saved, err := starter.SaveRecipe(ctx, db, clock, workspaceID, "banana-walnut-oatmeal", 1)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Banana walnut oatmeal" || saved.CanonicalYield != "4" || len(saved.Ingredients) != 5 || len(saved.Methods) != 1 || len(saved.Methods[0].Steps) != 4 || !containsString(saved.Groups, "plant") || saved.SourceURL != "https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=7" {
		t.Fatalf("saved oatmeal should preserve the four-serving vegan source adaptation: %+v", saved)
	}
	if saved.AllergenEvidence["tree_nuts"] != "declared-present" || saved.AllergenEvidence["soy"] != "declared-absent-within-scope" {
		t.Fatalf("saved oatmeal should declare walnuts and retain scoped soy evidence: %+v", saved.AllergenEvidence)
	}
	for _, item := range saved.Ingredients {
		if item.ID != "banana" {
			continue
		}
		food, err := catalog.NewSQLiteRepository(db, clock).Get(ctx, item.CatalogRevisionID, workspaceID, item.CatalogRevision)
		if err != nil || food.SourceRef != "https://fdc.nal.usda.gov/food-details/173944/nutrients" {
			t.Fatalf("banana should retain USDA FDC 173944 evidence: %+v %v", food, err)
		}
	}
	coverage := nutrition.NewSQLiteCoverageService(db, clock, recipe.NewService(recipe.NewSQLiteRepository(db, clock)))
	slice, err := coverage.RecipeCoverage(ctx, workspaceID, saved.ID, saved.Revision, decimalx.KnownInt(1))
	if err != nil {
		t.Fatal(err)
	}
	byNutrient := map[string]nutrition.CoverageNutrient{}
	for _, item := range slice.Nutrients {
		byNutrient[item.NutrientID] = item
	}
	if item := byNutrient["energy_kcal"]; item.Known != "254.895" || !item.Complete {
		t.Fatalf("one-serving oatmeal energy = %s complete=%t, want 254.895 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["protein"]; item.Known != "6.5059" || !item.Complete {
		t.Fatalf("one-serving oatmeal protein = %s complete=%t, want 6.5059 and complete", item.Known, item.Complete)
	}
	if item := byNutrient["iodine"]; item.Complete {
		t.Fatalf("the recipe should retain unknown iodine evidence for banana and maple syrup: %+v", item)
	}
}
