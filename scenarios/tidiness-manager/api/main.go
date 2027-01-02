package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	schema "tidiness-manager/internal/tidiness"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	vroolicli "github.com/vrooli/vrooli-cli-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// Config holds minimal runtime configuration
type Config struct {
	Port string
}

// Server wires the HTTP router and database connection
type Server struct {
	reductionFacts       ReductionFacts
	auditorFindings      AuditorFindingsSource
	config               *Config
	db                   *sql.DB
	store                *TidinessStore
	router               *mux.Router
	campaignMgr          *CampaignManager
	campaignOrchestrator *AutoCampaignOrchestrator
	scanCoordinator      *ScanCoordinator
	scenarioLocator      *ScenarioLocator
	budgetAuditMu        sync.RWMutex
	budgetAudits         map[string]*BudgetAuditReport
	// environment is the host CaptureEnvironment captured once at init
	// (os/arch/cpu/mem/present-GPUs). nil is safe — the metrics collector
	// backfills os/arch/num_cpu from the stdlib.
	environment *commonv1.CaptureEnvironment
}

// NewServer initializes configuration, database, and routes
func NewServer() (*Server, error) {
	// Connect to database with automatic retry and backoff.
	// Reads POSTGRES_* environment variables set by the lifecycle system.
	db, err := database.Connect(context.Background(), database.Config{
		Driver: "postgres",
	})
	if err != nil {
		return nil, fmt.Errorf("database connection failed: %w", err)
	}

	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(schema.Schema)); err != nil {
		return nil, fmt.Errorf("schema initialization failed: %w", err)
	}

	store := NewTidinessStore(db)
	if err := store.EnsureTypeSafetyColumns(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to ensure type-safety columns: %w", err)
	}
	scenarioLocator, err := NewScenarioLocator(5 * time.Minute)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize scenario locator: %w", err)
	}
	// Capture host facts once; they do not change during the process lifetime.
	// A failure (CLI unavailable) is non-fatal — the metrics collector backfills
	// os/arch/num_cpu from the stdlib, leaving richer facts unset.
	environment, envErr := vroolicli.New().HostCaptureEnvironment(context.Background())
	if envErr != nil {
		environment = nil
	}
	srv := &Server{
		reductionFacts:  resolvedCodeFactsClient{},
		config:          &Config{},
		db:              db,
		store:           store,
		router:          mux.NewRouter(),
		campaignMgr:     NewCampaignManager(),
		scenarioLocator: scenarioLocator,
		budgetAudits:    make(map[string]*BudgetAuditReport),
		environment:     environment,
	}

	srv.scanCoordinator = NewScanCoordinator(
		db,
		srv.scenarioLocator,
		srv.log,
		srv.persistDetailedFileMetrics,
		srv.persistFileMetrics,
		store.StoreLintTypeIssues,
		store.ResolveStaleMetricIssues,
		srv.storeAIIssue,
		srv.recordScanHistory,
		srv.reductionFacts,
	)

	// Best-effort creation; handlers will guard against nil orchestrator
	if orchestrator, err := NewAutoCampaignOrchestrator(db, srv.campaignMgr); err == nil {
		srv.campaignOrchestrator = orchestrator
	} else {
		srv.log("failed to initialize campaign orchestrator", map[string]interface{}{"error": err.Error()})
	}

	srv.setupRoutes()
	return srv, nil
}

func (s *Server) storeBudgetAudit(scenarioPath string, audit *BudgetAuditReport) {
	if s == nil || audit == nil {
		return
	}
	s.budgetAuditMu.Lock()
	defer s.budgetAuditMu.Unlock()
	if s.budgetAudits == nil {
		s.budgetAudits = make(map[string]*BudgetAuditReport)
	}
	s.budgetAudits[filepath.Clean(scenarioPath)] = audit
}

func (s *Server) loadBudgetAudit(scenarioPath string) (*BudgetAuditReport, bool) {
	if s == nil {
		return nil, false
	}
	s.budgetAuditMu.RLock()
	defer s.budgetAuditMu.RUnlock()
	audit, ok := s.budgetAudits[filepath.Clean(scenarioPath)]
	return audit, ok
}

