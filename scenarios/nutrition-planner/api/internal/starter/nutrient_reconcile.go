package starter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

// ReconcileNutrientEvidence adds the current pinned USDA food revision and
// advances untouched starter recipe copies to new immutable recipe revisions.
// Existing plan occurrences stay pinned to the revisions they were built with.
func ReconcileNutrientEvidence(ctx context.Context, db database.SQLTxExecutor) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	clock := schedule.System()
	workspaces, err := workspace.NewSQLiteRepository(tx, clock).List(ctx, workspace.LocalOwnerSubject)
	if err != nil {
		return fmt.Errorf("list local workspaces: %w", err)
	}
	for _, owner := range workspaces {
		foods, err := foodRevisions(owner.ID)
		if err != nil {
			return err
		}
		catalogs := catalog.NewSQLiteRepository(tx, clock)
		for _, food := range foods {
			_, err := catalogs.Get(ctx, food.ID, owner.ID, food.Revision)
			var missing catalog.ErrNotFound
			if errors.As(err, &missing) {
				_, err = catalogs.Create(ctx, food)
			}
			if err != nil {
				return fmt.Errorf("reconcile starter food %s: %w", food.Name, err)
			}
		}

		recipeService := recipe.NewService(recipe.NewSQLiteRepository(tx, clock))
		items, err := recipeService.List(ctx, owner.ID)
		if err != nil {
			return fmt.Errorf("list starter recipes: %w", err)
		}
		for _, item := range items {
			isOvernightMilkStarter := item.CuratedSource != nil && item.CuratedSource.Key == proteinOvernight
			starterKey := ""
			if item.CuratedSource != nil {
				starterKey = item.CuratedSource.Key
			}
			if item.SourceType != "starter" {
				continue
			}
			nextIngredients := append([]recipe.Ingredient(nil), item.Ingredients...)
			nextMethods := item.Methods
			nextMealSlots := item.MealSlots
			changed := false
			if item.Revision >= 3 {
				if updatedIngredients, updatedMethods, updated := addSunflowerSeeds(starterKey, nextIngredients, nextMethods); updated {
					nextIngredients = updatedIngredients
					nextMethods = updatedMethods
					changed = true
				}
			}
			if item.Revision == 1 && (starterKey == tofuEdamameBowl || starterKey == blackBeanQuinoa) {
				for _, example := range recipes() {
					if example.key != starterKey {
						continue
					}
					nextIngredients = append([]recipe.Ingredient(nil), example.input.Ingredients...)
					nextMethods = example.input.Methods
					changed = true
					break
				}
			}
			if starterKey == savoryTofuBowl && (item.Revision == 1 || item.Revision == 2) {
				for _, example := range recipes() {
					if example.key != starterKey {
						continue
					}
					nextIngredients = append([]recipe.Ingredient(nil), example.input.Ingredients...)
					nextMethods = example.input.Methods
					nextMealSlots = example.input.MealSlots
					changed = true
					break
				}
			}
			if isOvernightMilkStarter {
				for _, example := range recipes() {
					if example.key == proteinOvernight {
						nextMethods = example.input.Methods
						break
					}
				}
				for i := range nextIngredients {
					switch nextIngredients[i].ID {
					case "soy-milk":
						nextIngredients[i].ID = "silk-unsweet-soymilk"
						nextIngredients[i].Name = "Silk Unsweet Soymilk"
						nextIngredients[i].Unit = "ml"
						nextIngredients[i].Preparation = "current manufacturer label; check the carton because formulations can change"
						changed = true
					case "silk-unsweet-soymilk":
						if nextIngredients[i].Amount != "700" {
							nextIngredients[i].Amount = "700"
							changed = true
						}
					case "oats":
						if nextIngredients[i].Amount != "180" {
							nextIngredients[i].Amount = "180"
							changed = true
						}
					}
				}
			}
			for i := range nextIngredients {
				if nextIngredients[i].ID != "salt" {
					continue
				}
				nextIngredients[i].ID = "iodized-salt"
				nextIngredients[i].Name = "Iodized table salt"
				nextIngredients[i].Preparation = "check package label; iodine varies by product"
				changed = true
			}
			for methodIndex := range nextMethods {
				for stepIndex := range nextMethods[methodIndex].Steps {
					step := &nextMethods[methodIndex].Steps[stepIndex]
					for inputIndex, input := range step.Inputs {
						if input == "salt" {
							step.Inputs[inputIndex] = "iodized-salt"
							changed = true
						}
					}
				}
			}
			for i := range nextIngredients {
				food, ok := foods[nextIngredients[i].ID]
				if !ok || (nextIngredients[i].CatalogRevisionID == food.ID && nextIngredients[i].CatalogRevision == food.Revision) {
					continue
				}
				nextIngredients[i].CatalogRevisionID = food.ID
				nextIngredients[i].CatalogRevision = food.Revision
				changed = true
			}
			if !changed {
				continue
			}
			_, err := recipeService.Update(ctx, recipe.UpdateInput{
				WorkspaceID: owner.ID, ID: item.ID, ExpectedRevision: item.Revision,
				Name: item.Name, Notes: item.Notes, SourceURL: item.SourceURL, SourceType: item.SourceType,
				OriginalText: item.OriginalText, CanonicalYield: item.CanonicalYield, ServingUnit: item.ServingUnit,
				Methods: nextMethods, Groups: item.Groups, RequiredAppliances: item.RequiredAppliances,
				MealSlots: nextMealSlots, AllergenEvidence: item.AllergenEvidence, Ingredients: nextIngredients,
			})
			if err != nil {
				return fmt.Errorf("advance starter recipe %s nutrient evidence: %w", item.Name, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit USDA nutrient evidence reconciliation: %w", err)
	}
	return nil
}

var sunflowerSeedStep = map[string]string{
	lentilQuinoaSalad: "toss-lentil-quinoa-salad",
	edamameRiceSalad:  "toss-edamame-salad",
	tofuEdamameBowl:   "assemble-tofu-edamame-bowls",
	blackBeanQuinoa:   "assemble-black-bean-quinoa",
	savoryTofuBowl:    "assemble-savory-tofu-bowls",
	proteinOvernight:  "top-protein-oats",
}

// addSunflowerSeeds repairs/migrates the pinned starter method and ingredient
// together. The per-serving amount is 15 g (30 g across each two-serving recipe).
func addSunflowerSeeds(key string, ingredients []recipe.Ingredient, methods []recipe.Method) ([]recipe.Ingredient, []recipe.Method, bool) {
	stepID, ok := sunflowerSeedStep[key]
	if !ok {
		return ingredients, methods, false
	}
	changed := false
	hasSeed := false
	for _, current := range ingredients {
		if current.ID == sunflowerSeeds {
			hasSeed = true
			break
		}
	}
	if !hasSeed {
		ingredients = append(ingredients, ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"))
		changed = true
	}
	foundStep := false
	for methodIndex := range methods {
		for stepIndex := range methods[methodIndex].Steps {
			current := &methods[methodIndex].Steps[stepIndex]
			if current.ID != stepID {
				continue
			}
			foundStep = true
			if !strings.Contains(strings.ToLower(current.Instruction), "sunflower seed") {
				current.Instruction = strings.TrimSpace(current.Instruction) + " Finish with sunflower seed kernels."
				changed = true
			}
			found := false
			for _, input := range current.Inputs {
				if input == sunflowerSeeds {
					found = true
					break
				}
			}
			if !found {
				current.Inputs = append(current.Inputs, sunflowerSeeds)
				changed = true
			}
		}
	}
	if !foundStep {
		return ingredients, methods, false
	}
	return ingredients, methods, changed
}
