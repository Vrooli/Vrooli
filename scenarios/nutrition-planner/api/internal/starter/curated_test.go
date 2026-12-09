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
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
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
	if len(available) != 14 {
		t.Fatalf("existing workspace should discover new pinned starters: %+v", available)
	}
	want := map[string]string{"Apple walnut baked oats": "apple-walnut-baked-oats", "Black bean sweet potato hash": "black-bean-sweet-potato-hash", "Black bean tacos": "black-bean-tacos", "Chia pear pudding": "chia-pear-pudding", "Edamame brown rice salad": "edamame-brown-rice-salad", "Lemon lentil quinoa salad": "lemon-lentil-quinoa-salad", "Lentil quinoa spinach pilaf": "lentil-quinoa-spinach-pilaf", "Lentil tomato pasta": "lentil-tomato-pasta", "Miso mushroom noodles": "miso-mushroom-noodles", "Roasted chickpea and sweet potato bowls": "roasted-chickpea-sweet-potato-bowls", "Sesame tofu bowl": "sesame-tofu-bowl", "Tomato chickpea curry": "tomato-chickpea-curry", "Tomato spinach chickpeas over quinoa": "tomato-spinach-chickpeas-over-quinoa", "Savory tofu scramble": "savory-tofu-scramble"}
	for _, item := range available {
		if item.CuratedSource == nil || item.CuratedSource.Key != want[item.Name] || item.CuratedSource.Revision != 1 || !containsString(item.Groups, "plant") {
			t.Fatalf("existing workspace discovered an unpinned or non-vegan starter: %+v", item)
		}
		delete(want, item.Name)
	}
	if len(want) != 0 {
		t.Fatalf("existing workspace did not discover each new starter: %+v", want)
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
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema()} {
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
}
