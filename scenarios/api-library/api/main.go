package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	schema "github.com/vrooli/scenarios/api-library/api/internal/api"
	integrations "github.com/vrooli/scenarios/api-library/api/internal/discovery"
	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
	"github.com/vrooli/scenarios/api-library/api/internal/modelrates"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/rs/cors"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/preflight"
	coreRedis "github.com/vrooli/api-core/redis"
	"github.com/vrooli/api-core/server"
	searchregister "github.com/vrooli/searchregister-go"
)

// Data models
type API struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Provider         string    `json:"provider"`
	Description      string    `json:"description"`
	BaseURL          string    `json:"base_url"`
	DocumentationURL string    `json:"documentation_url"`
	PricingURL       string    `json:"pricing_url"`
	Category         string    `json:"category"`
	Status           string    `json:"status"`
	AuthType         string    `json:"auth_type"`
	Tags             []string  `json:"tags"`
	Capabilities     []string  `json:"capabilities"`
	Version          string    `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	LastRefreshed    time.Time `json:"last_refreshed"`
	SourceURL        string    `json:"source_url"`
}

type Note struct {
	ID        string    `json:"id"`
	APIID     string    `json:"api_id"`
	Content   string    `json:"content"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
}

type APIVersion struct {
	ID              string    `json:"id"`
	APIID           string    `json:"api_id"`
	Version         string    `json:"version"`
	ChangeSummary   string    `json:"change_summary"`
	BreakingChanges bool      `json:"breaking_changes"`
	CreatedAt       time.Time `json:"created_at"`
}

type SearchFilters struct {
	Configured *bool    `json:"configured,omitempty"`
	MaxPrice   *float64 `json:"max_price,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

type SearchRequest struct {
	Query      string         `json:"query"`
	Limit      int            `json:"limit"`
	Filters    *SearchFilters `json:"filters,omitempty"`
	Configured *bool          `json:"configured,omitempty"`
	MaxPrice   *float64       `json:"max_price,omitempty"`
	Categories []string       `json:"categories,omitempty"`
}

type SearchParams struct {
	Query             string
	Limit             int
	RequireConfigured bool
	ConfiguredValue   bool
	MaxPrice          *float64
	Categories        []string
}

type SearchResult struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	Description    string   `json:"description"`
	RelevanceScore float64  `json:"relevance_score"`
	Configured     bool     `json:"configured"`
	PricingSummary string   `json:"pricing_summary"`
	Category       string   `json:"category"`
	MinPrice       *float64 `json:"min_price,omitempty"`
}

type SemanticSearchClient struct {
	QdrantURL        string
	QdrantAPIKey     string
	QdrantCollection string
	OllamaRole       string
	HTTPClient       *http.Client
}

type ResearchRequest struct {
	Capability   string                 `json:"capability"`
	Requirements map[string]interface{} `json:"requirements"`
}

type ResearchResponse struct {
	ResearchID    string `json:"research_id"`
	Status        string `json:"status"`
	EstimatedTime int    `json:"estimated_time"`
}

// Integration Snippet models
type IntegrationSnippet struct {
	ID                   string                 `json:"id"`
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
	CommunityVerified    bool                   `json:"community_verified"`
	UsageCount           int                    `json:"usage_count"`
	HelpfulCount         int                    `json:"helpful_count"`
	NotHelpfulCount      int                    `json:"not_helpful_count"`
	EndpointID           *string                `json:"endpoint_id,omitempty"`
	CreatedAt            time.Time              `json:"created_at"`
	UpdatedAt            time.Time              `json:"updated_at"`
	CreatedBy            string                 `json:"created_by"`
	SourceURL            string                 `json:"source_url,omitempty"`
	Version              string                 `json:"version,omitempty"`
	LastVerified         *time.Time             `json:"last_verified,omitempty"`

	// Additional fields from JOIN
	APIName     string `json:"api_name,omitempty"`
	APIProvider string `json:"api_provider,omitempty"`
}

type IntegrationRecipe struct {
	ID                   string                   `json:"id"`
	APIID                string                   `json:"api_id"`
	Name                 string                   `json:"name"`
	Description          string                   `json:"description"`
	UseCase              string                   `json:"use_case"`
	Steps                []map[string]interface{} `json:"steps"`
	Prerequisites        map[string]interface{}   `json:"prerequisites,omitempty"`
	ExpectedOutcome      string                   `json:"expected_outcome"`
	EstimatedTimeMinutes int                      `json:"estimated_time_minutes"`
	DifficultyLevel      string                   `json:"difficulty_level"`
	RelatedAPIIDs        []string                 `json:"related_api_ids,omitempty"`
	TimesUsed            int                      `json:"times_used"`
	SuccessRate          float64                  `json:"success_rate"`
	Rating               float64                  `json:"rating"`
	RatingCount          int                      `json:"rating_count"`
	CreatedAt            time.Time                `json:"created_at"`
	UpdatedAt            time.Time                `json:"updated_at"`
	CreatedBy            string                   `json:"created_by"`
	LastUpdatedBy        string                   `json:"last_updated_by"`
	Tags                 []string                 `json:"tags"`
}

type SnippetRating struct {
	ID           string    `json:"id"`
	SnippetID    *string   `json:"snippet_id,omitempty"`
	RecipeID     *string   `json:"recipe_id,omitempty"`
	Rating       int       `json:"rating"`
	Comment      string    `json:"comment"`
	Helpful      bool      `json:"helpful"`
	ScenarioName string    `json:"scenario_name"`
	CreatedAt    time.Time `json:"created_at"`
}

type SnippetExecutionLog struct {
	ID                string    `json:"id"`
	SnippetID         *string   `json:"snippet_id,omitempty"`
	RecipeID          *string   `json:"recipe_id,omitempty"`
	ScenarioName      string    `json:"scenario_name"`
	ExecutionStatus   string    `json:"execution_status"`
	ExecutionTimeMs   int       `json:"execution_time_ms"`
	ErrorMessage      string    `json:"error_message,omitempty"`
	ModificationsMade string    `json:"modifications_made,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

var (
	db             *sql.DB
	redisClient    *redis.Client
	cacheEnabled   bool
	webhookManager *WebhookManager
	rateLimiter    *RateLimiter
)

// RateLimiter manages API rate limiting
type RateLimiter struct {
	mu      sync.RWMutex
	clients map[string]*ClientRateInfo
}

// ClientRateInfo tracks rate limit info for a client
type ClientRateInfo struct {
	Requests []time.Time
	LastSeen time.Time
	Window   time.Duration
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter() *RateLimiter {
	rl := &RateLimiter{
		clients: make(map[string]*ClientRateInfo),
	}

	// Start cleanup goroutine to remove old entries
	go rl.cleanup()

	return rl
}

// cleanup removes old client entries periodically
func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		rl.mu.Lock()
		now := time.Now()
		for clientID, info := range rl.clients {
			if now.Sub(info.LastSeen) > info.Window {
				delete(rl.clients, clientID)
			}
		}
		rl.mu.Unlock()
	}
}

// Allow checks if a request is allowed for the given client
func (rl *RateLimiter) Allow(clientID string, bucketSize int, window time.Duration) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Get or create client info
	info, exists := rl.clients[clientID]
	if !exists {
		info = &ClientRateInfo{
			Requests: make([]time.Time, 0, bucketSize),
			LastSeen: now,

			Window: window,
		}
		rl.clients[clientID] = info
	}

	// Remove old requests outside the window
	cutoff := now.Add(-window)
	validRequests := info.Requests[:0]
	for _, reqTime := range info.Requests {
		if reqTime.After(cutoff) {
			validRequests = append(validRequests, reqTime)
		}
	}
	info.Requests = validRequests

	// Check if we can allow this request
	if len(info.Requests) >= bucketSize {
		return false
	}

	// Add the current request
	info.LastSeen = now
	info.Requests = append(info.Requests, now)
	return true
}

