package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	integrations "github.com/vrooli/scenarios/api-library/api/internal/discovery"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

func searchAPIsHandler(w http.ResponseWriter, r *http.Request) {
	response, cached, err := searchResponse(r)
	if err != nil {
		writeSearchError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if cached {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	httpjson.Encode(w, response)
}

func searchResponse(r *http.Request) (map[string]interface{}, bool, error) {
	searchReq, ok := parseSearchRequest(r)
	if !ok {
		if r.Method == http.MethodPost {
			return nil, false, errInvalidSearchBody
		}
		if _, exists := singleQueryValue(r.URL.Query(), "max_price"); exists {
			return nil, false, errInvalidMaxPrice
		}
		return nil, false, errInvalidConfiguredFilter
	}
	params, err := validateSearchRequest(searchReq)
	if err != nil {
		return nil, false, err
	}
	if cached, found := cachedSearch(r.Context(), params); found {
		return cached, true, nil
	}
	response, err := executeSearchResponse(r.Context(), params)
	if err != nil {
		return nil, false, err
	}
	if err := setCache(r.Context(), searchCacheKey(params), response, 5*time.Minute); err != nil {
		slog.Warn("failed to cache API search response", "error", err)
	}
	return response, false, nil
}

func cachedSearch(ctx context.Context, params SearchParams) (map[string]interface{}, bool) {
	cached, err := getFromCache(ctx, searchCacheKey(params))
	if err != nil {
		return nil, false
	}
	var response map[string]interface{}
	if err := json.Unmarshal(cached, &response); err != nil {
		slog.Warn("failed to decode cached API search response", "error", err)
		return nil, false
	}
	return response, true
}

func executeSearchResponse(ctx context.Context, params SearchParams) (map[string]interface{}, error) {
	results, method, err := performSearch(ctx, params)
	if err != nil {
		slog.Error("API search query failed", "error", err)
		return nil, fmt.Errorf("search failed: %w", err)
	}
	response := map[string]interface{}{"results": results, "count": len(results), "query": params.Query, "method": method}
	if includeDirectoryPreview(params) {
		directory, err := integrations.Preview(params.Query, params.Limit)
		if err != nil {
			return nil, integrationSearchError{err}
		}
		response["integrations"] = directory
	}
	return response, nil
}

func includeDirectoryPreview(params SearchParams) bool {
	return !params.RequireConfigured && params.MaxPrice == nil && len(params.Categories) == 0
}

var (
	errInvalidSearchBody       = fmt.Errorf("invalid search request body")
	errInvalidConfiguredFilter = fmt.Errorf("invalid configured filter")
	errInvalidMaxPrice         = fmt.Errorf("invalid max price")
)

type integrationSearchError struct{ err error }

func (e integrationSearchError) Error() string { return e.err.Error() }

func writeSearchError(w http.ResponseWriter, err error) {
	if err == errInvalidSearchBody {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if err == errInvalidConfiguredFilter {
		catalogError(w, http.StatusBadRequest, "invalid or conflicting configured filter")
		return
	}
	if err == errInvalidMaxPrice {
		catalogError(w, http.StatusBadRequest, "invalid max_price")
		return
	}
	if _, ok := err.(integrationSearchError); ok {
		http.Error(w, "Integration search unavailable", http.StatusServiceUnavailable)
		return
	}
	if err.Error() == "query parameter is required" || err.Error() == "invalid max_price" || err.Error() == "conflicting search filters" {
		catalogError(w, http.StatusBadRequest, err.Error())
		return
	}
	http.Error(w, "Search failed", http.StatusInternalServerError)
}

func parseSearchRequest(r *http.Request) (SearchRequest, bool) {
	if r.Method == http.MethodPost {
		defer r.Body.Close()
		var req SearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return SearchRequest{}, false
		}
		return req, true
	}
	return parseSearchQuery(r)
}

func parseSearchQuery(r *http.Request) (SearchRequest, bool) {
	values := r.URL.Query()
	req := SearchRequest{Query: strings.TrimSpace(values.Get("query"))}
	if req.Query == "" {
		req.Query = strings.TrimSpace(values.Get("q"))
	}
	if limit := strings.TrimSpace(values.Get("limit")); limit != "" {
		if parsed, err := strconv.Atoi(limit); err == nil {
			req.Limit = parsed
		}
	}
	configured, ok := parseConfiguredFilter(values)
	if !ok {
		return SearchRequest{}, false
	}
	req.Configured = configured
	price, ok := parseMaxPriceFilter(values)
	if !ok {
		return SearchRequest{}, false
	}
	req.MaxPrice = price
	req.Categories = values["category"]
	if categories := strings.TrimSpace(values.Get("categories")); categories != "" {
		req.Categories = append(req.Categories, strings.Split(categories, ",")...)
	}
	return req, true
}

func parseConfiguredFilter(values map[string][]string) (*bool, bool) {
	var configured *bool
	for _, key := range []string{"configured", "configured_only"} {
		value, exists := singleQueryValue(values, key)
		if !exists {
			continue
		}
		parsed, err := strconv.ParseBool(value)
		if err != nil || configured != nil && *configured != parsed {
			return nil, false
		}
		configured = &parsed
	}
	return configured, true
}

func parseMaxPriceFilter(values map[string][]string) (*float64, bool) {
	value, exists := singleQueryValue(values, "max_price")
	if !exists {
		return nil, true
	}
	price, err := parsePrice(value)
	if err != nil {
		return nil, false
	}
	return &price, true
}

func singleQueryValue(values map[string][]string, key string) (string, bool) {
	items, exists := values[key]
	if !exists {
		return "", false
	}
	if len(items) != 1 {
		return "", true
	}
	return strings.TrimSpace(items[0]), true
}

func validateSearchRequest(req SearchRequest) (SearchParams, error) {
	if filters := req.Filters; filters != nil && conflictingFilters(filters, req) {
		return SearchParams{}, fmt.Errorf("conflicting search filters")
	}
	params := normalizeSearchParams(req)
	if params.MaxPrice != nil && !validPrice(*params.MaxPrice) {
		return SearchParams{}, fmt.Errorf("invalid max_price")
	}
	if params.Query == "" {
		return SearchParams{}, fmt.Errorf("query parameter is required")
	}
	return params, nil
}

func conflictingFilters(filters *SearchFilters, req SearchRequest) bool {
	priceConflict := filters.MaxPrice != nil && req.MaxPrice != nil && *filters.MaxPrice != *req.MaxPrice
	configuredConflict := filters.Configured != nil && req.Configured != nil && *filters.Configured != *req.Configured
	return priceConflict || configuredConflict
}

func performSearch(ctx context.Context, params SearchParams) ([]SearchResult, string, error) {
	results, err := executeFullTextSearch(ctx, params)
	if err != nil {
		return nil, "keyword", err
	}
	return results, "keyword", nil
}

func initSemanticSearchClient() *SemanticSearchClient {
	return initSemanticSearchClientWithEnv(os.Getenv)
}

// initSemanticSearchClientWithEnv makes the deployment configuration contract
// testable without mutating process-wide environment state.
func initSemanticSearchClientWithEnv(getenv func(string) string) *SemanticSearchClient {
	qdrantURL := strings.TrimSpace(getenv("QDRANT_URL"))
	if qdrantURL == "" {
		qdrantURL = strings.TrimSpace(getenv("QDRANT_BASE_URL"))
	}
	if qdrantURL == "" {
		if port := strings.TrimSpace(getenv("RESOURCE_PORT_QDRANT")); port != "" {
			qdrantURL = fmt.Sprintf("http://localhost:%s", port)
		}
	}
	qdrantURL = strings.TrimRight(qdrantURL, "/")

	if qdrantURL == "" {
		slog.Info("semantic search disabled because Qdrant URL is missing")
		return nil
	}

	collection := strings.TrimSpace(getenv("QDRANT_COLLECTION"))
	if collection == "" {
		namespace, err := storage.ResolveNamespace(storage.NamespaceConfig{FallbackScenario: "api-library"})
		if err != nil {
			slog.Warn("semantic search disabled because collection namespace is unavailable", "error", err)
			return nil
		}
		collection, err = namespace.Collection("embeddings")
		if err != nil {
			slog.Warn("semantic search disabled because collection namespace is invalid", "error", err)
			return nil
		}
	}

	role := strings.TrimSpace(getenv("OLLAMA_EMBED_ROLE"))
	if role == "" {
		role = "embedding.default"
	}

	client := &SemanticSearchClient{
		QdrantURL:        qdrantURL,
		QdrantAPIKey:     strings.TrimSpace(getenv("QDRANT_API_KEY")),
		QdrantCollection: collection,
		OllamaRole:       role,
		HTTPClient:       newNoRedirectHTTPClient(15 * time.Second),
	}

	slog.Info("Qdrant embedding client configured")
	return client
}

// Code Generator Integration Handlers

// getCodeGenTemplatesHandler returns code generation templates for a language
