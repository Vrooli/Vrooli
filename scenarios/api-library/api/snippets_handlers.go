package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

// CreateSnippetRequest represents the request to create a new snippet
type CreateSnippetRequest struct {
	APIID                string                 `json:"api_id"`
	Title                string                 `json:"title"`
	Description          string                 `json:"description"`
	Language             string                 `json:"language"`
	Framework            string                 `json:"framework,omitempty"`
	Code                 string                 `json:"code"`
	Dependencies         map[string]interface{} `json:"dependencies,omitempty"`
	EnvironmentVariables []string               `json:"environment_variables,omitempty"`
	Prerequisites        string                 `json:"prerequisites,omitempty"`
	SnippetType          string                 `json:"snippet_type"`
	Tags                 []string               `json:"tags,omitempty"`
	Tested               bool                   `json:"tested"`
	Official             bool                   `json:"official"`
	EndpointID           string                 `json:"endpoint_id,omitempty"`
	SourceURL            string                 `json:"source_url,omitempty"`
	Version              string                 `json:"version,omitempty"`
}

func scanSnippet(row interface{ Scan(...any) error }) (IntegrationSnippet, error) {
	var s IntegrationSnippet
	var deps []byte
	var environment, tags postgres.StringArray
	err := row.Scan(&s.ID, &s.APIID, &s.Title, &s.Description, &s.Language, &s.Framework,
		&s.Code, &deps, &environment, &s.Prerequisites,
		&s.SnippetType, &tags, &s.Tested, &s.Official, &s.CommunityVerified,
		&s.UsageCount, &s.HelpfulCount, &s.NotHelpfulCount, &s.EndpointID, &s.CreatedAt,
		&s.UpdatedAt, &s.CreatedBy, &s.SourceURL, &s.Version, &s.LastVerified, &s.APIName, &s.APIProvider)
	if err == nil && len(deps) > 0 {
		err = json.Unmarshal(deps, &s.Dependencies)
	}
	s.EnvironmentVariables, s.Tags = []string(environment), []string(tags)
	return s, err
}

func getSnippetsHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := repository.New(db).Snippets(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		http.Error(w, "Error fetching snippets", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	snippets := []IntegrationSnippet{}
	for rows.Next() {
		s, err := scanSnippet(rows)
		if err != nil {
			http.Error(w, "Error reading snippet", http.StatusInternalServerError)
			return
		}
		snippets = append(snippets, s)
	}
	writeSnippets(w, rows, snippets)
}

func writeSnippets[T any](w http.ResponseWriter, rows *sql.Rows, snippets []T) {
	if rows.Err() != nil {
		http.Error(w, "Error reading snippets", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"snippets": snippets, "count": len(snippets)})
}

// createSnippetHandler creates a new integration snippet
func createSnippetHandler(w http.ResponseWriter, r *http.Request) {
	req, err := parseCreateSnippetRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Generate new ID
	snippetID := uuid.New().String()

	// Prepare dependencies as JSON
	var depsJSON []byte
	if req.Dependencies != nil {
		depsJSON, _ = json.Marshal(req.Dependencies)
	}

	// Prepare optional fields
	var endpointID *string
	if req.EndpointID != "" {
		endpointID = &req.EndpointID
	}

	createdAt, updatedAt, err := repository.New(db).CreateSnippet(r.Context(), snippetID, req.APIID, req.Title, req.Description,
		req.Language, req.Framework, req.Code, depsJSON, req.EnvironmentVariables, req.Prerequisites,
		req.SnippetType, req.Tags, req.Tested, req.Official, endpointID, req.SourceURL, req.Version, "submitted")
	if err != nil {
		slog.Error("failed to create integration snippet", "api_id", req.APIID, "error", err)
		http.Error(w, "Error creating snippet", http.StatusInternalServerError)
		return
	}

	// Return the created snippet
	snippet := IntegrationSnippet{
		ID:                   snippetID,
		APIID:                req.APIID,
		Title:                req.Title,
		Description:          req.Description,
		Language:             req.Language,
		Framework:            req.Framework,
		Code:                 req.Code,
		Dependencies:         req.Dependencies,
		EnvironmentVariables: req.EnvironmentVariables,
		Prerequisites:        req.Prerequisites,
		SnippetType:          req.SnippetType,
		Tags:                 req.Tags,
		Tested:               req.Tested,
		Official:             req.Official,
		EndpointID:           endpointID,
		SourceURL:            req.SourceURL,
		Version:              req.Version,
		CreatedAt:            createdAt,
		UpdatedAt:            updatedAt,
		CreatedBy:            "submitted",
		UsageCount:           0,
		HelpfulCount:         0,
		NotHelpfulCount:      0,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, snippet)
}

func parseCreateSnippetRequest(r *http.Request) (CreateSnippetRequest, error) {
	var req CreateSnippetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return req, errors.New("Invalid request body")
	}
	req.APIID = mux.Vars(r)["id"]
	if req.Title == "" || req.Code == "" || req.Language == "" || req.SnippetType == "" {
		return req, errors.New("Missing required fields: title, code, language, snippet_type")
	}
	if req.Official || req.Tested {
		return req, errors.New("Official and tested status require independent review")
	}
	return req, nil
}

