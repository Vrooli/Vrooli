package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workspaceipc"
	"github.com/vrooli/browser-automation-studio/automation/agentaccess"
	"github.com/vrooli/browser-automation-studio/automation/browsertargets"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/automation/harness"
	"github.com/vrooli/browser-automation-studio/config"
	"github.com/vrooli/browser-automation-studio/database"
	"github.com/vrooli/browser-automation-studio/handlers"
	agentaccessconnect "github.com/vrooli/browser-automation-studio/handlers/agentaccess"
	aihandlers "github.com/vrooli/browser-automation-studio/handlers/ai"
	aiserviceconnect "github.com/vrooli/browser-automation-studio/handlers/ai_service"
	captureconnect "github.com/vrooli/browser-automation-studio/handlers/capture"
	consumerdeclarationsconnect "github.com/vrooli/browser-automation-studio/handlers/consumer_declarations"
	drillsconnect "github.com/vrooli/browser-automation-studio/handlers/drills"
	entitlementconnect "github.com/vrooli/browser-automation-studio/handlers/entitlement"
	executionsconnect "github.com/vrooli/browser-automation-studio/handlers/executions"
	exportsserviceconnect "github.com/vrooli/browser-automation-studio/handlers/exports_service"
	basmeasuresconnect "github.com/vrooli/browser-automation-studio/handlers/measures"
	observabilityconnect "github.com/vrooli/browser-automation-studio/handlers/observability"
	projectfilesconnect "github.com/vrooli/browser-automation-studio/handlers/project_files"
	projectsconnect "github.com/vrooli/browser-automation-studio/handlers/projects"
	readinessconnect "github.com/vrooli/browser-automation-studio/handlers/readiness"
	recordingsconnect "github.com/vrooli/browser-automation-studio/handlers/recordings"
	replayconfigconnect "github.com/vrooli/browser-automation-studio/handlers/replay_config"
	scenariosconnect "github.com/vrooli/browser-automation-studio/handlers/scenarios"
	schedulesconnect "github.com/vrooli/browser-automation-studio/handlers/schedules"
	schemaconnect "github.com/vrooli/browser-automation-studio/handlers/schema"
	sessionprofilesconnect "github.com/vrooli/browser-automation-studio/handlers/session_profiles"
	uxcaptureconnect "github.com/vrooli/browser-automation-studio/handlers/uxcapture"
	uxmetricsconnect "github.com/vrooli/browser-automation-studio/handlers/uxmetrics"
	visionnavconnect "github.com/vrooli/browser-automation-studio/handlers/vision_navigation"
	workflowsconnect "github.com/vrooli/browser-automation-studio/handlers/workflows"
	"github.com/vrooli/browser-automation-studio/internal/paths"
	"github.com/vrooli/browser-automation-studio/middleware"
	"github.com/vrooli/browser-automation-studio/performance"
	"github.com/vrooli/browser-automation-studio/services/credits"
	"github.com/vrooli/browser-automation-studio/services/entitlement"
	readinessservice "github.com/vrooli/browser-automation-studio/services/readiness"
	"github.com/vrooli/browser-automation-studio/services/recovery"
	"github.com/vrooli/browser-automation-studio/services/retention"
	"github.com/vrooli/browser-automation-studio/services/scheduler"
	"github.com/vrooli/browser-automation-studio/services/testgenie"
	"github.com/vrooli/browser-automation-studio/services/uxmetrics"
	uxanalyzer "github.com/vrooli/browser-automation-studio/services/uxmetrics/analyzer"
	uxrepository "github.com/vrooli/browser-automation-studio/services/uxmetrics/repository"
	"github.com/vrooli/browser-automation-studio/services/vision"
	"github.com/vrooli/browser-automation-studio/sidecar"
	"github.com/vrooli/browser-automation-studio/usecases/import/adapters"
	importassets "github.com/vrooli/browser-automation-studio/usecases/import/assets"
	importprojects "github.com/vrooli/browser-automation-studio/usecases/import/projects"
	importroutines "github.com/vrooli/browser-automation-studio/usecases/import/routines"
	importscan "github.com/vrooli/browser-automation-studio/usecases/import/scan"
	"github.com/vrooli/browser-automation-studio/usecases/import/shared"
	wsHub "github.com/vrooli/browser-automation-studio/websocket"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"

	// Unified recording service for timeline persistence
	unifiedrecording "github.com/vrooli/browser-automation-studio/services/recording"
	unifiedpersistence "github.com/vrooli/browser-automation-studio/services/recording/persistence"

	repocontract "github.com/vrooli/repo-contract-go"
)

const globalRequestTimeout = 15 * time.Minute

// managedShutdownTimeout bounds the HTTP graceful-drain window during a
// managed restart. Accepted executions are detached from their request and
// persist their terminal state independently; waiting for a long-running HTTP
// request here would delay browser interruption and process-boundary recovery.
const managedShutdownTimeout = 250 * time.Millisecond

// Cleanup has its own bounded budget. Managed restarts deliberately stop
// waiting for long-poll requests quickly, but browser/sidecar/database teardown
// must still have time to finish after that drain deadline expires.
const managedCleanupTimeout = 15 * time.Second

const maxConcurrentSystemCaptures = 2

