package recipe

import (
	"fmt"
	"sort"
	"strings"

	"nutrition-planner/internal/decimalx"
)

type MethodAction struct {
	Step                   MethodStep
	Number, Stage          int
	Title                  string
	Prerequisites          []int
	UnresolvedDependencies []string
	Inputs                 []ActionInput
}

type ActionInput struct {
	ID, Name, Amount, Unit string
	Producer               int
	Unresolved, Split      bool
}

func ComponentName(id string) string {
	return strings.Join(strings.FieldsFunc(id, func(r rune) bool { return r == '_' || r == '-' || r == ' ' }), " ")
}

// DisplayAmount projects a saved amount into the selected yield with the six
// fractional places used by the recipe viewer. Qualitative amounts stay literal.
func DisplayAmount(amount, canonicalYield, targetYield string) string {
	amount = strings.TrimSpace(amount)
	if amount == "" || strings.EqualFold(amount, "unknown") {
		return ""
	}
	if canonicalYield == "" && targetYield == "" {
		return amount
	}
	value, err := decimalx.Parse(amount)
	if err != nil {
		return amount
	}
	base, err := decimalx.Parse(canonicalYield)
	if err != nil {
		return ""
	}
	target, err := decimalx.Parse(targetYield)
	if err != nil || target.IsUnknown() {
		return ""
	}
	ratio, err := decimalx.Div(target, base)
	if err != nil {
		return ""
	}
	projected, err := decimalx.Mul(value, ratio)
	if err != nil {
		return ""
	}
	return projected.Display(6)
}

func UnitAmount(amount, unit string) string {
	if amount == "" {
		amount = "Amount unknown"
	}
	return strings.TrimSpace(amount + " " + unit)
}

type actionReferences struct {
	ids         []string
	allocations map[string]string
}

// ProjectMethod resolves the stored graph for print. Steps retain their pinned
// indices and historical references remain visible when they cannot be resolved.
func ProjectMethod(item Recipe, method Method, targetYield string) []MethodAction {
	ingredients := make(map[string]Ingredient, len(item.Ingredients))
	ingredientNames := make(map[string]string, len(item.Ingredients))
	for _, ingredient := range item.Ingredients {
		ingredients[ingredient.ID] = ingredient
		if ingredient.Name != "" {
			if _, duplicate := ingredientNames[ingredient.Name]; duplicate {
				ingredientNames[ingredient.Name] = ""
			} else {
				ingredientNames[ingredient.Name] = ingredient.ID
			}
		}
	}
	uses := make(map[string]int)
	stepNumbers := make(map[string]int)
	producers := make(map[string]int)
	references := make([]actionReferences, len(method.Steps))
	for index, step := range method.Steps {
		stepNumbers[step.ID] = index + 1
		for _, output := range step.Outputs {
			producers[output] = index + 1
		}
		refs := actionReferences{allocations: make(map[string]string, len(step.Allocations))}
		seen := make(map[string]bool)
		for _, ref := range step.Inputs {
			id := ref
			if _, ok := ingredients[id]; !ok && ingredientNames[ref] != "" {
				id = ingredientNames[ref]
			}
			if !seen[id] {
				refs.ids = append(refs.ids, id)
				seen[id] = true
			}
		}
		for _, allocation := range step.Allocations {
			id := allocation.IngredientID
			refs.allocations[id] = allocation.Amount
			if !seen[id] {
				refs.ids = append(refs.ids, id)
				seen[id] = true
			}
		}
		for _, id := range refs.ids {
			uses[id]++
		}
		references[index] = refs
	}

	actions := make([]MethodAction, 0, len(method.Steps))
	for index, step := range method.Steps {
		title := strings.TrimSpace(step.Title)
		if title == "" {
			title = strings.TrimSpace(step.Instruction)
		}
		if title == "" {
			title = ComponentName(step.ID)
		}
		if title == "" {
			title = fmt.Sprintf("Step %d", index+1)
		}
		action := MethodAction{Step: step, Number: index + 1, Title: title}
		prerequisites := make(map[int]bool)
		for _, dependency := range step.DependsOn {
			if number := stepNumbers[dependency]; number > 0 && number <= index {
				prerequisites[number] = true
			} else {
				action.UnresolvedDependencies = append(action.UnresolvedDependencies, dependency)
			}
		}
		refs := references[index]
		for _, id := range refs.ids {
			input := ActionInput{ID: id, Name: ComponentName(id)}
			if ingredient, ok := ingredients[id]; ok {
				input.Name, input.Unit = ingredient.Name, ingredient.Unit
				if input.Name == "" {
					input.Name = id
				}
				input.Split = uses[id] > 1
				amount, allocated := refs.allocations[id]
				if !allocated && !input.Split {
					amount = ingredient.Amount
				}
				input.Amount = DisplayAmount(amount, item.CanonicalYield, targetYield)
			} else if producer := producers[id]; producer > 0 && producer <= index {
				input.Producer = producer
				prerequisites[producer] = true
			} else {
				input.Unresolved = true
			}
			action.Inputs = append(action.Inputs, input)
		}
		for dependency := range prerequisites {
			action.Prerequisites = append(action.Prerequisites, dependency)
			action.Stage = max(action.Stage, actions[dependency-1].Stage+1)
		}
		sort.Ints(action.Prerequisites)
		actions = append(actions, action)
	}
	return actions
}
