package recipe

import (
	"fmt"
	"strings"
	"testing"

	"nutrition-planner/internal/decimalx"
)

// [REQ:REV-003]
func TestCompositionRejectsCyclicAndTooDeepSourceGraphs(t *testing.T) {
	leaf := func(id string) Recipe {
		return Recipe{
			ID: id, Revision: 1, Name: id, CanonicalYield: "1",
			Ingredients: []Ingredient{{ID: id, Name: id, Amount: "10", Unit: "g"}},
			Methods:     []Method{{ID: assembledMethodID, PreparationMode: "ready_to_eat"}},
		}
	}
	component := func(base, addition string) MealComposition {
		return MealComposition{
			Family: "component", AssemblyInstruction: "Combine and serve.",
			Choices: []ComponentChoice{
				{Slot: "base", Source: Origin{base, 1}, MethodID: assembledMethodID, Servings: "1"},
				{Slot: "addition", Source: Origin{addition, 1}, MethodID: assembledMethodID, Servings: "1"},
			},
		}
	}
	withComposition := func(id, base, addition string) Recipe {
		item := leaf(id)
		composition := component(base, addition)
		item.Methods[0].Composition = &composition
		return item
	}
	scale := decimalx.KnownInt(1)
	sources := map[string]Recipe{
		"a":    withComposition("a", "b", "side"),
		"b":    withComposition("b", "a", "side"),
		"side": leaf("side"),
	}
	lookup := func(pin Origin) (Recipe, error) {
		item, ok := sources[pin.RecipeID]
		if !ok {
			return Recipe{}, ErrNotFound{pin.RecipeID}
		}
		return item, nil
	}
	if _, err := compileComposition(component("a", "side"), scale, lookup); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle result: %v", err)
	}
	for i := range maxComponentDepth {
		id := fmt.Sprintf("part-%d", i)
		sources[id] = withComposition(id, fmt.Sprintf("part-%d", i+1), "side")
	}
	sources[fmt.Sprintf("part-%d", maxComponentDepth)] = leaf("deep")
	if _, err := compileComposition(component("part-0", "side"), scale, lookup); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Fatalf("depth result: %v", err)
	}
}

func TestCompositionAccumulatesIndependentUsesBeforeDecimalSerialization(t *testing.T) {
	sources := map[string]Recipe{}
	var choices []ComponentChoice
	for _, slot := range familySlots["grain_bowl"] {
		sources[slot] = Recipe{
			ID: slot, Revision: 1, Name: slot, CanonicalYield: "3",
			Ingredients: []Ingredient{{ID: "shared-ingredient", Name: "Shared ingredient", Amount: "1", Unit: "g"}},
			Methods:     []Method{{ID: "serve", PreparationMode: "ready_to_eat"}},
		}
		choices = append(choices, ComponentChoice{Slot: slot, Source: Origin{slot, 1}, MethodID: "serve", Servings: "1"})
	}
	composition := MealComposition{Family: "grain_bowl", Choices: choices, AssemblyInstruction: "Serve."}
	expanded, err := compileComposition(composition, decimalx.KnownInt(1), func(pin Origin) (Recipe, error) {
		return sources[pin.RecipeID], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(expanded.ingredients) != 1 || expanded.ingredients[0].Amount != "1" {
		t.Fatalf("three independent thirds should sum to one gram: %v", expanded.ingredients)
	}
}
