package recipe

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
)

func TestAdaptationReassessesChangedIngredientsAtPublication(t *testing.T) {
	ctx := context.Background()
	store := repo(t).(*sqliteRepository)
	if _, err := store.db.ExecContext(ctx, catalog.Schema()); err != nil {
		t.Fatal(err)
	}
	foods := catalog.NewSQLiteRepository(store.db, store.clock)
	saveFood := func(name string, evidence eligibility.EvidenceState) catalog.Revision {
		t.Helper()
		saved, err := foods.Create(ctx, catalog.Revision{
			WorkspaceID: "home", ConceptID: name, Name: name, ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
			AllergenEvidence: map[string]string{"soy": string(evidence)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	beans := saveFood("Beans", eligibility.DeclaredAbsent)
	tofu := saveFood("Tofu", eligibility.DeclaredPresent)
	originalIngredients := []Ingredient{
		{ID: "protein", Name: beans.Name, Amount: "200", Unit: "g", CatalogRevisionID: beans.ID, CatalogRevision: beans.Revision},
	}
	service := NewService(store)
	source, err := service.Create(ctx, CreateInput{
		WorkspaceID: "home", Name: "Bean bowl", CanonicalYield: "2", Ingredients: originalIngredients,
		AllergenEvidence: beans.AllergenEvidence,
		Methods:          []Method{{ID: "eat", PreparationMode: "ready_to_eat"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	origin := Origin{RecipeID: source.ID, Revision: source.Revision}
	draft, err := service.ForkDraft(ctx, "home", origin, "Tofu bowl", "adapt")
	if err != nil {
		t.Fatal(err)
	}
	in := UpdateInput{
		WorkspaceID: "home", ID: draft.ID, Name: draft.Name, CanonicalYield: draft.CanonicalYield,
		DraftUpdatedAt: &draft.UpdatedAt, Methods: draft.Methods, AllergenEvidence: draft.AllergenEvidence,
		Ingredients: []Ingredient{{ID: "protein", Name: tofu.Name, Unit: "g", CatalogRevisionID: tofu.ID, CatalogRevision: tofu.Revision}},
	}
	// Incomplete substitutions can remain private drafts.
	draft, err = service.Update(ctx, in)
	if err != nil || draft.Revision != 0 {
		t.Fatalf("save incomplete draft: %+v, %v", draft, err)
	}
	in.PublishDraft, in.DraftUpdatedAt = true, &draft.UpdatedAt
	if _, err := service.Update(ctx, in); !errors.As(err, new(ErrInvalid)) {
		t.Fatalf("publish unquantified substitution: %v", err)
	}
	in.Ingredients[0].Amount = "160"
	adapted, err := service.Update(ctx, in)
	if err != nil || adapted.Revision != 1 || adapted.AdaptedFrom != origin || !maps.Equal(adapted.AllergenEvidence, tofu.AllergenEvidence) {
		t.Fatalf("publish reassessed substitution: %+v, %v", adapted, err)
	}
	in.ExpectedRevision, in.PublishDraft = adapted.Revision, false
	in.Ingredients[0] = Ingredient{ID: "protein", Name: "Unlabeled protein", Amount: "160", Unit: "g"}
	unknown, err := service.Update(ctx, in)
	if err != nil || len(unknown.AllergenEvidence) != 0 {
		t.Fatalf("unlinked substitution must not inherit evidence: %+v, %v", unknown, err)
	}
	historical, err := service.GetRevision(ctx, source.ID, "home", source.Revision)
	if err != nil || !maps.Equal(historical.AllergenEvidence, beans.AllergenEvidence) ||
		len(historical.Ingredients) != 1 || historical.Ingredients[0] != originalIngredients[0] {
		t.Fatalf("source changed after adapting: %+v, %v", historical, err)
	}
}

func TestOldAdaptationsProjectEvidenceWithoutRewritingHistory(t *testing.T) {
	ctx := context.Background()
	store := repo(t).(*sqliteRepository)
	if _, err := store.db.ExecContext(ctx, catalog.Schema()); err != nil {
		t.Fatal(err)
	}
	foods := catalog.NewSQLiteRepository(store.db, store.clock)
	saveFood := func(name string, evidence eligibility.EvidenceState) catalog.Revision {
		t.Helper()
		food, err := foods.Create(ctx, catalog.Revision{
			WorkspaceID: "home", ConceptID: name, Name: name, ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
			AllergenEvidence: map[string]string{"soy": string(evidence)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return food
	}
	beans := saveFood("Beans", eligibility.DeclaredAbsent)
	tofu := saveFood("Tofu", eligibility.DeclaredPresent)
	beanLine := Ingredient{ID: "protein", Name: beans.Name, Amount: "200", Unit: "g", CatalogRevisionID: beans.ID, CatalogRevision: beans.Revision}
	source, err := store.Create(ctx, Recipe{
		WorkspaceID: "home", Name: "Verified bowl", Status: "ready", CanonicalYield: "2", Ingredients: []Ingredient{beanLine},
		OriginalText: "Original source remains immutable.", AllergenEvidence: beans.AllergenEvidence,
	})
	if err != nil {
		t.Fatal(err)
	}
	plant := func(source Recipe, name string, lines ...Ingredient) Recipe {
		t.Helper()
		fork, err := store.ForkDraft(ctx, "home", Origin{source.ID, source.Revision}, name, name)
		if err != nil {
			t.Fatal(err)
		}
		ingredients, err := json.Marshal(lines)
		if err != nil {
			t.Fatal(err)
		}
		// Before this fix a published fork copied its source recipe's allergen declaration.
		if _, err := store.db.ExecContext(ctx, `UPDATE recipe_revisions SET revision=1,status='ready',ingredients_json=?,allergen_evidence_json=?
			WHERE recipe_id=? AND revision=0`, ingredients, `{"soy":"declared-absent-within-scope"}`, fork.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.ExecContext(ctx, `UPDATE recipes SET current_revision=1 WHERE id=?`, fork.ID); err != nil {
			t.Fatal(err)
		}
		fork.Revision = 1
		return fork
	}
	tofuLine := Ingredient{ID: "protein", Name: tofu.Name, Amount: "160", Unit: "g", CatalogRevisionID: tofu.ID, CatalogRevision: tofu.Revision}
	adapted := plant(source, "Old tofu bowl", tofuLine)
	inherited := plant(adapted, "Copy of old tofu bowl", tofuLine)
	renamed := beanLine
	renamed.Name = "Tofu"
	stalePin := plant(source, "Old text-only substitution", renamed)
	addition := beanLine
	addition.ID = "side"
	furtherAdapted := plant(stalePin, "Another substitution after the stale pin", renamed, addition)
	unchanged := plant(source, "Unchanged adaptation", beanLine)
	want := map[string]string{source.ID: string(eligibility.DeclaredAbsent), unchanged.ID: string(eligibility.DeclaredAbsent),
		adapted.ID: string(eligibility.DeclaredPresent), inherited.ID: string(eligibility.DeclaredPresent), stalePin.ID: "",
		furtherAdapted.ID: string(eligibility.Unknown)}
	for id, state := range want {
		current, err := store.Get(ctx, id, "home")
		if err != nil || current.AllergenEvidence["soy"] != state || current.OriginalText != source.OriginalText {
			t.Fatalf("current recipe %s: %+v (%v), want soy %q", id, current, err, state)
		}
		pinned, err := store.GetRevision(ctx, id, "home", 1)
		if err != nil || !maps.Equal(pinned.AllergenEvidence, current.AllergenEvidence) || pinned.UpdatedAt != current.UpdatedAt {
			t.Fatalf("pinned recipe %s: %+v (%v), current %+v", id, pinned, err, current)
		}
	}
	list, err := store.List(ctx, "home")
	if err != nil || len(list) != len(want) {
		t.Fatalf("list: %+v (%v)", list, err)
	}
	for _, item := range list {
		if item.AllergenEvidence["soy"] != want[item.ID] {
			t.Fatalf("listed recipe %q with evidence %v, want %s", item.Name, item.AllergenEvidence, want[item.ID])
		}
	}
	updated, err := store.Update(ctx, UpdateInput{
		WorkspaceID: "home", ID: adapted.ID, ExpectedRevision: 1, Name: "Current tofu bowl",
		Ingredients: []Ingredient{tofuLine}, AllergenEvidence: beans.AllergenEvidence,
	})
	if err != nil || updated.Revision != 2 || updated.AllergenEvidence["soy"] != string(eligibility.DeclaredPresent) {
		t.Fatalf("new revision of old fork: %+v (%v)", updated, err)
	}
	old, err := store.GetRevision(ctx, adapted.ID, "home", 1)
	if err != nil || old.AllergenEvidence["soy"] != string(eligibility.DeclaredPresent) || old.Name != adapted.Name {
		t.Fatalf("non-current revision lost its effective evidence: %+v (%v)", old, err)
	}
	var persisted string
	if err := store.db.QueryRowContext(ctx, `SELECT allergen_evidence_json FROM recipe_revisions WHERE recipe_id=? AND revision=1`,
		adapted.ID).Scan(&persisted); err != nil || persisted != `{"soy":"declared-absent-within-scope"}` {
		t.Fatalf("projection rewrote stored history: %s (%v)", persisted, err)
	}
}
