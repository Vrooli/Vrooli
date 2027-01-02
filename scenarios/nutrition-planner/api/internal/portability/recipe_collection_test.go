package portability

import (
	"context"
	"testing"

	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/recipe"
)

func TestWorkspaceBackupRestoresRecipeCollectionStateAndRemapsAdaptationOrigin(t *testing.T) {
	db := restoreDB(t)
	ctx := context.Background()
	clock := schedule.System()
	if _, err := db.Exec(`INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at) VALUES('other','Other','actor',0,'now','now')`); err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	source, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "w1", Name: "Soup", OriginalText: "Exact source"})
	if err != nil {
		t.Fatal(err)
	}
	if err := recipes.SetFavorite(ctx, "w1", source.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := recipes.SetArchived(ctx, recipe.ArchiveInput{WorkspaceID: "w1", ID: source.ID, ExpectedRevision: source.Revision, Archived: true}); err != nil {
		t.Fatal(err)
	}
	origin := recipe.Origin{RecipeID: source.ID, Revision: 1}
	draft, err := recipes.ForkDraft(ctx, "w1", origin, "Adapted soup", "fork-key")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := recipes.List(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	content, err := Workspace(WorkspaceSnapshot{ID: "w1", Recipes: saved})
	if err != nil {
		t.Fatal(err)
	}
	backup, err := ImportWorkspace(content)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSQLiteRestorer(db, clock).ApplyWorkspace(ctx, "other", 0, "restore", backup); err != nil {
		t.Fatal(err)
	}
	items, err := recipes.List(ctx, "other")
	if err != nil || len(items) != 2 {
		t.Fatalf("restored recipes %+v: %v", items, err)
	}
	var privateSource, privateDraft recipe.Recipe
	for _, item := range items {
		if item.Revision == 0 {
			privateDraft = item
		} else {
			privateSource = item
		}
	}
	if privateSource.ID == source.ID || !privateSource.Favorite || !privateSource.Archived || privateDraft.ID == draft.ID || privateDraft.Favorite || privateDraft.Archived ||
		privateDraft.AdaptedFrom != (recipe.Origin{RecipeID: privateSource.ID, Revision: 1}) || privateDraft.OriginalText != source.OriginalText {
		t.Fatalf("restored source or draft provenance is incorrect: %+v %+v", privateSource, privateDraft)
	}
}
