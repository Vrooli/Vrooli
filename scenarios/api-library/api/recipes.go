package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

const recipeColumns = `id,api_id,name,COALESCE(description,''),use_case,steps,prerequisites,
 COALESCE(expected_outcome,''),COALESCE(estimated_time_minutes,0),COALESCE(difficulty_level,''),
 related_api_ids,COALESCE(times_used,0),COALESCE(success_rate,0),COALESCE(rating,0),COALESCE(rating_count,0),
 created_at, updated_at, COALESCE(created_by,''), COALESCE(last_updated_by,''),tags`
const recipeSelect = "SELECT " + recipeColumns + " FROM integration_recipes"

func scanRecipe(row interface{ Scan(...any) error }) (IntegrationRecipe, error) {
	var r IntegrationRecipe
	var steps, prereq []byte
	err := row.Scan(&r.ID, &r.APIID, &r.Name, &r.Description, &r.UseCase, &steps, &prereq,
		&r.ExpectedOutcome, &r.EstimatedTimeMinutes, &r.DifficultyLevel, pq.Array(&r.RelatedAPIIDs),
		&r.TimesUsed, &r.SuccessRate, &r.Rating, &r.RatingCount, &r.CreatedAt, &r.UpdatedAt, &r.CreatedBy, &r.LastUpdatedBy, pq.Array(&r.Tags))
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(steps, &r.Steps); err != nil {
		return r, err
	}
	if len(prereq) > 0 {
		err = json.Unmarshal(prereq, &r.Prerequisites)
	}
	return r, err
}

// Recipe handlers

func getRecipesHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	rows, err := db.QueryContext(r.Context(), recipeSelect+" WHERE api_id=$1 ORDER BY rating DESC, times_used DESC", apiID)
	if err != nil {
		http.Error(w, "Failed to fetch recipes", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	recipes := []IntegrationRecipe{}
	for rows.Next() {
		recipe, err := scanRecipe(rows)
		if err != nil {
			http.Error(w, "Failed to read recipe", http.StatusInternalServerError)
			return
		}
		recipes = append(recipes, recipe)
	}
	if rows.Err() != nil {
		http.Error(w, "Failed to read recipes", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]interface{}{
		"recipes": recipes,
		"count":   len(recipes),
	})
}

func createRecipeHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	var recipe IntegrationRecipe
	if err := json.NewDecoder(r.Body).Decode(&recipe); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if recipe.Name == "" || recipe.Description == "" || recipe.UseCase == "" {
		http.Error(w, "Name, description, and use_case are required", http.StatusBadRequest)
		return
	}

	recipe.ID = uuid.New().String()
	recipe.APIID = apiID
	if recipe.CreatedBy == "" {
		recipe.CreatedBy = "api"
	}
	recipe.LastUpdatedBy = recipe.CreatedBy
	if recipe.DifficultyLevel == "" {
		recipe.DifficultyLevel = "intermediate"
	}

	stepsJSON, _ := json.Marshal(recipe.Steps)
	prereqJSON, _ := json.Marshal(recipe.Prerequisites)

	query := `
		INSERT INTO integration_recipes (
			id, api_id, name, description, use_case, steps, prerequisites,
			expected_outcome, estimated_time_minutes, difficulty_level,
			related_api_ids, tags, created_by, last_updated_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING ` + recipeColumns

	recipe, err := scanRecipe(db.QueryRowContext(r.Context(),
		query, recipe.ID, apiID, recipe.Name, recipe.Description, recipe.UseCase,
		string(stepsJSON), string(prereqJSON), recipe.ExpectedOutcome,
		recipe.EstimatedTimeMinutes, recipe.DifficultyLevel,
		pq.Array(recipe.RelatedAPIIDs), pq.Array(recipe.Tags), recipe.CreatedBy, recipe.LastUpdatedBy,
	))
	if err != nil {
		http.Error(w, "Failed to create recipe", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, recipe)
}

func getRecipeHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	recipeID := vars["id"]

	recipe, err := scanRecipe(db.QueryRowContext(r.Context(), recipeSelect+" WHERE id=$1", recipeID))
	if err == sql.ErrNoRows {
		http.Error(w, "Recipe not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "Failed to fetch recipe", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, recipe)
}

func updateRecipeHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	recipeID := vars["id"]

	var recipe IntegrationRecipe
	if err := json.NewDecoder(r.Body).Decode(&recipe); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if recipe.LastUpdatedBy == "" {
		recipe.LastUpdatedBy = "api"
	}

	stepsJSON, _ := json.Marshal(recipe.Steps)
	prereqJSON, _ := json.Marshal(recipe.Prerequisites)

	query := `
		UPDATE integration_recipes
		SET name = $2, description = $3, use_case = $4, steps = $5,
			prerequisites = $6, expected_outcome = $7, estimated_time_minutes = $8,
			difficulty_level = $9, related_api_ids = $10, tags = $11,
			updated_at = CURRENT_TIMESTAMP, last_updated_by = $12
		WHERE id = $1
		RETURNING ` + recipeColumns

	recipe, err := scanRecipe(db.QueryRowContext(r.Context(),
		query, recipeID, recipe.Name, recipe.Description, recipe.UseCase,
		string(stepsJSON), string(prereqJSON), recipe.ExpectedOutcome,
		recipe.EstimatedTimeMinutes, recipe.DifficultyLevel,
		pq.Array(recipe.RelatedAPIIDs), pq.Array(recipe.Tags),
		recipe.LastUpdatedBy,
	))

	if err == sql.ErrNoRows {
		http.Error(w, "Recipe not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "Failed to update recipe", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, recipe)
}

func deleteRecipeHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	recipeID := vars["id"]

	query := `DELETE FROM integration_recipes WHERE id = $1`
	result, err := db.ExecContext(r.Context(), query, recipeID)
	if err != nil {
		http.Error(w, "Failed to delete recipe", http.StatusInternalServerError)
		return
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil || rowsAffected == 0 {
		http.Error(w, "Recipe not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func getSuccessfulRecipesHandler(w http.ResponseWriter, r *http.Request) {
	minSuccessRate := 0.7
	if rate := r.URL.Query().Get("min_success_rate"); rate != "" {
		if parsed, err := strconv.ParseFloat(rate, 64); err == nil {
			minSuccessRate = parsed
		}
	}

	limit := 20
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	query := `
		SELECT id, api_id, name, COALESCE(description,''), use_case,
               success_rate, COALESCE(rating,0), times_used, COALESCE(difficulty_level,'')
		FROM integration_recipes
		WHERE success_rate >= $1 AND times_used >= 10
		ORDER BY success_rate DESC, rating DESC
		LIMIT $2
	`

	rows, err := db.QueryContext(r.Context(), query, minSuccessRate, limit)
	if err != nil {
		http.Error(w, "Failed to fetch successful recipes", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	recipes := []map[string]interface{}{}
	for rows.Next() {
		var id, apiID, name, description, useCase, difficulty string
		var successRate, rating float64
		var timesUsed int

		err := rows.Scan(&id, &apiID, &name, &description, &useCase,
			&successRate, &rating, &timesUsed, &difficulty)
		if err != nil {
			http.Error(w, "Failed to read recipe", http.StatusInternalServerError)
			return
		}

		recipes = append(recipes, map[string]interface{}{
			"id":               id,
			"api_id":           apiID,
			"name":             name,
			"description":      description,
			"use_case":         useCase,
			"success_rate":     successRate,
			"rating":           rating,
			"times_used":       timesUsed,
			"difficulty_level": difficulty,
		})
	}

	if rows.Err() != nil {
		http.Error(w, "Failed to read recipes", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]interface{}{
		"recipes": recipes,
		"count":   len(recipes),
	})
}
