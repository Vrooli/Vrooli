package starter

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

const (
	DemoWorkspaceID            = "nooch-demo"
	DemoWorkspaceName          = "Nooch demo"
	defaultWorkspaceID         = "nooch-daily"
	DefaultWorkspaceID         = defaultWorkspaceID
	starterRecipePrefix        = "nooch-starter-"
	foodEvidenceRevision int64 = 15
	iodineDatabaseSource       = "https://www.ars.usda.gov/ARSUserFiles/80400535/Data/Iodine/IODINE_DATABASE_RELEASE_4_PER_100G.pdf"
)

// These foods have direct NDB matches in the USDA/FDA/ODS-NIH iodine database:
// apples 09003, avocado 09037, garlic 11215, tomatoes 11529, onions 11282,
// pears 09252, quinoa 20137, spinach 11457, walnuts 12155, brown rice 20041,
// soy milk 16222, tap water 14411, and iodized table salt 02047. Canned black beans (TDS 527),
// canned chickpeas (TDS 545), canned kidney beans (TDS 528), and cooked lentils
// (TDS 546) match Release 4 FDA preparation categories. The raw lentil row is
// USDA SR Legacy FDC 172420 and has no Release 4 iodine match. foods.csv stores
// the reported Release 4 means per 100 g; a reported zero remains distinct
// from an unreported iodine value. Additional produce, pulse, and grain rows
// are pinned to USDA FoodData Central SR Legacy April 2018 records.
var iodineDatabaseFoods = map[string]bool{
	"apple": true, "avocado": true, "black-beans": true, "brown-rice": true,
	"chickpeas": true, "fresh-tomato": true, "garlic": true, "iodized-salt": true,
	"kidney-beans": true, "lentils-cooked": true, "onion": true, "pear": true,
	"quinoa-cooked": true, "soy-milk": true, "spinach": true, "walnuts": true, "water": true,
}

// foods.csv stores nutrient values by food identity. Most generic rows use
// USDA FoodData Central SR Legacy values per 100 g; the Silk row is a dated
// manufacturer label per 100 ml, and listed iodine values use the separate
// USDA/FDA/ODS-NIH iodine database. Blank cells represent unreported values
// and must never be converted to zero.
//
//go:embed foods.csv
var foodData string

func EnsureDefault(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock) error {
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
func ReconcileMealSlots(ctx context.Context, db database.SQLTxExecutor) error {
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
	// Starter catalogs grow over time. Reconcile missing bundled originals for
	// existing workspaces too; stable starter IDs make this repeatable, and
	// existing user recipes and starter copies are never rewritten.
	missing := make([]meal, 0)
	for _, example := range recipes() {
		if _, found := findPrivateCopy(existing, workspaceID, example.key); found {
			continue
		}
		missing = append(missing, example)
	}
	if len(missing) == 0 {
		return nil
	}
	foods, err := foodRevisions(workspaceID)
	if err != nil {
		return err
	}
	for _, example := range missing {
		if _, err := saveRecipe(ctx, tx, clock, workspaceID, example, foods); err != nil {
			return fmt.Errorf("install starter recipe %s: %w", example.key, err)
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
			ID: id, Revision: foodEvidenceRevision, WorkspaceID: workspaceID, ConceptID: id,
			Name: fdcDescription, Preparation: fdcDescription, ServingQuantity: basis, ServingUnit: "g",
			SourceType: "usda_fdc", SourceRef: source,
		}
		basisUnit, evidenceKind := "g", catalog.EvidenceSource
		if slug == "silk-unsweet-soymilk" {
			basisUnit, evidenceKind = "ml", catalog.EvidenceLabel
			item.ServingUnit = basisUnit
			item.SourceType = "manufacturer_label"
			item.SourceRef = "https://www.silk.com/plant-based-products/soymilk/unsweet-soymilk"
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
			nutrientSource := item.SourceRef
			nutrientEvidence := evidenceKind
			if column.id == "iodine" && iodineDatabaseFoods[slug] {
				nutrientSource = iodineDatabaseSource
				if slug == "iodized-salt" {
					// Release 4 reports a population mean across salt samples, not
					// the iodine concentration of the operator's specific package.
					// Preserve the value and source while keeping it out of exact
					// nutrient totals until label evidence is available.
					nutrientEvidence = catalog.EvidenceEstimate
				}
			}
			item.Nutrients = append(item.Nutrients, catalog.NutrientValue{
				NutrientID: column.id, Unit: column.unit, Amount: amount, Basis: basis, BasisUnit: basisUnit,
				Evidence: nutrientEvidence, SourceRef: nutrientSource,
			})
		}
		out[slug] = item
	}
	return out, nil
}
