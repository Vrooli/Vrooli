package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

// Export handlers
func exportAPIsHandler(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		http.Error(w, "format must be json or csv", http.StatusBadRequest)
		return
	}

	// Check if database is connected
	if db == nil {
		slog.Error("API export failed because the database connection is nil")
		http.Error(w, "Database not connected", http.StatusInternalServerError)
		return
	}

	items, err := repository.New(db).ExportAPIs(r.Context())
	if err != nil {
		slog.Error("API export query failed", "error", err)
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	apis := make([]API, 0, len(items))
	for _, i := range items {
		apis = append(apis, API{ID: i.ID, Name: i.Name, Provider: i.Provider, Description: i.Description, BaseURL: i.BaseURL, DocumentationURL: i.DocumentationURL, PricingURL: i.PricingURL, Category: i.Category, Status: i.Status, AuthType: i.AuthType, Tags: i.Tags, Capabilities: i.Capabilities, Version: i.Version, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt, LastRefreshed: i.LastRefreshed, SourceURL: i.SourceURL})
	}

	slog.Info("exporting API catalog", "record_count", len(apis))

	writeAPIExport(w, apis, format)
}

func writeAPIExport(w http.ResponseWriter, apis []API, format string) {
	switch format {
	case "csv":
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=api-library.csv")
		writer := csv.NewWriter(w)
		if err := writer.Write([]string{"Name", "Provider", "Category", "Status", "Description", "BaseURL", "DocumentationURL", "Tags"}); err != nil {
			return
		}
		for _, api := range apis {
			if err := writer.Write([]string{
				csvExportCell(api.Name), csvExportCell(api.Provider), csvExportCell(api.Category), csvExportCell(api.Status), csvExportCell(api.Description),
				csvExportCell(api.BaseURL), csvExportCell(api.DocumentationURL), csvExportCell(strings.Join(api.Tags, ";")),
			}); err != nil {
				return
			}
		}
		writer.Flush()
	default:
		// JSON format (default)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=api-library.json")
		httpjson.Encode(w, apis)
	}
}

// csvExportCell prevents spreadsheet formula execution while preserving normal
// catalog values and relying on encoding/csv for structural escaping.
func csvExportCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}

// Category and tag handlers
func getCategoriesHandler(w http.ResponseWriter, r *http.Request) {
	items, err := repository.New(db).CategoryCounts(r.Context())
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, items)
}

func getTagsHandler(w http.ResponseWriter, r *http.Request) {
	tags, err := repository.New(db).TagCounts(r.Context())
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, tags)
}

func updateAPITagsHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	var request struct {
		Tags []string `json:"tags"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	updatedAPI, err := repository.New(db).UpdateTags(r.Context(), apiID, request.Tags)

	if !mutationResult(w, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, updatedAPI)
}

func updateAPIStatusHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	var request struct {
		Status     string  `json:"status"`
		SunsetDate *string `json:"sunset_date,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate status
	validStatuses := []string{"active", "deprecated", "sunset", "beta"}
	isValid := false
	for _, s := range validStatuses {
		if request.Status == s {
			isValid = true
			break
		}
	}

	if !isValid {
		http.Error(w, "Invalid status. Must be one of: active, deprecated, sunset, beta", http.StatusBadRequest)
		return
	}

	var sunset *time.Time
	if request.SunsetDate != nil {
		parsed, err := time.Parse("2006-01-02", *request.SunsetDate)
		if err != nil {
			catalogError(w, 400, "invalid sunset_date")
			return
		}
		sunset = &parsed
	}
	updatedAPI, err := repository.New(db).UpdateStatus(r.Context(), apiID, request.Status, sunset)

	if !mutationResult(w, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, updatedAPI)
}

// compareAPIsHandler generates a comparison matrix for multiple APIs
func compareAPIsHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeComparisonRequest(w, r)
	if !ok {
		return
	}
	rows, err := repository.New(db).CompareAPIs(r.Context(), req.APIIDs)
	if err != nil {
		catalogError(w, 500, "failed to compare APIs")
		return
	}
	matrix, err := comparisonMatrix(rows, req.Attributes)
	if err != nil {
		catalogError(w, 500, "failed to read comparison")
		return
	}
	if len(matrix) != len(req.APIIDs) {
		catalogError(w, 404, "API not found")
		return
	}
	response := map[string]interface{}{
		"comparison_matrix": matrix,
		"attributes":        req.Attributes,
		"api_count":         len(matrix),
		"generated_at":      time.Now(),
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, response)
}

