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
