package recipe

import (
	"fmt"
	"slices"
	"strings"

	"nutrition-planner/internal/decimalx"
)

func (e *componentExpansion) appendPreparation(source Recipe, method Method, ratio decimalx.Decimal, prefix string) (MethodStep, error) {
	if err := validateRecipeMethods([]Method{method}, source.Ingredients); err != nil {
		return MethodStep{}, err
	}
	e.method.RequiredAppliances = appendDistinct(e.method.RequiredAppliances, source.RequiredAppliances...)
	e.method.RequiredAppliances = appendDistinct(e.method.RequiredAppliances, method.RequiredAppliances...)
	e.method.RequiredCookware = appendDistinct(e.method.RequiredCookware, method.RequiredCookware...)
	e.method.RequiredTools = appendDistinct(e.method.RequiredTools, method.RequiredTools...)
	e.method.RequiredDeviceFunctions = appendDistinct(e.method.RequiredDeviceFunctions, method.RequiredDeviceFunctions...)
	if method.PreparationMode == "cooking" || (method.PreparationMode == "" && len(method.Steps) > 0) {
		e.method.PreparationMode = "cooking"
	}
	ingredientIDs := make(map[string]string, len(source.Ingredients))
	var unused []string
	for _, ingredient := range source.Ingredients {
		id := strings.TrimSpace(ingredient.ID)
		if id == "" {
			id = strings.TrimSpace(ingredient.Name)
		}
		if id == "" || strings.TrimSpace(ingredient.Name) == "" {
			return MethodStep{}, ErrInvalid{"composition", source.Name + " contains an unnamed ingredient"}
		}
		if _, exists := ingredientIDs[ingredient.ID]; ingredient.ID != "" && exists {
			return MethodStep{}, ErrInvalid{"composition", source.Name + " contains duplicate ingredient IDs"}
		}
		if ingredient.ID != "" {
			ingredientIDs[ingredient.ID] = id
		}
		ingredient.ID = id
		if err := e.appendIngredient(ingredient, ratio); err != nil {
			return MethodStep{}, err
		}
		unused = appendDistinct(unused, id)
	}
	consumedSteps := make(map[string]bool)
	for _, step := range method.Steps {
		for _, prior := range step.DependsOn {
			consumedSteps[prior] = true
		}
	}
	var terminal []string
	producer := make(map[string]string)
	for _, step := range method.Steps {
		next := step
		next.ID = prefix + "step-" + step.ID
		if !consumedSteps[step.ID] {
			terminal = append(terminal, next.ID)
		}
		next.DependsOn = prefixed(step.DependsOn, prefix+"step-")
		next.Outputs = prefixed(step.Outputs, prefix+"output-")
		next.Inputs = nil
		for _, input := range step.Inputs {
			id, isIngredient := ingredientIDs[input]
			if isIngredient {
				unused = slices.DeleteFunc(unused, func(candidate string) bool { return candidate == id })
			} else {
				if dependency := producer[input]; dependency != "" {
					next.DependsOn = appendDistinct(next.DependsOn, dependency)
				}
				id = prefix + "output-" + input
			}
			next.Inputs = append(next.Inputs, id)
		}
		next.Allocations = nil
		for _, allocation := range step.Allocations {
			id := ingredientIDs[allocation.IngredientID]
			amount, _ := decimalx.Parse(allocation.Amount)
			scaled, _ := decimalx.Mul(amount, ratio)
			if _, err := positiveDecimal(scaled.String()); err != nil {
				return MethodStep{}, ErrInvalid{"composition", "an ingredient allocation is too small or precise to represent"}
			}
			next.Allocations = append(next.Allocations, IngredientAllocation{IngredientID: id, Amount: scaled.String()})
			next.Inputs = appendDistinct(next.Inputs, id)
			unused = slices.DeleteFunc(unused, func(candidate string) bool { return candidate == id })
		}
		for _, output := range step.Outputs {
			producer[output] = next.ID
		}
		e.method.Steps = append(e.method.Steps, next)
	}
	return MethodStep{Instruction: source.Name, Inputs: unused, DependsOn: terminal}, nil
}

func prefixed(values []string, prefix string) []string {
	var result []string
	for _, value := range values {
		result = append(result, prefix+value)
	}
	return result
}

func (e *componentExpansion) appendIngredient(ingredient Ingredient, ratio decimalx.Decimal) error {
	amount, err := decimalx.Parse(ingredient.Amount)
	if err != nil && ingredient.Amount != "" {
		return ErrInvalid{"composition", fmt.Sprintf("%s has an invalid quantity", ingredient.Name)}
	}
	scaled, _ := decimalx.Mul(amount, ratio)
	if sign, err := decimalx.Compare(scaled, decimalx.KnownInt(0)); err == nil && sign < 0 {
		return ErrInvalid{"composition", fmt.Sprintf("%s has a negative quantity", ingredient.Name)}
	}
	if ingredient.Discrete && !scaled.IsUnknown() {
		whole, _ := decimalx.Ceil(scaled)
		if equal, _ := decimalx.Compare(scaled, whole); equal != 0 {
			return ErrInvalid{"composition", fmt.Sprintf("%s would become fractional", ingredient.Name)}
		}
	}
	if index, exists := e.ingredient[ingredient.ID]; exists {
		total := &e.ingredientTotals[index]
		prior := total.use
		if prior.Unit != ingredient.Unit || prior.CatalogRevisionID != ingredient.CatalogRevisionID ||
			prior.CatalogRevision != ingredient.CatalogRevision || prior.Discrete != ingredient.Discrete ||
			prior.Preparation != ingredient.Preparation || prior.Name != ingredient.Name {
			return ErrInvalid{"composition", fmt.Sprintf("%s has incompatible evidence across components", ingredient.Name)}
		}
		total.amount, _ = decimalx.Add(total.amount, scaled)
		return nil
	}
	e.ingredient[ingredient.ID] = len(e.ingredientTotals)
	e.ingredientTotals = append(e.ingredientTotals, ingredientTotal{use: ingredient, amount: scaled})
	return nil
}
