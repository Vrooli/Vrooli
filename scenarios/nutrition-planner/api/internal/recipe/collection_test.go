package recipe

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestArchiveKeepsPinnedContentAndTimestamps(t *testing.T) {
	ctx := context.Background()
	service := NewService(repo(t))
	first, err := service.Create(ctx, CreateInput{WorkspaceID: "home", Name: "Original soup"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Update(ctx, UpdateInput{WorkspaceID: "home", ID: first.ID, ExpectedRevision: first.Revision, Name: "Updated soup"})
	if err != nil {
		t.Fatal(err)
	}
	input := ArchiveInput{WorkspaceID: "home", ID: first.ID, ExpectedRevision: first.Revision, Archived: true}
	if _, err := service.SetArchived(ctx, input); !errors.As(err, new(ErrConflict)) {
		t.Fatalf("stale archive: %v", err)
	}
	input.ExpectedRevision = second.Revision
	for range 2 {
		archived, err := service.SetArchived(ctx, input)
		if err != nil || !archived.Archived || archived.Revision != second.Revision || !archived.UpdatedAt.Equal(second.UpdatedAt) {
			t.Fatalf("archive changed current revision: %+v %v", archived, err)
		}
	}
	pinned, err := service.GetRevision(ctx, first.ID, "home", first.Revision)
	if err != nil || !pinned.Archived || pinned.Name != first.Name || !pinned.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("archived pin changed: %+v %v", pinned, err)
	}
	input.Archived = false
	restored, err := service.SetArchived(ctx, input)
	if err != nil || restored.Archived || restored.Revision != second.Revision || restored.Status != second.Status {
		t.Fatalf("restore did not recover prior collection entry: %+v %v", restored, err)
	}
}

func TestFavoriteAndAdaptationAreSeparateFromRecipeRevision(t *testing.T) {
	ctx := context.Background()
	service := NewService(repo(t))
	source, err := service.Create(ctx, CreateInput{
		WorkspaceID: "home", Name: "Soup", OriginalText: "Source kept verbatim", SourceURL: "https://example.test/soup", SourceType: "web",
		CanonicalYield: "2", Ingredients: []Ingredient{{ID: "lentils", Name: "Lentils", Amount: "180", Unit: "g"}},
		MealSlots: []string{"dinner"}, Methods: []Method{{ID: "pan", Name: "Stovetop", Steps: []MethodStep{{ID: "cook", Instruction: "Cook through."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetFavorite(ctx, "other", source.ID, true); !errors.As(err, new(ErrNotFound)) {
		t.Fatalf("cross-workspace favorite: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := service.SetFavorite(ctx, "home", source.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	current, err := service.GetRevision(ctx, source.ID, "home", 1)
	if err != nil || !current.Favorite || current.Revision != 1 || !current.UpdatedAt.Equal(source.UpdatedAt) {
		t.Fatalf("favorite changed immutable identity: %+v %v", current, err)
	}
	origin := Origin{RecipeID: source.ID, Revision: 1}
	if _, err := service.ForkDraft(ctx, "other", origin, "Adapted soup", "fork"); !errors.As(err, new(ErrNotFound)) {
		t.Fatalf("cross-workspace adaptation: %v", err)
	}
	draft, err := service.ForkDraft(ctx, "home", origin, "Adapted soup", "fork")
	if err != nil {
		t.Fatal(err)
	}
	if draft.ID == source.ID || draft.Revision != 0 || draft.Favorite || draft.AdaptedFrom != origin || draft.OriginalText != source.OriginalText ||
		!reflect.DeepEqual(draft.Methods, current.Methods) || !reflect.DeepEqual(draft.Ingredients, current.Ingredients) {
		t.Fatalf("adaptation lost provenance or copied personal state: %+v", draft)
	}
	replay, err := service.ForkDraft(ctx, "home", origin, "Adapted soup", "fork")
	if err != nil || replay.ID != draft.ID || replay.AdaptedFrom != origin {
		t.Fatalf("fork replay did not resolve the same draft: %+v %v", replay, err)
	}
	if _, err := service.ForkDraft(ctx, "home", origin, "Different name", "fork"); !errors.As(err, new(ErrIdempotencyConflict)) {
		t.Fatalf("fork allowed different request to reuse receipt: %v", err)
	}
	items, err := service.List(ctx, "home")
	if err != nil || len(items) != 2 {
		t.Fatalf("expected source and one draft: %+v %v", items, err)
	}
}
