package recipe

import (
	"testing"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
)

func TestCompositionSnapshotMustMatchPinnedComponentExpansion(t *testing.T) {
	sources := map[string]Recipe{
		"protein":   {ID: "protein", Revision: 2, Name: "Tofu", CanonicalYield: "2", Ingredients: []Ingredient{{ID: "tofu", Name: "Tofu", Amount: "200", Unit: "g"}}, Groups: []string{"vegan"}, Methods: []Method{{ID: "pan", PreparationMode: "cooking", Steps: []MethodStep{{ID: "cook", Instruction: "Warm tofu."}}}}},
		"grain":     {ID: "grain", Revision: 1, Name: "Rice", CanonicalYield: "2", Ingredients: []Ingredient{{ID: "rice", Name: "Rice", Amount: "100", Unit: "g"}}, Groups: []string{"gluten_free"}, Methods: []Method{{ID: assembledMethodID, PreparationMode: "ready_to_eat"}}},
		"vegetable": {ID: "vegetable", Revision: 1, Name: "Greens", CanonicalYield: "2", Ingredients: []Ingredient{{ID: "greens", Name: "Greens", Amount: "50", Unit: "g"}}, Methods: []Method{{ID: assembledMethodID, PreparationMode: "ready_to_eat"}}},
	}
	composition := MealComposition{Family: "grain_bowl", AssemblyInstruction: "Serve together.", Choices: []ComponentChoice{
		{Slot: "protein", Source: Origin{RecipeID: "protein", Revision: 2}, MethodID: "pan", Servings: "1"},
		{Slot: "grain", Source: Origin{RecipeID: "grain", Revision: 1}, MethodID: assembledMethodID, Servings: "1"},
		{Slot: "vegetable", Source: Origin{RecipeID: "vegetable", Revision: 1}, MethodID: assembledMethodID, Servings: "1"},
	}}
	resolve := func(pin Origin) (Recipe, error) { return sources[pin.RecipeID], nil }
	expansion, err := compileComposition(composition, decimalx.KnownInt(1), resolve)
	if err != nil {
		t.Fatal(err)
	}
	item := Recipe{SourceType: "composition", CanonicalYield: "1", Methods: []Method{expansion.method}, Ingredients: expansion.ingredients,
		Groups: expansion.groups, AllergenEvidence: expansion.allergens()}
	if err := ValidateCompositionSnapshot(item, resolve); err != nil {
		t.Fatalf("matching pinned expansion rejected: %v", err)
	}
	tampered := item
	tampered.Ingredients = append([]Ingredient(nil), item.Ingredients...)
	tampered.Ingredients[0].Amount = "999"
	if err := ValidateCompositionSnapshot(tampered, resolve); err == nil {
		t.Fatal("modified materialized ingredient escaped snapshot validation")
	}
	tampered = item
	tampered.SourceType = "manual"
	if err := ValidateCompositionSnapshot(tampered, resolve); err == nil {
		t.Fatal("a composed method with a noncomposition source type was accepted")
	}
	if err := ValidateCompositionSnapshot(Recipe{SourceType: "manual", Methods: []Method{{ID: "ordinary"}}}, resolve); err != nil {
		t.Fatalf("ordinary recipe without materialized composition rejected: %v", err)
	}
}

func TestInheritCompositionRetainsOnlyUnchangedMaterialization(t *testing.T) {
	composition := &MealComposition{Family: "component", AssemblyInstruction: "Combine.", Choices: []ComponentChoice{
		{Slot: "base", Source: Origin{RecipeID: "base", Revision: 1}, MethodID: "assemble", Servings: "1"},
		{Slot: "addition", Source: Origin{RecipeID: "addition", Revision: 1}, MethodID: "assemble", Servings: "1"},
	}}
	current := Recipe{SourceType: "composition", CanonicalYield: "2", ServingUnit: "servings", Methods: []Method{{ID: "assemble", Composition: composition}},
		Ingredients: []Ingredient{{ID: "rice", Amount: "200", Unit: "g"}}, Groups: []string{"vegan"}, RequiredAppliances: []string{"stove"}, AllergenEvidence: map[string]string{"milk": string(eligibility.DeclaredAbsent), "peanut": string(eligibility.DeclaredPresent)}}
	unchanged := current
	unchanged.Methods = []Method{{ID: "assemble"}}
	unchanged.Methods[0].Composition = nil
	unchanged.AllergenEvidence = map[string]string{"milk": string(eligibility.DeclaredAbsent), "peanut": string(eligibility.DeclaredPresent)}
	inheritComposition(current, &unchanged)
	if unchanged.SourceType != "composition" || unchanged.Methods[0].Composition == nil {
		t.Fatalf("unchanged assembly lost its source pin: %+v", unchanged)
	}
	changed := current
	changed.Methods = []Method{{ID: "assemble", Steps: []MethodStep{{ID: "step", Instruction: "Stir differently."}}}}
	changed.AllergenEvidence = map[string]string{"milk": string(eligibility.DeclaredAbsent), "peanut": string(eligibility.DeclaredPresent)}
	inheritComposition(current, &changed)
	if changed.SourceType != "manual" || changed.Methods[0].Composition != nil {
		t.Fatalf("edited materialization retained a stale composition pin: %+v", changed)
	}
	if _, ok := changed.AllergenEvidence["milk"]; ok || changed.AllergenEvidence["peanut"] != string(eligibility.DeclaredPresent) {
		t.Fatalf("stale derived allergen absence was not removed while preserving explicit presence: %+v", changed.AllergenEvidence)
	}
}