// Bucket by transport peer. Caller-supplied headers are neither authenticated
// identities nor safe values to retain in the client map.
func getClientID(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// rateLimitMiddleware applies rate limiting to requests
func rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip rate limiting for health endpoints
		if strings.HasSuffix(r.URL.Path, "/health") {
			next.ServeHTTP(w, r)
			return
		}

		clientID := getClientID(r)

		// Different rate limits for different operations
		var bucketSize int
		var window time.Duration

		switch {
		case strings.Contains(r.URL.Path, "/search"):
			// Search endpoints: 100 requests per minute
			bucketSize = 100
			window = 1 * time.Minute
		case r.Method == "POST" || r.Method == "PUT" || r.Method == "DELETE":
			// Write operations: 30 requests per minute
			bucketSize = 30
			window = 1 * time.Minute
		default:
			// Read operations: 300 requests per minute
			bucketSize = 300
			window = 1 * time.Minute
		}

		// Check rate limit
		if !rateLimiter.Allow(clientID+"|"+strconv.Itoa(bucketSize), bucketSize, window) {
			// Add rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(bucketSize))
			w.Header().Set("X-RateLimit-Window", window.String())
			w.Header().Set("X-RateLimit-Retry-After", window.String())

			http.Error(w, "Rate limit exceeded. Please try again later.", http.StatusTooManyRequests)
			return
		}

		// Add rate limit headers for successful requests
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(bucketSize))
		w.Header().Set("X-RateLimit-Window", window.String())

		next.ServeHTTP(w, r)
	})
}

func normalizeSearchParams(req SearchRequest) SearchParams {
	params := SearchParams{
		Query: strings.TrimSpace(req.Query),
		Limit: req.Limit,
	}

	if params.Limit <= 0 {
		params.Limit = 10
	} else if params.Limit > 50 {
		params.Limit = 50
	}

	mergeCategories := func(dst *[]string, values []string) {
		if len(values) == 0 {
			return
		}
		seen := make(map[string]struct{}, len(*dst))
		for _, existing := range *dst {
			seen[existing] = struct{}{}
		}
		for _, raw := range values {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			if _, exists := seen[trimmed]; exists {
				continue
			}
			seen[trimmed] = struct{}{}
			*dst = append(*dst, trimmed)
		}
	}

	if req.Filters != nil {
		if req.Filters.Configured != nil {
			params.RequireConfigured = true
			params.ConfiguredValue = *req.Filters.Configured
		}
		if req.Filters.MaxPrice != nil {
			value := *req.Filters.MaxPrice
			params.MaxPrice = &value
		}
		mergeCategories(&params.Categories, req.Filters.Categories)
	}

	if req.Configured != nil {
		params.RequireConfigured = true
		params.ConfiguredValue = *req.Configured
	}
	if req.MaxPrice != nil {
		value := *req.MaxPrice
		params.MaxPrice = &value
	}
	mergeCategories(&params.Categories, req.Categories)

	return params
}

func formatPricingSummary(value *float64) string {
	if value == nil || !validPrice(*value) {
		return "Per-request price unknown"
	}
	return "$" + strconv.FormatFloat(*value, 'f', -1, 64) + " per request · other fees may apply"
}

