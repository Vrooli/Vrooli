package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/preflight"
	"seo-optimizer-api/internal/demand"
	"seo-optimizer-api/internal/duework"
	schema "seo-optimizer-api/internal/seo"
	"seo-optimizer-api/internal/workspace"
)

type SEOAuditRequest struct {
	URL   string `json:"url"`
	Depth int    `json:"depth,omitempty"`
}

type ContentOptimizeRequest struct {
	Content        string `json:"content"`
	TargetKeywords string `json:"target_keywords"`
	ContentType    string `json:"content_type,omitempty"`
}

type CompetitorAnalysisRequest struct {
	CompetitorURL string `json:"competitor_url"`
	YourURL       string `json:"your_url"`
	AnalysisType  string `json:"analysis_type,omitempty"`
}

type KeywordResearchRequest struct {
	TargetLine     string `json:"target_line"`
	TargetName     string `json:"target_name,omitempty"`
	SeedKeyword    string `json:"seed_keyword"`
	TargetLocation string `json:"target_location,omitempty"`
	Language       string `json:"language,omitempty"`
}

var seoProcessor *SEOProcessor
var demandStore *demand.SQLStore
var dataForSEOTrial *demand.DataForSEOTrialGateway
var dueWorkStore *duework.Store
var dueWorkAuth authn.Config

