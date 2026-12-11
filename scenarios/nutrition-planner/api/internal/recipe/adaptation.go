package recipe

import (
	"context"
	"errors"
	"slices"
	"strings"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
)

// Rebuild the adapted revision's evidence from its current ingredient pins.
// The source recipe's whole-recipe declaration only covers its original ingredients.
func (r *sqliteRepository) reassessAdaptation(ctx context.Context, current Recipe, next *Recipe, publish bool) error {
	origin := next.AdaptedFrom
	if origin.RecipeID == "" {
		return nil
	}
	source, err := r.getRevision(ctx, origin.RecipeID, next.WorkspaceID, origin.Revision)
	if err != nil {
		return err
	}
	if publish || current.Revision > 0 {
		from := current.Ingredients
		if publish {
			// A changed line may have been saved as an incomplete draft already.
			from = source.Ingredients
		}
		previous := make(map[string]Ingredient, len(from))
		for _, ingredient := range from {
			previous[ingredient.ID] = ingredient
		}
		for _, ingredient := range next.Ingredients {
			if previous[ingredient.ID] == ingredient {
				continue
			}
			if !quantifiedIngredient(ingredient) {
				return ErrInvalid{"ingredients", "enter an amount and unit for each changed ingredient before saving a recipe revision"}
			}
		}
	}

	reverted := slices.Equal(source.Ingredients, next.Ingredients) && !slices.Equal(current.Ingredients, next.Ingredients)
	return r.projectAdaptationEvidence(ctx, next, reverted)
}

func quantifiedIngredient(ingredient Ingredient) bool {
	amount, err := decimalx.Parse(ingredient.Amount)
	sign, compareErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	return err == nil && compareErr == nil && sign >= 0 && strings.TrimSpace(ingredient.Unit) != ""
}

// Old adaptations can carry a recipe-level declaration copied from before
// the substitution. Read the effective evidence without altering the revision.
func (r *sqliteRepository) projectAdaptationEvidence(ctx context.Context, item *Recipe, rebuild bool) error {
	if item.AdaptedFrom.RecipeID == "" {
		return nil
	}
	seen := map[Origin]bool{{RecipeID: item.ID, Revision: item.Revision}: true}
	var ancestors []map[string]Ingredient
	for pin := item.AdaptedFrom; pin.RecipeID != ""; {
		if seen[pin] {
			break
		}
		seen[pin] = true
		source, err := r.getRevision(ctx, pin.RecipeID, item.WorkspaceID, pin.Revision)
		if errors.As(err, new(ErrNotFound)) {
			break
		}
		if err != nil {
			return err
		}
		rebuild = rebuild || !slices.Equal(source.Ingredients, item.Ingredients)
		lines := make(map[string]Ingredient, len(source.Ingredients))
		for _, ingredient := range source.Ingredients {
			lines[ingredient.ID] = ingredient
		}
		ancestors = append(ancestors, lines)
		pin = source.AdaptedFrom
		if pin.RecipeID == "" {
			if !rebuild {
				return nil
			}
			return r.projectIngredientEvidence(ctx, item, ancestors, true)
		}
	}
	return r.projectIngredientEvidence(ctx, item, ancestors, false)
}

func (r *sqliteRepository) projectIngredientEvidence(ctx context.Context, item *Recipe, ancestors []map[string]Ingredient, completeOrigin bool) error {
	foods := catalog.NewSQLiteRepository(r.db, r.clock)
	evidence := make([]map[string]string, len(item.Ingredients))
	for index, ingredient := range item.Ingredients {
		if ingredient.CatalogRevisionID == "" || ingredient.CatalogRevision <= 0 {
			continue
		}
		changed, stalePin := ingredientHistory(ingredient, ancestors)
		if stalePin {
			continue
		}
		food, err := foods.Get(ctx, ingredient.CatalogRevisionID, item.WorkspaceID, ingredient.CatalogRevision)
		if errors.As(err, new(catalog.ErrNotFound)) {
			continue
		}
		if err != nil {
			return err
		}
		evidence[index] = food.AllergenEvidence
		if !completeOrigin || changed && !quantifiedIngredient(ingredient) {
			// Unquantified replacements may establish a conflict, while their
			// label cannot clear a restriction for the recipe.
			evidence[index] = presentAllergens(food.AllergenEvidence)
		}
	}
	item.AllergenEvidence = mergeAllergenEvidence(evidence)
	return nil
}

func ingredientHistory(ingredient Ingredient, ancestors []map[string]Ingredient) (changed, stalePin bool) {
	for _, lines := range ancestors {
		previous := lines[ingredient.ID]
		if previous.CatalogRevisionID != ingredient.CatalogRevisionID || previous.CatalogRevision != ingredient.CatalogRevision {
			return true, false
		}
		// A descendant must not inherit clearance from a link retained on
		// an older text-only substitution.
		if !strings.EqualFold(strings.TrimSpace(previous.Name), strings.TrimSpace(ingredient.Name)) ||
			previous.Preparation != ingredient.Preparation {
			return true, true
		}
		changed = changed || previous != ingredient
	}
	return changed, false
}

func presentAllergens(evidence map[string]string) map[string]string {
	present := make(map[string]string)
	for allergen, state := range evidence {
		if state == string(eligibility.DeclaredPresent) {
			present[allergen] = state
		}
	}
	return present
}