func (s *Server) setupRoutes() {
	// Add CORS middleware for all routes
	s.router.Use(loggingMiddleware)
	s.router.Use(corsMiddleware)

	// Expose health at both root (for infrastructure) and /api/v1 (for clients)
	healthHandler := health.New().Version("1.0.0").Check(health.DB(s.db), health.Critical).Handler()
	s.router.HandleFunc("/health", healthHandler).Methods("GET")
	s.router.HandleFunc("/api/v1/health", healthHandler).Methods("GET")

	// Light scanning endpoints
	s.router.HandleFunc("/api/v1/scan/light", s.handleLightScan).Methods("POST")
	s.router.HandleFunc("/api/v1/scan/light/parse-lint", s.handleParseLint).Methods("POST")
	s.router.HandleFunc("/api/v1/scan/light/parse-type", s.handleParseType).Methods("POST")
	s.router.HandleFunc("/api/v1/budget-audit", s.handleBudgetAudit).Methods("POST")

	// Scenario-level tidiness validation is exposed through the shared
	// scenario-validation/v1 Connect-RPC contract.
	mountScenarioValidation(s.router, newScenarioValidationHandler(s), s.validationDescriber())

	// Smart scanning endpoints (TM-SS-001, TM-SS-002)
	s.router.HandleFunc("/api/v1/scan/smart", s.handleSmartScan).Methods("POST", "OPTIONS")

	// Agent API endpoints (TM-API-001 through TM-API-007)
	s.router.HandleFunc("/api/v1/agent/issues", s.handleAgentGetIssues).Methods("GET", "OPTIONS")
	s.router.HandleFunc("/api/v1/agent/issues", s.handleAgentStoreIssue).Methods("POST", "OPTIONS")
	s.router.HandleFunc("/api/v1/agent/issues/{id}", s.handleAgentUpdateIssue).Methods("PATCH", "OPTIONS")
	s.router.HandleFunc("/api/v1/agent/issues/generate-from-metrics", s.handleGenerateIssuesFromMetrics).Methods("POST", "OPTIONS")
	s.router.HandleFunc("/api/v1/agent/staleness", s.handleGetStalenessInfo).Methods("GET", "OPTIONS")

	// Scenario detail endpoint (OT-P0-010) - must be registered before generic list endpoint
	s.router.HandleFunc("/api/v1/agent/scenarios/{name}", s.handleAgentGetScenarioDetail).Methods("GET", "OPTIONS")
	s.router.HandleFunc("/api/v1/agent/scenarios", s.handleAgentGetScenarios).Methods("GET", "OPTIONS")

	// Refactor recommendations endpoint - combines visited-tracker + file metrics
	s.router.HandleFunc("/api/v1/agent/refactor-recommendations", s.handleRefactorRecommendations).Methods("GET", "OPTIONS")

	// Tidiness score endpoint provides aggregate tidiness metrics to consumers.
	s.router.HandleFunc("/api/v1/scenarios/{scenario}/tidiness", s.handleGetTidinessScore).Methods("GET", "OPTIONS")

	// Auto-campaign endpoints (OT-P1-001, OT-P1-002)
	s.router.HandleFunc("/api/v1/campaigns", s.handleCreateCampaign).Methods("POST", "OPTIONS")
	s.router.HandleFunc("/api/v1/campaigns", s.handleListCampaigns).Methods("GET", "OPTIONS")
	s.router.HandleFunc("/api/v1/campaigns/{id}", s.handleGetCampaign).Methods("GET", "OPTIONS")
	s.router.HandleFunc("/api/v1/campaigns/{id}/action", s.handleCampaignAction).Methods("POST", "OPTIONS")
}

// Router returns the HTTP handler for use with server.Run
func (s *Server) Router() http.Handler {
	return handlers.RecoveryHandler()(devrouting.WithIsolatedRoutes(s.router, nil, signalInventory))
}

// Cleanup releases resources when the server shuts down
func (s *Server) Cleanup() error {
	s.log("cleaning up resources", nil)
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// corsMiddleware adds CORS headers to allow cross-origin requests from the UI
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setStandardSecurityHeaders(w)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")

		// Allow requests from localhost origins only
		origin := r.Header.Get("Origin")
		if origin != "" && (strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Max-Age", "3600")

		// Handle preflight requests
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// loggingMiddleware prints structured request logs
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		// Structured logging for better observability
		logJSON(map[string]interface{}{
			"method":   r.Method,
			"uri":      r.RequestURI,
			"duration": time.Since(start).String(),
			"type":     "request",
		})
	})
}

func (s *Server) log(msg string, fields map[string]interface{}) {
	if len(fields) == 0 {
		logJSON(map[string]interface{}{
			"message": msg,
		})
		return
	}
	fields["message"] = msg
	logJSON(fields)
}

// logJSON outputs structured JSON logs for better observability
func logJSON(fields map[string]interface{}) {
	fields["timestamp"] = time.Now().UTC().Format(time.RFC3339)
	if data, err := json.Marshal(fields); err == nil {
		log.Println(string(data))
	} else {
		log.Printf("ERROR: failed to marshal log: %v", err)
	}
}

// getCampaignOrchestrator returns a ready orchestrator, initializing it if needed.
func (s *Server) getCampaignOrchestrator() (*AutoCampaignOrchestrator, error) {
	if s.campaignOrchestrator != nil {
		return s.campaignOrchestrator, nil
	}

	if s.campaignMgr == nil {
		s.campaignMgr = NewCampaignManager()
	}

	if s.db == nil {
		return nil, fmt.Errorf("campaign orchestrator dependencies missing")
	}

	orchestrator, err := NewAutoCampaignOrchestrator(s.db, s.campaignMgr)
	if err != nil {
		return nil, err
	}

	s.campaignOrchestrator = orchestrator
	return orchestrator, nil
}

func (s *Server) ensureScanCoordinator() error {
	if s.scanCoordinator != nil {
		return nil
	}

	if s.scenarioLocator == nil {
		locator, err := NewScenarioLocator(5 * time.Minute)
		if err != nil {
			return err
		}
		s.scenarioLocator = locator
	}

	if s.db == nil {
		return fmt.Errorf("scan coordinator dependencies missing")
	}

	s.scanCoordinator = NewScanCoordinator(
		s.db,
		s.scenarioLocator,
		s.log,
		s.persistDetailedFileMetrics,
		s.persistFileMetrics,
		s.store.StoreLintTypeIssues,
		s.store.ResolveStaleMetricIssues,
		s.storeAIIssue,
		s.recordScanHistory,
		s.reductionFacts,
	)
	return nil
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "tidiness-manager",
	}) {
		return // Process was re-exec'd after rebuild
	}

	srv, err := NewServer()
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}

	if err := server.Run(server.Config{
		Handler: srv.Router(),
		// A control-plane validation includes the Code Facts symbol scan and can
		// legitimately exceed the 30s default write budget. Cutting it off makes
		// the caller see a 500/EOF for a validation that actually completed.
		// Match the ten-minute control-plane validation deadline.
		WriteTimeout: 10 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			return srv.Cleanup()
		},
	}); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
