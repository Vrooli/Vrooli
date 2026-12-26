package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/rs/cors"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
	"github.com/vrooli/searchregister-go"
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
	db             *database.RoutedDB
	redisClient    *redis.Client
	cacheEnabled   bool
	webhookManager *WebhookManager
	rateLimiter    *RateLimiter
)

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

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{ScenarioName: "api-library"}) {
		return // Process was re-exec'd after rebuild
	}

	initDB()
	initRedisCache()

	// Initialize webhook manager
	worker, stopWorker := context.WithCancel(context.Background())
	webhookManager = newWebhookManager(worker, db, time.Now, calculateBackoffAt)
	researchTasks = newResearchTaskGroup(worker)
	var workers sync.WaitGroup
	startBackgroundServices(worker, &workers)
	router := serviceRouter()
	handler := secureHandler(router)
	startServer(handler, stopWorker, &workers, researchTasks)
}

func startBackgroundServices(worker context.Context, workers *sync.WaitGroup) {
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
			workers.Add(1)
			go func() {
				defer workers.Done()
				populateInitialEmbeddings(worker, client)
			}()
		}
	}

	sourceSetting := os.Getenv("API_LIBRARY_SOURCE_CHECKS")
	ratesOff := os.Getenv("API_LIBRARY_MODEL_RATES") == "off"
	checks := directoryChecks(time.Now, sourceChecksDisabled(sourceSetting, os.Getenv("API_LIBRARY_MODEL_RATES")))
	jobs := append(checks.Jobs(), modelRates(time.Now, ratesOff).Service)
	for _, job := range jobs {
		workers.Add(1)
		go func(job feeds.Service) {
			defer workers.Done()
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			job.Run(worker, ticker.C, func(message string) { slog.Warn(message) })
		}(job)
	}
}

func serviceRouter() http.Handler {
	router := setupRouter()
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)
	rootMux.Handle("/", router)
	return rootMux
}

func secureHandler(root http.Handler) http.Handler {
	c := cors.New(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"*"},
	})

	return apihttp.SecurityHeaders(c.Handler(apihttp.TestModeMiddleware(root)))
}

func startServer(handler http.Handler, stopWorker context.CancelFunc, workers *sync.WaitGroup, researchTasks *researchTaskGroup) {
	slog.Info("API Library service starting")

	if err := server.Run(server.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error {
			stopWorker()
			if researchTasks != nil {
				if err := researchTasks.Shutdown(ctx); err != nil {
					return err
				}
			}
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
