package recipe

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
)

// MealComposition is part of a recipe method's immutable source evidence.
// Servings are the amount of each component used by the whole assembled recipe.
type MealComposition struct {
	Family              string
	Choices             []ComponentChoice
	AssemblyInstruction string
}

type ComponentChoice struct {
	Slot, MethodID, Servings, SourceName string
	Source                               Origin
}

const (
	assembledMethodID = "assembled-components"
	maxComponentDepth = 8
	maxComponentNodes = 48
	maxComposedSteps  = 30
	maxComposedUses   = 80
)

var familySlots = map[string][]string{
	"grain_bowl": {"protein", "grain", "vegetable"},
	"plate":      {"protein", "vegetable", "side"},
	"component":  {"base", "addition"},
}

func (s *service) createComposition(ctx context.Context, in CreateInput) (Recipe, error) {
	if in.SaveDraft || len(in.Ingredients) != 0 || len(in.Methods) != 0 || len(in.Groups) != 0 ||
		len(in.AllergenEvidence) != 0 || len(in.RequiredAppliances) != 0 || in.CuratedSource != nil {
		return Recipe{}, ErrInvalid{"composition", "ingredients, methods, and constraints come from the selected component revisions"}
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		return Recipe{}, ErrInvalid{"idempotency_key", "is required for a meal composition"}
	}
	if in.ServingUnit != "serving" && in.ServingUnit != "servings" {
		return Recipe{}, ErrInvalid{"serving_unit", "measure the assembled recipe in servings"}
	}
	yield, err := positiveDecimal(in.CanonicalYield)
	if err != nil {
		return Recipe{}, ErrInvalid{"canonical_yield", "enter the assembled recipe's positive serving count"}
	}
	expansion, err := compileComposition(*in.Composition, yield, func(origin Origin) (Recipe, error) {
		return s.repo.GetRevision(ctx, origin.RecipeID, in.WorkspaceID, origin.Revision)
	})
	if err != nil {
		return Recipe{}, err
	}
	in.CanonicalYield = yield.String()
	in.SourceType = "composition"
	in.Methods = []Method{expansion.method}
	in.Ingredients = expansion.ingredients
	in.Groups = expansion.groups
	in.AllergenEvidence = expansion.allergens()
	return s.repo.Create(ctx, Recipe{
		ID: in.ID, WorkspaceID: in.WorkspaceID, Name: in.Name, Notes: in.Notes, Status: "ready",
		SourceType: in.SourceType, CanonicalYield: in.CanonicalYield, ServingUnit: in.ServingUnit,
		Ingredients: in.Ingredients, Methods: in.Methods, Groups: in.Groups, MealSlots: in.MealSlots,
		AllergenEvidence: in.AllergenEvidence, IdempotencyKey: key, RequestHash: RequestHash(in),
	})
}

func compileComposition(input MealComposition, yield decimalx.Decimal, resolve func(Origin) (Recipe, error)) (componentExpansion, error) {
	composition, err := normalizeComposition(input, yield)
	if err != nil {
		return componentExpansion{}, err
	}
	expansion := componentExpansion{
		resolve:    resolve,
		visiting:   make(map[Origin]bool),
		resolved:   make(map[Origin]expandedComponent),
		ingredient: make(map[string]int),
		method:     Method{ID: assembledMethodID, Name: "Assembly", PreparationMode: "assembly"},
	}
	dependencies, inputs, _, err := expansion.expand(composition, decimalx.KnownInt(1), 1)
	if err != nil {
		return componentExpansion{}, err
	}
	expansion.method.Steps = append(expansion.method.Steps, MethodStep{
		ID: "assemble", Instruction: composition.AssemblyInstruction,
		DependsOn: dependencies, Inputs: inputs,
	})
	expansion.method.Composition = &composition
	for _, total := range expansion.ingredientTotals {
		ingredient := total.use
		if total.amount.IsUnknown() {
			ingredient.Amount = ""
		} else {
			ingredient.Amount = total.amount.String()
			if ingredient.Amount == "0" && !total.amount.IsZero() {
				return componentExpansion{}, ErrInvalid{"composition", ingredient.Name + " has an amount too small to represent"}
			}
		}
		expansion.ingredients = append(expansion.ingredients, ingredient)
	}
	if err := validateComposedMethod(expansion.method, expansion.ingredients); err != nil {
		return componentExpansion{}, err
	}
	return expansion, nil
}

