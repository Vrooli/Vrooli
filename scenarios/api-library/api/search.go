package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func normalizeSearchParams(req SearchRequest) SearchParams {
	params := SearchParams{
		Query: strings.TrimSpace(req.Query),
		Limit: normalizeSearchLimit(req.Limit),
	}
	applySearchFilters(&params, req.Filters)
	applySearchOverrides(&params, req)
	return params
}

func normalizeSearchLimit(limit int) int {
	if limit <= 0 {
		return 10
	}
	if limit > 50 {
		return 50
	}
	return limit
}

func applySearchFilters(params *SearchParams, filters *SearchFilters) {
	if filters == nil {
		return
	}
	if filters.Configured != nil {
		params.RequireConfigured = true
		params.ConfiguredValue = *filters.Configured
	}
	if filters.MaxPrice != nil {
		value := *filters.MaxPrice
		params.MaxPrice = &value
	}
	params.Categories = mergeCategories(params.Categories, filters.Categories)
}

func applySearchOverrides(params *SearchParams, req SearchRequest) {
	if req.Configured != nil {
		params.RequireConfigured = true
		params.ConfiguredValue = *req.Configured
	}
	if req.MaxPrice != nil {
		value := *req.MaxPrice
		params.MaxPrice = &value
	}
	params.Categories = mergeCategories(params.Categories, req.Categories)
}

func mergeCategories(existing, values []string) []string {
	if len(values) == 0 {
		return existing
	}
	merged := append([]string(nil), existing...)
	seen := make(map[string]struct{}, len(merged)+len(values))
	for _, value := range merged {
		seen[value] = struct{}{}
	}
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		merged = append(merged, value)
	}
	return merged
}

func formatPricingSummary(value *float64) string {
	if value == nil || !validPrice(*value) {
		return "Per-request price unknown"
	}
	return "$" + strconv.FormatFloat(*value, 'f', -1, 64) + " per request · other fees may apply"
}

func executeFullTextSearch(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	hits, err := repository.New(db).FullTextSearch(ctx, repository.SearchQuery{
		Query: params.Query, Limit: params.Limit, RequireConfigured: params.RequireConfigured,
		ConfiguredValue: params.ConfiguredValue, Categories: params.Categories, MaxPrice: params.MaxPrice,
	})
	if err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0, len(hits))
	for _, hit := range hits {
		result := SearchResult{
			ID: hit.ID, Name: hit.Name, Provider: hit.Provider, Description: hit.Description,
			Category: hit.Category, RelevanceScore: hit.Relevance, Configured: hit.Configured, MinPrice: hit.MinPrice,
		}
		result.PricingSummary = formatPricingSummary(result.MinPrice)
		results = append(results, result)
	}
	return results, nil
}

func (c *SemanticSearchClient) isReady() bool {
	return c != nil && c.QdrantURL != ""
}

func (c *SemanticSearchClient) SemanticSearch(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	if !c.isReady() {
		return nil, fmt.Errorf("semantic search not configured")
	}

	embedding, err := c.generateEmbedding(ctx, params.Query)
	if err != nil {
		return nil, err
	}

	ids, scores, err := c.searchQdrant(ctx, embedding, params)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []SearchResult{}, nil
	}

	return hydrateSearchResults(ctx, ids, scores, params)
}

func (c *SemanticSearchClient) generateEmbedding(ctx context.Context, text string) ([]float32, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("empty query")
	}

	role := c.OllamaRole
	if role == "" {
		role = "embedding.default"
	}
	if !ollamaRolePattern.MatchString(role) {
		return nil, fmt.Errorf("invalid Ollama embedding role %q", role)
	}

	// The executable and subcommand are fixed; the only variable argument is
	// constrained to the resource gateway's role identifier syntax above.
	// #nosec G204 -- role is validated and passed as one argv value; no shell is used.
	cmd := exec.CommandContext(ctx, "resource-ollama", "gateway", "embed",
		"--role", role, "--json", "--input-stdin")
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if exitErr, ok := err.(*exec.ExitError); ok {
			stderr = strings.TrimSpace(string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("resource-ollama gateway embed failed: %v: %s", err, stderr)
	}

	var result struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("decode gateway embed response: %w", err)
	}
	if len(result.Embedding) == 0 {
		return nil, fmt.Errorf("embedding response was empty")
	}
	return result.Embedding, nil
}

var ollamaRolePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

const maxQdrantResponseBytes = 4 << 20

func (c *SemanticSearchClient) searchQdrant(ctx context.Context, vector []float32, params SearchParams) ([]string, map[string]float64, error) {
	body, err := json.Marshal(qdrantRequestBody(vector, params))
	if err != nil {
		return nil, nil, err
	}
	req, err := c.qdrantRequest(ctx, body)
	if err != nil {
		return nil, nil, err
	}
	client := c.HTTPClient
	if client == nil {
		client = newNoRedirectHTTPClient(15 * time.Second)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, qdrantStatusError(resp)
	}
	return decodeQdrantResults(resp.Body)
}

func qdrantRequestBody(vector []float32, params SearchParams) map[string]interface{} {
	body := map[string]interface{}{"vector": vector, "limit": params.Limit, "with_payload": true, "with_vector": false}
	must := make([]map[string]interface{}, 0, 2)
	if params.RequireConfigured {
		must = append(must, map[string]interface{}{"key": "configured", "match": map[string]interface{}{"value": params.ConfiguredValue}})
	}
	if len(params.Categories) > 0 {
		must = append(must, map[string]interface{}{"key": "category", "match": map[string]interface{}{"any": params.Categories}})
	}
	if len(must) > 0 {
		body["filter"] = map[string]interface{}{"must": must}
	}
	return body
}

