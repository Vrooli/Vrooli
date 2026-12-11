package portability

import (
	"reflect"
	"strings"
	"testing"

	"nutrition-planner/internal/recipe"
)

func TestValidatePortableCompositions(t *testing.T) {
	if err := validatePortableCompositions(nil); err != nil {
		t.Fatalf("empty recipe history rejected: %v", err)
	}

	ordinary := Recipe{
		ID: "ordinary", Revision: 3, Name: "Soup",
		Methods: []recipe.Method{{ID: "heat", PreparationMode: "cooking"}},
	}
	if err := validatePortableCompositions(map[string][]Recipe{"ordinary": {ordinary}}); err != nil {
		t.Fatalf("ordinary portable recipe rejected: %v", err)
	}

	composed := Recipe{
		ID: "bowl", Revision: 2, Name: "Grain bowl", SourceType: "composition", CanonicalYield: "1",
		Methods: []recipe.Method{{ID: "assemble", Composition: &recipe.MealComposition{
			Family: "grain_bowl", AssemblyInstruction: "Serve together.", Choices: []recipe.ComponentChoice{
				{Slot: "protein", Source: recipe.Origin{RecipeID: "missing", Revision: 1}, MethodID: "cook", Servings: "1"},
				{Slot: "grain", Source: recipe.Origin{RecipeID: "rice", Revision: 1}, MethodID: "ready", Servings: "1"},
				{Slot: "vegetable", Source: recipe.Origin{RecipeID: "greens", Revision: 1}, MethodID: "ready", Servings: "1"},
			},
		}}},
	}
	err := validatePortableCompositions(map[string][]Recipe{"bowl": {composed}})
	if err == nil || !strings.Contains(err.Error(), `recipe "bowl" revision 2`) || !strings.Contains(err.Error(), "pinned component revision is unavailable") {
		t.Fatalf("missing pinned source error = %v", err)
	}
}

func TestRecipeDomainSnapshotCopiesCompositionRelevantFields(t *testing.T) {
	item := Recipe{
		ID: "meal", Revision: 4, Name: "Meal", SourceType: "composition", CanonicalYield: "2", ServingUnit: "servings",
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "200", Unit: "g"}},
		Groups:      []string{"vegan"}, RequiredAppliances: []string{"stove"}, AllergenEvidence: map[string]string{"milk": "declared_absent"},
		Methods: []recipe.Method{{ID: "assemble", Composition: &recipe.MealComposition{Family: "component"}}},
	}
	want := recipe.Recipe{
		ID: item.ID, Revision: item.Revision, Name: item.Name, SourceType: item.SourceType,
		CanonicalYield: item.CanonicalYield, ServingUnit: item.ServingUnit, Methods: item.Methods,
		Ingredients: item.Ingredients, Groups: item.Groups, RequiredAppliances: item.RequiredAppliances,
		AllergenEvidence: item.AllergenEvidence,
	}
	if got := recipeDomainSnapshot(item); !reflect.DeepEqual(got, want) {
		t.Fatalf("domain snapshot = %#v, want %#v", got, want)
	}
}

func TestRemapCompositionPinsRemapsRevisionsThenRecipeIDsWithoutMutatingInput(t *testing.T) {
	plain := Recipe{ID: "plain", Methods: []recipe.Method{{ID: "cook"}}}
	if got := remapCompositionPins(plain, map[string]string{"plain": "copy"}, nil); !reflect.DeepEqual(got, plain) {
		t.Fatalf("ordinary recipe changed during pin remap: %#v", got)
	}

	item := Recipe{ID: "bowl", Methods: []recipe.Method{
		{ID: "cook"},
		{ID: "assemble", Composition: &recipe.MealComposition{Choices: []recipe.ComponentChoice{
			{Source: recipe.Origin{RecipeID: "source", Revision: 1}},
			{Source: recipe.Origin{RecipeID: "other", Revision: 5}},
			{Source: recipe.Origin{RecipeID: "unchanged", Revision: 2}},
		}}},
	}}
	revisions := map[recipe.Origin]recipe.Origin{
		{RecipeID: "source", Revision: 1}: {RecipeID: "revision-copy", Revision: 7},
	}
	ids := map[string]string{"revision-copy": "workspace-copy", "other": "other-copy"}
	got := remapCompositionPins(item, ids, revisions)
	wantSources := []recipe.Origin{
		{RecipeID: "workspace-copy", Revision: 7},
		{RecipeID: "other-copy", Revision: 5},
		{RecipeID: "unchanged", Revision: 2},
	}
	for i, want := range wantSources {
		if got.Methods[1].Composition.Choices[i].Source != want {
			t.Errorf("choice %d source = %+v, want %+v", i, got.Methods[1].Composition.Choices[i].Source, want)
		}
	}
	if item.Methods[1].Composition.Choices[0].Source != (recipe.Origin{RecipeID: "source", Revision: 1}) {
		t.Fatal("remapping mutated the input composition")
	}
	if item.Methods[0].Composition != nil || got.Methods[0].Composition != nil {
		t.Fatal("ordinary method gained a composition during remapping")
	}
}