// getPopularSnippetsHandler returns the most popular snippets across all APIs
func getPopularSnippetsHandler(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 100 {
			limit = l
		}
	}

	languageFilter := r.URL.Query().Get("language")
	typeFilter := r.URL.Query().Get("type")

	rows, err := repository.New(db).PopularSnippets(r.Context(), limit, languageFilter, typeFilter)
	if err != nil {
		http.Error(w, "Error fetching popular snippets", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type PopularSnippet struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		Language     string `json:"language"`
		SnippetType  string `json:"snippet_type"`
		APIName      string `json:"api_name"`
		APIProvider  string `json:"api_provider"`
		HelpfulCount int    `json:"helpful_count"`
		UsageCount   int    `json:"usage_count"`
		Official     bool   `json:"official"`
		Tested       bool   `json:"tested"`
	}

	snippets := []PopularSnippet{}
	for rows.Next() {
		var snippet PopularSnippet
		err := rows.Scan(
			&snippet.ID, &snippet.Title, &snippet.Description,
			&snippet.Language, &snippet.SnippetType,
			&snippet.APIName, &snippet.APIProvider,
			&snippet.HelpfulCount, &snippet.UsageCount,
			&snippet.Official, &snippet.Tested,
		)
		if err != nil {
			http.Error(w, "Error reading popular snippet", http.StatusInternalServerError)
			return
		}
		snippets = append(snippets, snippet)
	}

	writeSnippets(w, rows, snippets)
}

// voteSnippetHandler handles voting on snippet helpfulness
func voteSnippetHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	snippetID := vars["snippet_id"]

	var req struct {
		Helpful *bool `json:"helpful"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Helpful == nil {
		http.Error(w, "helpful is required", http.StatusBadRequest)
		return
	}
	rowsAffected, err := repository.New(db).VoteSnippet(r.Context(), snippetID, *req.Helpful)
	if err != nil {
		http.Error(w, "Error updating vote", http.StatusInternalServerError)
		return
	}
	if rowsAffected == 0 {
		http.Error(w, "Snippet not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]string{
		"status":  "success",
		"message": "Vote recorded",
	})
}

// Record usage and return the same version in one bounded database operation.
func getSnippetByIDHandler(w http.ResponseWriter, r *http.Request) {
	snippet, err := scanSnippet(repository.New(db).RecordSnippetView(r.Context(), mux.Vars(r)["snippet_id"]))
	if err == sql.ErrNoRows {
		http.Error(w, "Snippet not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Error fetching snippet", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, snippet)
}
