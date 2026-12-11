package portability

import (
	"context"
	"testing"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
)

func TestNativeRestoreKeepsCuratedSourceAndRepeatSafePrivateCopy(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	if _, err := db.Exec(`INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at)
		VALUES('restore','Restored','actor',0,'now','now')`); err != nil {
		t.Fatal(err)
	}
	original, err := starter.SaveRecipe(ctx, db, clock, "w1", "crispy-tofu-bowls", 1)
	if err != nil {
		t.Fatal(err)
	}
	foods, err := catalog.NewSQLiteRepository(db, clock).List(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	backup, err := Workspace(WorkspaceSnapshot{ID: "w1", Recipes: []recipe.Recipe{original}, CatalogRevisions: foods})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := ImportWorkspace(backup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSQLiteRestorer(db, clock).ApplyWorkspace(ctx, "restore", 0, "curated-source", envelope); err != nil {
		t.Fatal(err)
	}
	replayed, err := starter.SaveRecipe(ctx, db, clock, "restore", "crispy-tofu-bowls", 1)
	if err != nil || replayed.ID == original.ID || replayed.CuratedSource == nil || *replayed.CuratedSource != *original.CuratedSource {
		t.Fatalf("restored copy lost its source or was duplicated: %+v %v", replayed, err)
	}
	items, err := recipe.NewSQLiteRepository(db, clock).List(ctx, "restore")
	if err != nil || len(items) != 1 || items[0].ID != replayed.ID {
		t.Fatalf("save after restore created more than one copy: %+v %v", items, err)
	}
	for _, ingredient := range replayed.Ingredients {
		if _, err := catalog.NewSQLiteRepository(db, clock).Get(ctx, ingredient.CatalogRevisionID, "restore", ingredient.CatalogRevision); err != nil {
			t.Fatalf("restored recipe lost its food evidence for %s: %v", ingredient.Name, err)
		}
	}
}
