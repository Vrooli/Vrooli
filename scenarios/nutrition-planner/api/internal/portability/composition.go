package portability

import (
	"fmt"
	"slices"

	"nutrition-planner/internal/recipe"
)

func validatePortableCompositions(history map[string][]Recipe) error {
	versions := make(map[recipe.Origin]recipe.Recipe)
	for id, revisions := range history {
		for _, item := range revisions {
			versions[recipe.Origin{RecipeID: id, Revision: item.Revision}] = recipeDomainSnapshot(item)
		}
	}
	for _, item := range versions {
		err := recipe.ValidateCompositionSnapshot(item, func(pin recipe.Origin) (recipe.Recipe, error) {
			source, ok := versions[pin]
			if !ok {
				return recipe.Recipe{}, recipe.ErrNotFound{ID: pin.RecipeID}
			}
			return source, nil
		})
		if err != nil {
			return fmt.Errorf("recipe %q revision %d: %w", item.ID, item.Revision, err)
		}
	}
	return nil
}

func recipeDomainSnapshot(item Recipe) recipe.Recipe {
	return recipe.Recipe{
		ID: item.ID, Revision: item.Revision, Name: item.Name, SourceType: item.SourceType,
		CanonicalYield: item.CanonicalYield, ServingUnit: item.ServingUnit, Methods: item.Methods,
		Ingredients: item.Ingredients, Groups: item.Groups, RequiredAppliances: item.RequiredAppliances,
		AllergenEvidence: item.AllergenEvidence,
	}
}

func remapCompositionPins(item Recipe, ids map[string]string, revisions map[recipe.Origin]recipe.Origin) Recipe {
	for index, method := range item.Methods {
		if method.Composition == nil {
			continue
		}
		item.Methods = slices.Clone(item.Methods)
		composition := *method.Composition
		composition.Choices = slices.Clone(composition.Choices)
		for n, choice := range composition.Choices {
			if replacement, ok := revisions[choice.Source]; ok {
				choice.Source = replacement
			}
			if replacement := ids[choice.Source.RecipeID]; replacement != "" {
				choice.Source.RecipeID = replacement
			}
			composition.Choices[n] = choice
		}
		method.Composition = &composition
		item.Methods[index] = method
	}
	return item
}
