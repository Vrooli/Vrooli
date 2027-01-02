package recipe

import (
	"maps"
	"reflect"
	"slices"

	"nutrition-planner/internal/eligibility"
)

// ValidateCompositionSnapshot verifies that portable derived fields can be
// reproduced using exactly the component revisions supplied by the transfer.
func ValidateCompositionSnapshot(item Recipe, resolve func(Origin) (Recipe, error)) error {
	for _, method := range item.Methods {
		if method.Composition == nil {
			continue
		}
		yield, err := positiveDecimal(item.CanonicalYield)
		if err != nil || len(item.Methods) != 1 || item.SourceType != "composition" {
			return ErrInvalid{"composition", "invalid assembled recipe snapshot"}
		}
		expansion, err := compileComposition(*method.Composition, yield, resolve)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(method, expansion.method) || !slices.Equal(item.Ingredients, expansion.ingredients) ||
			!slices.Equal(item.Groups, expansion.groups) || !maps.Equal(item.AllergenEvidence, expansion.allergens()) {
			return ErrInvalid{"composition", "saved meal does not match its pinned components"}
		}
	}
	return nil
}

// Recipe edits retain the pin while the materialized composition is unchanged.
func inheritComposition(current Recipe, next *Recipe) {
	if len(current.Methods) != 1 || current.Methods[0].Composition == nil {
		return
	}
	pinned := current.Methods[0]
	pinned.Composition = nil
	if len(next.Methods) == 1 && reflect.DeepEqual(pinned, next.Methods[0]) &&
		slices.Equal(current.Ingredients, next.Ingredients) && slices.Equal(current.Groups, next.Groups) &&
		slices.Equal(current.RequiredAppliances, next.RequiredAppliances) && maps.Equal(current.AllergenEvidence, next.AllergenEvidence) &&
		current.CanonicalYield == next.CanonicalYield && current.ServingUnit == next.ServingUnit {
		next.Methods = current.Methods
		next.SourceType = current.SourceType
		return
	}
	next.Methods = slices.Clone(next.Methods)
	for index := range next.Methods {
		next.Methods[index].Composition = nil
	}
	if next.SourceType == "composition" {
		next.SourceType = "manual"
	}
	next.AllergenEvidence = maps.Clone(next.AllergenEvidence)
	for allergen, evidence := range next.AllergenEvidence {
		if evidence == string(eligibility.DeclaredAbsent) {
			delete(next.AllergenEvidence, allergen)
		}
	}
}