func (c *SemanticSearchClient) qdrantRequest(ctx context.Context, body []byte) (*http.Request, error) {
	endpoint := fmt.Sprintf("%s/collections/%s/points/search", strings.TrimRight(c.QdrantURL, "/"), c.QdrantCollection)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.QdrantAPIKey != "" {
		req.Header.Set("api-key", c.QdrantAPIKey)
	}
	return req, nil
}

type qdrantResponse struct {
	Result []struct {
		ID      interface{}            `json:"id"`
		Score   float64                `json:"score"`
		Payload map[string]interface{} `json:"payload"`
	} `json:"result"`
}

func decodeQdrantResults(body io.Reader) ([]string, map[string]float64, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxQdrantResponseBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read Qdrant search response: %w", err)
	}
	if len(raw) > maxQdrantResponseBytes {
		return nil, nil, fmt.Errorf("Qdrant search response exceeds %d bytes", maxQdrantResponseBytes)
	}
	var response qdrantResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, nil, fmt.Errorf("decode Qdrant search response: %w", err)
	}
	ids := make([]string, 0, len(response.Result))
	scores := make(map[string]float64, len(response.Result))
	for _, item := range response.Result {
		id := qdrantAPIID(item.Payload, item.ID)
		if id == "" {
			continue
		}
		ids = append(ids, id)
		scores[id] = item.Score
	}
	return ids, scores, nil
}

func qdrantAPIID(payload map[string]interface{}, pointID interface{}) string {
	if id, ok := payload["api_id"].(string); ok && id != "" {
		return id
	}
	id, _ := pointID.(string)
	return id
}

func qdrantStatusError(resp *http.Response) error {
	return fmt.Errorf("Qdrant search failed with HTTP %d", resp.StatusCode)
}

func hydrateSearchResults(ctx context.Context, ids []string, scores map[string]float64, params SearchParams) ([]SearchResult, error) {
	filteredIDs := filterValidUUIDs(ids)
	if len(filteredIDs) == 0 {
		return []SearchResult{}, nil
	}

	rows, err := repository.New(db).HydratedSearchRows(ctx, filteredIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	resultMap, err := scanHydratedResults(rows, scores, len(filteredIDs))
	if err != nil {
		return nil, err
	}
	return filterHydratedResults(filteredIDs, resultMap, params), nil
}

func scanHydratedResults(rows *sql.Rows, scores map[string]float64, capacity int) (map[string]SearchResult, error) {
	resultMap := make(map[string]SearchResult, capacity)
	for rows.Next() {
		var (
			res         SearchResult
			configured  bool
			minPriceVal sql.NullFloat64
		)

		err := rows.Scan(
			&res.ID,
			&res.Name,
			&res.Provider,
			&res.Description,
			&res.Category,
			&configured,
			&minPriceVal,
		)
		if err != nil {
			slog.Error("failed to scan semantic search row", "error", err)
			continue
		}

		res.Configured = configured
		if minPriceVal.Valid {
			value := minPriceVal.Float64
			res.MinPrice = &value
		}
		res.PricingSummary = formatPricingSummary(res.MinPrice)
		res.RelevanceScore = scores[res.ID]

		resultMap[res.ID] = res
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	return resultMap, nil
}

func filterHydratedResults(ids []string, byID map[string]SearchResult, params SearchParams) []SearchResult {
	results := make([]SearchResult, 0, len(ids))
	for _, id := range ids {
		res, ok := byID[id]
		if !ok {
			continue
		}
		if params.RequireConfigured && res.Configured != params.ConfiguredValue {
			continue
		}
		if params.MaxPrice != nil {
			if res.MinPrice == nil || *res.MinPrice > *params.MaxPrice {
				continue
			}
		}
		results = append(results, res)
		if len(results) >= params.Limit {
			break
		}
	}
	return results
}

func filterValidUUIDs(ids []string) []string {
	valid := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(strings.TrimSpace(id)); err == nil {
			valid = append(valid, strings.TrimSpace(id))
		}
	}
	return valid
}

func populateInitialEmbeddings(parent context.Context, semanticClient *SemanticSearchClient) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()

	slog.Info("checking for APIs needing embeddings")

	// Get all APIs
	apisToEmbed, err := repository.New(db).APIsForEmbedding(ctx)
	if err != nil {
		slog.Error("failed to fetch APIs for embedding", "error", err)
		return
	}
	if len(apisToEmbed) == 0 {
		slog.Info("no APIs found to embed")
		return
	}

	// Check which APIs already have embeddings
	for _, api := range apisToEmbed {
		// Create embedding text from API information
		embeddingText := fmt.Sprintf("%s %s %s %s", api.Name, api.Provider, api.Description, api.Category)

		// Generate embedding
		embedding, err := semanticClient.generateEmbedding(ctx, embeddingText)
		if err != nil {
			slog.Error("failed to generate API embedding", "api_name", api.Name, "error", err)
			continue
		}

		// Store in Qdrant
		if err := semanticClient.storeEmbedding(ctx, api.ID, embedding, api.Name, api.Provider, api.Category); err != nil {
			slog.Error("failed to store API embedding", "api_name", api.Name, "error", err)
			continue
		}

		slog.Info("created API embedding", "api_name", api.Name)
	}

	slog.Info("API embedding population complete")
}

// generateSavingsTip generates cost-saving recommendations based on usage