func executeFullTextSearch(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	whereClauses := []string{"a.search_vector @@ plainto_tsquery('english', $1)"}
	args := []interface{}{params.Query}
	argIndex := 2

	if params.RequireConfigured {
		if params.ConfiguredValue {
			// Looking for configured APIs
			whereClauses = append(whereClauses, fmt.Sprintf("c.is_configured = $%d", argIndex))
			args = append(args, true)
		} else {
			// Looking for non-configured APIs (including those with no credentials entry)
			whereClauses = append(whereClauses, fmt.Sprintf("(c.is_configured IS NULL OR c.is_configured = $%d)", argIndex))
			args = append(args, false)
		}
		argIndex++
	}

	if len(params.Categories) > 0 {
		whereClauses = append(whereClauses, fmt.Sprintf("a.category = ANY($%d)", argIndex))
		args = append(args, pq.Array(params.Categories))
		argIndex++
	}

	if params.MaxPrice != nil {
		whereClauses = append(whereClauses, fmt.Sprintf("p.min_price IS NOT NULL AND p.min_price <= $%d", argIndex))
		args = append(args, *params.MaxPrice)
		argIndex++
	}

	query := fmt.Sprintf(`
		SELECT 
			a.id, a.name, a.provider, COALESCE(a.description, ''), COALESCE(a.category, ''),
			ts_rank(a.search_vector, plainto_tsquery('english', $1)) AS relevance,
			COALESCE(c.is_configured, false) AS configured,
			p.min_price
		FROM apis a
		LEFT JOIN (SELECT api_id, BOOL_OR(is_configured) AS is_configured FROM api_credentials GROUP BY api_id) c ON a.id=c.api_id
		`+requestPrices+`
		WHERE %s
		ORDER BY relevance DESC
		LIMIT $%d
	`, strings.Join(whereClauses, " AND "), argIndex)

	args = append(args, params.Limit)

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := []SearchResult{}
	for rows.Next() {
		var (
			result      SearchResult
			configured  bool
			minPriceVal sql.NullFloat64
		)

		err := rows.Scan(
			&result.ID,
			&result.Name,
			&result.Provider,
			&result.Description,
			&result.Category,
			&result.RelevanceScore,
			&configured,
			&minPriceVal,
		)
		if err != nil {
			return nil, fmt.Errorf("scan search result: %w", err)
		}

		result.Configured = configured
		if minPriceVal.Valid {
			value := minPriceVal.Float64
			result.MinPrice = &value
		}
		result.PricingSummary = formatPricingSummary(result.MinPrice)

		results = append(results, result)
	}

	return results, rows.Err()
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

func (c *SemanticSearchClient) searchQdrant(ctx context.Context, vector []float32, params SearchParams) ([]string, map[string]float64, error) {
	requestBody := map[string]interface{}{
		"vector":       vector,
		"limit":        params.Limit,
		"with_payload": true,
		"with_vector":  false,
	}

	must := make([]map[string]interface{}, 0)
	if params.RequireConfigured {
		must = append(must, map[string]interface{}{
			"key": "configured",
			"match": map[string]interface{}{
				"value": params.ConfiguredValue,
			},
		})
	}
	if len(params.Categories) > 0 {
		must = append(must, map[string]interface{}{
			"key": "category",
			"match": map[string]interface{}{
				"any": params.Categories,
			},
		})
	}
	if len(must) > 0 {
		requestBody["filter"] = map[string]interface{}{"must": must}
	}

	body, err := json.Marshal(requestBody)
	if err != nil {
		return nil, nil, err
	}

	endpoint := fmt.Sprintf("%s/collections/%s/points/search", strings.TrimRight(c.QdrantURL, "/"), c.QdrantCollection)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.QdrantAPIKey != "" {
		req.Header.Set("api-key", c.QdrantAPIKey)
	}

	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(resp.Body)
		return nil, nil, fmt.Errorf("qdrant search failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var qdrantResp struct {
		Result []struct {
			ID      interface{}            `json:"id"`
			Score   float64                `json:"score"`
			Payload map[string]interface{} `json:"payload"`
		} `json:"result"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&qdrantResp); err != nil {
		return nil, nil, err
	}

	ids := make([]string, 0, len(qdrantResp.Result))
	scores := make(map[string]float64, len(qdrantResp.Result))

	for _, item := range qdrantResp.Result {
		var apiID string
		if payloadID, ok := item.Payload["api_id"].(string); ok && payloadID != "" {
			apiID = payloadID
		} else if strID, ok := item.ID.(string); ok && strID != "" {
			apiID = strID
		} else {
			continue
		}

		ids = append(ids, apiID)
		scores[apiID] = item.Score
	}

	return ids, scores, nil
}

func hydrateSearchResults(ctx context.Context, ids []string, scores map[string]float64, params SearchParams) ([]SearchResult, error) {
	filteredIDs := filterValidUUIDs(ids)
	if len(filteredIDs) == 0 {
		return []SearchResult{}, nil
	}

	query := `
		SELECT 
			a.id, a.name, a.provider, COALESCE(a.description, ''), COALESCE(a.category, ''),
			COALESCE(c.is_configured, false) AS configured,
			p.min_price
		FROM apis a
		LEFT JOIN (SELECT api_id, BOOL_OR(is_configured) AS is_configured FROM api_credentials GROUP BY api_id) c ON a.id=c.api_id
		` + requestPrices + `
		WHERE a.id = ANY($1::uuid[])
		ORDER BY array_position($1::uuid[], a.id)
	`

	rows, err := db.QueryContext(ctx, query, pq.Array(filteredIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	resultMap := make(map[string]SearchResult, len(filteredIDs))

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

	results := make([]SearchResult, 0, len(filteredIDs))
	for _, id := range filteredIDs {
		res, ok := resultMap[id]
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

	return results, nil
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

func populateInitialEmbeddings(semanticClient *SemanticSearchClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	slog.Info("checking for APIs needing embeddings")

	// Get all APIs
	rows, err := db.QueryContext(ctx, `
		SELECT id, name, provider, COALESCE(description,''), COALESCE(category,'')
		FROM apis
		WHERE status != 'deprecated'
	`)
	if err != nil {
		slog.Error("failed to fetch APIs for embedding", "error", err)
		return
	}
	defer rows.Close()

	var apisToEmbed []struct {
		ID          string
		Name        string
		Provider    string
		Description string
		Category    string
	}

	for rows.Next() {
		var api struct {
			ID          string
			Name        string
			Provider    string
			Description string
			Category    string
		}
		if err := rows.Scan(&api.ID, &api.Name, &api.Provider, &api.Description, &api.Category); err != nil {
			continue
		}
		apisToEmbed = append(apisToEmbed, api)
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
func generateSavingsTip(requestsPerMonth int) string {
	switch {
	case requestsPerMonth > 1000000:
		return "Consider negotiating an enterprise agreement for volume discounts"
	case requestsPerMonth > 100000:
		return "Look for APIs with better bulk pricing or consider caching frequently used responses"
	case requestsPerMonth > 10000:
		return "Implement request batching and response caching to reduce API calls"
	default:
		return "Monitor usage patterns to identify optimization opportunities"
	}
}

// trackAPIVersion tracks version changes for APIs
func trackAPIVersion(apiID string, newVersion string, changeSummary string, breakingChanges bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			slog.Warn("failed to roll back API version transaction", "api_id", apiID, "error", rollbackErr)
		}
	}()

	// Lock the API row so concurrent version updates cannot overwrite each other's history.
	var currentVersion string
	err = tx.QueryRow("SELECT version FROM apis WHERE id = $1 FOR UPDATE", apiID).Scan(&currentVersion)
	if err != nil {
		return err
	}

	if currentVersion != newVersion {
		if _, err := tx.Exec("UPDATE apis SET version = $1 WHERE id = $2", newVersion, apiID); err != nil {
			return err
		}
		// The database trigger creates the canonical history row for every version update.
		// Enrich it here to preserve the request's details without writing a duplicate row.
		result, err := tx.Exec(`
			UPDATE api_versions
			SET change_summary = $1, breaking_changes = $2
			WHERE id = (
				SELECT id FROM api_versions
				WHERE api_id = $3 AND version = $4
				ORDER BY created_at DESC, id DESC
				LIMIT 1
			)
		`, changeSummary, breakingChanges, apiID, newVersion)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return err
			}
			return fmt.Errorf("expected one version history row for API %s version %s, updated %d", apiID, newVersion, n)
		}

		slog.Info("tracked API version change", "api_id", apiID, "previous_version", currentVersion, "version", newVersion)
	}

	return tx.Commit()
}

// getAPIVersionsHandler returns version history for an API
func getAPIVersionsHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	apiID := vars["id"]

	rows, err := db.Query(`
		SELECT id, version, change_summary, breaking_changes, created_at
		FROM api_versions
		WHERE api_id = $1
		ORDER BY created_at DESC
	`, apiID)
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
	if err := trackAPIVersion(apiID, req.Version, req.ChangeSummary, req.BreakingChanges); err != nil {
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

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "api-library",
	}) {
		return // Process was re-exec'd after rebuild
	}

	initDB()
	initRedisCache()

	// Initialize webhook manager
	worker, stopWorker := context.WithCancel(context.Background())
	webhookManager = newWebhookManager(worker, db, time.Now, calculateBackoffAt)
	var workers sync.WaitGroup
	searchFilePath, err := filepath.Abs(filepath.Join("..", ".vrooli", "search.json"))
	if err != nil {
		slog.Warn("search descriptor path unavailable; integration search remains local", "error", err)
	} else {
		workers.Add(1)
		go func() {
			defer workers.Done()
			searchregister.Register(worker, searchregister.Config{
				ScenarioID:     "api-library",
				SearchFilePath: searchFilePath,
				Logger:         log.Default(),
			})
		}()
	}

	// Initialize rate limiter
	rateLimiter = NewRateLimiter()

	// Keyword search needs no model calls. Indexing the entire catalog is opt-in.
	if os.Getenv("API_LIBRARY_INDEX_ON_START") == "true" {
		if client := initSemanticSearchClient(); client != nil && client.isReady() {
			go populateInitialEmbeddings(client)
		}
	}

	checks := directoryChecks()
	jobs := append(checks.Jobs(), modelRates().Service)
	for _, job := range jobs {
		workers.Add(1)
		go func(job feeds.Service) {
			defer workers.Done()
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			job.Run(worker, ticker.C, func(message string) { slog.Warn(message) })
		}(job)
	}
	router := setupRouter()

	// Setup CORS
	c := cors.New(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"*"},
	})

	handler := c.Handler(router)

	slog.Info("API Library service starting")

	if err := server.Run(server.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error {
			stopWorker()
			workers.Wait()
			if webhookManager != nil {
				if err := webhookManager.Shutdown(ctx); err != nil {
					return err
				}
			}
			if db != nil {
				return db.Close()
			}
			return nil
		},
	}); err != nil {
		slog.Error("API Library server failed", "error", err)
		os.Exit(1)
	}
}

func initDB() {
	var err error
	db, err = database.Connect(context.Background(), database.Config{
		Driver: "postgres",
	})
	if err != nil {
		slog.Error("database connection failed", "error", err)
		os.Exit(1)
	}

	// Set connection pool settings with better values
	db.SetMaxOpenConns(50)                  // Increased from 25
	db.SetMaxIdleConns(10)                  // Increased from 5
	db.SetConnMaxLifetime(30 * time.Minute) // Increased from 5 minutes
	db.SetConnMaxIdleTime(10 * time.Minute) // Added idle timeout

	slog.Info("database connection pool established")

	// Initialize database schema
	if err := initializeSchema(); err != nil {
		slog.Warn("failed to initialize schema", "error", err)
		// Continue anyway as schema might already exist
	}
}

func initRedisCache() {
	// Redis is optional - if not available, caching will be disabled
	redisConfig, err := coreRedis.Resolve(os.Getenv)
	if err != nil {
		slog.Warn("Redis configuration unavailable; caching disabled", "error", err)
		return
	}

	redisClient = redis.NewClient(&redis.Options{
		Addr: redisConfig.Addr, DB: redisConfig.DB, Password: redisConfig.Password,
	})

	// Test Redis connection
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		slog.Warn("Redis unavailable; caching disabled", "error", err)
		redisClient = nil
		cacheEnabled = false
	} else {
		slog.Info("Redis cache enabled", "address", redisConfig.Addr)
		cacheEnabled = true
	}
}

// Cache helper functions
// Each API instance owns a random cache namespace. Rotating its generation
// also isolates late responses from requests that started before a change.
var (
	searchInstance   = uuid.NewString()
	searchGeneration atomic.Uint64
)

func searchCacheKey(params SearchParams) string {
	data, _ := json.Marshal(params)
	hash := sha256.Sum256(data)
	return fmt.Sprintf("api-library:search:%s:%d:%s", searchInstance, searchGeneration.Load(), hex.EncodeToString(hash[:]))
}

func invalidateSearchCache() { searchGeneration.Add(1) }

func getFromCache(ctx context.Context, key string) ([]byte, error) {
	if !cacheEnabled || redisClient == nil {
		return nil, fmt.Errorf("cache disabled")
	}

	result, err := redisClient.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, fmt.Errorf("key not found")
	} else if err != nil {
		return nil, err
	}

	return []byte(result), nil
}

func setCache(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	if !cacheEnabled || redisClient == nil {
		return nil // Silently skip if cache is disabled
	}

	data, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return redisClient.Set(ctx, key, data, expiration).Err()
}

func initializeSchema() error {
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(schema.Schema)); err != nil {
		return fmt.Errorf("apply api-library schema: %w", err)
	}

	// Insert minimal seed data to get started. The schema itself remains owned
	// by the domain provider above.
	seedData := []string{
		`INSERT INTO apis (name, provider, description, base_url, documentation_url, category, auth_type, tags, capabilities)
		 VALUES ('OpenAI API', 'OpenAI', 'Access to GPT models for text generation, embeddings, and more', 
		         'https://api.openai.com', 'https://platform.openai.com/docs', 'AI/ML', 'bearer',
		         ARRAY['ai', 'ml', 'nlp', 'gpt'], ARRAY['text-generation', 'embeddings', 'chat'])
		 ON CONFLICT (name) DO NOTHING`,
		`INSERT INTO apis (name, provider, description, base_url, documentation_url, category, auth_type, tags, capabilities)
		 VALUES ('Stripe API', 'Stripe', 'Payment processing and financial services', 
		         'https://api.stripe.com', 'https://stripe.com/docs', 'Payment', 'bearer',
		         ARRAY['payment', 'finance', 'billing'], ARRAY['payment-processing', 'subscriptions', 'invoicing'])
		 ON CONFLICT (name) DO NOTHING`,
	}

	for _, seed := range seedData {
		if _, err := db.Exec(seed); err != nil {
			slog.Warn("failed to insert seed data", "error", err)
		}
	}

	return nil
}

func directoryChecks() integrations.Checks {
	setting := os.Getenv("API_LIBRARY_SOURCE_CHECKS")
	return integrations.Checks{Base: feeds.Service{DB: db, Now: time.Now, Disabled: setting == "off" || setting == "" && os.Getenv("API_LIBRARY_MODEL_RATES") == "off"}}
}

func modelRates() modelrates.Service {
	return modelrates.New(feeds.Service{DB: db, Now: time.Now, Disabled: os.Getenv("API_LIBRARY_MODEL_RATES") == "off"})
}

func setupRouter() *mux.Router {
	router := mux.NewRouter()

	// Health check
	healthHandler := health.New().Version("1.0.0").Check(health.DB(db), health.Critical).Handler()
	router.HandleFunc("/health", healthHandler).Methods("GET")

	// API v1 routes with rate limiting
	v1 := router.PathPrefix("/api/v1").Subrouter()
	v1.Use(rateLimitMiddleware)

	// Search endpoints
	v1.HandleFunc("/search", searchAPIsHandler).Methods("GET", "POST")
	v1.HandleFunc("/integrations", integrations.Handler).Methods("GET")
	v1.Handle("/integration-sources", directoryChecks()).Methods("GET")
	v1.Handle("/model-rates", modelRates()).Methods("GET")

	// API CRUD
	v1.HandleFunc("/apis", listAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis", createAPIHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}", getAPIHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}", updateAPIHandler).Methods("PUT")
	v1.HandleFunc("/apis/{id}", deleteAPIHandler).Methods("DELETE")

	// Notes
	v1.HandleFunc("/apis/{id}/notes", getNotesHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/notes", addNoteHandler).Methods("POST")

	// Endpoints
	v1.HandleFunc("/apis/{id}/endpoints", getAPIEndpointsHandler).Methods("GET")

	// Configuration tracking
	v1.HandleFunc("/configured", getConfiguredAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/configure", markConfiguredHandler).Methods("POST")

	// Research integration
	v1.HandleFunc("/request-research", requestResearchHandler).Methods("POST")

	// Cost calculator
	v1.HandleFunc("/calculate-cost", calculateCostHandler).Methods("POST")

	// Version tracking
	v1.HandleFunc("/apis/{id}/versions", getAPIVersionsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/versions", updateAPIVersionHandler).Methods("POST")

	// Export capabilities
	v1.HandleFunc("/export", exportAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/status", updateAPIStatusHandler).Methods("PUT")

	// Categories and tags
	v1.HandleFunc("/categories", getCategoriesHandler).Methods("GET")
	v1.HandleFunc("/tags", getTagsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/tags", updateAPITagsHandler).Methods("PUT")

	// Integration snippets
	v1.HandleFunc("/apis/{id}/snippets", getSnippetsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/snippets", createSnippetHandler).Methods("POST")
	v1.HandleFunc("/snippets/popular", getPopularSnippetsHandler).Methods("GET")
	v1.HandleFunc("/snippets/{snippet_id}", getSnippetByIDHandler).Methods("GET")
	v1.HandleFunc("/snippets/{snippet_id}/vote", voteSnippetHandler).Methods("POST")

	// Integration recipes
	v1.HandleFunc("/apis/{id}/recipes", getRecipesHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/recipes", createRecipeHandler).Methods("POST")
	v1.HandleFunc("/recipes/successful", getSuccessfulRecipesHandler).Methods("GET")
	v1.HandleFunc("/recipes/{id}", getRecipeHandler).Methods("GET")
	v1.HandleFunc("/recipes/{id}", updateRecipeHandler).Methods("PUT")
	v1.HandleFunc("/recipes/{id}", deleteRecipeHandler).Methods("DELETE")

	// API Comparison Matrix
	v1.HandleFunc("/compare", compareAPIsHandler).Methods("POST")

	// Usage Analytics
	v1.HandleFunc("/apis/{id}/usage", trackUsageHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/analytics", getAnalyticsHandler).Methods("GET")
	v1.HandleFunc("/recommendations", recommendationsHandler(time.Now)).Methods("GET")

	// Webhook Management
	v1.HandleFunc("/webhooks", createWebhookHandler).Methods("POST")
	v1.HandleFunc("/webhooks", listWebhooksHandler).Methods("GET")
	v1.HandleFunc("/webhooks/{id}", deleteWebhookHandler).Methods("DELETE")
	v1.HandleFunc("/webhooks/{id}/test", testWebhookHandler).Methods("POST")

	// Code Generator Integration
	v1.HandleFunc("/codegen/apis/{id}", getCodeGenSpecHandler).Methods("GET")
	v1.HandleFunc("/codegen/search", searchCodeGenAPIsHandler).Methods("POST")
	v1.HandleFunc("/codegen/templates/{language}", getCodeGenTemplatesHandler).Methods("GET")

	// Snippet/Recipe ratings and execution logs
	// v1.HandleFunc("/snippets/{id}/rate", rateSnippetHandler).Methods("POST")
	// v1.HandleFunc("/recipes/{id}/rate", rateRecipeHandler).Methods("POST")
	// v1.HandleFunc("/snippets/{id}/execute", logSnippetExecutionHandler).Methods("POST")
	// v1.HandleFunc("/recipes/{id}/execute", logRecipeExecutionHandler).Methods("POST")

	return router
}

// Handlers

func searchAPIsHandler(w http.ResponseWriter, r *http.Request) {
	var searchReq SearchRequest

	if r.Method == http.MethodPost {
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&searchReq); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}
	} else {
		query := strings.TrimSpace(r.URL.Query().Get("query"))
		if query == "" {
			query = strings.TrimSpace(r.URL.Query().Get("q"))
		}
		searchReq.Query = query

		if limitStr := strings.TrimSpace(r.URL.Query().Get("limit")); limitStr != "" {
			if parsed, err := strconv.Atoi(limitStr); err == nil {
				searchReq.Limit = parsed
			}
		}

		values := r.URL.Query()
		for _, key := range []string{"configured", "configured_only"} {
			if !values.Has(key) {
				continue
			}
			parsed, err := strconv.ParseBool(strings.TrimSpace(values.Get(key)))
			if err != nil || len(values[key]) != 1 || searchReq.Configured != nil && *searchReq.Configured != parsed {
				catalogError(w, 400, "invalid or conflicting configured filter")
				return
			}
			searchReq.Configured = &parsed
		}
		if values.Has("max_price") {
			price, err := parsePrice(values.Get("max_price"))
			if err != nil || len(values["max_price"]) != 1 {
				catalogError(w, 400, "invalid max_price")
				return
			}
			searchReq.MaxPrice = &price
		}

		allCategories := r.URL.Query()["category"]
		if categoriesCSV := strings.TrimSpace(r.URL.Query().Get("categories")); categoriesCSV != "" {
			allCategories = append(allCategories, strings.Split(categoriesCSV, ",")...)
		}
		if len(allCategories) > 0 {
			searchReq.Categories = allCategories
		}
	}

	if f := searchReq.Filters; f != nil {
		if f.MaxPrice != nil && searchReq.MaxPrice != nil && *f.MaxPrice != *searchReq.MaxPrice || f.Configured != nil && searchReq.Configured != nil && *f.Configured != *searchReq.Configured {
			catalogError(w, 400, "conflicting search filters")
			return
		}
	}
	params := normalizeSearchParams(searchReq)
	if params.MaxPrice != nil && !validPrice(*params.MaxPrice) {
		catalogError(w, 400, "invalid max_price")
		return
	}
	if params.Query == "" {
		catalogError(w, 400, "query parameter is required")
		return
	}

	// Try to get from cache first
	cacheKey := searchCacheKey(params)
	if cached, err := getFromCache(r.Context(), cacheKey); err == nil {
		// Cache hit - return cached response
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Cache", "HIT")
		if _, err := w.Write(cached); err != nil {
			slog.Debug("failed to write cached search response", "error", err)
		}
		return
	}

	// Cache miss - perform search
	results, method, err := performSearch(r.Context(), params)
	if err != nil {
		slog.Error("API search query failed", "error", err)
		http.Error(w, "Search failed", http.StatusInternalServerError)
		return
	}

	response := map[string]interface{}{
		"results": results,
		"count":   len(results),
		"query":   params.Query,
		"method":  method,
	}

	// Keep local rows and discovery results distinct. A listing cannot
	// satisfy a configured, category or pricing filter without local evidence.
	if !params.RequireConfigured && params.MaxPrice == nil && len(params.Categories) == 0 {
		directory, err := integrations.Preview(params.Query, params.Limit)
		if err != nil {
			http.Error(w, "Integration search unavailable", http.StatusServiceUnavailable)
			return
		}
		response["integrations"] = directory
	}

	// Cache the response for 5 minutes
	if err := setCache(r.Context(), cacheKey, response, 5*time.Minute); err != nil {
		slog.Warn("failed to cache API search response", "error", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Cache", "MISS")
	httpjson.Encode(w, response)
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
		collection = "api_embeddings"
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
		HTTPClient: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}

	slog.Info("Qdrant embedding client configured")
	return client
}

func listAPIsHandler(w http.ResponseWriter, r *http.Request) {
	// Add context with timeout to prevent hanging
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	category := r.URL.Query().Get("category")
	status := r.URL.Query().Get("status")

	query := `SELECT id, name, provider, COALESCE(description,''), COALESCE(category,''), COALESCE(status,'active') FROM apis WHERE 1=1`
	var args []interface{}
	argCount := 0

	if category != "" {
		argCount++
		query += fmt.Sprintf(" AND category = $%d", argCount)
		args = append(args, category)
	}

	if status != "" {
		argCount++
		query += fmt.Sprintf(" AND status = $%d", argCount)
		args = append(args, status)
	}

	query += " ORDER BY name"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		slog.Error("failed to fetch APIs", "error", err)
		http.Error(w, "Failed to fetch APIs", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	apis := []API{}
	for rows.Next() {
		var api API
		err := rows.Scan(&api.ID, &api.Name, &api.Provider, &api.Description, &api.Category, &api.Status)
		if err != nil {
			slog.Error("failed to scan API", "error", err)
			catalogError(w, 500, "failed to read catalog row")
			return
		}
		apis = append(apis, api)
	}

	if rows.Err() != nil {
		catalogError(w, 500, "incomplete catalog results")
		return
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

	query := `
		INSERT INTO apis (id, name, provider, description, base_url, documentation_url, 
			pricing_url, category, status, auth_type, tags, capabilities, source_url)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING created_at, updated_at
	`

	err := db.QueryRow(query, api.ID, api.Name, api.Provider, api.Description,
		api.BaseURL, api.DocumentationURL, api.PricingURL, api.Category,
		api.Status, api.AuthType, pq.Array(api.Tags), pq.Array(api.Capabilities),
		api.SourceURL).Scan(&api.CreatedAt, &api.UpdatedAt)

	if !mutationResult(w, err) {
		return
	}

	// Trigger webhook event for API creation
	if webhookManager != nil {
		webhookManager.TriggerEvent("api.created", map[string]interface{}{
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

	var api API
	var baseURL, docURL, pricingURL, sourceURL sql.NullString
	var description sql.NullString

	query := `
		SELECT id, name, provider, COALESCE(description, ''), 
			base_url, documentation_url, pricing_url, 
			COALESCE(category, 'general'), COALESCE(status, 'active'), COALESCE(auth_type, 'none'), 
			tags, capabilities,
			created_at, updated_at, last_refreshed, source_url, COALESCE(version,'')
		FROM apis WHERE id = $1
	`

	err := db.QueryRow(query, apiID).Scan(
		&api.ID, &api.Name, &api.Provider, &description,
		&baseURL, &docURL, &pricingURL,
		&api.Category, &api.Status, &api.AuthType,
		pq.Array(&api.Tags), pq.Array(&api.Capabilities),
		&api.CreatedAt, &api.UpdatedAt, &api.LastRefreshed, &sourceURL, &api.Version)

	if err == sql.ErrNoRows {
		catalogError(w, 404, "API not found")
		return
	} else if err != nil {
		slog.Error("failed to fetch API", "api_id", apiID, "error", err)
		http.Error(w, "Failed to fetch API", http.StatusInternalServerError)
		return
	}

	// Handle nullable fields
	if description.Valid {
		api.Description = description.String
	}
	if baseURL.Valid {
		api.BaseURL = baseURL.String
	}
	if docURL.Valid {
		api.DocumentationURL = docURL.String
	}
	if pricingURL.Valid {
		api.PricingURL = pricingURL.String
	}
	if sourceURL.Valid {
		api.SourceURL = sourceURL.String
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
	rows, err := db.Query(`
		SELECT id, path, method, description, rate_limit_requests, rate_limit_period,
		       request_schema, response_schema, requires_auth, auth_details,
		       created_at, updated_at
		FROM endpoints 
		WHERE api_id = $1
		ORDER BY method, path`, apiID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var endpoints []map[string]interface{}
	for rows.Next() {
		var id, path, method string
		var description, rateLimitPeriod sql.NullString
		var rateLimitRequests sql.NullInt64
		var requestSchema, responseSchema, authDetails sql.NullString
		var requiresAuth bool
		var createdAt, updatedAt time.Time

		err := rows.Scan(&id, &path, &method, &description, &rateLimitRequests,
			&rateLimitPeriod, &requestSchema, &responseSchema, &requiresAuth,
			&authDetails, &createdAt, &updatedAt)
		if err != nil {
			continue
		}

		endpoint := map[string]interface{}{
			"id":            id,
			"path":          path,
			"method":        method,
			"requires_auth": requiresAuth,
			"created_at":    createdAt,
			"updated_at":    updatedAt,
		}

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

		endpoints = append(endpoints, endpoint)
	}

	// If no endpoints, return empty array instead of null
	if endpoints == nil {
		endpoints = []map[string]interface{}{}
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, endpoints)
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
	rows, err := db.QueryContext(ctx, `SELECT id,content,type,created_at,COALESCE(created_by,'') FROM notes WHERE api_id=$1 ORDER BY created_at DESC,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := []Note{}
	for rows.Next() {
		note := Note{APIID: id}
		if err := rows.Scan(&note.ID, &note.Content, &note.Type, &note.CreatedAt, &note.CreatedBy); err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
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

	query := `
		INSERT INTO notes (id, api_id, content, type, created_by)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`

	err := db.QueryRowContext(r.Context(), query, note.ID, note.APIID, note.Content, note.Type, note.CreatedBy).Scan(&note.CreatedAt)
	if !mutationResult(w, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, note)
}

func getConfiguredAPIsHandler(w http.ResponseWriter, r *http.Request) {
	query := `
		SELECT a.id, a.name, a.provider, COALESCE(a.description,''), COALESCE(a.category,''), COALESCE(c.environment,''), c.configuration_date
		FROM apis a
		JOIN api_credentials c ON a.id = c.api_id
		WHERE c.is_configured = true
		ORDER BY a.name
	`

	rows, err := db.QueryContext(r.Context(), query)
	if err != nil {
		http.Error(w, "Failed to fetch configured APIs", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	results := []map[string]interface{}{}
	for rows.Next() {
		var id, name, provider, description, category, environment string
		var configDate *time.Time

		err := rows.Scan(&id, &name, &provider, &description, &category, &environment, &configDate)
		if err != nil {
			catalogError(w, 500, "failed to read catalog row")
			return
		}

		results = append(results, map[string]interface{}{
			"id":                 id,
			"name":               name,
			"provider":           provider,
			"description":        description,
			"category":           category,
			"environment":        environment,
			"configuration_date": configDate,
		})
	}

	if rows.Err() != nil {
		catalogError(w, 500, "incomplete catalog results")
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

	query := `
		INSERT INTO api_credentials (api_id, is_configured, environment, configuration_notes, configuration_date)
		VALUES ($1, true, $2, $3, NOW())
		ON CONFLICT (api_id, environment) 
		DO UPDATE SET is_configured = true, configuration_notes = $3, configuration_date = NOW()
	`

	_, err := db.ExecContext(r.Context(), query, apiID, config.Environment, config.Notes)
	if !mutationResult(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func requestResearchHandler(w http.ResponseWriter, r *http.Request) {
	var req ResearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Capability == "" {
		http.Error(w, "Capability is required", http.StatusBadRequest)
		return
	}

	// Create research request in database
	researchID := uuid.New().String()
	query := `
		INSERT INTO research_requests (id, capability, requirements, status)
		VALUES ($1, $2, $3, 'queued')
	`

	reqJSON, _ := json.Marshal(req.Requirements)
	_, err := db.Exec(query, researchID, req.Capability, reqJSON)
	if err != nil {
		slog.Error("failed to create research request", "error", err)
		http.Error(w, "Failed to create research request", http.StatusInternalServerError)
		return
	}

	// Trigger research-assistant scenario if available
	go triggerResearchAssistant(researchID, req.Capability, req.Requirements)

	response := ResearchResponse{
		ResearchID:    researchID,
		Status:        "queued",
		EstimatedTime: 300, // 5 minutes estimate
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, response)
}

// triggerResearchAssistant calls the research-assistant API to perform research
func triggerResearchAssistant(researchID string, capability string, requirements map[string]interface{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	researchURL, err := resolveResearchAssistantURL(ctx, configuredResearchAssistantResolver())
	if err != nil {
		slog.Warn("research assistant unavailable", "research_id", researchID, "error", err)
		updateResearchStatus(researchID, "failed", researchAssistantUnavailableMessage(err))
		return
	}

	// Build search query from capability
	searchQuery := fmt.Sprintf("APIs for %s", capability)
	if req, ok := requirements["features"]; ok {
		if features, ok := req.([]string); ok && len(features) > 0 {
			searchQuery += " with " + strings.Join(features, ", ")
		}
	}

	// Call research-assistant search API
	searchReq := map[string]interface{}{
		"query":    searchQuery,
		"category": "web",
		"limit":    10,
	}

	searchJSON, _ := json.Marshal(searchReq)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, researchAssistantSearchURL(researchURL), bytes.NewBuffer(searchJSON))
	if err != nil {
		slog.Error("failed to prepare research assistant request", "error", err)
		updateResearchStatus(researchID, "failed", "Failed to prepare research request")
		return
	}
	request.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		slog.Error("research assistant request failed", "error", err)
		updateResearchStatus(researchID, "failed", "Failed to connect to research service")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("research assistant returned an unsuccessful status", "status_code", resp.StatusCode)
		updateResearchStatus(researchID, "failed", "Research service returned an error")
		return
	}

	// Parse research results and store discovered APIs
	var searchResults map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&searchResults); err != nil {
		slog.Error("failed to parse research results", "error", err)
		updateResearchStatus(researchID, "failed", "Failed to parse research results")
		return
	}

	// Process and store discovered APIs
	processResearchResults(researchID, capability, searchResults)
}

type scenarioURLResolver interface {
	ResolveScenarioURLDefault(ctx context.Context, scenarioSlug string) (string, error)
}

const researchAssistantAPIBaseURLEnv = "RESEARCH_ASSISTANT_API_BASE_URL"

func configuredResearchAssistantResolver() scenarioURLResolver {
	return discovery.NewResolverWithOptionalStaticOverride(os.Getenv(researchAssistantAPIBaseURLEnv))
}

func resolveResearchAssistantURL(ctx context.Context, resolver scenarioURLResolver) (string, error) {
	if resolver == nil {
		return "", fmt.Errorf("scenario URL resolver is not configured")
	}
	return resolver.ResolveScenarioURLDefault(ctx, "research-assistant")
}

func researchAssistantSearchURL(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/api/search"
}

func researchAssistantUnavailableMessage(err error) string {
	return fmt.Sprintf("Research-assistant service unavailable: %v. Configure %s for an external or deployed service.", err, researchAssistantAPIBaseURLEnv)
}

// updateResearchStatus updates the status of a research request in the database
func updateResearchStatus(researchID string, status string, errorMsg string) {
	query := `UPDATE research_requests SET status = $1, error_message = $2, updated_at = NOW() WHERE id = $3`
	if _, err := db.Exec(query, status, errorMsg, researchID); err != nil {
		slog.Error("failed to update research status", "error", err)
	}
}

// processResearchResults processes the results from research-assistant and stores discovered APIs
func processResearchResults(researchID string, capability string, results map[string]interface{}) {
	// Extract search results
	searchResults, ok := results["results"].([]interface{})
	if !ok || len(searchResults) == 0 {
		updateResearchStatus(researchID, "completed", "No APIs found for the requested capability")
		return
	}

	apiCount := 0
	for _, result := range searchResults {
		if res, ok := result.(map[string]interface{}); ok {
			// Extract API information from search result
			title, _ := res["title"].(string)
			urlStr, _ := res["url"].(string)
			snippet, _ := res["snippet"].(string)

			// Try to identify if this is an API documentation page
			if strings.Contains(strings.ToLower(title+snippet), "api") {
				// Create a new API entry
				apiID := uuid.New().String()
				apiName := extractAPIName(title, urlStr)
				provider := extractProvider(urlStr)

				insertQuery := `
					INSERT INTO apis (id, name, provider, description, documentation_url, category, status, created_at, updated_at)
					VALUES ($1, $2, $3, $4, $5, $6, 'active', NOW(), NOW())
					ON CONFLICT (name, provider) DO UPDATE SET 
						description = EXCLUDED.description,
						documentation_url = EXCLUDED.documentation_url,
						updated_at = NOW()
				`

				_, err := db.Exec(insertQuery, apiID, apiName, provider, snippet, urlStr, capability)
				if err == nil {
					apiCount++

					// Add a note about automatic discovery
					noteID := uuid.New().String()
					noteQuery := `
						INSERT INTO notes (id, api_id, content, type, created_by, created_at)
						VALUES ($1, $2, $3, 'tip', 'research-assistant', NOW())
					`
					noteContent := fmt.Sprintf("Automatically discovered via research for '%s' capability", capability)
					if _, err := db.Exec(noteQuery, noteID, apiID, noteContent); err != nil {
						slog.Warn("failed to save research discovery note", "api_id", apiID, "error", err)
					}
				}
			}
		}
	}

	// Update research request status
	if apiCount > 0 {
		msg := fmt.Sprintf("Successfully discovered %d APIs", apiCount)
		updateResearchStatus(researchID, "completed", msg)
	} else {
		updateResearchStatus(researchID, "completed", "Research completed but no suitable APIs identified")
	}
}

// extractAPIName attempts to extract a clean API name from title and URL
func extractAPIName(title string, urlStr string) string {
	// Try to extract from title first
	if title != "" {
		// Remove common suffixes
		name := strings.TrimSuffix(title, " API Documentation")
		name = strings.TrimSuffix(name, " API")
		name = strings.TrimSuffix(name, " Documentation")
		name = strings.TrimSuffix(name, " Docs")
		if name != "" {
			return name
		}
	}

	// Fallback to extracting from URL
	u, err := url.Parse(urlStr)
	if err == nil && u.Host != "" {
		parts := strings.Split(u.Host, ".")
		if len(parts) > 0 {
			// Use the first subdomain or domain name
			name := parts[0]
			if name == "www" && len(parts) > 1 {
				name = parts[1]
			}
			return titleWords(name)
		}
	}

	return "Unknown API"
}

// extractProvider attempts to extract the provider from URL
func extractProvider(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err == nil && u.Host != "" {
		// Remove www. prefix
		host := strings.TrimPrefix(u.Host, "www.")
		// Get domain without TLD
		parts := strings.Split(host, ".")
		if len(parts) > 0 {
			return titleWords(parts[0])
		}
	}
	return "Unknown Provider"
}

// getEnv removed to prevent hardcoded defaults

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

	// Query all APIs with their details
	query := `
		SELECT a.id, a.name, a.provider, a.description, a.category, 
			   a.base_url, a.documentation_url, a.pricing_url, a.status,
			   a.tags, a.capabilities, a.created_at, a.updated_at
		FROM apis a
		ORDER BY a.name
	`

	rows, err := db.QueryContext(r.Context(), query)
	if err != nil {
		slog.Error("API export query failed", "error", err)
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var apis []API
	for rows.Next() {
		var api API
		var tags, capabilities pq.StringArray
		var docURL, pricingURL sql.NullString
		err := rows.Scan(
			&api.ID, &api.Name, &api.Provider, &api.Description, &api.Category,
			&api.BaseURL, &docURL, &pricingURL, &api.Status,
			&tags, &capabilities, &api.CreatedAt, &api.UpdatedAt,
		)
		if err != nil {
			slog.Error("API export row scan failed", "error", err)
			http.Error(w, "Failed to read export row", http.StatusInternalServerError)
			return
		}
		if docURL.Valid {
			api.DocumentationURL = docURL.String
		}
		if pricingURL.Valid {
			api.PricingURL = pricingURL.String
		}
		api.Tags = []string(tags)
		api.Capabilities = []string(capabilities)
		apis = append(apis, api)
	}
	if err := rows.Err(); err != nil {
		slog.Error("API export row iteration failed", "error", err)
		http.Error(w, "Failed to read export rows", http.StatusInternalServerError)
		return
	}

	slog.Info("exporting API catalog", "record_count", len(apis))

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
	query := `
		SELECT DISTINCT category, COUNT(*) as count
		FROM apis
		WHERE category IS NOT NULL AND category != ''
		GROUP BY category
		ORDER BY count DESC
	`

	rows, err := db.Query(query)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type CategoryCount struct {
		Category string `json:"category"`
		Count    int    `json:"count"`
	}

	var categories []CategoryCount
	for rows.Next() {
		var cat CategoryCount
		if err := rows.Scan(&cat.Category, &cat.Count); err == nil {
			categories = append(categories, cat)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, categories)
}

func getTagsHandler(w http.ResponseWriter, r *http.Request) {
	query := `
		SELECT UNNEST(tags) as tag, COUNT(*) as count
		FROM apis
		WHERE tags IS NOT NULL
		GROUP BY tag
		ORDER BY count DESC
		LIMIT 50
	`

	rows, err := db.Query(query)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type TagCount struct {
		Tag   string `json:"tag"`
		Count int    `json:"count"`
	}

	var tags []TagCount
	for rows.Next() {
		var tag TagCount
		if err := rows.Scan(&tag.Tag, &tag.Count); err == nil {
			tags = append(tags, tag)
		}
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

	query := `
		UPDATE apis 
		SET tags = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, name, tags
	`

	var updatedAPI struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Tags pq.StringArray `json:"tags"`
	}

	err := db.QueryRowContext(r.Context(), query, apiID, pq.Array(request.Tags)).Scan(
		&updatedAPI.ID, &updatedAPI.Name, &updatedAPI.Tags,
	)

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

	query := `
		UPDATE apis 
		SET status = $2, sunset_date = $3, updated_at = NOW()
		WHERE id = $1
		RETURNING id, name, status, sunset_date
	`

	var updatedAPI struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		Status     string     `json:"status"`
		SunsetDate *time.Time `json:"sunset_date,omitempty"`
	}

	err := db.QueryRowContext(r.Context(), query, apiID, request.Status, request.SunsetDate).Scan(
		&updatedAPI.ID, &updatedAPI.Name, &updatedAPI.Status, &updatedAPI.SunsetDate,
	)

	if !mutationResult(w, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, updatedAPI)
}

// compareAPIsHandler generates a comparison matrix for multiple APIs
func compareAPIsHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIIDs     []string `json:"api_ids"`
		Attributes []string `json:"attributes,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if len(req.APIIDs) < 2 {
		http.Error(w, "At least 2 API IDs required for comparison", http.StatusBadRequest)
		return
	}

	if len(req.Attributes) == 0 {
		req.Attributes = []string{"pricing", "rate_limits", "auth_type", "category", "features", "status"}
	}
	ids := make(map[string]bool)
	for i, raw := range req.APIIDs {
		id, err := uuid.Parse(raw)
		if err != nil || ids[id.String()] {
			catalogError(w, 400, "expected distinct API ids")
			return
		}
		req.APIIDs[i] = id.String()
		ids[id.String()] = true
	}
	// Keep missing values null and return all recorded terms, including caps.
	const query = `SELECT id,name,provider,json_build_object(
 'auth_type',auth_type,'category',category,'features',capabilities,'status',status,
 'pricing',(SELECT json_agg(json_build_object('name',p.name,'price_per_request',price_per_request,
 'price_per_mb',price_per_mb,'price_per_minute',price_per_minute,'monthly_cost',monthly_cost,
 'annual_cost',annual_cost,'free_tier_requests',free_tier_requests,'free_tier_mb',free_tier_mb,
 'max_requests_per_month',max_requests_per_month) ORDER BY p.name) FROM pricing_tiers p WHERE p.api_id=a.id),
 'rate_limits',(SELECT json_agg(json_build_object('path',path,'method',method,'requests',rate_limit_requests,
 'period',rate_limit_period) ORDER BY path,method) FROM endpoints e WHERE e.api_id=a.id AND rate_limit_requests IS NOT NULL)
 ) FROM apis a WHERE a.id=ANY($1)`
	rows, err := db.QueryContext(r.Context(), query, pq.Array(req.APIIDs))
	if err != nil {
		catalogError(w, 500, "failed to compare APIs")
		return
	}
	defer rows.Close()
	matrix := map[string]map[string]any{}
	for rows.Next() {
		var id, name, provider string
		var raw []byte
		var values map[string]json.RawMessage
		if rows.Scan(&id, &name, &provider, &raw) != nil || json.Unmarshal(raw, &values) != nil {
			catalogError(w, 500, "failed to read comparison")
			return
		}
		item := map[string]any{"name": name, "provider": provider}
		for _, key := range req.Attributes {
			if key == "name" || key == "provider" {
				continue
			}
			item[key] = values[key]
		}
		matrix[id] = item
	}
	if rows.Err() != nil {
		catalogError(w, 500, "incomplete comparison")
		return
	}
	if len(matrix) != len(ids) {
		catalogError(w, 404, "API not found")
		return
	}

	// Generate comparison summary
	response := map[string]interface{}{
		"comparison_matrix": matrix,
		"attributes":        req.Attributes,
		"api_count":         len(matrix),
		"generated_at":      time.Now(),
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, response)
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
	_, err := db.Exec(`
		INSERT INTO api_usage_logs (action, api_id, user_id, requests, data_mb, errors, timestamp)
		VALUES ('use', $1, $2, $3, $4, $5, $6)`,
		apiID, req.UserID, req.Requests, req.DataMB, req.Errors, time.Now())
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
	rows, err := db.QueryContext(r.Context(), `SELECT DATE(timestamp),COALESCE(SUM(requests),0),
 COALESCE(SUM(data_mb),0),COALESCE(SUM(errors),0),COUNT(DISTINCT NULLIF(user_id,''))
 FROM api_usage_logs WHERE api_id=$1 AND timestamp >= $2 AND `+validUsage+`
 GROUP BY GROUPING SETS ((DATE(timestamp)),()) ORDER BY 1 DESC`, apiID, since)
	if err != nil {
		catalogError(w, 500, "failed to retrieve analytics")
		return
	}
	defer rows.Close()
	var totalRequests, totalErrors, uniqueUsers int64
	var totalDataMB float64
	var errorRate *float64
	dailyStats := []map[string]any{}
	for rows.Next() {
		var day *time.Time
		var requests, errs, users int64
		var data float64
		if rows.Scan(&day, &requests, &data, &errs, &users) != nil {
			catalogError(w, 500, "failed to read analytics")
			return
		}
		if day == nil {
			totalRequests, totalDataMB, totalErrors, uniqueUsers = requests, data, errs, users
			if requests > 0 {
				percent := 100 * float64(errs) / float64(requests)
				errorRate = &percent
			}
		} else {
			dailyStats = append(dailyStats, map[string]any{"date": day.Format("2006-01-02"), "requests": requests, "data_mb": data})
		}
	}
	if rows.Err() != nil {
		catalogError(w, 500, "incomplete analytics")
		return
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

// Code Generator Integration Handlers

// getCodeGenTemplatesHandler returns code generation templates for a language
func getCodeGenTemplatesHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	language := vars["language"]

	// Define templates for common patterns
	templates := map[string]map[string]interface{}{
		"python": {
			"client_class": `import requests
from typing import Dict, Any, Optional

class {api_name}Client:
    def __init__(self, api_key: str, base_url: str = "{base_url}"):
        self.api_key = api_key
        self.base_url = base_url
        self.session = requests.Session()
        self.session.headers.update({auth_header})
    
    def _request(self, method: str, endpoint: str, **kwargs) -> Dict[str, Any]:
        url = f"{self.base_url}{endpoint}"
        response = self.session.request(method, url, **kwargs)
        response.raise_for_status()
        return response.json()`,
			"auth_patterns": map[string]string{
				"bearer":  `{"Authorization": f"Bearer {self.api_key}"}`,
				"api_key": `{"X-API-Key": self.api_key}`,
				"basic":   `{"Authorization": f"Basic {self.api_key}"}`,
			},
		},
		"javascript": {
			"client_class": `class {api_name}Client {
    constructor(apiKey, baseUrl = '{base_url}') {
        this.apiKey = apiKey;
        this.baseUrl = baseUrl;
        this.headers = {auth_header};
    }
    
    async request(method, endpoint, options = {}) {
        const url = ` + "`${this.baseUrl}${endpoint}`" + `;
        const response = await fetch(url, {
            method,
            headers: this.headers,
            ...options
        });
        
        if (!response.ok) {
            throw new Error(` + "`HTTP error! status: ${response.status}`" + `);
        }
        
        return await response.json();
    }
}`,
			"auth_patterns": map[string]string{
				"bearer":  "'Authorization': `Bearer ${this.apiKey}`",
				"api_key": "'X-API-Key': this.apiKey",
				"basic":   "'Authorization': `Basic ${this.apiKey}`",
			},
		},
		"go": {
			"client_struct": `package {package_name}

import (
	"github.com/vrooli/api-core/preflight"
    "bytes"
    "encoding/json"
	"errors"
    "fmt"
    "net/http"
)

type Client struct {
    APIKey  string
    BaseURL string
    client  *http.Client
}

func NewClient(apiKey string) *Client {
    return &Client{
        APIKey:  apiKey,
        BaseURL: "{base_url}",
        client:  &http.Client{},
    }
}

func (c *Client) request(method, endpoint string, body interface{}) ([]byte, error) {
    url := c.BaseURL + endpoint
    
    var reqBody []byte
    if body != nil {
        var err error
        reqBody, err = json.Marshal(body)
        if err != nil {
            return nil, err
        }
    }
    
    req, err := http.NewRequest(method, url, bytes.NewBuffer(reqBody))
    if err != nil {
        return nil, err
    }
    
    {auth_header}
    req.Header.Set("Content-Type", "application/json")
    
    resp, err := c.client.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    
    if resp.StatusCode != http.StatusOK {
        return nil, fmt.Errorf("API request failed with status %d", resp.StatusCode)
    }
    
    return io.ReadAll(resp.Body)
}`,
			"auth_patterns": map[string]string{
				"bearer":  `req.Header.Set("Authorization", "Bearer " + c.APIKey)`,
				"api_key": `req.Header.Set("X-API-Key", c.APIKey)`,
				"basic":   `req.Header.Set("Authorization", "Basic " + c.APIKey)`,
			},
		},
	}

	template, exists := templates[language]
	if !exists {
		http.Error(w, "Language not supported", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]interface{}{
		"language":             language,
		"templates":            template,
		"supported_auth_types": []string{"bearer", "api_key", "basic"},
	})
}

// Helper functions for code generation

func getAuthPattern(authType string) string {
	patterns := map[string]string{
		"bearer":  "Authorization: Bearer <token>",
		"api_key": "Check provider documentation for key placement", "none": "No authentication",
		"basic":  "Authorization: Basic <base64>",
		"oauth2": "OAuth 2.0 flow required",
	}

	if pattern, ok := patterns[authType]; ok {
		return pattern
	}
	return "Custom authentication"
}

// titleWords capitalizes the first letter of each punctuation-delimited word.
// It keeps the domain-label behavior without the deprecated strings.Title API.
func titleWords(value string) string {
	var output strings.Builder
	output.Grow(len(value))
	startWord := true
	for len(value) > 0 {
		r, size := utf8.DecodeRuneInString(value)
		value = value[size:]
		if startWord && unicode.IsLetter(r) {
			r = unicode.ToTitle(r)
		}
		output.WriteRune(r)
		startWord = unicode.IsPunct(r) || unicode.IsSpace(r)
	}
	return output.String()
}
