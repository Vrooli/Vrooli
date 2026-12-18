package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"nutrition-planner/internal/recipe"
)

// Restore identity metadata after all recipe IDs have been allocated.
func restoreRecipeCollection(ctx context.Context, tx *sql.Tx, envelope Export, history map[string][]Recipe, remap map[string]string) error {
	for _, record := range envelope.Records {
		if record.Kind != "recipe" || len(history[record.ID]) == 0 {
			continue
		}
		var metadata recipeCollectionMetadata
		if err := json.Unmarshal(record.Data, &metadata); err != nil {
			return err
		}
		if !metadata.Favorite && metadata.Origin == nil && metadata.Curated == nil && metadata.Archived == nil {
			continue
		}
		var origin recipe.Origin
		if metadata.Origin != nil {
			origin = *metadata.Origin
			if origin.RecipeID == "" || origin.RecipeID == record.ID || origin.Revision < 1 {
				return fmt.Errorf("invalid adaptation source for recipe %q", record.ID)
			}
			if mapped := remap[origin.RecipeID]; mapped != "" {
				origin.RecipeID = mapped
			}
		}
		id := record.ID
		if mapped := remap[id]; mapped != "" {
			id = mapped
		}
		if metadata.Favorite || origin.RecipeID != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_collection_metadata(recipe_id,favorite,source_recipe_id,source_revision) VALUES(?,?,?,?)`, id, metadata.Favorite, origin.RecipeID, origin.Revision); err != nil {
				return err
			}
		}
		if metadata.Curated != nil {
			if err := storeCuratedRecipeSource(ctx, tx, id, metadata.Curated); err != nil {
				return err
			}
		}
		if metadata.Archived != nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_archives(recipe_id,archived) VALUES(?,?)`, id, *metadata.Archived); err != nil {
				return err
			}
		}
	}
	return nil
}

func storeCuratedRecipeSource(ctx context.Context, tx *sql.Tx, id string, source *recipe.CuratedSource) error {
	if source.Key == "" || source.Revision < 1 || source.Attribution == "" || source.Rights == "" {
		return fmt.Errorf("invalid curated source for recipe %q", id)
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO recipe_collection_metadata(recipe_id,curated_source_json) VALUES(?,?)
		ON CONFLICT(recipe_id) DO UPDATE SET curated_source_json=excluded.curated_source_json`, id, string(raw))
	return err
}