func positiveDecimal(raw string) (decimalx.Decimal, error) {
	if len(raw) > 24 {
		return decimalx.Unknown, errors.New("quantity is too precise")
	}
	value, err := decimalx.Parse(raw)
	sign, compareErr := decimalx.Compare(value, decimalx.KnownInt(0))
	if err != nil || compareErr != nil || sign <= 0 {
		return decimalx.Unknown, errors.New("quantity must be positive")
	}
	return value, nil
}

func normalizeComposition(input MealComposition, yield decimalx.Decimal) (MealComposition, error) {
	slots, ok := familySlots[input.Family]
	if !ok || len(input.Choices) != len(slots) {
		return MealComposition{}, ErrInvalid{"composition", "choose one component for each slot in a supported meal family"}
	}
	instruction := strings.TrimSpace(input.AssemblyInstruction)
	if instruction == "" || len(instruction) > 2000 {
		return MealComposition{}, ErrInvalid{"composition", "provide a short instruction for assembling the chosen components"}
	}
	out := MealComposition{Family: input.Family, AssemblyInstruction: instruction}
	sources := make(map[Origin]bool, len(slots))
	lower, _ := decimalx.Mul(yield, quarterServing())
	upper, _ := decimalx.Mul(yield, decimalx.KnownInt(4))
	for _, slot := range slots {
		idx := slices.IndexFunc(input.Choices, func(choice ComponentChoice) bool { return choice.Slot == slot })
		if idx == -1 {
			return MealComposition{}, ErrInvalid{"composition", "missing component for " + slot}
		}
		choice := input.Choices[idx]
		servings, err := positiveDecimal(choice.Servings)
		below, _ := decimalx.Compare(servings, lower)
		above, _ := decimalx.Compare(servings, upper)
		if err != nil || below < 0 || above > 0 {
			return MealComposition{}, ErrInvalid{"composition", slot + " needs ¼ to 4 component servings per meal serving"}
		}
		if choice.Source.RecipeID == "" || choice.Source.Revision < 1 || choice.MethodID == "" {
			return MealComposition{}, ErrInvalid{"composition", slot + " needs a saved recipe revision and preparation method"}
		}
		if sources[choice.Source] {
			return MealComposition{}, ErrInvalid{"composition", "choose a different recipe revision for each slot"}
		}
		sources[choice.Source] = true
		choice.Servings = servings.String()
		out.Choices = append(out.Choices, choice)
	}
	return out, nil
}

func quarterServing() decimalx.Decimal {
	quantity, _ := decimalx.Parse("0.25")
	return quantity
}

type expandedComponent struct {
	method, step, output string
	quantity             decimalx.Decimal
	height               int
}

type ingredientTotal struct {
	use    Ingredient
	amount decimalx.Decimal
}

type componentExpansion struct {
	resolve          func(Origin) (Recipe, error)
	visiting         map[Origin]bool
	resolved         map[Origin]expandedComponent
	ingredient       map[string]int
	ingredientTotals []ingredientTotal
	ingredients      []Ingredient
	method           Method
	groups           []string
	evidence         []map[string]string
	nodes            int
}

func (e *componentExpansion) expand(composition MealComposition, ratio decimalx.Decimal, depth int) (steps, outputs []string, height int, err error) {
	for i, choice := range composition.Choices {
		part, name, err := e.expandChoice(choice, ratio, depth)
		if err != nil {
			return nil, nil, 0, err
		}
		composition.Choices[i].SourceName = name
		steps = appendDistinct(steps, part.step)
		outputs = appendDistinct(outputs, part.output)
		height = max(height, part.height)
	}
	return steps, outputs, height, nil
}

