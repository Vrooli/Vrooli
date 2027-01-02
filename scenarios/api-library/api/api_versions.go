package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func trackAPIVersion(ctx context.Context, apiID string, newVersion string, changeSummary string, breakingChanges bool) error {
	return repository.New(db).TrackAPIVersion(ctx, apiID, newVersion, changeSummary, breakingChanges)
}

// getAPIVersionsHandler returns version history for an API
func getAPIVersionsHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	rows, err := repository.New(db).APIVersions(r.Context(), apiID)
	if err != nil {
		http.Error(w, "Failed to fetch version history", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var versions []APIVersion
	for rows.Next() {
		var v APIVersion
		if err := rows.Scan(&v.ID, &v.Version, &v.ChangeSummary, &v.BreakingChanges, &v.CreatedAt); err != nil {
			continue
		}
		v.APIID = apiID
		versions = append(versions, v)
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, versions)
}

// updateAPIVersionHandler updates API version with tracking
func updateAPIVersionHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	var req struct {
		Version         string `json:"version"`
		ChangeSummary   string `json:"change_summary"`
		BreakingChanges bool   `json:"breaking_changes"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Version == "" {
		http.Error(w, "Version is required", http.StatusBadRequest)
		return
	}

	// Track the version change
	if err := trackAPIVersion(r.Context(), apiID, req.Version, req.ChangeSummary, req.BreakingChanges); err != nil {
		http.Error(w, "Failed to track version change", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (c *SemanticSearchClient) storeEmbedding(ctx context.Context, apiID string, embedding []float32, name, provider, category string) error {
	// Convert float32 to float64 for JSON marshaling
	embedFloat64 := make([]float64, len(embedding))
	for i, v := range embedding {
		embedFloat64[i] = float64(v)
	}

	// Prepare the point for Qdrant
	point := map[string]interface{}{
		"id":     apiID,
		"vector": embedFloat64,
		"payload": map[string]interface{}{
			"api_id":   apiID,
			"name":     name,
			"provider": provider,
			"category": category,
		},
	}

	// Prepare the request
	reqBody := map[string]interface{}{
		"points": []map[string]interface{}{point},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal point: %w", err)
	}

	// Store in Qdrant
	url := fmt.Sprintf("%s/collections/%s/points?wait=true", c.QdrantURL, c.QdrantCollection)
	req, err := http.NewRequestWithContext(ctx, "PUT", url, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	if c.QdrantAPIKey != "" {
		req.Header.Set("api-key", c.QdrantAPIKey)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to store embedding: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to store embedding (status %d)", resp.StatusCode)
	}

	return nil
}