func mustCaptureServiceAdmission(logger *logrus.Logger) *agentaccess.CaptureServiceAdmission {
	admission, err := agentaccess.NewCaptureServiceAdmission(agentaccess.CaptureServiceVerifier(), maxConcurrentSystemCaptures)
	if err != nil {
		logger.WithError(err).Fatal("BAS system capture admission unavailable")
	}
	return admission
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "browser-automation-studio",
	}) {
		return // Process was re-exec'd after rebuild
	}

	projectRoot, err := resolveProjectRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to determine project root via repo contract: %v\n", err)
		os.Exit(1)
	}

	if err := os.Chdir(projectRoot); err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to change to project root directory %s: %v\n", projectRoot, err)
		os.Exit(1)
	}

	// Initialize logger
	log := logrus.New()
	log.SetFormatter(&logrus.JSONFormatter{})
	retainedDriver, err := sidecar.LoadRetainedDriver()
	if err != nil {
		log.WithError(err).Fatal("Retained Playwright driver launch is unavailable")
	}
	credentialAuthority, credentialAuthorityErr := credentialauthority.Default()
	if credentialAuthorityErr != nil {
		log.WithError(credentialAuthorityErr).Warn("credential authority unavailable; credential provisioning disabled")
	}
	var browserEvidenceTokens agentaccess.BrowserEvidenceTokenSource
	var browserTabConsentTokens agentaccess.BrowserEvidenceTokenSource
	if credentialAuthority != nil {
		identity, identityErr := credentialauthority.ParseIdentity(agentaccess.BrowserEvidenceReporterRole.CredentialIdentity("browser-automation-studio"))
		if identityErr != nil {
			log.WithError(identityErr).Warn("browser evidence service identity unavailable; trusted evidence disabled")
		} else {
			browserEvidenceTokens = agentaccess.BrowserEvidenceReporterRole.NewTokens("browser-automation-studio", func(context.Context) (string, error) {
				return credentialAuthority.Require(identity, "credential")
			})
		}
		tabConsentIdentity, tabConsentIdentityErr := credentialauthority.ParseIdentity(agentaccess.BrowserTabConsentBrokerRole.CredentialIdentity("browser-automation-studio"))
		if tabConsentIdentityErr != nil {
			log.WithError(tabConsentIdentityErr).Warn("browser tab consent service identity unavailable; selected-tab attach remains fail-closed")
		} else {
			browserTabConsentTokens = agentaccess.BrowserTabConsentBrokerRole.NewTokens("browser-automation-studio", func(context.Context) (string, error) {
				return credentialAuthority.Require(tabConsentIdentity, "credential")
			})
		}
	}
	credentialClient, credentialClientErr := credentialclient.NewClient(credentialclient.ClientOptions{
		Authority: credentialAuthority,
		Descriptors: func() ([]credentialclient.CredentialRef, error) {
			return credentialclient.DiscoverDescriptors(projectRoot)
		},
	})
	if credentialClientErr != nil {
		log.WithError(credentialClientErr).Warn("credential client unavailable; credential provisioning disabled")
		credentialClient = nil
	}
	if credentialClient != nil {
		callerTokens := lpbsidentity.GatewayCreditInference.NewTokens("browser-automation-studio", func(ctx context.Context) (string, error) {
			return credentialClient.Resolve(ctx, lpbsidentity.GatewayCreditInference.CredentialIdentity("browser-automation-studio"), "credential")
		})
		aihandlers.SetDefaultGatewayCreditCallerAuthorization(callerTokens.Token)
	}
	var subscriptionResolver interface {
		ResolveAt(context.Context, string) (credentialclient.ConsumerAccess, error)
	}

	logLevel := os.Getenv("LOG_LEVEL")
	switch logLevel {
	case "debug":
		log.SetLevel(logrus.DebugLevel)
	case "warn":
		log.SetLevel(logrus.WarnLevel)
	case "error":
		log.SetLevel(logrus.ErrorLevel)
	default:
		log.SetLevel(logrus.InfoLevel)
	}
	logrus.SetFormatter(log.Formatter)
	logrus.SetLevel(log.Level)
	logrus.SetOutput(log.Out)

	// Log current working directory for transparency
	if cwd, err := os.Getwd(); err == nil {
		log.WithField("cwd", cwd).Info("Starting Vrooli Ascension API")
	} else {
		log.Info("Starting Vrooli Ascension API")
	}

	// Initialize database connection
	db, err := database.NewConnection(log)
	if err != nil {
		log.WithError(err).Fatal("Failed to connect to database")
	}
	recordingsRoot, err := paths.NewRecordingsRootProvider(log)
	if err != nil {
		log.WithError(err).Fatal("Failed to initialize routed recordings storage")
	}

	// Initialize repository
	repo := database.NewRepository(db, log)

	// Resolve ownership left by the previous API process before starting any
	// workers or sidecars. Serving with active rows whose recovery failed could
	// let a new process accept work while stale executions still look owned.
	recoverySvc := recovery.NewService(repo, log, paths.ResolveRecordingsRoot(log))
	recoverCtx, recoverCancel := context.WithTimeout(context.Background(), 30*time.Second)
	recoveryResult, recoveryErr := recoverySvc.RecoverInterruptedExecutions(recoverCtx)
	recoverCancel()
	if recoveryErr != nil {
		fields := logrus.Fields{}
		if recoveryResult != nil {
			fields["artifact_temps_removed"] = recoveryResult.ArtifactTempsRemoved
			fields["artifact_cleanup_failures"] = recoveryResult.ArtifactCleanupFailed
		}
		log.WithError(recoveryErr).WithFields(fields).Fatal("Interrupted execution recovery failed; refusing to start")
	}
	if recoveryResult.TotalActive > 0 || recoveryResult.ArtifactTempsRemoved > 0 {
		log.WithFields(logrus.Fields{
			"recovered":                 recoveryResult.Recovered,
			"total_active":              recoveryResult.TotalActive,
			"artifact_temps_removed":    recoveryResult.ArtifactTempsRemoved,
			"artifact_cleanup_failures": recoveryResult.ArtifactCleanupFailed,
		}).Info("✅ Interrupted execution recovery completed")
	}

	exportRecoverCtx, exportRecoverCancel := context.WithTimeout(context.Background(), 30*time.Second)
	_, exportRecoverErr := database.RecoverInterruptedExports(exportRecoverCtx, db)
	exportRecoverCancel()
	if exportRecoverErr != nil {
		log.WithError(exportRecoverErr).Fatal("Interrupted export recovery failed; refusing to start")
	}

	// Initialize import usecase handlers
	fsScanner := shared.NewFilesystemScanner(log)
	projectAdapter := adapters.NewProjectAdapter(repo)
	workflowAdapter := adapters.NewWorkflowAdapter(repo)
	assetAdapter := adapters.NewAssetAdapter(repo)
	routineImportSvc := importroutines.NewService(fsScanner, workflowAdapter, projectAdapter, log)
	routineImportHandler := importroutines.NewHandler(routineImportSvc, log)
	assetImportSvc := importassets.NewService(fsScanner, projectAdapter, assetAdapter, log)
	assetImportHandler := importassets.NewHandler(assetImportSvc, log)
	scanImportSvc := importscan.NewService(fsScanner, projectAdapter, workflowAdapter, log)
	scanImportHandler := importscan.NewHandler(scanImportSvc, log)

	// Initialize WebSocket hub
	hub := wsHub.NewHub(log)
	go hub.Run()

	// Initialize unified recording service for timeline persistence
	// This service manages all recorded actions and page events across the application
	unifiedRecordingRepo := unifiedpersistence.NewSQLiteRepository(db.Routed)
	unifiedRecordingSvc := unifiedrecording.NewService(
		unifiedRecordingRepo, unifiedrecording.ServiceConfig{},
	)
	log.Info("✅ Unified recording service initialized")

	// Load configuration
	cfg := config.Load()
	cfg.Entitlement.ServiceURL = resolveEntitlementServiceURL(context.Background(), cfg.Entitlement.ServiceURL, func(ctx context.Context, scenario string) (string, error) {
		resolver := discovery.NewResolver(discovery.ResolverConfig{VrooliPath: "vrooli"})
		return resolver.ResolveScenarioURLDefault(ctx, scenario)
	})

	// Initialize entitlement service
	entitlementSvc := entitlement.NewService(cfg.Entitlement, log)
	if credentialClient != nil {
		lpbsBaseURL := cfg.Entitlement.ServiceURL
		if strings.TrimSpace(lpbsBaseURL) == "" {
			lpbsBaseURL = "http://localhost:15000"
		}
		resolver := &credentialclient.ConsumerSessionResolver{
			Credentials: credentialClient,
			LPBSBaseURL: lpbsBaseURL,
		}
		entitlementSvc.SetSessionResolver(resolver)
		subscriptionResolver = resolver
	}
	entitlementMiddleware := middleware.NewEntitlementMiddleware(entitlementSvc, log, repo)
	byokMiddleware := middleware.NewBYOKMiddleware()

	if cfg.Entitlement.ServiceURL != "" {
		log.WithFields(logrus.Fields{
			"service_url": cfg.Entitlement.ServiceURL,
			"cache_ttl":   cfg.Entitlement.CacheTTL,
		}).Info("✅ Entitlement service configured")
	} else {
		log.Info("ℹ️  No entitlement service URL - paid features remain unavailable until a verified lease is available")
	}

	// Initialize unified credits service (always enabled for tracking)
	creditService := credits.NewService(credits.ServiceOptions{
		DB:             db.Routed,
		Logger:         log,
		EntitlementSvc: entitlementSvc,
		LPBSURL:        cfg.Entitlement.ServiceURL,
	})
	creditService.StartOutboxDrainer(context.Background(), 10*time.Second)
	log.Info("✅ Unified credits service initialized with durable LPBS usage outbox")

	// Initialize entitlement handler (uses unified credit service)

	// Initialize UX metrics repository (used by both handler wiring and API endpoints)
	uxRepo := uxrepository.NewRepository(db.Routed)

	// Initialize navigator registry for vision navigation
	navigatorRegistry := vision.NewNavigatorRegistry()

	// Resolve allowed origins before constructing handlers
	corsCfg := middleware.GetCachedCorsConfig()

	// Initialize handlers with UX metrics integration and entitlement services
	// The UX metrics collector wraps the event sink to passively capture interaction data
	// The entitlement services enable tier-based feature gating and credit tracking
	deps := handlers.InitDefaultDepsWithOptions(repo, hub, log, handlers.DepsOptions{
		UXMetricsRepo:           uxRepo,
		EntitlementService:      entitlementSvc,
		CreditService:           creditService,
		NavigatorRegistry:       navigatorRegistry,
		UnifiedRecordingService: unifiedRecordingSvc,
		RecordingsRoot:          recordingsRoot,
		ProjectRoot:             recordingsRoot.ProjectsRoot,
	})
	// Construct the navigator only after BAS has composed its session broker so
	// every driver request is bound to the canonical owner from first use.
	playwrightNav := vision.NewPlaywrightVisionNavigator(log,
		vision.WithPlaywrightHub(hub),
		vision.WithPlaywrightSessionBroker(deps.SessionBroker),
	)
	navigatorRegistry.Register(playwrightNav)
	deps.PlaywrightNavigator = playwrightNav
	log.WithField("navigator_count", navigatorRegistry.Count()).Info("✅ Vision navigator registry initialized")
	handler := handlers.NewHandlerWithDeps(repo, hub, log, corsCfg.AllowedOrigins, deps)
	var managedTargets *browsertargets.Service
	var managedTargetsDone chan struct{}
	checkpointCtx, cancelCheckpoints := context.WithCancel(context.Background())
	if deps.SessionBroker != nil {
		managedTargets = browsertargets.New(paths.ResolveSessionProfilesRoot(log), deps.SessionBroker, log)
		managedTargetsDone = make(chan struct{})
		go func() {
			defer close(managedTargetsDone)
			managedTargets.Run(checkpointCtx)
		}()
	}
	checkpointsDone := make(chan struct{})
	go func() {
		defer close(checkpointsDone)
		deps.SessionProfileService.RunCheckpoints(checkpointCtx, handler.CaptureSessionProfileState)
	}()

	// Initialize project import usecase handler (needs deps.CatalogService for workflow sync)
	workflowSyncAdapter := adapters.NewWorkflowSyncAdapter(deps.CatalogService)
	projectImportSvc := importprojects.NewService(fsScanner, projectAdapter, workflowSyncAdapter, log)
	projectImportHandler := importprojects.NewHandler(projectImportSvc, log)

	// Initialize UX metrics service for API endpoints
	// The collector is integrated in the workflow service via InitDefaultDepsWithUXMetrics
	uxAnalyzer := uxanalyzer.NewAnalyzer(uxRepo, nil)
	uxService := uxmetrics.NewService(nil, uxAnalyzer, uxRepo)
	log.Info("✅ UX metrics service initialized with event pipeline integration")

	// Wire up WebSocket input forwarding for low-latency input events
	// This allows the UI to send input via WebSocket instead of HTTP POST
	hub.SetInputForwarder(handler.CreateInputForwarder())
	hub.SetInputStateReleaser(handler.CreateInputStateReleaser())

	// Initialize playwright-driver sidecar management
	// This enables automatic restart on crashes, health monitoring, and recording recovery
	var sidecarDeps *sidecar.Dependencies
	var stopSessionReconciler context.CancelFunc
	var sessionReconcilerDone chan struct{}
	resolveCtx, resolveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	gatewayURL, resolveErr := discovery.ResolveScenarioURLDefault(resolveCtx, "ai-gateway")
	resolveCancel()
	if resolveErr != nil {
		log.WithError(resolveErr).Warn("AI Gateway discovery unavailable; managed vision calls will fail closed")
		gatewayURL = ""
	}
	driverClient, err := driver.NewClient(driver.WithLogger(log))
	if err != nil {
		if retainedDriver != nil {
			log.WithError(err).Fatal("Retained Playwright driver endpoint is invalid")
		}
		log.WithError(err).Warn("⚠️  Failed to create driver client - sidecar management disabled")
	} else {
		sidecarDeps, err = sidecar.BuildDependencies(db.DB, driverClient, deps.SessionBroker, hub, log, gatewayURL, retainedDriver)
		if err != nil {
			if retainedDriver != nil {
				log.WithError(err).Fatal("Retained Playwright driver supervision is unavailable")
			}
			log.WithError(err).Warn("⚠️  Failed to initialize sidecar management")
		} else if sidecarDeps.IsEnabled() {
			if deps.SessionBroker != nil {
				deps.SessionBroker.SetAdministrativeSecret(sidecarDeps.AdminSecret)
			}
			// Start sidecar services (spawns playwright-driver)
			startCtx, startCancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := sidecarDeps.Start(startCtx)
			startCancel()
			if err != nil {
				if retainedDriver != nil {
					log.WithError(err).Fatal("Retained Playwright driver failed to start")
				}
				log.WithError(err).Warn("⚠️  Sidecar failed to start - playwright-driver may not be available")
			} else {
				log.Info("✅ Playwright-driver sidecar started")
			}
		}
	}

	// Startup health check - validate critical dependencies before accepting requests
	// This prevents the scenario where the API starts but all workflow executions fail
	if err := performStartupHealthCheck(log); err != nil {
		log.WithError(err).Warn("⚠️  Startup health check failed - some features may be unavailable")
		// Continue startup but log the warning - this allows the API to serve health endpoints
		// and provide diagnostic information even when the automation engine is unavailable
	}

	// Terminal executions are the API's source of truth for session ownership.
	// Reconcile their driver sessions in the background without weakening the
	// normal lease-protected close endpoint.
	if deps.SessionBroker != nil {
		reconcilerCtx, cancelReconciler := context.WithCancel(context.Background())
		stopSessionReconciler = cancelReconciler
		sessionReconcilerDone = make(chan struct{})
		go func() {
			defer close(sessionReconcilerDone)
			recovery.NewSessionReconciler(deps.SessionBroker, repo, log).Run(reconcilerCtx)
		}()
	} else {
		log.Warn("Session broker unavailable; terminal session reconciliation disabled")
	}

	// Setup router
	r := chi.NewRouter()
	r.Use(aihandlers.PrivacyConsentContextMiddleware)

	// Middleware
	r.Use(middleware.NewPrivacySafeRequestLogger(log))
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.Timeout(globalRequestTimeout))
	r.Use(middleware.SecurityHeaders)

	// CORS middleware - secure by default, configurable via environment
	r.Use(middleware.CorsMiddleware(log))

	// Entitlement middleware - injects user identity and entitlement into context
	r.Use(entitlementMiddleware.InjectEntitlement)

	// BYOK middleware - extracts OpenRouter API key from request header for AI requests
	r.Use(byokMiddleware.InjectBYOKKey)

	// Correlation ID middleware - generates and propagates correlation IDs for request tracing
	correlationMiddleware := middleware.NewCorrelationMiddleware(log)
	r.Use(correlationMiddleware.InjectCorrelationID)

	// Development-only control surface for Test Genie. A lease installs an
	// isolated pool into db.Routed; the outer test-mode middleware marks only
	// explicitly opted-in requests so routed domain repositories select it.
	devrouting.RegisterWithFileRoots(r, db.Routed, recordingsRoot.FileRoots())

	// === Connect-RPC services (side-by-side with chi REST routes) ===
	// Each new Connect service appends one line to connectMounts. The
	// chi REST routes below are unaffected; Connect routes get the full
	// middleware stack above. Do not migrate REST endpoints here — that
	// is a separate, per-endpoint decision.
	drillSecret := ""
	if sidecarDeps != nil {
		drillSecret = sidecarDeps.AdminSecret
	}
	recordingsEvidenceRoot := handler.RecordingsRoot()
	capturesEvidenceRoot := paths.ResolveCapturesRoot(log)
	retentionPlanner := retention.NewService(repo, retention.OSFileSystem{}, recordingsEvidenceRoot, log).
		WithCaptureRoot(capturesEvidenceRoot).
		WithRecoveryLockPath(sharedRecoveryLockPath())
	var accessBroker *agentaccess.Broker
	var paneStreamReceipts *agentaccess.PaneStreamReceiptAuthority
	var agentAccessHarnesses *harness.Registry
	if deps.SessionBroker == nil {
		log.Warn("Agent browser access services disabled: BAS session owner unavailable")
	} else {
		agentManagerURL := strings.TrimSpace(os.Getenv("AGENT_MANAGER_API_URL"))
		if agentManagerURL == "" {
			resolved, resolveErr := discovery.ResolveScenarioURLDefault(context.Background(), "agent-manager")
			if resolveErr != nil {
				log.WithError(resolveErr).Warn("Agent browser access will fail closed: Agent Manager URL unavailable")
			} else {
				agentManagerURL = resolved
			}
		}
		runContext := &agentaccess.AgentManagerRunContext{BaseURL: agentManagerURL}
		openAuthorizer := &agentaccess.AgentManagerOpenAuthorizer{BaseURL: agentManagerURL, Context: runContext}
		tabConsent := &agentaccess.AgentManagerTabConsentAuthority{RunContext: runContext, ServiceTokens: browserTabConsentTokens}
		profiles := &agentaccess.AgentManagerProfileResolver{RunContext: runContext, ConsentVerifier: tabConsent}
		extensionArtifactURL := strings.TrimSpace(os.Getenv("SCENARIO_TO_EXTENSION_API_URL"))
		if extensionArtifactURL == "" {
			resolved, resolveErr := discovery.ResolveScenarioURLDefault(context.Background(), "scenario-to-extension")
			if resolveErr != nil {
				log.WithError(resolveErr).Warn("Browser extension lifecycle remains unavailable: scenario-to-extension artifact owner URL could not be resolved")
			} else {
				extensionArtifactURL = resolved
			}
		}
		var extensionController agentaccess.ExtensionController
		if extensionArtifactURL != "" {
			controller, controllerErr := agentaccess.NewManagedExtensionController(deps.SessionBroker, extensionArtifactURL)
			if controllerErr != nil {
				log.WithError(controllerErr).Warn("Browser extension lifecycle remains unavailable: managed extension controller could not be initialized")
			} else {
				extensionController = controller
			}
		}
		broker, brokerErr := agentaccess.NewBroker(deps.SessionBroker, profiles, openAuthorizer, runContext, extensionController)
		if brokerErr != nil {
			log.WithError(brokerErr).Error("Agent browser access services unavailable")
		} else {
			accessBroker = broker
			accessBroker.SetTabConsentIssuer(tabConsent)
			paneStreamReceipts = agentaccess.NewPaneStreamReceiptAuthority(accessBroker)
			accessBroker.SetStreamAuthority(paneStreamReceipts, hub)
			accessBroker.SetTrustedOpenContextResolver(runContext)
			accessBroker.SetManagedTargets(managedTargets, runContext)
			accessBroker.SetEvidenceRecorder(&agentaccess.AgentManagerEvidenceRecorder{RunContext: runContext, ServiceTokens: browserEvidenceTokens})
			accessBroker.SetAudioFixtureResolver(agentaccess.NewVrooliAudioFixtureResolver(os.Getenv("VROOLI_ROOT")))
			if extensionArtifactURL != "" {
				artifactVerifier, verifierErr := agentaccess.NewScenarioToExtensionArtifactVerifier(extensionArtifactURL, nil)
				if verifierErr != nil {
					log.WithError(verifierErr).Warn("Browser extension install remains unavailable: scenario-to-extension artifact owner URL is invalid")
				} else {
					accessBroker.SetExtensionArtifactVerifier(artifactVerifier)
				}
			}
			agentAccessHarnesses, brokerErr = harness.NewDefaultRegistry()
			if brokerErr != nil {
				log.WithError(brokerErr).Error("Agent browser harness registry unavailable")
				agentAccessHarnesses = nil
			}
		}
	}
	captureServiceAdmission := mustCaptureServiceAdmission(log)
	connectMounts := []connectx.ServiceMount{
		readinessconnect.Module(readinessconnect.Deps{Reader: readinessservice.NewProfileReader(), Logger: log}),
		consumerdeclarationsconnect.Module(consumerdeclarationsconnect.Deps{Logger: log}),
		drillsconnect.Module(drillsconnect.Deps{AdminSecret: drillSecret, SessionBroker: deps.SessionBroker, Logger: log}),
		captureconnect.Module(captureconnect.Deps{
			Executor:          deps.ExecutionService,
			ServiceAdmission:  captureServiceAdmission,
			RequestStore:      captureconnect.NewSQLCaptureRequestStore(db.DB),
			Storage:           deps.Storage,
			Resolver:          discovery.NewResolver(discovery.ResolverConfig{}),
			ReadinessResolver: captureconnect.NewReadinessProfileResolver(),
			Logger:            log,
		}),
		scenariosconnect.Module(scenariosconnect.Deps{
			Logger: log,
		}),
		entitlementconnect.Module(entitlementconnect.Deps{
			Provider: entitlementSvc,
			Credits:  creditService,
			Settings: repo,
			Logger:   log,
		}),
		projectfilesconnect.Module(projectfilesconnect.Deps{
			Repo:    repo,
			Catalog: deps.CatalogService,
			Logger:  log,
		}),
		projectsconnect.Module(projectsconnect.Deps{
			Catalog:  deps.CatalogService,
			Executor: deps.ExecutionService,
			Logger:   log,
		}),
		executionsconnect.Module(executionsconnect.Deps{
			Executor:       handler.ExecutionService(),
			SeedScheduler:  handler.SeedCleanupManager(),
			RecordingsRoot: handler.RecordingsRoot(),
			Retention:      retentionPlanner,
			Logger:         log,
		}),
		replayconfigconnect.Module(replayconfigconnect.Deps{
			Store:  repo,
			Logger: log,
		}),
		uxmetricsconnect.Module(uxmetricsconnect.Deps{
			Service: uxService,
			Logger:  log,
		}),
		schedulesconnect.Module(schedulesconnect.Deps{
			Repo:     repo,
			Catalog:  deps.CatalogService,
			Executor: deps.ExecutionService,
			Logger:   log,
		}),
		sessionprofilesconnect.Module(sessionprofilesconnect.Deps{
			Repo:   deps.SessionProfileService,
			Logger: log,
		}),
		recordingsconnect.Module(recordingsconnect.Deps{
			Repo:       deps.SessionProfileService,
			RecordMode: deps.RecordModeService,
			Logger:     log,
		}),
		aiserviceconnect.Module(aiserviceconnect.Deps{
			Screenshot:      handler.ScreenshotHandler(),
			DOM:             handler.DOMHandler(),
			ElementAnalysis: handler.ElementAnalysisHandler(),
			AIAnalysis:      handler.AIAnalysisHandler(),
			LinkPreview: func(ctx context.Context, u string) (*aiserviceconnect.LinkPreviewData, bool, error) {
				preview, found, err := handlers.FetchLinkPreview(ctx, u)
				if err != nil || !found || preview == nil {
					return nil, found, err
				}
				return &aiserviceconnect.LinkPreviewData{
					Title:       preview.Title,
					Description: preview.Description,
					Image:       preview.Image,
					Favicon:     preview.Favicon,
					SiteName:    preview.SiteName,
				}, true, nil
			},
			Logger: log,
		}),
		workflowsconnect.Module(workflowsconnect.Deps{
			Catalog:       deps.CatalogService,
			Executor:      deps.ExecutionService,
			Validator:     workflowsconnect.NewDefaultValidator(handler.WorkflowValidator()),
			SeedRunner:    workflowsconnect.NewDefaultSeedRunner(testgenie.NewClient(nil, nil)),
			SeedScheduler: handler.SeedCleanupManager(),
			UserIdentity:  monetization.UserIdentityFromContext,
			Logger:        log,
		}),
		exportsserviceconnect.Module(exportsserviceconnect.Deps{
			CancelExport: handler.CancelExport,
			Repo:         repo,
			Executor:     deps.ExecutionService,
			Catalog:      deps.CatalogService,
			Logger:       log,
		}),
		observabilityconnect.Module(observabilityconnect.Deps{
			Proxy:  handler,
			Logger: log,
		}),
		visionnavconnect.Module(visionnavconnect.Deps{
			Logger:                 log,
			Registry:               navigatorRegistry,
			Tracker:                playwrightNav,
			CredentialAuthority:    credentialAuthority,
			BrowserBindingResolver: accessBroker,
		}),
	}
	schemaMount, err := schemaconnect.Module(schemaconnect.Deps{Logger: log})
	if err != nil {
		log.WithError(err).Warn("⚠️  Failed to initialize schema handler; SchemaService disabled")
	} else {
		connectMounts = append(connectMounts, schemaMount)
	}
	basMeasuresMount, basMeasuresErr := basmeasuresconnect.ServeMount(db.Routed, time.Now)
	if basMeasuresErr != nil {
		log.WithError(basMeasuresErr).Fatal("failed to initialize BAS measures")
	}
	connectMounts = append(connectMounts, basMeasuresMount)
	if err := basmeasuresconnect.MountHTTP(r, db.Routed, time.Now); err != nil {
		log.WithError(err).Fatal("failed to mount BAS measures registry")
	}
	if accessBroker != nil {
		connectMounts = append(connectMounts, agentaccessconnect.Module(agentaccessconnect.Deps{Broker: accessBroker, Workflows: deps.CatalogService}))
	}
	connectx.RegisterChi(r, connectMounts...)

	// Routes
	// Health endpoint using api-core/health for standardized response format
	playwrightURL, err := driver.ResolveEndpoint(os.Getenv(driver.PlaywrightDriverEnv))
	if err != nil {
		log.WithError(err).Fatal("Invalid Playwright driver endpoint")
	}

	playwrightCheck := health.HTTP("playwright_driver", playwrightURL+"/health")
	playwrightCriticality := health.Optional
	if retainedDriver != nil {
		playwrightCheck = health.Func("playwright_driver", sidecarDeps.CheckRetainedDriver)
		playwrightCriticality = health.Critical
	}
	healthHandler := health.New().
		Version("1.0.0").
		Check(health.DB(db.RawDB()), health.Critical).
		Check(health.Func("storage", func(ctx context.Context) error {
			if deps.Storage == nil {
				return health.NewErrorDetail(
					"STORAGE_NOT_INITIALIZED",
					"storage client not initialized - screenshot/artifact storage unavailable",
					"internal",
					false,
				)
			}
			if err := deps.Storage.HealthCheck(ctx); err != nil {
				return health.NewErrorDetail(
					"STORAGE_CONNECTION_ERROR",
					fmt.Sprintf("storage health check failed: %v", err),
					"resource",
					true,
				)
			}
			return nil
		}), health.Optional).
		Check(health.CheckerFunc(func(ctx context.Context) health.CheckResult {
			if deps.CatalogService == nil {
				return health.CheckResult{
					Name:      "automation_engine",
					Connected: false,
					Error: health.NewErrorDetail(
						"AUTOMATION_ENGINE_NOT_INITIALIZED",
						"automation workflow service not initialized",
						"internal",
						false,
					),
				}
			}
			ok, err := deps.CatalogService.CheckAutomationHealth(ctx)
			if err != nil {
				return health.CheckResult{
					Name:      "automation_engine",
					Connected: false,
					Error: health.NewErrorDetail(
						"AUTOMATION_ENGINE_ERROR",
						fmt.Sprintf("automation engine health check failed: %v", err),
						"resource",
						true,
					),
				}
			}
			if !ok {
				return health.CheckResult{
					Name:      "automation_engine",
					Connected: false,
					Error: health.NewErrorDetail(
						"AUTOMATION_ENGINE_UNHEALTHY",
						"automation engine reported unhealthy",
						"resource",
						true,
					),
				}
			}
			return health.CheckResult{
				Name:      "automation_engine",
				Connected: true,
			}
		}), health.Optional).
		Check(playwrightCheck, playwrightCriticality).
		Check(health.Func("profile_checkpoints", func(context.Context) error {
			return deps.SessionProfileService.CheckpointHealth()
		}), health.Optional).
		Handler()
	r.Get("/health", healthHandler)
	registerOwnerCleanupRoutes(r, retentionPlanner)
	retentionPlanner.StartAutomaticRetention(context.Background())
	// RESTException: WebSocket endpoints are not RPC and stay on chi.
	// RESTReason: third_party_shape (browser WebSocket transport + binary
	// playwright-driver frame stream). Tracked in docs/internal/REST_EXCEPTIONS.md.
	r.Get("/ws", handler.HandleWebSocket)                               // WebSocket endpoint for browser clients
	r.Get("/ws/sessions/{sessionID}", handler.HandleRecordingWebSocket) // Owner-bound recording stream
	r.Get("/ws/frames", handler.HandleDriverFrameStream)                // Shared recording and execution driver-frame ingress.

	r.Route("/api/v1", func(r chi.Router) {
		// RESTException: Managed browser target lifecycle and leased input share
		// the driver-bound browser live transport with binary JPEG frames.
		// RESTReason: third_party_shape (Playwright input and frame protocol).
		browsertargets.Register(r, managedTargets, browsertargets.GatewayRole.NewVerifier())
		// Agent CLI/MCP and program clients share the established BAS session
		// manager. Optional authority wiring is resolved from Agent Manager;
		// every browser mode remains unqualified until an owner supplies live
		// qualification receipts, and every operation fails closed on missing
		// run context or profile authority.
		if accessBroker == nil {
			log.Warn("Agent browser access routes disabled: BAS session owner unavailable")
		} else if agentAccessHarnesses == nil {
			log.Warn("Agent browser REST routes disabled: harness registry unavailable; typed Connect service remains mounted")
		} else {
			fallbackInputForwarder := handler.CreateInputForwarder()
			hub.SetInputForwarder(func(sessionID string, input map[string]any) (*driver.ForwardInputResponse, error) {
				body, marshalErr := json.Marshal(input)
				if marshalErr != nil {
					return nil, marshalErr
				}
				if receipt, handled, inputErr := accessBroker.ForwardControlInput(sessionID, body); handled {
					return receipt, inputErr
				}
				return fallbackInputForwarder(sessionID, input)
			})
			(&agentaccess.HTTPHandler{
				Broker: accessBroker, Harnesses: agentAccessHarnesses, Workflows: deps.CatalogService,
				EvidenceTokenVerifier: agentaccess.NewBrowserEvidenceTokenVerifier(),
				BridgeOrigin:          os.Getenv("BAS_BROWSER_BRIDGE_ORIGIN"),
				BridgeExtensionOrigin: os.Getenv("BAS_BROWSER_BRIDGE_EXTENSION_ORIGIN"),
			}).RegisterRoutes(r)
			agentaccess.RegisterPaneStreamReceiptRoutes(r, paneStreamReceipts, agentaccess.NewBrowserPaneIssuerTokenVerifier())
			log.Info("Agent browser access routes mounted under /api/v1/browser")
		}

		r.Get("/ai/privacy-consent", aihandlers.PrivacyConsentHandler().ServeHTTP)
		r.Post("/ai/privacy-consent", aihandlers.PrivacyConsentHandler().ServeHTTP)
		r.Delete("/ai/privacy-consent/{id}", aihandlers.PrivacyConsentHandler().ServeHTTP)
		uxcaptureconnect.MountHTTP(r, driverClient, capturesEvidenceRoot)
		uxcaptureconnect.MountScenarioHTTP(r, driverClient, discovery.NewResolver(discovery.ResolverConfig{}), capturesEvidenceRoot)
		sessionModule := monetization.NewSessionModule(credentialClient, lpbsAccountIdentity, lpbsAccountField)
		sessionModule.OnDelete = entitlementSvc.ClearSession
		r.Post("/credentials/provision", credentialProvisionHandler(credentialClient))
		r.Post("/auth/subscription/session", sessionModule.Provision)
		r.Get("/auth/subscription/session", sessionModule.Status)
		r.Delete("/auth/subscription/session", sessionModule.Delete)
		// Health endpoint under /api/v1 for consistency
		r.Get("/health", healthHandler)

		// This loopback-only bridge is enabled for the scenario-to-desktop
		// evidence process. The smoke environment marker is preferred, while the
		// peer check keeps the local validation route usable against a lifecycle-
		// managed BAS process that was not launched by scenario-to-desktop.
		r.Get("/internal/monetization/journey", func(w http.ResponseWriter, req *http.Request) {
			if os.Getenv("SMOKE_TEST_DEMO") != "1" && os.Getenv("SMOKE_TEST") != "1" && !isLoopbackPeer(req.RemoteAddr) {
				http.NotFound(w, req)
				return
			}
			operation := strings.TrimSpace(req.URL.Query().Get("operation"))
			journeyCtx := req.Context()
			if token := strings.TrimSpace(os.Getenv("SMOKE_TEST_MONETIZATION_ACCESS_TOKEN")); token != "" && monetization.AccessTokenFromContext(journeyCtx) == "" {
				journeyCtx = monetization.WithAccessToken(journeyCtx, token)
			}
			respond := func(result map[string]string) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(result)
			}
			lpbsURL := strings.TrimRight(cfg.Entitlement.ServiceURL, "/")
			if lpbsURL == "" {
				lpbsURL = strings.TrimRight(cfg.LPBSFallback.BaseURL, "/")
			}
			resolveJourneyAccess := func(ctx context.Context) (string, error) {
				token := monetization.AccessTokenFromContext(ctx)
				if token != "" {
					return token, nil
				}
				if subscriptionResolver == nil || lpbsURL == "" {
					return "", fmt.Errorf("LPBS authority or shared subscription resolver is unavailable")
				}
				access, err := subscriptionResolver.ResolveAt(ctx, lpbsURL)
				if err != nil || strings.TrimSpace(access.AccessToken) == "" {
					return "", fmt.Errorf("resolve shared consumer session: %w", err)
				}
				return access.AccessToken, nil
			}
			resolveJourneyUser := func(ctx context.Context) (string, error) {
				if user := strings.TrimSpace(strings.ToLower(os.Getenv("SMOKE_TEST_MONETIZATION_EMAIL"))); user != "" {
					return user, nil
				}
				token, err := resolveJourneyAccess(ctx)
				if err != nil {
					return "", err
				}
				request, err := http.NewRequestWithContext(ctx, http.MethodGet, lpbsURL+"/api/v1/auth/me", nil)
				if err != nil {
					return "", fmt.Errorf("create LPBS identity request: %w", err)
				}
				request.Header.Set("Authorization", "Bearer "+token)
				response, err := apihttp.NewTestModeClient(&http.Client{Timeout: 15 * time.Second}).Do(request) // #nosec G704 -- LPBS URL is operator-configured.
				if err != nil {
					return "", fmt.Errorf("resolve LPBS consumer identity: %w", err)
				}
				defer response.Body.Close()
				if response.StatusCode != http.StatusOK {
					return "", fmt.Errorf("LPBS identity endpoint returned HTTP %d", response.StatusCode)
				}
				var payload struct {
					User struct {
						Email string `json:"email"`
					} `json:"user"`
				}
				if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
					return "", fmt.Errorf("decode LPBS consumer identity: %w", err)
				}
				user := strings.TrimSpace(strings.ToLower(payload.User.Email))
				if user == "" {
					return "", fmt.Errorf("LPBS consumer identity is missing an email")
				}
				return user, nil
			}
			fetchJourneyUsage := func(ctx context.Context, token string) (int64, error) {
				if lpbsURL == "" || strings.TrimSpace(token) == "" {
					return 0, fmt.Errorf("LPBS authority and access token are required for usage reconciliation")
				}
				request, err := http.NewRequestWithContext(ctx, http.MethodGet, lpbsURL+"/api/v1/usage/summary", nil)
				if err != nil {
					return 0, err
				}
				request.Header.Set("Authorization", "Bearer "+token)
				response, err := apihttp.NewTestModeClient(&http.Client{Timeout: 20 * time.Second}).Do(request) // #nosec G704 -- LPBS URL is operator-configured.
				if err != nil {
					return 0, fmt.Errorf("fetch LPBS usage summary: %w", err)
				}
				defer response.Body.Close()
				if response.StatusCode != http.StatusOK {
					return 0, fmt.Errorf("LPBS usage summary returned HTTP %d", response.StatusCode)
				}
				var summary struct {
					Usage map[string]int64 `json:"usage"`
				}
				if err := json.NewDecoder(response.Body).Decode(&summary); err != nil {
					return 0, fmt.Errorf("decode LPBS usage summary: %w", err)
				}
				return summary.Usage["workflow_executions"], nil
			}
			switch operation {
			case "signin_shared_session":
				if subscriptionResolver == nil {
					http.Error(w, "shared subscription resolver unavailable", http.StatusServiceUnavailable)
					return
				}
				if lpbsURL == "" {
					http.Error(w, "LPBS authority is unavailable", http.StatusServiceUnavailable)
					return
				}
				access, err := subscriptionResolver.ResolveAt(journeyCtx, lpbsURL)
				if err != nil || strings.TrimSpace(access.AccessToken) == "" {
					http.Error(w, "shared session resolution failed: "+fmt.Sprint(err), http.StatusServiceUnavailable)
					return
				}
				respond(map[string]string{"observed": "session=shared", "route": "credential-authority"})
			case "second_app_resolves":
				if credentialClient == nil || lpbsURL == "" {
					http.Error(w, "shared subscription resolver unavailable", http.StatusServiceUnavailable)
					return
				}
				// A fresh resolver models a second application process. It shares
				// only the credential-authority client, never BAS's in-memory access.
				secondResolver := &credentialclient.ConsumerSessionResolver{Credentials: credentialClient, LPBSBaseURL: lpbsURL}
				access, err := secondResolver.ResolveAt(journeyCtx, lpbsURL)
				if err != nil || strings.TrimSpace(access.AccessToken) == "" {
					http.Error(w, "second app could not resolve shared session: "+fmt.Sprint(err), http.StatusServiceUnavailable)
					return
				}
				respond(map[string]string{"observed": "session=reused", "route": "credential-authority"})
			case "tampered_class_a":
				// Class A authority is LPBS, not the optional provider-chain URL.
				// Keeping this provider-neutral prevents a bundled app from
				// accidentally sending the boundary probe to a legacy Vrooli
				// endpoint when the configured entitlement authority is local.
				baseURL := strings.TrimRight(cfg.Entitlement.ServiceURL, "/")
				if baseURL == "" {
					baseURL = strings.TrimRight(cfg.LPBSFallback.BaseURL, "/")
				}
				token := monetization.AccessTokenFromContext(journeyCtx)
				if token == "" && subscriptionResolver != nil {
					access, resolveErr := subscriptionResolver.ResolveAt(journeyCtx, baseURL)
					if resolveErr == nil {
						token = access.AccessToken
					}
				}
				if baseURL == "" || token == "" {
					http.Error(w, "LPBS authority or consumer access token unavailable", http.StatusServiceUnavailable)
					return
				}
				// Use LPBS's provider-neutral role contract so this conformance
				// probe never smuggles a concrete model policy across the boundary.
				body, _ := json.Marshal(map[string]any{
					"role":     "chat.default",
					"messages": []map[string]string{{"role": "user", "content": "desktop monetization boundary probe"}},
					"metadata": map[string]string{
						"app_bundle_key":         "business_suite",
						"operation":              "desktop.monetization.boundary",
						"local_plan_rank":        "2147483647",
						"local_feature_override": "ai",
					},
				})
				request, err := http.NewRequestWithContext(req.Context(), http.MethodPost, baseURL+"/api/v1/ai/inference", bytes.NewReader(body))
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Authorization", "Bearer "+token)
				response, err := apihttp.NewTestModeClient(&http.Client{Timeout: 20 * time.Second}).Do(request) // #nosec G704 -- baseURL is operator-configured LPBS authority.
				if err != nil {
					http.Error(w, "LPBS Class A probe: "+err.Error(), http.StatusBadGateway)
					return
				}
				defer response.Body.Close()
				if response.StatusCode == http.StatusPaymentRequired || response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusBadRequest {
					respond(map[string]string{"observed": "class_a=refused", "route": fmt.Sprintf("lpbs-http-%d", response.StatusCode)})
					return
				}
				if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
					respond(map[string]string{"observed": "class_a=allowed", "route": "lpbs"})
					return
				}
				http.Error(w, fmt.Sprintf("LPBS Class A probe returned unexpected HTTP %d", response.StatusCode), http.StatusBadGateway)
			case "class_b_local":
				// The loopback smoke journey has no browser Authorization header.
				// Its fixture identity is explicit process configuration, never
				// caller-controlled request data. Prefer it over a persisted BAS
				// UI identity so the access token and lease identity stay paired.
				user, err := resolveJourneyUser(journeyCtx)
				if err != nil {
					http.Error(w, "resolve Class B consumer identity: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				token, err := resolveJourneyAccess(journeyCtx)
				if err != nil {
					http.Error(w, "resolve Class B usage session: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				admissionCtx := monetization.WithAccessToken(journeyCtx, token)
				admissionCtx = monetization.WithUserIdentity(admissionCtx, user)
				// Probe the same signed lease and LPBS quota path as real execution,
				// then release the hold so this smoke check consumes no allowance.
				if err := entitlementSvc.ProbeWorkflowExecution(admissionCtx, user); err == nil {
					respond(map[string]string{"observed": "class_b=allowed", "route": "lpbs-usage-and-signed-lease"})
					return
				}
				respond(map[string]string{"observed": "class_b=refused", "route": "lpbs-usage-and-signed-lease"})
			case "offline_class_b":
				user, err := resolveJourneyUser(journeyCtx)
				if err != nil {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				if _, err := entitlementSvc.GetEntitlement(journeyCtx, user); err != nil {
					http.Error(w, "seed verified lease cache: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				// A cached signed limit is not enough to authorize a capped meter
				// without its current use count. Do not fabricate zero when the
				// LPBS usage authority is unavailable.
				respond(map[string]string{"observed": "offline_class_b=unsupported", "reason": "workflow execution usage count is not cached", "route": "cached-lease"})
			case "offline_gate_degrades":
				user, err := resolveJourneyUser(journeyCtx)
				if err != nil {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				// This is a lease-survival probe, not a second meter probe. An
				// empty feature key asks the shared gate to validate only the
				// cached signed status and validity window, which is the common
				// boundary for local Class B feature gates.
				if !entitlementSvc.CanUseFeatureOffline(user, "", 0) {
					http.Error(w, "cached entitlement did not preserve local access", http.StatusPaymentRequired)
					return
				}
				respond(map[string]string{"observed": "cached_lease=allowed", "route": "entitlement-cache"})
			case "outbox_drains_once":
				user, err := resolveJourneyUser(journeyCtx)
				if err != nil {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				token := monetization.AccessTokenFromContext(journeyCtx)
				if token == "" && subscriptionResolver != nil {
					access, resolveErr := subscriptionResolver.ResolveAt(journeyCtx, lpbsURL)
					if resolveErr != nil {
						http.Error(w, "resolve usage session: "+resolveErr.Error(), http.StatusServiceUnavailable)
						return
					}
					token = access.AccessToken
				}
				before, err := fetchJourneyUsage(journeyCtx, token)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadGateway)
					return
				}
				opID := uuid.NewString()
				usage, err := creditService.EnqueueJourneyUsage(journeyCtx, user, opID)
				if err != nil {
					http.Error(w, "enqueue Class B usage: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				delivered, drainErr := creditService.DrainOutbox(journeyCtx, 1)
				if drainErr != nil || delivered != 1 {
					http.Error(w, fmt.Sprintf("drain Class B outbox: delivered=%d err=%v", delivered, drainErr), http.StatusBadGateway)
					return
				}
				if err := creditService.ReplayJourneyUsage(journeyCtx, usage); err != nil {
					http.Error(w, "replay Class B usage: "+err.Error(), http.StatusBadGateway)
					return
				}
				after, err := fetchJourneyUsage(journeyCtx, token)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadGateway)
					return
				}
				if after-before != usage.Units {
					http.Error(w, fmt.Sprintf("LPBS ledger delta=%d, want exactly %d", after-before, usage.Units), http.StatusBadGateway)
					return
				}
				respond(map[string]string{"observed": "outbox=exactly_once", "route": "lpbs-ledger"})
			case "expired_lease_falls_back":
				user, err := resolveJourneyUser(journeyCtx)
				if err != nil {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				ent, err := entitlementSvc.GetEntitlement(journeyCtx, user)
				if err != nil {
					http.Error(w, "seed lease expiry proof: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				if entitlementSvc.CanExecuteWorkflowAt(user, 0, ent.ExpiresAt) {
					http.Error(w, "expired signed lease still allowed Class B work", http.StatusBadGateway)
					return
				}
				respond(map[string]string{"observed": "expired_lease=denied", "route": "lease-expiry"})
			default:
				http.Error(w, "unknown monetization journey operation", http.StatusBadRequest)
			}
		})

		// Project CRUD + project-scoped workflow operations are owned by
		// ProjectsService (Connect-RPC); see handlers/projects/.
		// RESTException: GET /projects/{id}/files/* streams arbitrary file
		// bytes with MIME types decided by extension; consumed by the browser
		// via <img>, <a download>, and file viewers.
		// RESTReason: third_party_shape (browser-native binary streaming).
		// Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.Get("/projects/{id}/files/*", handler.ServeProjectFile)

		// Import usecase routes (project, routine/workflow, and asset import handlers)
		projectImportHandler.RegisterRoutes(r)
		routineImportHandler.RegisterRoutes(r)
		assetImportHandler.RegisterRoutes(r)
		scanImportHandler.RegisterRoutes(r)

		// Workflow routes are served by WorkflowsService via Connect-RPC; see
		// connectMounts above. The legacy REST routes were removed during the
		// Phase 7 Connect-RPC migration.

		// Execution JSON queries / lifecycle controls are served by
		// ExecutionsService via Connect-RPC; see connectMounts above. The
		// legacy REST routes were removed during the Phase 8 migration.
		//
		// Two endpoints intentionally remain on chi REST:
		//   - POST /executions/{id}/export — multipart-ish replay export.
		//     RESTException: third_party_shape — streams binary mp4/gif/webm,
		//     HTML zip bundles, or writes files to a caller-supplied
		//     output_dir on the server filesystem. Not RPC-shaped.
		r.Post("/executions/{id}/export", handler.PostExecutionExport)
		// Export library routes are served by ExportsService via Connect-RPC;
		// see connectMounts above. The legacy REST routes were removed during
		// the Phase 9 proto+Connect migration.
		//
		// One endpoint intentionally remains on chi REST:
		//   - POST /executions/{id}/export — multipart-ish replay export.
		//     RESTException: third_party_shape — streams binary mp4/gif/webm
		//     or writes files to a caller-supplied output_dir on the server
		//     filesystem. Not RPC-shaped. Already declared above.
		// Replay configuration is served via Connect-RPC (ReplayConfigService);
		// see connectMounts above. The legacy REST surface was removed in
		// the Phase 9 proto+Connect migration.

		// Recording session profile CRUD is served via Connect-RPC
		// (SessionProfilesService); the storage/cookies/service-workers/
		// history/tabs sub-resources are served by RecordingsService —
		// see connectMounts above. The legacy REST routes were removed
		// during the Phase 8 proto+Connect migration.

		// Internal callback for history events from playwright driver.
		// RESTException: webhook_receiver — fire-and-forget history-entry sink
		// posted by the out-of-process playwright-driver; bound to the driver
		// protocol, not RPC-shaped. Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.Post("/internal/history-callback", handler.HistoryCallback)

		// Screenshot and artifact binary-serve routes.
		//
		// These endpoints stream image/binary bytes from the storage backend
		// (MinIO) directly to <img src=...> and <a download> consumers in the
		// UI. There is no JSON metadata sibling surface: no list/get/delete
		// metadata operations exist for these resources today (storage paths
		// are addressed by name, not by RPC entity). If/when a metadata
		// catalog is added it will be served via Connect-RPC; the byte-streaming
		// sub-routes below will remain REST.
		//
		// RESTException: third_party_shape — binary media serve, not RPC.
		// Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.With(captureServiceAdmission.RejectServiceToken).Get("/screenshots/*", handler.ServeScreenshot)
		// RESTException: third_party_shape — binary media serve, not RPC.
		r.With(captureServiceAdmission.RejectServiceToken).Get("/screenshots/thumbnail/*", handler.ServeThumbnail)
		// RESTException: third_party_shape — binary media serve, not RPC.
		r.With(captureServiceAdmission.RejectServiceToken).Get("/artifacts/*", handler.ServeArtifact)

		// AI helper routes (preview-screenshot, link-preview, analyze-elements,
		// element-at-coordinate, ai-analyze-elements, dom-tree) are served via
		// Connect-RPC by AIService; see connectMounts above. The legacy REST
		// surface was removed in the Phase 9 proto+Connect migration.

		// AI Vision Navigation is served via Connect-RPC by
		// VisionNavigationService; see connectMounts above. The legacy REST
		// surface (/ai-navigate/*) was removed in the proto+Connect migration.
		//
		// RESTException: webhook_receiver — playwright driver POSTs step and
		// completion events to this endpoint; the driver protocol is not
		// RPC-shaped. Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.Post("/internal/ai-navigate/callback", handler.AINavigateCallback)

		// Recording ingestion and asset serving
		// RESTException: multipart upload of recording archive (zip bytes);
		// proto JSON would force base64 round-trip. Stays REST.
		// RESTReason: multipart_upload. Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.Post("/recordings/import", handler.ImportRecording)
		// RESTException: streams stored recording asset bytes (frames, screenshots,
		// video) from disk directly to <img>/<video>/<a download> consumers in the
		// UI Replay tab and CLI renderer. Path-addressed by storage filename, not
		// by RPC entity.
		// RESTReason: third_party_shape. Tracked in docs/internal/REST_EXCEPTIONS.md.
		r.Get("/recordings/assets/{executionID}/*", handler.ServeRecordingAsset)

		// Live recording routes (Record Mode)
		r.Post("/recordings/live/session", handler.CreateRecordingSession)
		r.Post("/recordings/live/session/{sessionId}/close", handler.CloseRecordingSession)
		r.Post("/recordings/live/start", handler.StartLiveRecording)
		r.Post("/recordings/live/{sessionId}/stop", handler.StopLiveRecording)
		r.Get("/recordings/live/{sessionId}/status", handler.GetRecordingStatus)
		r.Get("/recordings/live/{sessionId}/actions", handler.GetRecordedActions)
		r.Get("/recordings/live/{sessionId}/debug", handler.GetRecordingDebug)
		r.Post("/recordings/live/{sessionId}/action", handler.ReceiveRecordingAction) // Callback for driver action streaming
		r.Post("/recordings/live/{sessionId}/navigate", handler.NavigateRecordingSession)
		r.Post("/recordings/live/{sessionId}/reload", handler.ReloadRecordingSession)
		r.Post("/recordings/live/{sessionId}/go-back", handler.GoBackRecordingSession)
		r.Post("/recordings/live/{sessionId}/go-forward", handler.GoForwardRecordingSession)
		r.Get("/recordings/live/{sessionId}/navigation-state", handler.GetNavigationState)
		r.Get("/recordings/live/{sessionId}/navigation-stack", handler.GetNavigationStack)
		r.Post("/recordings/live/{sessionId}/viewport", handler.UpdateRecordingViewport)
		r.Post("/recordings/live/{sessionId}/input", handler.ForwardRecordingInput)
		r.Post("/recordings/live/{sessionId}/stream-settings", handler.UpdateStreamSettings)
		r.Get("/recordings/live/{sessionId}/frame", handler.GetRecordingFrame)
		r.Post("/recordings/live/{sessionId}/screenshot", handler.CaptureRecordingScreenshot)
		r.Post("/recordings/live/{sessionId}/generate-workflow", handler.GenerateWorkflowFromRecording)
		r.Post("/recordings/live/{sessionId}/validate-selector", handler.ValidateSelector)
		r.Post("/recordings/live/{sessionId}/replay-preview", handler.ReplayRecordingPreview)
		r.Post("/recordings/live/{sessionId}/persist", handler.PersistRecordingSession)

		// Multi-tab/page support endpoints
		r.Get("/recordings/live/{sessionId}/pages", handler.GetRecordingPages)
		r.Post("/recordings/live/{sessionId}/pages", handler.CreateRecordingPage)
		r.Post("/recordings/live/{sessionId}/pages/{pageId}/activate", handler.ActivateRecordingPage)
		r.Post("/recordings/live/{sessionId}/pages/{pageId}/close", handler.CloseRecordingPage)
		r.Post("/recordings/live/{sessionId}/page-event", handler.ReceivePageEvent) // Callback for driver page events
		r.Get("/recordings/live/{sessionId}/timeline", handler.GetRecordingTimeline)

		// DOM tree extraction is served by AIService.GetDOMTree (Connect-RPC).

		// Entitlement routes are served via Connect-RPC (EntitlementService);
		// see connectMounts above. The legacy REST surface was removed in
		// the Phase 4 proto+Connect migration.

		// UX metrics routes are served via Connect-RPC (UXMetricsService);
		// see connectMounts above. The legacy REST surface was removed in
		// the Phase 9 proto+Connect migration.

		// Schedule routes are served by SchedulesService (Connect-RPC).

		// Observability routes are served by ObservabilityService (Connect-RPC).
	})

	// Initialize and start the workflow scheduler
	// The scheduler loads active schedules from the database and triggers workflow executions
	// at the configured cron times
	scheduleNotifier := scheduler.NewWSNotifier(hub, log)
	schedulerSvc := scheduler.New(scheduler.SchedulerOptions{
		Repo:         repo,
		Executor:     handler.GetExecutionService(),
		Notifier:     scheduleNotifier,
		Log:          log,
		SettingsRepo: repo,
	})
	if err := schedulerSvc.Start(); err != nil {
		log.WithError(err).Warn("⚠️  Scheduler failed to start - scheduled workflows will not run")
	} else {
		log.WithField("scheduled_count", schedulerSvc.RegisteredCount()).Info("✅ Scheduler service started")
		// Scheduler is stopped during graceful shutdown signal handling
	}

	// Register debug performance endpoints (when enabled in config)
	if cfg.Performance.ExposeEndpoint {
		perfEndpoints := performance.NewEndpoints(handler.GetPerfRegistry(), log)
		perfEndpoints.RegisterRoutes(r)
		log.Info("✅ Debug performance endpoints registered at /debug/performance")
	}

	// Get API host for logging
	apiHost := os.Getenv("API_HOST")
	if apiHost == "" {
		apiHost = "localhost"
	}

	log.WithFields(logrus.Fields{
		"api_host":    apiHost,
		"cors_policy": strings.Join(corsCfg.AllowedOrigins, ","),
	}).Info("🚀 Vrooli Ascension API starting")

	var stopBrowserWorkspace func()
	if managedTargets != nil {
		var err error
		stopBrowserWorkspace, err = workspaceipc.Serve(checkpointCtx, "browser-automation-studio", "web-console", browsertargets.PrivateHandler(managedTargets))
		if err != nil {
			log.WithError(err).Warn("Browser workspace local transport unavailable")
		}
	}

	// Start server with graceful shutdown
	// WriteTimeout is extended to allow long-running automation requests
	if err := server.Run(server.Config{
		// Exact cleanup is a trusted-local operator operation. Pin the listener
		// to loopback instead of relying on api-core's configurable default.
		BindAddress:     "127.0.0.1",
		Handler:         apihttp.TestModeMiddleware(r),
		WriteTimeout:    globalRequestTimeout + 30*time.Second,
		ShutdownTimeout: managedShutdownTimeout,
		CleanupTimeout:  managedCleanupTimeout,
		Cleanup: func(ctx context.Context) error {
			if stopBrowserWorkspace != nil {
				stopBrowserWorkspace()
			}
			if managedTargets != nil {
				cancelCheckpoints()
				select {
				case <-managedTargetsDone:
					managedTargets.Flush(ctx)
				case <-ctx.Done():
				}
			}
			plan := apiCleanupPlan{
				drainExports:      handler.DrainExports,
				cancelCheckpoints: cancelCheckpoints,
				checkpointsDone:   checkpointsDone,
				cancelReconciler:  stopSessionReconciler,
				reconcilerDone:    sessionReconcilerDone,
			}
			if schedulerSvc != nil {
				plan.schedulerStop = schedulerSvc.StopContext
			}
			if shutdowner, ok := deps.ExecutionService.(interface{ Shutdown(context.Context) error }); ok {
				plan.workflowShutdown = shutdowner.Shutdown
			} else {
				plan.workflowShutdown = func(context.Context) error {
					return errors.New("workflow execution service does not expose shutdown ownership")
				}
			}
			if sidecarDeps != nil && sidecarDeps.IsEnabled() {
				plan.stopSidecar = sidecarDeps.Stop
			}
			if db != nil {
				plan.closeDatabase = db.Close
			}
			if err := runAPICleanup(ctx, plan); err != nil {
				log.WithError(err).Error("API cleanup did not complete; process recovery will reconcile unresolved owners")
				return err
			}
			log.Info("✅ Server stopped gracefully")
			return nil
		},
	}); err != nil {
		log.WithError(err).Fatal("Server error")
	}
}

type scenarioURLResolver func(context.Context, string) (string, error)

func resolveEntitlementServiceURL(ctx context.Context, configuredURL string, resolve scenarioURLResolver) string {
	if strings.TrimSpace(configuredURL) != "" {
		return configuredURL
	}
	if resolve == nil {
		return configuredURL
	}
	resolved, err := resolve(ctx, "landing-page-business-suite")
	if err != nil || strings.TrimSpace(resolved) == "" {
		return configuredURL
	}
	return resolved
}

func isLoopbackPeer(remoteAddr string) bool {
	peer := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	} else {
		peer = strings.Trim(peer, "[]")
	}
	ip := net.ParseIP(peer)
	return ip != nil && ip.IsLoopback()
}

func resolveProjectRoot() (string, error) {
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return repocontract.FindRepoRootFromPath(root)
	}
	return repocontract.ResolveRepoRoot()
}

func sharedRecoveryLockPath() string {
	if resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto}); err == nil {
		if paths, resolveErr := resolver.Resolve(storage.Options{}); resolveErr == nil && paths.StateDir != "" {
			return filepath.Join(paths.StateDir, "recovery.lock")
		}
	}
	base := strings.TrimSpace(os.Getenv("VROOLI_HOME"))
	if base == "" {
		base, _ = os.UserHomeDir()
		base = filepath.Join(base, ".vrooli")
	}
	return filepath.Join(base, "state", "storage-manager", "recovery.lock")
}

// performStartupHealthCheck validates critical dependencies are available before accepting requests.
// This catches configuration issues early rather than having workflows fail at runtime.
func performStartupHealthCheck(log *logrus.Logger) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var errors []string

	// Check 1: Playwright driver health
	playwrightURL, endpointErr := driver.ResolveEndpoint(os.Getenv(driver.PlaywrightDriverEnv))
	if endpointErr != nil {
		errors = append(errors, fmt.Sprintf("playwright driver endpoint: %v", endpointErr))
		return fmt.Errorf("startup health check failed: %s", strings.Join(errors, "; "))
	}

	// #nosec G704 -- endpoint is validated by driver.ResolveEndpoint before request creation.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, playwrightURL+"/health", nil)
	if err != nil {
		errors = append(errors, fmt.Sprintf("playwright driver: failed to create request: %v", err))
	} else {
		client := &http.Client{Timeout: 5 * time.Second}
		// #nosec G704 -- request target is restricted to the validated Playwright driver endpoint.
		resp, err := client.Do(req)
		if err != nil {
			errors = append(errors, fmt.Sprintf("playwright driver at %s: %v (ensure playwright-driver is running)", playwrightURL, err))
		} else {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errors = append(errors, fmt.Sprintf("playwright driver at %s: unhealthy (status %d)", playwrightURL, resp.StatusCode))
			} else {
				log.WithField("url", playwrightURL).Info("✅ Playwright driver healthy")
			}
		}
	}

	// Check 2: MinIO storage health (if configured)
	minioEndpoint := os.Getenv("MINIO_ENDPOINT")
	if minioEndpoint != "" {
		// MinIO health check is optional - storage issues are handled gracefully at runtime
		log.WithField("endpoint", minioEndpoint).Info("✅ MinIO endpoint configured")
	}

	if len(errors) > 0 {
		for _, e := range errors {
			log.Warn("⚠️  " + e)
		}
		return fmt.Errorf("%d startup health check(s) failed", len(errors))
	}

	return nil
}

// checkPortAvailable checks if a TCP port is available for binding.
// Returns nil if available, or an error with diagnostic hints if unavailable.
func checkPortAvailable(port string) error {
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("invalid port number: %s", port)
	}
	if portNum < 0 || portNum > 65535 {
		return fmt.Errorf("port out of valid range (0-65535): %d", portNum)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return fmt.Errorf("port %s unavailable (hint: use 'lsof -i :%s' or 'ss -tlnp | grep %s' to find the process)", port, port, port)
	}
	listener.Close()
	return nil
}