func (e *componentExpansion) expandChoice(choice ComponentChoice, ratio decimalx.Decimal, depth int) (expandedComponent, string, error) {
	if e.visiting[choice.Source] {
		return expandedComponent{}, "", ErrInvalid{"composition", "component cycle detected"}
	}
	if depth > maxComponentDepth {
		return expandedComponent{}, "", ErrInvalid{"composition", "component nesting is too deep"}
	}
	source, err := e.resolve(choice.Source)
	if err != nil {
		var missing ErrNotFound
		if errors.As(err, &missing) {
			err = ErrInvalid{"composition", "the pinned component revision is unavailable"}
		}
		return expandedComponent{}, "", err
	}
	servings, _ := decimalx.Parse(choice.Servings)
	quantity, _ := decimalx.Mul(servings, ratio)
	if prior, exists := e.resolved[choice.Source]; exists {
		if depth+prior.height-1 > maxComponentDepth {
			return expandedComponent{}, "", ErrInvalid{"composition", "component nesting is too deep"}
		}
		equal, _ := decimalx.Compare(prior.quantity, quantity)
		if equal != 0 || prior.method != choice.MethodID {
			return expandedComponent{}, "", ErrInvalid{"composition", source.Name + " is shared by multiple components with incompatible portions or methods"}
		}
		return prior, source.Name, nil
	}
	if e.nodes >= maxComponentNodes {
		return expandedComponent{}, "", ErrInvalid{"composition", "too many component revisions in one meal"}
	}
	e.nodes++
	prefix := fmt.Sprintf("part-%d-", e.nodes)
	index := slices.IndexFunc(source.Methods, func(method Method) bool { return method.ID == choice.MethodID })
	yield, err := positiveDecimal(source.CanonicalYield)
	if index < 0 || err != nil {
		return expandedComponent{}, "", ErrInvalid{"composition", source.Name + " needs a usable saved method and yield"}
	}
	method := source.Methods[index]
	if err := checkComponentMethod(source, method, quantity); err != nil {
		return expandedComponent{}, "", err
	}
	sourceRatio, _ := decimalx.Div(quantity, yield)
	e.visiting[choice.Source] = true
	defer delete(e.visiting, choice.Source)
	part := expandedComponent{method: method.ID, quantity: quantity, step: prefix + "ready", output: prefix + "prepared", height: 1}
	var ready MethodStep
	if method.Composition != nil {
		nested, err := normalizeComposition(*method.Composition, yield)
		if err != nil {
			return expandedComponent{}, "", err
		}
		steps, outputs, height, err := e.expand(nested, sourceRatio, depth+1)
		if err != nil {
			return expandedComponent{}, "", err
		}
		part.height += height
		ready = MethodStep{DependsOn: steps, Inputs: outputs, Instruction: nested.AssemblyInstruction}
	} else {
		ready, err = e.appendPreparation(source, method, sourceRatio, prefix)
		if err != nil {
			return expandedComponent{}, "", err
		}
	}
	ready.ID, ready.Title, ready.Outputs = part.step, source.Name, []string{part.output}
	e.method.Steps = append(e.method.Steps, ready)
	if len(e.method.Steps) >= maxComposedSteps || len(e.ingredientTotals) > maxComposedUses {
		return expandedComponent{}, "", ErrInvalid{"composition", "the meal exceeds 30 preparation steps or 80 ingredient uses"}
	}
	e.groups = appendDistinct(e.groups, source.Groups...)
	e.evidence = append(e.evidence, source.AllergenEvidence)
	e.resolved[choice.Source] = part
	return part, source.Name, nil
}

func validateComposedMethod(method Method, ingredients []Ingredient) error {
	ids := ingredientIDs(ingredients)
	for _, step := range method.Steps {
		for _, output := range step.Outputs {
			if ids[output] {
				return ErrInvalid{"composition", "a preparation output conflicts with an ingredient ID"}
			}
		}
	}
	return validateRecipeMethods([]Method{method}, ingredients)
}

func checkComponentMethod(source Recipe, method Method, quantity decimalx.Decimal) error {
	if len(source.Ingredients) == 0 || (len(method.Steps) == 0 && method.PreparationMode != "ready_to_eat") {
		return ErrInvalid{"composition", source.Name + " needs ingredients and a complete preparation method"}
	}
	if method.PreparationMode != "ready_to_eat" && !method.FitsOneRun(quantity, source.CanonicalYield) {
		return ErrInvalid{"composition", source.Name + " exceeds the selected method's supported serving count"}
	}
	for _, step := range method.Steps {
		if strings.TrimSpace(step.Instruction) == "" {
			return ErrInvalid{"composition", source.Name + " has an incomplete preparation step"}
		}
	}
	return nil
}

func appendDistinct(values []string, additions ...string) []string {
	for _, addition := range additions {
		if !slices.Contains(values, addition) {
			values = append(values, addition)
		}
	}
	return values
}

func (e *componentExpansion) allergens() map[string]string {
	return mergeAllergenEvidence(e.evidence)
}

func mergeAllergenEvidence(evidence []map[string]string) map[string]string {
	result := make(map[string]string)
	for _, source := range evidence {
		for allergen := range source {
			result[allergen] = string(eligibility.DeclaredAbsent)
		}
	}
	for _, source := range evidence {
		for allergen, current := range result {
			state := eligibility.EvidenceState(source[allergen])
			switch {
			case state == eligibility.DeclaredPresent:
				result[allergen] = string(state)
			case current == string(eligibility.DeclaredAbsent) && state != eligibility.DeclaredAbsent:
				result[allergen] = string(eligibility.Unknown)
			}
		}
	}
	return result
}