func main() {
	// The local deployment observer has no server, database, or startup jobs.
	if len(os.Args) > 1 && os.Args[1] == "observe-release" {
		os.Exit(observeRelease(os.Args[2:], os.Stdout, os.Stderr))
	}
	// Run migrations with a separate owner process. It must never become
	// the HTTP server or initialize connectors and background work.
	if len(os.Args) > 1 && os.Args[1] == "migrate-workspace" {
		if len(os.Args) != 2 {
			log.Fatal("migrate-workspace takes no arguments")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		db, err := database.Connect(ctx, database.Config{Driver: database.DriverPostgres})
		if err != nil {
			log.Fatalf("migration database connection failed: %v", err)
		}
		defer db.Close()
		if err := workspace.Migrate(ctx, db); err != nil {
			log.Fatalf("workspace migration failed: %v", err)
		}
		return
	}
	// Preflight must run before server initialization.
	if preflight.Run(preflight.Config{
		ScenarioName: "seo-optimizer",
	}) {
		return // Process was re-exec'd after rebuild
	}

	db, err := database.Connect(context.Background(), database.Config{Driver: database.DriverPostgres})
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer db.Close()
	port := getEnv("API_PORT", getEnv("PORT", ""))
	if port == "" {
		log.Fatal("❌ API_PORT environment variable is required")
	}

	dataDir := getEnv("SCENARIO_DATA_DIR", filepath.Join("data"))
	mode := os.Getenv("SEO_DATABASE_MODE")
	if mode != "" && mode != "local" && mode != "restricted" {
		log.Fatal("SEO_DATABASE_MODE must be local or restricted")
	}
	restricted := mode == "restricted"
	if !restricted {
		registerCompatibility(db, dataDir)
	}
	registerWorkspaceRoutes(db, restricted)
	http.HandleFunc("GET /api/v1/scenarios", scenarioCatalog)
	registerCaptureRoutes(db)
	registerExecutionRoutes(db)
	registerStrategyRoutes(db)
	registerResultsRoutes(db, dataDir, restricted)
	registerPlanningRoutes(db)
	registerSettingsRoutes(db)
	if !restricted {
		registerSEOValidation()
	}

	// Health check - use api-core/health for standardized response
	apiCoreHealthHandler := health.New().
		Version("1.0.0").
		Handler()
	http.HandleFunc("/health", corsMiddleware(apiCoreHealthHandler))
	log.Printf("SEO Optimizer API starting on port %s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}

// Only the established private installation owns the historical, unscoped
// audit and demand data. A restricted process serves project-scoped work.
func registerCompatibility(db *sql.DB, dataDir string) {
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(schema.Schema)); err != nil {
		log.Fatalf("database schema initialization failed: %v", err)
	}

	// Initialize SEO Processor
	seoProcessor = NewSEOProcessor()
	demandStore = demand.NewSQLStore(db)
	seoProcessor.SetDemandService(demand.NewService(
		demand.NewLiveSearch(discovery.NewResolver(discovery.ResolverConfig{}), &http.Client{Timeout: 12 * time.Second}),
		demandStore,
		demand.NewGitHubIssues(&http.Client{Timeout: 10 * time.Second}),
	))
	// DataForSEO is disabled unless the operator sign-in item is explicitly
	// recorded as ready and every trial-credit, no-payment, no-auto-top-up, and
	// fresh-price check is injected from trusted configuration. Credentials are
	// secret-injected into the process and are never logged or returned.
	dataForSEOTrial = demand.NewDataForSEOTrialGateway(demand.DataForSEOTrialConfigFromEnv(os.Getenv), demandStore, nil)
	dueWorkStore = duework.NewStore(dataDir)
	var err error
	dueWorkAuth, err = authn.FromEnvironment(func(key string) string {
		if key == "VROOLI_AUTH_SCENARIO_AUDIENCE" && strings.TrimSpace(os.Getenv(key)) == "" {
			return "scenario-authenticator:seo-optimizer"
		}
		return os.Getenv(key)
	})
	if err != nil {
		log.Printf("due-work authentication configuration unavailable; due-work routes will deny requests")
		dueWorkAuth = authn.Config{}
	} else if !dueWorkAuth.Enabled() {
		log.Printf("due-work authentication is not configured; due-work routes will deny requests")
	}
	http.HandleFunc("/api/seo-audit", corsMiddleware(seoAuditHandler))
	http.HandleFunc("/api/audit", corsMiddleware(seoAuditHandler))
	http.HandleFunc("/api/keyword-research", corsMiddleware(keywordResearchHandler))
	http.HandleFunc("/api/demand/research", corsMiddleware(demandResearchArchiveHandler))
	http.HandleFunc("/api/demand/dataforseo/status", corsMiddleware(dataForSEOTrialStatusHandler))
	http.HandleFunc("/api/demand/dataforseo/tasks", corsMiddleware(requireSameOrigin(dataForSEOTasksHandler)))
	http.HandleFunc("/api/demand/dataforseo/fetch", corsMiddleware(requireSameOrigin(dataForSEOFetchHandler)))
	http.HandleFunc("/api/demand/score", corsMiddleware(demandScoreHandler))
	http.HandleFunc("/api/demand/scores", corsMiddleware(demandScoreHandler))
	http.HandleFunc("/api/demand/forecasts", corsMiddleware(demandForecastHandler))
	http.HandleFunc("/api/demand/opportunity-sheet", corsMiddleware(demandOpportunitySheetHandler))
	http.HandleFunc("/api/content-optimize", corsMiddleware(contentOptimizeHandler))
	http.HandleFunc("/api/competitor-analysis", corsMiddleware(competitorAnalysisHandler))
	http.Handle("/api/v1/due-work", dueWorkReadRoute(dueWorkAuth))
	http.Handle("/api/v1/due-work/items", dueWorkWriteRoute(dueWorkAuth))

}

// dueWorkHandler serves the durable owner snapshot without consulting Portfolio,
// Personal Planner, audit execution, or external providers.
func dueWorkHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if dueWorkStore == nil {
		http.Error(w, "Due-work store unavailable", http.StatusServiceUnavailable)
		return
	}
	snapshot, err := dueWorkStore.Read(time.Now().UTC(), 24*time.Hour)
	if err != nil {
		log.Printf("due-work projection read failed: %v", err)
		http.Error(w, "Due-work projection unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snapshot)
}

func dueWorkReadRoute(config authn.Config) http.Handler {
	return corsHTTPMiddleware(authn.Middleware(config)(http.HandlerFunc(requireSEOServiceRead(dueWorkHandler))))
}

func dueWorkWriteRoute(config authn.Config) http.Handler {
	return corsHTTPMiddleware(authn.Middleware(config)(http.HandlerFunc(requireSameOrigin(dueWorkItemsHandler))))
}

func corsHTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireSEOServiceRead(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := authn.RequireService(r.Context())
		if err != nil {
			http.Error(w, "Verified service principal required", http.StatusUnauthorized)
			return
		}
		if principal.Source != identity.SourceScenarioAuthenticator {
			http.Error(w, "Scenario service principal required", http.StatusForbidden)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), "seo-optimizer:read"); err != nil {
			http.Error(w, "SEO due-work read capability required", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

type dueWorkItemOperationAuthority struct {
	capability string
	operation  string
	target     string
}

func (a dueWorkItemOperationAuthority) AuthorizeOperation(ctx context.Context, principal identity.Principal, capability, operation, target string) error {
	if !principal.IsVerified() || principal.Kind != identity.ActorService || principal.Source != identity.SourceScenarioAuthenticator {
		return authn.ErrOperation
	}
	if capability != a.capability || operation != a.operation || target != a.target {
		return authn.ErrOperation
	}
	if _, err := authn.RequireCapability(ctx, capability); err != nil {
		return err
	}
	return nil
}

type dueWorkUpdateRequest struct {
	ExpectedSnapshotRevision uint64       `json:"expected_snapshot_revision"`
	Completeness             string       `json:"completeness"`
	Item                     duework.Item `json:"item"`
}

// dueWorkItemsHandler records an owner revision. Downstream consumers use only
// the read route; writes never run an audit or schedule a timer.
func dueWorkItemsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if dueWorkStore == nil {
		http.Error(w, "Due-work store unavailable", http.StatusServiceUnavailable)
		return
	}
	var req dueWorkUpdateRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "Invalid due-work request", http.StatusBadRequest)
		return
	}
	if err := duework.ValidateItem(req.Item); err != nil {
		http.Error(w, "Invalid due-work item", http.StatusBadRequest)
		return
	}
	operation := "seo.due_work.upsert"
	if req.Item.Status == "withdrawn" {
		operation = "seo.due_work.withdraw"
	}
	target := "seo-optimizer:due-work/item/" + req.Item.ID
	authorizedContext := authn.WithRequestOperationAuthority(r.Context(), dueWorkItemOperationAuthority{
		capability: "seo-optimizer:write",
		operation:  operation,
		target:     target,
	})
	if _, err := authn.RequireOperation(authorizedContext, "seo-optimizer:write", operation, target); err != nil {
		http.Error(w, "SEO due-work operation not authorized", http.StatusForbidden)
		return
	}
	snapshot, err := dueWorkStore.Apply(req.ExpectedSnapshotRevision, req.Item, req.Completeness, time.Now().UTC())
	if err != nil {
		if errors.Is(err, duework.ErrConflict) {
			http.Error(w, "Due-work revision conflict", http.StatusConflict)
			return
		}
		http.Error(w, "Invalid due-work item", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(snapshot)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func corsMiddleware(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		handler(w, r)
	}
}

func seoAuditHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req SEOAuditRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.URL == "" {
		http.Error(w, "URL is required", http.StatusBadRequest)
		return
	}

	result, err := seoProcessor.PerformSEOAudit(r.Context(), req.URL, req.Depth)
	if err != nil {
		log.Printf("Error performing SEO audit: %v", err)
		http.Error(w, "Failed to perform SEO audit", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func contentOptimizeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ContentOptimizeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Content == "" {
		http.Error(w, "Content is required", http.StatusBadRequest)
		return
	}

	// Use SEO Processor to optimize content
	ctx := context.Background()
	result, err := seoProcessor.OptimizeContent(ctx, req.Content, req.TargetKeywords, req.ContentType)
	if err != nil {
		log.Printf("Error optimizing content: %v", err)
		http.Error(w, "Failed to optimize content", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func competitorAnalysisHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req CompetitorAnalysisRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.YourURL == "" || req.CompetitorURL == "" {
		http.Error(w, "Both your_url and competitor_url are required", http.StatusBadRequest)
		return
	}

	// Use SEO Processor to analyze competitor
	ctx := context.Background()
	result, err := seoProcessor.AnalyzeCompetitor(ctx, req.YourURL, req.CompetitorURL, req.AnalysisType)
	if err != nil {
		log.Printf("Error analyzing competitor: %v", err)
		http.Error(w, "Failed to analyze competitor", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func keywordResearchHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req KeywordResearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.SeedKeyword) == "" {
		http.Error(w, "Seed keyword is required", http.StatusBadRequest)
		return
	}
	if len(req.SeedKeyword) > 256 || len(req.TargetName) > 255 {
		http.Error(w, "Seed keyword or target name is too long", http.StatusBadRequest)
		return
	}
	if req.TargetLine != "O3" && req.TargetLine != "O14" {
		http.Error(w, "target_line must be O3 or O14", http.StatusBadRequest)
		return
	}

	// Use SEO Processor to research keywords
	ctx := r.Context()
	result, err := seoProcessor.ResearchKeywords(ctx, req.TargetLine, req.TargetName, req.SeedKeyword, req.TargetLocation, req.Language)
	if err != nil {
		log.Printf("Error researching keywords: %v", err)
		http.Error(w, "Failed to research keywords", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func demandScoreHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		line := r.URL.Query().Get("target_line")
		limit := 25
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil {
				limit = parsed
			}
		}
		records, err := demandStore.ListScores(r.Context(), line, limit)
		if err != nil {
			http.Error(w, "Failed to read demand scores", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"scores": records})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		TargetLine  string `json:"target_line"`
		TargetName  string `json:"target_name,omitempty"`
		SeedKeyword string `json:"seed_keyword"`
		demand.ScoreInput
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	req.TargetLine = strings.ToUpper(strings.TrimSpace(req.TargetLine))
	req.TargetName = strings.TrimSpace(req.TargetName)
	req.SeedKeyword = strings.TrimSpace(req.SeedKeyword)
	if req.TargetLine != "O3" && req.TargetLine != "O14" {
		http.Error(w, "target_line must be O3 or O14", http.StatusBadRequest)
		return
	}
	if req.SeedKeyword == "" || len(req.SeedKeyword) > 256 || len(req.TargetName) > 255 {
		http.Error(w, "seed_keyword is required; query and target name must fit their limits", http.StatusBadRequest)
		return
	}
	auditedInput, err := demandStore.AuditScoreEvidence(r.Context(), req.TargetLine, req.TargetName, req.SeedKeyword, req.ScoreInput)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.ScoreInput = auditedInput
	result, err := demand.EvaluateScore(req.ScoreInput)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	observedAt := time.Now().UTC()
	id, err := demandStore.RecordScore(r.Context(), req.TargetLine, req.TargetName, req.SeedKeyword, result, observedAt)
	if err != nil {
		log.Printf("Error archiving demand score: %v", err)
		http.Error(w, "Failed to archive demand score", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(demand.ScoreRecord{ID: id, TargetLine: req.TargetLine, TargetName: req.TargetName,
		Query: req.SeedKeyword, ObservedAt: observedAt, ScoreResult: result})
}

func demandForecastHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		line := r.URL.Query().Get("target_line")
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		plans, err := demandStore.ListForecastPlans(r.Context(), line, limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"forecasts": plans})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req demand.ForecastPlanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	plan, err := demandStore.CreateForecastPlan(r.Context(), req, time.Now().UTC())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(plan)
}

func demandResearchArchiveHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	line := r.URL.Query().Get("target_line")
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	results, err := demandStore.List(r.Context(), line, limit)
	if err != nil {
		http.Error(w, "Failed to read archived demand research", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"research": results})
}

func dataForSEOTrialStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	status := currentDataForSEOTrialStatus()
	_ = json.NewEncoder(w).Encode(status)
}

func dataForSEOTasksHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		line := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("target_line")))
		if demandStore == nil {
			http.Error(w, "Demand task store is unavailable", http.StatusServiceUnavailable)
			return
		}
		pending, err := demandStore.PendingProviderTasks(r.Context(), line, 100)
		if err != nil {
			http.Error(w, "Could not read pending provider tasks", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tasks": pending})
	case http.MethodPost:
		if !currentDataForSEOTrialStatus().Available {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(currentDataForSEOTrialStatus())
			return
		}
		var req struct {
			TargetLine     string `json:"target_line"`
			TargetName     string `json:"target_name,omitempty"`
			SeedKeyword    string `json:"seed_keyword"`
			TargetLocation string `json:"target_location"`
			Language       string `json:"language"`
			TaskKind       string `json:"task_kind"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}
		request := demand.Request{Line: strings.ToUpper(strings.TrimSpace(req.TargetLine)), Target: strings.TrimSpace(req.TargetName), Query: strings.TrimSpace(req.SeedKeyword), Location: strings.TrimSpace(req.TargetLocation), Language: strings.TrimSpace(req.Language)}
		if request.Query == "" || len(request.Query) > 80 || len(request.Target) > 255 || (request.Line != "O3" && request.Line != "O14") || request.Location == "" || request.Language == "" {
			http.Error(w, "A valid target line, one keyword, location, and language are required", http.StatusBadRequest)
			return
		}
		ref, err := dataForSEOTrial.Submit(r.Context(), request, strings.TrimSpace(req.TaskKind))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"state": "submitted", "task": ref})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func dataForSEOFetchHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !currentDataForSEOTrialStatus().Available {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(currentDataForSEOTrialStatus())
		return
	}
	var req struct {
		TargetLine string `json:"target_line"`
		TaskID     string `json:"provider_task_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	metrics, err := dataForSEOTrial.Fetch(r.Context(), strings.ToUpper(strings.TrimSpace(req.TargetLine)), strings.TrimSpace(req.TaskID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"state": "retrieved", "keyword_metrics": metrics})
}

func currentDataForSEOTrialStatus() demand.DataForSEOTrialStatus {
	if dataForSEOTrial == nil {
		return demand.DataForSEOTrialStatus{Provider: "dataforseo-google-ads", TaskLimit: 3, SpendLimitUSD: 0.18, PerTaskLimitUSD: 0.06, Reason: "DataForSEO provider is unavailable; no request was sent."}
	}
	status := dataForSEOTrial.Status()
	if status.Available {
		status.Available = false
		status.Reason = "Provider dispatch requires an authorized quote and an aggregate spending limit."
	}
	return status
}

// Provider task mutations accept only same-origin browser requests or local
// loopback callers. The operator's one-tap setup gate is not transferable to
// arbitrary cross-origin sites.
func requireSameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOriginOrLoopback(r) {
			http.Error(w, "Same-origin operator request required", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func sameOriginOrLoopback(r *http.Request) bool {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		parsed, err := url.Parse(origin)
		return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host) && (parsed.Scheme == "http" || parsed.Scheme == "https")
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	ip := net.ParseIP(remoteHost)
	return ip != nil && ip.IsLoopback()
}

// demandOpportunitySheetHandler assembles the archived inputs for a targeting
// review in one response. It intentionally exposes missing measurements and
// never turns SERP evidence into a volume or traffic forecast.
func demandOpportunitySheetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	line := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("target_line")))
	if line != "O3" && line != "O14" {
		http.Error(w, "target_line must be O3 or O14", http.StatusBadRequest)
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target_name"))
	limit := 100
	research, err := demandStore.List(r.Context(), line, limit)
	if err != nil {
		http.Error(w, "Failed to read archived demand research", http.StatusInternalServerError)
		return
	}
	forecasts, err := demandStore.ListForecastPlans(r.Context(), line, 200)
	if err != nil {
		http.Error(w, "Failed to read dated demand forecasts", http.StatusInternalServerError)
		return
	}
	scores, err := demandStore.ListScores(r.Context(), line, 200)
	if err != nil {
		http.Error(w, "Failed to read archived targeting scores", http.StatusInternalServerError)
		return
	}
	if target != "" {
		research = filterResearchByTarget(research, target)
		forecasts = filterForecastsByTarget(forecasts, target)
		scores = filterScoresByTarget(scores, target)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"target_line": line, "target_name": target, "generated_at": time.Now().UTC(),
		"research": research, "forecasts": forecasts, "scores": scores,
		"interpretation":        "Archived research, plans, and scores are evidence inputs, not proof of search volume, sales, ranking, or adoption. Null forecast fields mean unmeasured; provider and host costs stay as recorded.",
		"publication_authority": "No publication or property authority is implied by this sheet.",
	})
}

func filterResearchByTarget(items []demand.Response, target string) []demand.Response {
	filtered := make([]demand.Response, 0, len(items))
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.TargetName), target) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterForecastsByTarget(items []demand.ForecastPlan, target string) []demand.ForecastPlan {
	filtered := make([]demand.ForecastPlan, 0, len(items))
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.TargetName), target) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterScoresByTarget(items []demand.ScoreRecord, target string) []demand.ScoreRecord {
	filtered := make([]demand.ScoreRecord, 0, len(items))
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.TargetName), target) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
