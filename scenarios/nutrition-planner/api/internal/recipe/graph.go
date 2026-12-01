package recipe

import (
	"fmt"

	"nutrition-planner/internal/decimalx"
)

type (
	Method struct {
		ID, Name, PreparationMode              string
		RequiredAppliances, RequiredCookware   []string
		RequiredTools, RequiredDeviceFunctions []string
		Steps                                  []MethodStep
		Batchable                              bool
		ReheatMinutes                          *int32
		MaxBatchServings                       string           `json:",omitempty"`
		Composition                            *MealComposition `json:",omitempty"`
	}
	MethodStep struct {
		ID, Instruction, Title        string
		DependsOn, Inputs, Outputs    []string
		Equipment, Settings           []string
		AllocationCount               int
		Allocations                   []IngredientAllocation
		ActiveMinutes, PassiveMinutes *int32
	}
	IngredientAllocation struct {
		IngredientID, Amount string
	}
)

type GraphError struct{ Path, Reason string }

func (e GraphError) Error() string { return e.Path + ": " + e.Reason }

// ValidateMethod rejects ambiguous execution graphs before they can reach planning.
// Inputs may refer to the canonical ingredient/component namespace supplied by the
// caller; outputs must be unique within a method and dependencies must point back.
func ValidateMethod(m Method, available map[string]bool) error {
	if m.PreparationMode != "" && m.PreparationMode != "cooking" && m.PreparationMode != "assembly" && m.PreparationMode != "ready_to_eat" {
		return GraphError{"preparation_mode", "must be cooking, assembly, or ready_to_eat"}
	}
	if m.MaxBatchServings != "" {
		limit, err := decimalx.Parse(m.MaxBatchServings)
		sign, compareErr := decimalx.Compare(limit, decimalx.KnownInt(0))
		if err != nil || compareErr != nil || sign <= 0 {
			return GraphError{"max_batch_servings", "must be a positive serving count"}
		}
	}
	for path, values := range map[string][]string{
		"required_appliances":       m.RequiredAppliances,
		"required_cookware":         m.RequiredCookware,
		"required_tools":            m.RequiredTools,
		"required_device_functions": m.RequiredDeviceFunctions,
	} {
		seenRequirements := map[string]bool{}
		for _, value := range values {
			if value == "" {
				return GraphError{path, "must contain explicit non-empty IDs"}
			}
			if seenRequirements[value] {
				return GraphError{path, "contains a duplicate ID"}
			}
			seenRequirements[value] = true
		}
	}
	seen := map[string]bool{}
	produced := map[string]bool{}
	for i, step := range m.Steps {
		if step.ID == "" {
			return GraphError{fmt.Sprintf("steps[%d].id", i), "must not be empty"}
		}
		if seen[step.ID] {
			return GraphError{fmt.Sprintf("steps[%d].id", i), "duplicate step id"}
		}
		seen[step.ID] = true
		for _, dep := range step.DependsOn {
			if dep == step.ID {
				return GraphError{fmt.Sprintf("steps[%d].depends_on", i), "self-dependency"}
			}
			found := false
			for j := 0; j < i; j++ {
				if m.Steps[j].ID == dep {
					found = true
				}
			}
			if !found {
				for j := i + 1; j < len(m.Steps); j++ {
					for _, laterDep := range m.Steps[j].DependsOn {
						if laterDep == step.ID && m.Steps[j].ID == dep {
							return GraphError{fmt.Sprintf("steps[%d].depends_on", i), "cycle detected"}
						}
					}
				}
				return GraphError{fmt.Sprintf("steps[%d].depends_on", i), "dependency must reference an earlier step"}
			}
		}
		if step.AllocationCount > 1 {
			return GraphError{fmt.Sprintf("steps[%d].allocation_count", i), "one ingredient use cannot be split across multiple allocations"}
		}
		seenAllocations := map[string]bool{}
		for j, allocation := range step.Allocations {
			path := fmt.Sprintf("steps[%d].allocations[%d]", i, j)
			if !available[allocation.IngredientID] {
				return GraphError{path, "allocation must reference a recipe ingredient"}
			}
			if seenAllocations[allocation.IngredientID] {
				return GraphError{path, "duplicate allocation in one step"}
			}
			seenAllocations[allocation.IngredientID] = true
			amount, err := decimalx.Parse(allocation.Amount)
			if err != nil || amount.IsUnknown() {
				return GraphError{path, "allocation amount must be a positive decimal in the ingredient unit"}
			}
			sign, _ := decimalx.Compare(amount, decimalx.KnownInt(0))
			if sign <= 0 {
				return GraphError{path, "allocation amount must be a positive decimal in the ingredient unit"}
			}
		}
		for _, input := range step.Inputs {
			if !available[input] && !produced[input] {
				return GraphError{fmt.Sprintf("steps[%d].inputs", i), "dangling component reference: " + input}
			}
		}
		for _, output := range step.Outputs {
			if produced[output] {
				return GraphError{fmt.Sprintf("steps[%d].outputs", i), "duplicate output: " + output}
			}
			produced[output] = true
		}
	}
	return nil
}

// FitsOneRun compares a requested yield with a method's reviewed capacity.
// Older batch methods can use their recipe's canonical yield as the fallback.
func (m Method) FitsOneRun(amount decimalx.Decimal, canonicalYield string) bool {
	limit := m.MaxBatchServings
	if limit == "" {
		limit = canonicalYield
	}
	maximum, err := decimalx.Parse(limit)
	sign, signErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	comparison, compareErr := decimalx.Compare(amount, maximum)
	return err == nil && signErr == nil && sign > 0 && compareErr == nil && comparison <= 0
}

// validateRecipeMethods checks allocation quantities against the canonical use.
func validateRecipeMethods(methods []Method, ingredients []Ingredient) error {
	available := ingredientIDs(ingredients)
	quantities := make(map[string]decimalx.Decimal, len(ingredients))
	for _, ingredient := range ingredients {
		amount, _ := decimalx.Parse(ingredient.Amount)
		quantities[ingredient.ID] = amount
	}
	for _, method := range methods {
		if err := ValidateMethod(method, available); err != nil {
			return err
		}
		allocated := make(map[string]decimalx.Decimal)
		for _, step := range method.Steps {
			for _, allocation := range step.Allocations {
				id := allocation.IngredientID
				amount, _ := decimalx.Parse(allocation.Amount)
				if prior, exists := allocated[id]; exists {
					amount, _ = decimalx.Add(prior, amount)
				}
				allocated[id] = amount
				if comparison, err := decimalx.Compare(amount, quantities[id]); err == nil && comparison > 0 {
					return GraphError{"steps.allocations", fmt.Sprintf("allocated amount for %q exceeds the recipe ingredient amount", id)}
				}
			}
		}
	}
	return nil
}
