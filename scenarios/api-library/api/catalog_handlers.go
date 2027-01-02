package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func listAPIsHandler(w http.ResponseWriter, r *http.Request) {
	// Add context with timeout to prevent hanging
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	category := r.URL.Query().Get("category")
	status := r.URL.Query().Get("status")

	items, err := repository.New(db).ListAPIs(ctx, category, status)
	if err != nil {
		slog.Error("failed to fetch APIs", "error", err)
		http.Error(w, "Failed to fetch APIs", http.StatusInternalServerError)
		return
	}
	apis := make([]API, 0, len(items))
	for _, item := range items {
		apis = append(apis, API{ID: item.ID, Name: item.Name, Provider: item.Provider, Description: item.Description, Category: item.Category, Status: item.Status})
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, apis)
}

// sanitizeString escapes HTML to prevent XSS attacks
func sanitizeString(s string) string {
	return html.EscapeString(s)
}

// sanitizeStringSlice escapes HTML in all slice elements
func sanitizeStringSlice(slice []string) []string {
	if slice == nil {
		return nil
	}
	result := make([]string, len(slice))
	for i, s := range slice {
		result[i] = html.EscapeString(s)
	}
	return result
}

func createAPIHandler(w http.ResponseWriter, r *http.Request) {
	var api API
	if err := json.NewDecoder(r.Body).Decode(&api); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(api.Name) == "" || strings.TrimSpace(api.Provider) == "" {
		catalogError(w, 400, "name and provider are required")
		return
	}
	if api.Status == "" {
		api.Status = "active"
	}
	if api.AuthType == "" {
		api.AuthType = "none"
	}
	// Sanitize all string inputs to prevent XSS
	api.Name = sanitizeString(api.Name)
	api.Provider = sanitizeString(api.Provider)
	api.Description = sanitizeString(api.Description)
	api.BaseURL = sanitizeString(api.BaseURL)
	api.DocumentationURL = sanitizeString(api.DocumentationURL)
	api.PricingURL = sanitizeString(api.PricingURL)
	api.Category = sanitizeString(api.Category)
	api.Status = sanitizeString(api.Status)
	api.AuthType = sanitizeString(api.AuthType)
	api.SourceURL = sanitizeString(api.SourceURL)
	api.Tags = sanitizeStringSlice(api.Tags)
	api.Capabilities = sanitizeStringSlice(api.Capabilities)

	api.ID = uuid.New().String()
	api.CreatedAt = time.Now()
	api.UpdatedAt = time.Now()
	api.LastRefreshed = time.Now()

	createdAt, updatedAt, err := repository.New(db).CreateAPI(r.Context(), repository.CatalogAPI{
		ID: api.ID, Name: api.Name, Provider: api.Provider, Description: api.Description, BaseURL: api.BaseURL,
		DocumentationURL: api.DocumentationURL, PricingURL: api.PricingURL, Category: api.Category, Status: api.Status,
		AuthType: api.AuthType, Tags: api.Tags, Capabilities: api.Capabilities, SourceURL: api.SourceURL,
	})
	api.CreatedAt, api.UpdatedAt = createdAt, updatedAt

	if !mutationResult(w, err) {
		return
	}

	// Trigger webhook event for API creation
	if webhookManager != nil {
		webhookManager.TriggerEventContext(r.Context(), "api.created", map[string]interface{}{
			"api_id":   api.ID,
			"name":     api.Name,
			"provider": api.Provider,
			"category": api.Category,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, api)
}

func getAPIHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	item, err := repository.New(db).API(r.Context(), apiID)

	if err == sql.ErrNoRows {
		catalogError(w, 404, "API not found")
		return
	} else if err != nil {
		slog.Error("failed to fetch API", "api_id", apiID, "error", err)
		http.Error(w, "Failed to fetch API", http.StatusInternalServerError)
		return
	}

	api := API{
		ID: item.ID, Name: item.Name, Provider: item.Provider, Description: item.Description, BaseURL: item.BaseURL,
		DocumentationURL: item.DocumentationURL, PricingURL: item.PricingURL, Category: item.Category, Status: item.Status,
		AuthType: item.AuthType, Tags: item.Tags, Capabilities: item.Capabilities, Version: item.Version, CreatedAt: item.CreatedAt,
		UpdatedAt: item.UpdatedAt, LastRefreshed: item.LastRefreshed, SourceURL: item.SourceURL,
	}

	// Ensure arrays are not nil
	if api.Tags == nil {
		api.Tags = []string{}
	}
	if api.Capabilities == nil {
		api.Capabilities = []string{}
	}

	notes, err := loadNotes(r.Context(), apiID)
	if err != nil {
		catalogError(w, 500, "failed to fetch notes")
		return
	}
	response := map[string]interface{}{
		"api":   api,
		"notes": notes,
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, response)
}

func getAPIEndpointsHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	// Fetch endpoints
	rows, err := repository.New(db).APIEndpoints(r.Context(), apiID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var endpoints []map[string]interface{}
	for rows.Next() {
		endpoint, err := scanAPIEndpoint(rows)
		if err != nil {
			continue
		}
		endpoints = append(endpoints, endpoint)
	}

	// If no endpoints, return empty array instead of null
	if endpoints == nil {
		endpoints = []map[string]interface{}{}
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, endpoints)
}

func scanAPIEndpoint(rows *sql.Rows) (map[string]interface{}, error) {
	var id, path, method string
	var description, rateLimitPeriod, requestSchema, responseSchema, authDetails sql.NullString
	var rateLimitRequests sql.NullInt64
	var requiresAuth bool
	var createdAt, updatedAt time.Time
	if err := rows.Scan(&id, &path, &method, &description, &rateLimitRequests, &rateLimitPeriod,
		&requestSchema, &responseSchema, &requiresAuth, &authDetails, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	endpoint := map[string]interface{}{"id": id, "path": path, "method": method, "requires_auth": requiresAuth, "created_at": createdAt, "updated_at": updatedAt}
	addNullableEndpointFields(endpoint, description, rateLimitPeriod, requestSchema, responseSchema, authDetails, rateLimitRequests)
	return endpoint, nil
}

func addNullableEndpointFields(endpoint map[string]interface{}, description, rateLimitPeriod, requestSchema, responseSchema, authDetails sql.NullString, rateLimitRequests sql.NullInt64) {
	if description.Valid {
		endpoint["description"] = description.String
	}
	if rateLimitRequests.Valid {
		endpoint["rate_limit_requests"] = rateLimitRequests.Int64
	}
	if rateLimitPeriod.Valid {
		endpoint["rate_limit_period"] = rateLimitPeriod.String
	}
	if requestSchema.Valid {
		endpoint["request_schema"] = json.RawMessage(requestSchema.String)
	}
	if responseSchema.Valid {
		endpoint["response_schema"] = json.RawMessage(responseSchema.String)
	}
	if authDetails.Valid {
		endpoint["auth_details"] = json.RawMessage(authDetails.String)
	}
}

func getNotesHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	notes, err := loadNotes(r.Context(), apiID)
	if err != nil {
		catalogError(w, 500, "failed to fetch notes")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, notes)
}

func loadNotes(ctx context.Context, id string) ([]Note, error) {
	items, err := repository.New(db).Notes(ctx, id)
	if err != nil {
		return nil, err
	}
	notes := make([]Note, 0, len(items))
	for _, item := range items {
		notes = append(notes, Note{ID: item.ID, APIID: item.APIID, Content: item.Content, Type: item.Type, CreatedAt: item.CreatedAt, CreatedBy: item.CreatedBy})
	}
	return notes, nil
}

func addNoteHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	var note Note
	if err := json.NewDecoder(r.Body).Decode(&note); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Sanitize inputs to prevent XSS
	note.Content = sanitizeString(note.Content)
	note.Type = sanitizeString(note.Type)
	note.CreatedBy = sanitizeString(note.CreatedBy)

	note.ID = uuid.New().String()
	note.APIID = apiID
	note.CreatedAt = time.Now()
	if note.CreatedBy == "" {
		note.CreatedBy = "user"
	}

	createdAt, err := repository.New(db).CreateNote(r.Context(), repository.CatalogNote{ID: note.ID, APIID: note.APIID, Content: note.Content, Type: note.Type, CreatedBy: note.CreatedBy})
	note.CreatedAt = createdAt
	if !mutationResult(w, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, note)
}

func getConfiguredAPIsHandler(w http.ResponseWriter, r *http.Request) {
	results, err := repository.New(db).ConfiguredAPIs(r.Context())
	if err != nil {
		http.Error(w, "Failed to fetch configured APIs", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, results)
}

func markConfiguredHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	var config struct {
		Environment string `json:"environment"`
		Notes       string `json:"notes"`
	}

	if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if config.Environment == "" {
		config.Environment = "development"
	}

	err := repository.New(db).MarkConfigured(r.Context(), apiID, config.Environment, config.Notes)
	if !mutationResult(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
