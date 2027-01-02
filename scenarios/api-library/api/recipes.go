package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

type IntegrationRecipe = repository.IntegrationRecipe

func scanRecipe(row interface{ Scan(...any) error }) (IntegrationRecipe, error) {
	var r IntegrationRecipe
	var steps, prereq []byte
	var related, tags postgres.StringArray
	err := row.Scan(&r.ID, &r.APIID, &r.Name, &r.Description, &r.UseCase, &steps, &prereq,
		&r.ExpectedOutcome, &r.EstimatedTimeMinutes, &r.DifficultyLevel, &related,
		&r.TimesUsed, &r.SuccessRate, &r.Rating, &r.RatingCount, &r.CreatedAt, &r.UpdatedAt, &r.CreatedBy, &r.LastUpdatedBy, &tags)
	if err != nil {
		return r, err
	}
	r.RelatedAPIIDs, r.Tags = []string(related), []string(tags)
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

	rows, err := repository.New(db).Recipes(r.Context(), apiID)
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

	recipe, err := scanRecipe(repository.New(db).CreateRecipe(r.Context(), recipe.ID, apiID, recipe.Name, recipe.Description,
		recipe.UseCase, stepsJSON, prereqJSON, recipe.ExpectedOutcome, recipe.EstimatedTimeMinutes,
		recipe.DifficultyLevel, recipe.RelatedAPIIDs, recipe.Tags, recipe.CreatedBy, recipe.LastUpdatedBy))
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

	recipe, err := scanRecipe(repository.New(db).Recipe(r.Context(), recipeID))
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

	recipe, err := scanRecipe(repository.New(db).UpdateRecipe(r.Context(), recipeID, recipe.Name, recipe.Description,
		recipe.UseCase, stepsJSON, prereqJSON, recipe.ExpectedOutcome, recipe.EstimatedTimeMinutes,
		recipe.DifficultyLevel, recipe.RelatedAPIIDs, recipe.Tags, recipe.LastUpdatedBy))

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

	rowsAffected, err := repository.New(db).DeleteRecipe(r.Context(), recipeID)
	if err != nil {
		http.Error(w, "Failed to delete recipe", http.StatusInternalServerError)
		return
	}

	if err != nil || rowsAffected == 0 {
		http.Error(w, "Recipe not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func getSuccessfulRecipesHandler(w http.ResponseWriter, r *http.Request) {
	minSuccessRate, limit := successfulRecipeParams(r)

	rows, err := repository.New(db).SuccessfulRecipes(r.Context(), minSuccessRate, limit)
	if err != nil {
		http.Error(w, "Failed to fetch successful recipes", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	recipes := []map[string]interface{}{}
	for rows.Next() {
		recipe, err := scanSuccessfulRecipe(rows)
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

func successfulRecipeParams(r *http.Request) (float64, int) {
	rate, limit := 0.7, 20
	if parsed, err := strconv.ParseFloat(r.URL.Query().Get("min_success_rate"), 64); err == nil && r.URL.Query().Get("min_success_rate") != "" {
		rate = parsed
	}
	if parsed, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && parsed > 0 && parsed <= 100 {
		limit = parsed
	}
	return rate, limit
}

func scanSuccessfulRecipe(rows *sql.Rows) (map[string]interface{}, error) {
	var id, apiID, name, description, useCase, difficulty string
	var successRate, rating float64
	var timesUsed int
	if err := rows.Scan(&id, &apiID, &name, &description, &useCase, &successRate, &rating, &timesUsed, &difficulty); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id": id, "api_id": apiID, "name": name, "description": description,
		"use_case": useCase, "success_rate": successRate, "rating": rating, "times_used": timesUsed, "difficulty_level": difficulty,
	}, nil
}
