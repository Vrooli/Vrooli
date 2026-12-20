package repository

import (
	"context"
	"database/sql"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

const recipeColumns = `id,api_id,name,COALESCE(description,''),use_case,steps,prerequisites,
 COALESCE(expected_outcome,''),COALESCE(estimated_time_minutes,0),COALESCE(difficulty_level,''),
 related_api_ids,COALESCE(times_used,0),COALESCE(success_rate,0),COALESCE(rating,0),COALESCE(rating_count,0),
 created_at,updated_at,COALESCE(created_by,''),COALESCE(last_updated_by,''),tags`

func (r Repository) Recipes(ctx context.Context, apiID string) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, "SELECT "+recipeColumns+" FROM integration_recipes WHERE api_id=$1 ORDER BY rating DESC,times_used DESC", apiID)
}

func (r Repository) CreateRecipe(ctx context.Context, id, apiID, name, description, useCase string, steps, prerequisites []byte,
	expected string, minutes int, difficulty string, related, tags []string, createdBy, updatedBy string,
) *sql.Row {
	query := `INSERT INTO integration_recipes (
	 id,api_id,name,description,use_case,steps,prerequisites,expected_outcome,estimated_time_minutes,difficulty_level,
	 related_api_ids,tags,created_by,last_updated_by
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING ` + recipeColumns
	return r.db.QueryRowContext(ctx, query, id, apiID, name, description, useCase, string(steps), string(prerequisites),
		expected, minutes, difficulty, postgres.Array(related), postgres.Array(tags), createdBy, updatedBy)
}

func (r Repository) Recipe(ctx context.Context, id string) *sql.Row {
	return r.db.QueryRowContext(ctx, "SELECT "+recipeColumns+" FROM integration_recipes WHERE id=$1", id)
}

func (r Repository) UpdateRecipe(ctx context.Context, id, name, description, useCase string, steps, prerequisites []byte,
	expected string, minutes int, difficulty string, related, tags []string, updatedBy string,
) *sql.Row {
	query := `UPDATE integration_recipes SET name=$2,description=$3,use_case=$4,steps=$5,prerequisites=$6,
	 expected_outcome=$7,estimated_time_minutes=$8,difficulty_level=$9,related_api_ids=$10,tags=$11,
	 updated_at=CURRENT_TIMESTAMP,last_updated_by=$12 WHERE id=$1 RETURNING ` + recipeColumns
	return r.db.QueryRowContext(ctx, query, id, name, description, useCase, string(steps), string(prerequisites),
		expected, minutes, difficulty, postgres.Array(related), postgres.Array(tags), updatedBy)
}

func (r Repository) DeleteRecipe(ctx context.Context, id string) (int64, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM integration_recipes WHERE id=$1", id)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (r Repository) SuccessfulRecipes(ctx context.Context, minimum float64, limit int) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT id,api_id,name,COALESCE(description,''),use_case,success_rate,
	 COALESCE(rating,0),times_used,COALESCE(difficulty_level,'') FROM integration_recipes
	 WHERE success_rate >= $1 AND times_used >= 10 ORDER BY success_rate DESC,rating DESC LIMIT $2`, minimum, limit)
}