type comparisonRequest struct {
	APIIDs     []string `json:"api_ids"`
	Attributes []string `json:"attributes,omitempty"`
}

func decodeComparisonRequest(w http.ResponseWriter, r *http.Request) (comparisonRequest, bool) {
	var req comparisonRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return comparisonRequest{}, false
	}
	if len(req.APIIDs) < 2 {
		http.Error(w, "At least 2 API IDs required for comparison", http.StatusBadRequest)
		return comparisonRequest{}, false
	}
	ids, err := normalizeComparisonIDs(req.APIIDs)
	if err != nil {
		catalogError(w, 400, "expected distinct API ids")
		return comparisonRequest{}, false
	}
	req.APIIDs = ids
	if len(req.Attributes) == 0 {
		req.Attributes = []string{"pricing", "rate_limits", "auth_type", "category", "features", "status"}
	}
	return req, true
}

func normalizeComparisonIDs(rawIDs []string) ([]string, error) {
	ids := make([]string, len(rawIDs))
	seen := make(map[string]bool, len(rawIDs))
	for i, raw := range rawIDs {
		id, err := uuid.Parse(raw)
		if err != nil || seen[id.String()] {
			return nil, fmt.Errorf("expected distinct API ids")
		}
		ids[i] = id.String()
		seen[id.String()] = true
	}
	return ids, nil
}

func comparisonMatrix(rows []repository.ComparisonRow, attributes []string) (map[string]map[string]any, error) {
	matrix := map[string]map[string]any{}
	for _, row := range rows {
		var values map[string]json.RawMessage
		if json.Unmarshal(row.Values, &values) != nil {
			return nil, fmt.Errorf("invalid comparison values")
		}
		item := map[string]any{"name": row.Name, "provider": row.Provider}
		for _, key := range attributes {
			if key == "name" || key == "provider" {
				continue
			}
			item[key] = values[key]
		}
		matrix[row.ID] = item
	}
	return matrix, nil
}

// trackUsageHandler tracks API usage for analytics
func trackUsageHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	var req struct {
		Requests int     `json:"requests"`
		DataMB   float64 `json:"data_mb"`
		Errors   int     `json:"errors,omitempty"`
		UserID   string  `json:"user_id,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Requests <= 0 || req.Errors < 0 || req.Errors > req.Requests || req.DataMB < 0 {
		catalogError(w, 400, "invalid usage counts")
		return
	}
	// Insert usage data
	err := repository.New(db).TrackUsage(r.Context(), apiID, req.UserID, req.Requests, req.DataMB, req.Errors, time.Now())
	if err != nil {
		slog.Error("failed to track API usage", "error", err)
		http.Error(w, "Failed to track usage", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	httpjson.Encode(w, map[string]string{
		"status": "usage tracked",
		"api_id": apiID,
	})
}

// getAnalyticsHandler returns usage analytics for an API
func getAnalyticsHandler(w http.ResponseWriter, r *http.Request) {
	apiID, ok := catalogID(w, r)
	if !ok {
		return
	}

	timeRange := r.URL.Query().Get("range")
	if timeRange == "" {
		timeRange = "30d"
	}
	duration, ok := map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}[timeRange]
	if !ok {
		catalogError(w, 400, "invalid analytics range")
		return
	}
	since := time.Now().Add(-duration)
	// One snapshot for both the daily rows and overall totals.
	rows, err := repository.New(db).Analytics(r.Context(), apiID, since)
	if err != nil {
		catalogError(w, 500, "failed to retrieve analytics")
		return
	}
	var totalRequests, totalErrors, uniqueUsers int64
	var totalDataMB float64
	var errorRate *float64
	dailyStats := []map[string]any{}
	for _, row := range rows {
		if row.Day == nil {
			totalRequests, totalDataMB, totalErrors, uniqueUsers = row.Requests, row.DataMB, row.Errors, row.Users
			if row.Requests > 0 {
				percent := 100 * float64(row.Errors) / float64(row.Requests)
				errorRate = &percent
			}
		} else {
			dailyStats = append(dailyStats, map[string]any{"date": row.Day.Format("2006-01-02"), "requests": row.Requests, "data_mb": row.DataMB})
		}
	}

	response := map[string]interface{}{
		"api_id":     apiID,
		"time_range": timeRange,
		"since":      since,
		"summary": map[string]interface{}{
			"total_requests": totalRequests,
			"total_data_mb":  totalDataMB,
			"total_errors":   totalErrors,
			"error_rate":     errorRate,
			"unique_users":   uniqueUsers,
		},
		"daily_breakdown": dailyStats,
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, response)
}
