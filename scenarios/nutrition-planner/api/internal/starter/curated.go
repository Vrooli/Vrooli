package starter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/recipe"
)

const sourceRevision int64 = 1

var ErrStarterSourceUnavailable = errors.New("this starter recipe revision is unavailable")

// Available returns bundled originals that have no private copy in this
// workspace. The planning handler evaluates them before recommending them.
func Available(workspaceID string, saved []recipe.Recipe) []recipe.Recipe {
	var options []recipe.Recipe
	for _, original := range recipes() {
		if _, found := findPrivateCopy(saved, workspaceID, original.key); !found {
			options = append(options, original.preview(workspaceID))
		}
	}
	return options
}

func PreviewRecipe(workspaceID, key string, revision int64) (recipe.Recipe, error) {
	original, err := findRecipe(key, revision)
	if err != nil {
		return recipe.Recipe{}, err
	}
	return original.preview(workspaceID), nil
}

// SaveRecipe imports the pinned original and its ingredient evidence in one
// transaction. The catalog key and revision identify the same private copy
// across client retries, including retries with a lost response.
func SaveRecipe(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, workspaceID, key string, revision int64) (recipe.Recipe, error) {
	original, err := findRecipe(key, revision)
	if err != nil {
		return recipe.Recipe{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return recipe.Recipe{}, err
	}
	defer tx.Rollback()
	svc := recipe.NewService(recipe.NewSQLiteRepository(tx, clock))
	saved, err := svc.List(ctx, workspaceID)
	if err != nil {
		return recipe.Recipe{}, err
	}
	if item, found := findPrivateCopy(saved, workspaceID, key); found {
		pinned, err := svc.GetRevision(ctx, item.ID, workspaceID, 1)
		if err != nil {
			return recipe.Recipe{}, err
		}
		if pinned.SourceType != "starter" {
			return recipe.Recipe{}, ErrStarterSourceUnavailable
		}
		if pinned.CuratedSource == nil { // Existing boot-provisioned or demo original.
			pinned.CuratedSource = original.source()
		}
		return pinned, tx.Commit()
	}
	foods, err := foodRevisions(workspaceID)
	if err != nil {
		return recipe.Recipe{}, err
	}
	item, err := saveRecipe(ctx, tx, clock, workspaceID, original, foods)
	if err != nil {
		return recipe.Recipe{}, err
	}
	return item, tx.Commit()
}

func findRecipe(key string, revision int64) (meal, error) {
	if revision == sourceRevision {
		for _, original := range recipes() {
			if original.key == key {
				return original, nil
			}
		}
	}
	return meal{}, ErrStarterSourceUnavailable
}

func findPrivateCopy(items []recipe.Recipe, workspaceID, key string) (recipe.Recipe, bool) {
	id := starterRecipeID(workspaceID, key)
	for _, item := range items {
		if item.ID == id || (item.CuratedSource != nil && item.CuratedSource.Key == key && item.CuratedSource.Revision == sourceRevision) {
			return item, true
		}
	}
	return recipe.Recipe{}, false
}

func (m meal) source() *recipe.CuratedSource {
	attribution := "Nooch starter library; authorship evidence required"
	rights := "authorship_evidence_required"
	if m.input.SourceURL != "" {
		attribution = "Source adaptation; source and rights review required"
		rights = "source_rights_review_required"
	}
	if source := m.input.CuratedSource; source != nil {
		if source.Attribution != "" {
			attribution = source.Attribution
		}
		if source.Rights != "" {
			rights = source.Rights
		}
	}
	return &recipe.CuratedSource{
		Key: m.key, Revision: sourceRevision,
		Attribution: attribution,
		Rights:      rights,
	}
}

func (m meal) preview(workspaceID string) recipe.Recipe {
	in := m.input
	return recipe.Recipe{
		ID: starterRecipeID(workspaceID, m.key), WorkspaceID: workspaceID, Revision: 1,
		Name: in.Name, Notes: in.Notes, SourceType: "starter", Status: "ready",
		CanonicalYield: in.CanonicalYield, ServingUnit: "servings",
		Ingredients: in.Ingredients, Methods: in.Methods, Groups: in.Groups,
		RequiredAppliances: in.RequiredAppliances, MealSlots: in.MealSlots,
		AllergenEvidence: in.AllergenEvidence, CuratedSource: m.source(),
	}
}

func saveRecipe(ctx context.Context, tx *sql.Tx, clock schedule.Clock, workspaceID string, original meal, foods map[string]catalog.Revision) (recipe.Recipe, error) {
	input := original.input
	input.ID = starterRecipeID(workspaceID, original.key)
	input.WorkspaceID = workspaceID
	input.SourceType = "starter"
	input.ServingUnit = "servings"
	input.CuratedSource = original.source()
	input.Ingredients = append([]recipe.Ingredient(nil), input.Ingredients...)
	catalogRepo := catalog.NewSQLiteRepository(tx, clock)
	for i := range input.Ingredients {
		ingredient := &input.Ingredients[i]
		food, ok := foods[ingredient.ID]
		if !ok {
			return recipe.Recipe{}, fmt.Errorf("starter recipe %s has no food evidence for %s", input.Name, ingredient.ID)
		}
		ingredient.CatalogRevisionID = food.ID
		ingredient.CatalogRevision = food.Revision
		food.Name = ingredient.Name
		_, err := catalogRepo.Get(ctx, food.ID, workspaceID, food.Revision)
		var missing catalog.ErrNotFound
		if errors.As(err, &missing) {
			_, err = catalogRepo.Create(ctx, food)
		}
		if err != nil {
			return recipe.Recipe{}, fmt.Errorf("install starter ingredient %s: %w", ingredient.ID, err)
		}
	}
	return recipe.NewService(recipe.NewSQLiteRepository(tx, clock)).Create(ctx, input)
}
