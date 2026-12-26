package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/vrooli/api-core/discovery"

	"deployment-manager/bundles"
	"deployment-manager/codesigning"
	"deployment-manager/deployments"
	"deployment-manager/health"
	"deployment-manager/internal/business"
	internalReleaseDecision "deployment-manager/internal/releasedecision"
	transport "deployment-manager/internal/transport"
	"deployment-manager/migrationtasks"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/filerouting"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

func newFileRoots() (*filerouting.RoutedRoots, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return nil, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("deployment-manager")
	if err != nil {
		return nil, fmt.Errorf("resolve storage namespace: %w", err)
	}
	roots, err := storage.EnsureAllDirs(resolver, storage.Options{ScenarioID: scenarioID}, 0o755)
	if err != nil {
		return nil, fmt.Errorf("resolve storage roots: %w", err)
	}
	return filerouting.New(roots), nil
}

// Start launches the HTTP server with graceful shutdown.
func (s *Server) Start() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.startReleaseFactPublisher(ctx)
	if s.RoutedDB != nil {
		go (business.Inbox{DB: s.RoutedDB}).RunRefundNotices(ctx, eventbus.NewDiscoveredClient(ctx), func(err error) {
			LogStructured("refund notice handoff delayed", map[string]interface{}{"error": err.Error()})
		})
	}
	if s.releaseDecisionReconciler != nil {
		go s.releaseDecisionReconciler.Run(ctx, releaseDecisionReconcileInterval, func(res internalReleaseDecision.Result, err error) {
			switch {
			case err != nil:
				LogStructured("release decision reconcile failed", map[string]interface{}{"error": err.Error()})
			case res != (internalReleaseDecision.Result{}):
				LogStructured("release decision reconcile", map[string]interface{}{"lapsed": res.Lapsed, "cleared": res.Cleared, "replaced": res.Replaced, "republished": res.Republished})
			}
		})
	}
	if s.decisionSubscriptionTarget != "" && s.DecisionWebhookHandler != nil {
		go runDecisionEventSubscriptionReconciler(ctx, s.decisionSubscriptionTarget, func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "vrooli-events")
		}, decisionSubscriptionCycle, decisionSubscriptionWindow, 500*time.Millisecond, nil, func(err error) {
			LogStructured("release decision answer subscription reconciliation failed; retry scheduled", map[string]interface{}{
				"error": err.Error(), "retry_after": decisionSubscriptionCycle.String(),
			})
		})
	}

	LogStructured("starting server", map[string]interface{}{
		"service": "deployment-manager-api",
		"port":    s.Config.Port,
	})

	return apiserver.Run(apiserver.Config{
		Port:            s.Config.Port,
		Handler:         s.Handler,
		ReadTimeout:     30 * time.Second,
		WriteTimeout:    3 * time.Minute, // bundle export includes a bounded analyzer refresh and staging
		IdleTimeout:     120 * time.Second,
		ShutdownTimeout: 10 * time.Second,
		Cleanup: func(context.Context) error {
			cancel()
			if s.DB != nil {
				return s.DB.Close()
			}
			return nil
		},
	})
}

// WriteJSON sends a JSON response with the given status code.
func (s *Server) WriteJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// Server wires the HTTP router and database connection.
type Server struct {
	Config   *RuntimeConfig
	DB       interface{ Close() error }
	RoutedDB *database.RoutedDB
	Router   *mux.Router
	Logger   Logger

	// releaseDecisionReconciler closes open release decisions that lapsed, were
	// approved elsewhere, or were replaced by a newer release; Start runs it.
	releaseDecisionReconciler *internalReleaseDecision.Reconciler

	// Domain handlers
	HealthHandler              *health.Handler
	BundlesHandler             *bundles.Handler
	ApprovalsHandler           *deployments.ApprovalsHandler
	PublishedVersionsHandler   *deployments.PublishedVersionsHandler
	CloudCandidatesHandler     *deployments.CloudCandidatesHandler
	CloudDeploymentsHandler    *deployments.CloudDeploymentsHandler
	CloudCandidateBuildHandler *deployments.CloudCandidateBuildHandler
	LPBSConfigHandler          *profiles.LPBSConfigHandler
	ReleasesHandler            *releases.Handler
	MigrationTasksHandler      *migrationtasks.Handler
	EvidencePath               string
	EvidenceHandler            http.Handler
	AndroidValidationHandler   *deployments.AndroidValidationHandler
	ProfilesConnectPath        string
	ProfilesConnectHandler     http.Handler
	ConnectRoutes              []transport.Route
	Orchestrator               *deployments.Orchestrator
	Handler                    http.Handler
	DecisionWebhookHandler     http.Handler
	decisionSubscriptionTarget string

	// Repositories
	ProfilesRepo      profiles.Repository
	SigningRepo       codesigning.Repository // Interface to allow SQL or Proxy implementation
	LPBSConfigRepo    profiles.LPBSReleaseConfigRepository
	ReleasesRepo      releases.Repository
	ReadinessRepo     readiness.ReviewRepository
	ReadinessPreparer *readiness.Preparer
}
