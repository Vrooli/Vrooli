package starter

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

const (
	DemoWorkspaceID     = "nooch-demo"
	DemoWorkspaceName   = "Nooch demo"
	defaultWorkspaceID  = "nooch-daily"
	starterRecipePrefix = "nooch-starter-"
)

// Data is USDA FoodData Central SR Legacy values per 100 g. Blank cells
// represent unreported values and must never be converted to zero.
//
//go:embed foods.csv
var foodData string

func EnsureDefault(ctx context.Context, db *sql.DB, clock schedule.Clock) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	workspaces := workspace.NewSQLiteRepository(tx, clock)
	items, err := workspaces.List(ctx, workspace.LocalOwnerSubject)
	if err != nil {
		return err
	}
	for _, existing := range items {
		if existing.ID != DemoWorkspaceID {
			if err := installLibrary(ctx, tx, clock, existing.ID); err != nil {
				return err
			}
			return tx.Commit()
		}
	}

	if _, err := workspaces.Create(ctx, workspace.Workspace{
		ID: defaultWorkspaceID, Name: "My Nooch workspace", OwnerSubject: workspace.LocalOwnerSubject,
	}); err != nil {
		return err
	}
	if err := installLibrary(ctx, tx, clock, defaultWorkspaceID); err != nil {
		return err
	}
	return tx.Commit()
}

// ReconcileMealSlots records newly curated metadata for starter revisions
// created before meal-slot suitability was stored. Recipe and plan identities stay pinned.
func ReconcileMealSlots(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, example := range recipes() {
		slots, err := json.Marshal(example.input.MealSlots)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recipe_revisions
			SET meal_slots_json = ?
			WHERE source_type = 'starter' AND recipe_id = ? || workspace_id || '-' || ?
			AND meal_slots_json = 'null'`, string(slots), starterRecipePrefix, example.key); err != nil {
			return fmt.Errorf("record starter meal slots for %s: %w", example.key, err)
		}
	}
	return tx.Commit()
}

func installLibrary(ctx context.Context, tx *sql.Tx, clock schedule.Clock, workspaceID string) error {
	recipeService := recipe.NewService(recipe.NewSQLiteRepository(tx, clock))
	existing, err := recipeService.List(ctx, workspaceID)
	if err != nil {
		return err
	}
	if len(existing) != 0 {
		return nil
	}

	foods, err := foodRevisions(workspaceID)
	if err != nil {
		return err
	}
	catalogRepo := catalog.NewSQLiteRepository(tx, clock)
	used := map[string]bool{}
	for _, example := range recipes() {
		in := example.input
		in.ID = starterRecipeID(workspaceID, example.key)
		in.WorkspaceID = workspaceID
		in.SourceType = "starter"
		in.ServingUnit = "servings"
		for i := range in.Ingredients {
			item := &in.Ingredients[i]
			food, ok := foods[item.ID]
			if !ok {
				return fmt.Errorf("starter recipe %s has no food evidence for %s", in.Name, item.ID)
			}
			item.CatalogRevisionID = food.ID
			item.CatalogRevision = food.Revision
			if used[item.ID] {
				continue
			}
			food.Name = item.Name
			_, err := catalogRepo.Get(ctx, food.ID, workspaceID, food.Revision)
			var missing catalog.ErrNotFound
			if errors.As(err, &missing) {
				_, err = catalogRepo.Create(ctx, food)
			}
			if err != nil {
				return fmt.Errorf("install starter ingredient %s: %w", item.ID, err)
			}
			used[item.ID] = true
		}
		if _, err := recipeService.Create(ctx, in); err != nil {
			return fmt.Errorf("install starter recipe %s: %w", in.Name, err)
		}
	}
	return nil
}

func starterRecipeID(workspaceID, key string) string {
	return starterRecipePrefix + workspaceID + "-" + key
}

func foodRevisions(workspaceID string) (map[string]catalog.Revision, error) {
	rows, err := csv.NewReader(strings.NewReader(foodData)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read starter nutrition data: %w", err)
	}
	if len(rows) < 2 || len(rows[0]) < 4 {
		return nil, fmt.Errorf("starter nutrition data requires rows and nutrient columns")
	}
	type nutrientColumn struct{ id, unit string }
	columns := make([]nutrientColumn, 0, len(rows[0])-3)
	for _, column := range rows[0][3:] {
		id, unit, ok := strings.Cut(column, ":")
		if !ok || id == "" || unit == "" {
			return nil, fmt.Errorf("invalid starter nutrient column %q", column)
		}
		columns = append(columns, nutrientColumn{id, unit})
	}

	out := make(map[string]catalog.Revision, len(rows)-1)
	basis := decimalx.KnownInt(100)
	for _, row := range rows[1:] {
		slug, fdcID, fdcDescription := row[0], row[1], row[2]
		if slug == "" || fdcID == "" || fdcDescription == "" {
			return nil, fmt.Errorf("missing starter food identity in row %q", slug)
		}
		if _, exists := out[slug]; exists {
			return nil, fmt.Errorf("duplicate starter food %q", slug)
		}
		source := "https://fdc.nal.usda.gov/food-details/" + fdcID + "/nutrients"
		id := "nooch-food-" + workspaceID + "-" + slug
		item := catalog.Revision{
			ID: id, Revision: 1, WorkspaceID: workspaceID, ConceptID: id,
			Name: fdcDescription, Preparation: fdcDescription, ServingQuantity: basis, ServingUnit: "g",
			SourceType: "usda_fdc", SourceRef: source,
		}
		for i, cell := range row[3:] {
			if cell == "" {
				continue
			}
			amount, err := decimalx.Parse(cell)
			if err != nil {
				return nil, fmt.Errorf("starter food %s nutrient %s: %w", slug, columns[i].id, err)
			}
			if amount.IsUnknown() {
				continue
			}
			column := columns[i]
			item.Nutrients = append(item.Nutrients, catalog.NutrientValue{
				NutrientID: column.id, Unit: column.unit, Amount: amount, Basis: basis, BasisUnit: "g",
				Evidence: catalog.EvidenceSource, SourceRef: source,
			})
		}
		out[slug] = item
	}
	return out, nil
}
