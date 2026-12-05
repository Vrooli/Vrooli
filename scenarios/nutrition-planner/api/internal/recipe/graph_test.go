package recipe

import "testing"

func TestMethodGraphRejectsNegativeFixtures(t *testing.T) {
	cases := []struct {
		name   string
		method Method
		reason string
	}{
		{"self-dependency", Method{Steps: []MethodStep{{ID: "a", DependsOn: []string{"a"}}}}, "self-dependency"},
		{"cycle", Method{Steps: []MethodStep{{ID: "a", DependsOn: []string{"b"}}, {ID: "b", DependsOn: []string{"a"}}}}, "cycle"},
		{"forward-dependency", Method{Steps: []MethodStep{{ID: "a", DependsOn: []string{"b"}}, {ID: "b"}}}, "earlier step"},
		{"missing-output", Method{Steps: []MethodStep{{ID: "a", Inputs: []string{"missing"}}}}, "dangling"},
		{"over-split", Method{Steps: []MethodStep{{ID: "a", AllocationCount: 2}}}, "split"},
		{"duplicate-output", Method{Steps: []MethodStep{{ID: "a", Outputs: []string{"x"}}, {ID: "b", Outputs: []string{"x"}}}}, "duplicate output"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateMethod(tc.method, map[string]bool{"ingredient": true}); err == nil || !contains(err.Error(), tc.reason) {
				t.Fatalf("error=%v, want %q", err, tc.reason)
			}
		})
	}
}

func contains(value, want string) bool {
	for i := 0; i+len(want) <= len(value); i++ {
		if value[i:i+len(want)] == want {
			return true
		}
	}
	return false
}

func TestSplitAllocationsResolveBranchesWithoutDuplicatingTheIngredient(t *testing.T) {
	item := Recipe{CanonicalYield: "3", Ingredients: []Ingredient{{ID: "oil", Name: "Olive oil", Amount: "30", Unit: "g"}}}
	method := Method{Steps: []MethodStep{
		{ID: "base", Title: "Build the base", Outputs: []string{"vegetable-base"}, Allocations: []IngredientAllocation{{IngredientID: "oil", Amount: "20"}}},
		{ID: "garnish", Outputs: []string{"herb-garnish"}},
		{ID: "combine", Inputs: []string{"vegetable-base", "herb-garnish", "oil"}, Allocations: []IngredientAllocation{{IngredientID: "oil", Amount: "10"}}},
	}}
	if err := validateRecipeMethods([]Method{method}, item.Ingredients); err != nil {
		t.Fatal(err)
	}
	steps := ProjectMethod(item, method, "2")
	if steps[0].Inputs[0].Amount != "13.333333" || !steps[0].Inputs[0].Split ||
		steps[2].Stage != 1 || len(steps[2].Prerequisites) != 2 || steps[2].Inputs[0].Producer != 1 || steps[2].Inputs[2].Amount != "6.666666" {
		t.Fatalf("incorrect branch and split projection: %#v", steps)
	}
	method.Steps[2].Allocations[0].Amount = "11"
	if err := validateRecipeMethods([]Method{method}, item.Ingredients); err == nil || !contains(err.Error(), "exceeds") {
		t.Fatalf("overallocated amount rejected incorrectly: %v", err)
	}
}
