package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/connectx"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/health"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workspaceipc"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/harness"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers"
	agentaccessconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/agentaccess"
	aihandlers "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai"
	aiserviceconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai_service"
	captureconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/capture"
	consumerdeclarationsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/consumer_declarations"
	drillsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/drills"
	executionsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/executions"
	basmeasuresconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/measures"
	observabilityconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/observability"
	projectfilesconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/project_files"
	projectsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/projects"
	readinessconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/readiness"
	recordingsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/recordings"
	scenariosconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/scenarios"
	schemaconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/schema"
	sessionprofilesconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/session_profiles"
	uxcaptureconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/uxcapture"
	visionnavconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/vision_navigation"
	workflowsconnect "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/middleware"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/performance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/entitlement"
	readinessservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/readiness"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/testgenie"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/vision"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar"
	browserstorage "github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/adapters"
	importassets "github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/assets"
	importprojects "github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/projects"
	importroutines "github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/routines"
	importscan "github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/scan"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/usecases/import/shared"
	wsHub "github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench/calendar"

	// Unified recording service for timeline persistence
	unifiedrecording "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording"
	unifiedpersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording/persistence"

	repocontract "github.com/vrooli/repo-contract-go"
)

const globalRequestTimeout = 15 * time.Minute

const maxConcurrentSystemCaptures = 2

// StudioPrograms shares the same validator, execution owner and calendar as
// the private browser services. Callers still need the private owner check.
type StudioPrograms struct {
	agentBroker *agentaccess.Broker
	screenshots *browserstorage.FileStorage
	frameIndex  frameIndex
	*calendar.Clock
	workflowservice.WorkflowResolver
	workflowsconnect.Validator
	workflowservice.ExecutionService
}

func (s *StudioPrograms) SetRunProgramStore(store agentaccess.RunProgramStore) {
	if s != nil && s.agentBroker != nil {
		s.agentBroker.SetRunProgramStore(store)
	}
}

func (s *StudioPrograms) PrivateStudio(r *http.Request) bool {
	return s != nil && s.Validator != nil && s.ExecutionService != nil && isPrivateOwner(r)
}

func (s *StudioPrograms) ReserveAdhocExecution(ctx context.Context, id uuid.UUID) (context.Context, context.CancelFunc, error) {
	owner, ok := s.ExecutionService.(workflowservice.ExecutionReserver)
	if !ok {
		return nil, nil, errors.New("browser execution reservations unavailable")
	}
	return owner.ReserveAdhocExecution(ctx, id)
}

// Runtime owns browser transports and workers for the lifetime of Device Control.
// Storage, ingress, workspace IPC and process shutdown belong to the host.
type Runtime struct {
	Chrome   *agentaccess.StudioTabs
	Broker   *agentaccess.Broker
	WebViews *engine.AndroidWebViewEngine
	*StudioPrograms
	Targets   *browsertargets.Service
	Workspace http.Handler
	Close     func(context.Context) error
}

func Mount(mux *http.ServeMux, pool *coredb.RoutedDB, roots *filerouting.RoutedRoots, creditAuthorization func(context.Context) (string, error)) (*Runtime, error) {
	cfg := *config.Load()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("browser runtime settings: %w", err)
	}
	// Initialize logger
	log := logrus.New()
	log.SetFormatter(&logrus.JSONFormatter{})
	retainedDriver, err := sidecar.LoadRetainedDriver()
	if err != nil {
		return nil, fmt.Errorf("Packaged Playwright driver launch is unavailable: %w", err)
	}
	credentialAuthority, credentialAuthorityErr := credentialauthority.Default()
	if credentialAuthorityErr != nil {
		log.WithError(credentialAuthorityErr).Warn("credential authority unavailable; credential provisioning disabled")
	}
	var browserEvidenceTokens agentaccess.BrowserEvidenceTokenSource
	var browserTabConsentTokens agentaccess.BrowserEvidenceTokenSource
	if credentialAuthority != nil {
		identity, identityErr := credentialauthority.ParseIdentity(agentaccess.BrowserEvidenceReporterRole.CredentialIdentity("device-control"))
		if identityErr != nil {
			log.WithError(identityErr).Warn("browser evidence service identity unavailable; trusted evidence disabled")
		} else {
			browserEvidenceTokens = agentaccess.BrowserEvidenceReporterRole.NewTokens("device-control", func(context.Context) (string, error) {
				return credentialAuthority.Require(identity, "credential")
			})
		}
		tabConsentIdentity, tabConsentIdentityErr := credentialauthority.ParseIdentity(agentaccess.BrowserTabConsentBrokerRole.CredentialIdentity("device-control"))
		if tabConsentIdentityErr != nil {
			log.WithError(tabConsentIdentityErr).Warn("browser tab consent service identity unavailable; selected-tab attach remains fail-closed")
		} else {
			browserTabConsentTokens = agentaccess.BrowserTabConsentBrokerRole.NewTokens("device-control", func(context.Context) (string, error) {
				return credentialAuthority.Require(tabConsentIdentity, "credential")
			})
		}
	}
	credentialClient, credentialClientErr := credentialclient.NewClient(credentialclient.ClientOptions{
		Authority: credentialAuthority,
		Descriptors: func() ([]credentialclient.CredentialRef, error) {
			// A portable browser does not need a source checkout. Resolve the
			// credential catalog only when provisioning is actually requested.
			projectRoot, err := resolveProjectRoot()
			if err != nil {
				return nil, fmt.Errorf("locate credential descriptors: %w", err)
			}
			return credentialclient.DiscoverDescriptors(projectRoot)
		},
	})
	if credentialClientErr != nil {
		log.WithError(credentialClientErr).Warn("credential client unavailable; credential provisioning disabled")
		credentialClient = nil
	}
	aihandlers.SetDefaultGatewayCreditCallerAuthorization(creditAuthorization)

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

	// Initialize database connection
	db := database.Bind(pool, log)
	browserRoots := paths.BrowserRoots{Routes: roots, Recordings: paths.ResolveRecordingsRoot(log), Captures: paths.ResolveCapturesRoot(log)}
	objects, err := browserstorage.NewScreenshotStorage(log, browserRoots.Recordings)
	if err != nil {
		return nil, fmt.Errorf("browser evidence storage: %w", err)
	}
	repo := database.NewRepository(db, log)
	recoverySvc := recovery.NewService(repo, log, browserRoots.Recordings)
	recoverCtx, recoverCancel := context.WithTimeout(context.Background(), 30*time.Second)
	recoveryResult, recoveryErr := recoverySvc.RecoverInterruptedExecutions(recoverCtx)
	recoverCancel()
	if recoveryErr != nil {
		return nil, fmt.Errorf("Interrupted execution recovery failed; refusing to start: %w", recoveryErr)
	}
	if recoveryResult.TotalActive > 0 || recoveryResult.ArtifactTempsRemoved > 0 {
		log.WithFields(logrus.Fields{
			"recovered":                 recoveryResult.Recovered,
			"total_active":              recoveryResult.TotalActive,
			"artifact_temps_removed":    recoveryResult.ArtifactTempsRemoved,
			"artifact_cleanup_failures": recoveryResult.ArtifactCleanupFailed,
		}).Info("Interrupted execution recovery completed")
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
	log.Info("Unified recording service initialized")

	// Load configuration
	cfg.Entitlement.ServiceURL = resolveEntitlementServiceURL(context.Background(), cfg.Entitlement.ServiceURL, func(ctx context.Context, scenario string) (string, error) {
		resolver := discovery.NewResolver(discovery.ResolverConfig{VrooliPath: "vrooli"})
		return resolver.ResolveScenarioURLDefault(ctx, scenario)
	})

	sessionModule := monetization.NewSessionModule(credentialClient, credentialclient.SubscriptionIdentity, credentialclient.SubscriptionField)
	if credentialClient != nil && credentialclient.ValidateSubscriptionAuthority(cfg.Entitlement.ServiceURL) == nil {
		sessionModule.Resolver = &credentialclient.ConsumerSessionResolver{
			Credentials: credentialClient,
			LPBSBaseURL: cfg.Entitlement.ServiceURL,
		}
	}
	entitlementSvc := entitlement.NewService(cfg.Entitlement, sessionModule.Resolver, log)
	sessionModule.OnDelete = entitlementSvc.ClearSession
	accountContext := middleware.Account(entitlementSvc)
	aihandlers.Account{Session: sessionModule}.Mount(mux, privateOwner, accountContext)

	// Initialize navigator registry for vision navigation
	navigatorRegistry := vision.NewNavigatorRegistry()

	// Resolve allowed origins before constructing handlers
	corsCfg := middleware.GetCachedCorsConfig()

	// One private transport owns supervision and every session, including
	// capability checks on direct and workflow-driven browser launches.
	packagedDriver := retainedDriver != nil || os.Getenv("VROOLI_DESKTOP_MODE") == "true"
	driverClient, err := driver.NewClient(driver.WithLogger(log))
	if err != nil {
		if packagedDriver {
			return nil, fmt.Errorf("packaged Playwright driver endpoint is invalid: %w", err)
		}
		log.WithError(err).Warn("Playwright driver unavailable, disabling supervision and browser sessions")
	}
	deps := handlers.InitDefaultDepsWithOptions(repo, hub, log, handlers.DepsOptions{
		Storage:                 objects,
		DriverClient:            driverClient,
		NavigatorRegistry:       navigatorRegistry,
		UnifiedRecordingService: unifiedRecordingSvc,
		RecordingsRoot:          browserRoots,
		ProjectRoot:             browserRoots.ProjectsRoot,
	})
	// Construct the navigator after composing the session broker so
	// every driver request is bound to the canonical owner from first use.
	playwrightNav := vision.NewPlaywrightVisionNavigator(log,
		vision.WithPlaywrightHub(hub),
		vision.WithPlaywrightSessionBroker(deps.SessionBroker),
	)
	navigatorRegistry.Register(playwrightNav)
	deps.PlaywrightNavigator = playwrightNav
	log.WithField("navigator_count", navigatorRegistry.Count()).Info("Vision navigator registry initialized")
	handler := handlers.NewHandlerWithDeps(repo, hub, log, corsCfg.AllowedOrigins, deps)
	var managedTargets *browsertargets.Service
	if deps.SessionBroker != nil {
		managedTargets = browsertargets.New(paths.ResolveSessionProfilesRoot(log), deps.SessionBroker, log)
	}

	// Initialize project import usecase handler (needs deps.CatalogService for workflow sync)
	workflowSyncAdapter := adapters.NewWorkflowSyncAdapter(deps.CatalogService)
	projectImportSvc := importprojects.NewService(fsScanner, projectAdapter, workflowSyncAdapter, log)
	projectImportHandler := importprojects.NewHandler(projectImportSvc, log)

	// Wire up WebSocket input forwarding for low-latency input events
	// This allows the UI to send input via WebSocket instead of HTTP POST
	hub.SetInputForwarder(handler.CreateInputForwarder())
	hub.SetInputStateReleaser(handler.CreateInputStateReleaser())

	// Initialize playwright-driver sidecar management
	// The supervisor monitors driver health and restarts it after a crash.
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
	if driverClient != nil {
		sidecarDeps, err = sidecar.BuildDependencies(driverClient, hub, log, gatewayURL, retainedDriver)
		if err != nil {
			if packagedDriver {
				return nil, fmt.Errorf("Packaged Playwright driver supervision is unavailable: %w", err)
			}
			log.WithError(err).Warn(" Failed to initialize sidecar management")
		} else if sidecarDeps.IsEnabled() {
			// Start sidecar services (spawns playwright-driver)
			startCtx, startCancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := sidecarDeps.Start(startCtx)
			startCancel()
			if err != nil {
				if packagedDriver {
					return nil, fmt.Errorf("Packaged Playwright driver failed to start: %w", err)
				}
				log.WithError(err).Warn(" Sidecar failed to start - playwright-driver may not be available")
			} else {
				log.Info("Playwright-driver sidecar started")
			}
		}
	}

	// Startup health check - validate critical dependencies before accepting requests
	// This prevents the scenario where the API starts but all workflow executions fail
	if err := performStartupHealthCheck(log); err != nil {
		log.WithError(err).Warn(" Startup health check failed - some features may be unavailable")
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

	// Middleware
	r.Use(middleware.NewPrivacySafeRequestLogger(log))
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.Timeout(globalRequestTimeout))
	r.Use(middleware.SecurityHeaders)

	// CORS middleware - secure by default, configurable via environment
	bridgeOrigin, extensionOrigin := os.Getenv("DEVICE_CONTROL_BROWSER_BRIDGE_ORIGIN"), os.Getenv("DEVICE_CONTROL_BROWSER_BRIDGE_EXTENSION_ORIGIN")
	if workspaceipc.PrivateEnabled() && bridgeOrigin == "" && extensionOrigin == "" {
		if port, err := strconv.ParseUint(os.Getenv("API_PORT"), 10, 16); err == nil && port > 0 {
			bridgeOrigin = fmt.Sprintf("http://127.0.0.1:%d", port)
			extensionOrigin = agentaccess.SelectedTabExtensionOrigin
		}
	}
	r.Use(middleware.CorsWithSelectedTab(log, extensionOrigin))

	// Only the human owner may supply account or BYOK material. In particular,
	// never forward a delegation credential to the account service.
	aihandlers.RunAnalysis{Account: aihandlers.Account{Session: sessionModule}, Executions: deps.ExecutionService, DB: db, Gateway: aihandlers.NewGatewayRolePromptClient()}.Mount(mux, privateOwner, accountContext)
	ownerContext := chi.Chain(aihandlers.PrivacyConsentContextMiddleware, aihandlers.OnlineOnly(accountContext))

	// Correlation ID middleware - generates and propagates correlation IDs for request tracing
	correlationMiddleware := middleware.NewCorrelationMiddleware(log)
	r.Use(correlationMiddleware.InjectCorrelationID)

	// Development-only control surface for Test Genie. A lease installs an
	// isolated pool into db.Routed; the outer test-mode middleware marks only
	// explicitly opted-in requests so routed domain repositories select it.

	// === Connect-RPC services (side-by-side with chi REST routes) ===
	// Each new Connect service appends one line to connectMounts. The
	// chi REST routes below are unaffected; Connect routes get the full
	// middleware stack above. Do not migrate REST endpoints here — that
	// is a separate, per-endpoint decision.
	drillSecret := ""
	if sidecarDeps != nil {
		drillSecret = sidecarDeps.AdminSecret
	}
	retentionPlanner := retention.NewService(repo, retention.OSFileSystem{}, browserRoots.Recordings, log).
		WithCaptureRoot(browserRoots.Captures).
		WithRecoveryLockPath(sharedRecoveryLockPath())
	var chrome *agentaccess.StudioTabs
	var accessBroker *agentaccess.Broker
	var agentManagerRunContext *agentaccess.AgentManagerRunContext
	var paneStreamReceipts *agentaccess.PaneStreamReceiptAuthority
	var agentAccessHarnesses *harness.Registry
	if deps.SessionBroker == nil {
		log.Warn("Agent browser access services disabled: session owner unavailable")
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
		agentManagerRunContext = &agentaccess.AgentManagerRunContext{BaseURL: agentManagerURL}
		openAuthorizer := &agentaccess.AgentManagerOpenAuthorizer{BaseURL: agentManagerURL, Context: agentManagerRunContext}
		tabConsent := agentaccess.NewAgentManagerTabConsentAuthority(agentManagerRunContext, browserTabConsentTokens)
		profiles := &agentaccess.AgentManagerProfileResolver{RunContext: agentManagerRunContext, ConsentVerifier: tabConsent}
		if driverClient != nil {
			profiles.ByteBudgetVerifier = agentaccess.DriverTransferBudget{Client: driverClient}
		}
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
				if managedTargets != nil {
					managedTargets.SetWorkspaceExtensions(controller)
				}
			}
		}
		broker, brokerErr := agentaccess.NewBroker(deps.SessionBroker, profiles, openAuthorizer, agentManagerRunContext, extensionController)
		if brokerErr != nil {
			log.WithError(brokerErr).Error("Agent browser access services unavailable")
		} else {
			accessBroker = broker
			if sidecarDeps != nil {
				accessBroker.SetVerifiedRuntime(sidecarDeps.Runtime)
			}
			if driverClient != nil {
				accessBroker.SetCapabilityReporter(agentaccess.NewManagedCapabilityReporter(driverClient, profiles.ByteBudgetVerifier))
			}
			accessBroker.SetTabConsentIssuer(tabConsent)
			paneStreamReceipts = agentaccess.NewPaneStreamReceiptAuthority(accessBroker)
			accessBroker.SetStreamAuthority(paneStreamReceipts, hub)
			accessBroker.SetTrustedOpenContextResolver(agentManagerRunContext)
			accessBroker.SetManagedTargets(managedTargets, agentManagerRunContext)
			accessBroker.SetEvidenceRecorder(&agentaccess.AgentManagerEvidenceRecorder{RunContext: agentManagerRunContext, ServiceTokens: browserEvidenceTokens})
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
	captureServiceAdmission, err := agentaccess.NewCaptureServiceAdmission(agentaccess.CaptureServiceVerifier(), maxConcurrentSystemCaptures)
	if err != nil {
		return nil, fmt.Errorf("capture admission: %w", err)
	}
	clock := calendar.New(log)
	projectScopes := &agentaccess.AgentManagerProjectScopeAuthorizer{RunContext: agentManagerRunContext, ServiceTokens: browserEvidenceTokens, ByteBudgetVerifier: agentaccess.DriverTransferBudget{Client: driverClient}}
	workflowValidator := workflowsconnect.NewDefaultValidator(handler.WorkflowValidator())
	connectMounts := []connectx.ServiceMount{
		readinessconnect.Module(readinessconnect.Deps{Reader: readinessservice.NewProfileReader(), Logger: log}),
		consumerdeclarationsconnect.Module(consumerdeclarationsconnect.Deps{Logger: log}),
		drillsconnect.Module(drillsconnect.Deps{AdminSecret: drillSecret, SessionBroker: deps.SessionBroker, Logger: log}),
		captureconnect.Module(captureconnect.Deps{
			Executor:          deps.ExecutionService,
			ServiceAdmission:  captureServiceAdmission,
			RequestStore:      captureconnect.NewSQLCaptureRequestStore(pool),
			Storage:           deps.Storage,
			FileRoutes:        roots,
			Resolver:          discovery.NewResolver(discovery.ResolverConfig{}),
			ReadinessResolver: captureconnect.NewReadinessProfileResolver(),
			Logger:            log,
		}),
		scenariosconnect.Module(scenariosconnect.Deps{
			Logger: log,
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
			Requests:      db,
			WorkflowIndex: repo, ProjectScopes: projectScopes,
			Executor:      handler.ExecutionService(),
			SeedScheduler: handler.SeedCleanupManager(),
			Retention:     retentionPlanner,
			Logger:        log,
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
			Requests:      db,
			Catalog:       deps.CatalogService,
			ProjectScopes: projectScopes,
			Executor:      deps.ExecutionService,
			Validator:     workflowValidator,
			SeedRunner:    workflowsconnect.NewDefaultSeedRunner(testgenie.NewClient(nil, nil)),
			SeedScheduler: handler.SeedCleanupManager(),
			Logger:        log,
		}),
		observabilityconnect.Module(driverClient, log),
		visionnavconnect.Module(visionnavconnect.Deps{
			CallbackBase:           "http://127.0.0.1:" + os.Getenv("API_PORT"),
			Logger:                 log,
			Registry:               navigatorRegistry,
			Tracker:                playwrightNav,
			CredentialAuthority:    credentialAuthority,
			BrowserBindingResolver: accessBroker,
		}),
	}
	schemaMount, err := schemaconnect.Module(schemaconnect.Deps{Logger: log})
	if err != nil {
		log.WithError(err).Warn(" Failed to initialize schema handler; SchemaService disabled")
	} else {
		connectMounts = append(connectMounts, schemaMount)
	}
	basMeasuresMount, basMeasuresErr := basmeasuresconnect.ServeMount(db.Routed, time.Now)
	if basMeasuresErr != nil {
		return nil, fmt.Errorf("failed to initialize browser measures: %w", basMeasuresErr)
	}
	connectMounts = append(connectMounts, basMeasuresMount)
	if err := basmeasuresconnect.MountHTTP(r.With(privateOwner), db.Routed, time.Now); err != nil {
		return nil, fmt.Errorf("failed to mount browser measures registry: %w", err)
	}
	programVerifier := agentaccess.ProgramRuntimeRole.NewVerifier()
	for i := range connectMounts {
		connectMounts[i].Handler = admitBrowserRPC(connectMounts[i].Handler, ownerContext, programVerifier)
	}
	// This service authenticates individual run grants on every method.
	if accessBroker != nil {
		connectMounts = append(connectMounts, agentaccessconnect.Module(agentaccessconnect.Deps{
			Broker: accessBroker, Workflows: deps.CatalogService,
			ProjectScopes: projectScopes,
		}))
	}
	connectx.RegisterChi(r, connectMounts...)

	// Routes
	// Health endpoint using api-core/health for standardized response format
	playwrightURL, err := driver.Endpoint()
	if err != nil {
		return nil, fmt.Errorf("Invalid Playwright driver endpoint: %w", err)
	}

	playwrightCheck := health.HTTP("playwright_driver", playwrightURL+"/health")
	playwrightCriticality := health.Optional
	if retainedDriver != nil {
		playwrightCheck = health.Func("playwright_driver", sidecarDeps.CheckRetainedDriver)
		playwrightCriticality = health.Critical
	}
	healthHandler := health.New().
		Version("1.0.0").
		Check(health.DB(pool.Primary()), health.Critical).
		Check(health.Func("storage", func(ctx context.Context) error {
			if err := deps.Storage.HealthCheck(ctx); err != nil {
				return health.NewErrorDetail(
					"STORAGE_CONNECTION_ERROR",
					"The selected browser evidence store is unavailable.",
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

	registerOwnerCleanupRoutes(r.With(privateOwner), retentionPlanner)
	// RESTException: WebSocket endpoints are not RPC and stay on chi.
	// RESTReason: third_party_shape (browser WebSocket transport + binary
	// playwright-driver frame stream). Tracked in docs/internal/REST_EXCEPTIONS.md.
	r.With(privateOwner).Get("/ws", handler.HandleWebSocket)                       // WebSocket endpoint for browser clients
	r.Get("/ws/sessions/{sessionID}", handler.HandleRecordingWebSocket)            // Owner-bound recording stream
	r.With(driver.CallbackOnly).Get("/ws/frames", handler.HandleDriverFrameStream) // Shared recording and execution driver-frame ingress.

	r.Route("/api/v1/browser", func(r chi.Router) {
		if driverClient != nil {
			r.Handle("/protected/*", driverClient.ProtectedHandler())
		}
		// RESTException: Managed browser target lifecycle and leased input share
		// the driver-bound browser live transport with binary JPEG frames.
		// RESTReason: third_party_shape (Playwright input and frame protocol).
		browsertargets.Register(r, managedTargets, browsertargets.GatewayRole.NewVerifier())
		// Agent CLI/MCP and program clients share the same browser session
		// manager. Optional authority wiring is resolved from Agent Manager;
		// every browser mode remains unqualified until an owner supplies live
		// qualification receipts, and every operation fails closed on missing
		// run context or profile authority.
		if accessBroker == nil {
			log.Warn("Agent browser access routes disabled: session owner unavailable")
		} else if agentAccessHarnesses == nil {
			log.Warn("Agent browser REST routes disabled: harness registry unavailable; typed Connect service remains mounted")
		} else {
			hub.SetTabInputForwarder(accessBroker.ForwardTabControlInput)
			fallbackInputForwarder := handler.CreateInputForwarder()
			hub.SetInputForwarder(func(sessionID string, input map[string]any) (*driver.ForwardInputResponse, error) {
				body, marshalErr := json.Marshal(input)
				if marshalErr != nil {
					return nil, marshalErr
				}
				if receipt, handled, inputErr := accessBroker.ForwardControlInput(sessionID, body); handled {
					return receipt, inputErr
				}
				if input["type"] == "navigate" || input["type"] == "history" || input["type"] == "extension-action" {
					return nil, errors.New("browser command requires a broker-controlled session")
				}
				return fallbackInputForwarder(sessionID, input)
			})
			chrome = agentaccess.NewStudioTabs(bridgeOrigin, extensionOrigin)
			(&agentaccess.HTTPHandler{
				Studio: chrome,
				Broker: accessBroker, Harnesses: agentAccessHarnesses, HarnessDriver: driverClient, Workflows: deps.CatalogService,
				ProjectScopes:         projectScopes,
				EvidenceTokenVerifier: agentaccess.NewBrowserEvidenceTokenVerifier(),
				BridgeOrigin:          bridgeOrigin,
				BridgeExtensionOrigin: extensionOrigin,
			}).RegisterRoutes(r)
			agentaccess.RegisterPaneStreamReceiptRoutes(r, paneStreamReceipts, agentaccess.NewBrowserPaneIssuerTokenVerifier())
			log.Info("Agent browser access routes mounted under /api/v1/browser")
		}

		r.Get("/health", healthHandler)
		r.With(driver.CallbackOnly).Post("/internal/history-callback", handler.HistoryCallback)
		r.With(driver.CallbackOnly).Post("/internal/ai-navigate/callback", handler.AINavigateCallback)
		r.With(driver.CallbackOnly).Post("/recordings/live/{sessionId}/action", handler.ReceiveRecordingAction) // Callback for driver action streaming
		r.With(driver.CallbackOnly).Post("/recordings/live/{sessionId}/page-event", handler.ReceivePageEvent)   // Callback for driver page events
		r.Group(func(r chi.Router) {
			r.Use(privateOwner)

			uxcaptureconnect.MountHTTP(r, driverClient, browserRoots)
			uxcaptureconnect.MountScenarioHTTP(r, driverClient, discovery.NewResolver(discovery.ResolverConfig{}), browserRoots)
			r.Get("/projects/{id}/files/*", handler.ServeProjectFile)
			projectImportHandler.RegisterRoutes(r)
			routineImportHandler.RegisterRoutes(r)
			assetImportHandler.RegisterRoutes(r)
			scanImportHandler.RegisterRoutes(r)
			r.With(captureServiceAdmission.RejectServiceToken).Get("/screenshots/*", handler.ServeScreenshot)
			r.With(captureServiceAdmission.RejectServiceToken).Get("/screenshots/thumbnail/*", handler.ServeThumbnail)
			r.With(captureServiceAdmission.RejectServiceToken).Get("/artifacts/*", handler.ServeArtifact)
			r.Get("/recordings/assets/{executionID}/*", handler.ServeRecordingAsset)
			r.Post("/recordings/live/session", handler.CreateRecordingSession)
			r.Post("/recordings/live/session/{sessionId}/close", handler.CloseRecordingSession)
			r.Post("/recordings/live/start", handler.StartLiveRecording)
			r.Post("/recordings/live/{sessionId}/stop", handler.StopLiveRecording)
			r.Get("/recordings/live/{sessionId}/status", handler.GetRecordingStatus)
			r.Get("/recordings/live/{sessionId}/actions", handler.GetRecordedActions)
			r.Get("/recordings/live/{sessionId}/debug", handler.GetRecordingDebug)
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
			r.Post("/recordings/live/{sessionId}/persist", handler.PersistRecordingSession)
			r.Get("/recordings/live/{sessionId}/pages", handler.GetRecordingPages)
			r.Post("/recordings/live/{sessionId}/pages", handler.CreateRecordingPage)
			r.Post("/recordings/live/{sessionId}/pages/{pageId}/activate", handler.ActivateRecordingPage)
			r.Post("/recordings/live/{sessionId}/pages/{pageId}/close", handler.CloseRecordingPage)
			r.Get("/recordings/live/{sessionId}/timeline", handler.GetRecordingTimeline)
		})
	})

	// Register debug performance endpoints (when enabled in config)
	if cfg.Performance.ExposeEndpoint {
		perfEndpoints := performance.NewEndpoints(handler.GetPerfRegistry(), log)
		perfEndpoints.RegisterRoutes(r.With(privateOwner))
		log.Info("Debug performance endpoints registered at /debug/performance")
	}

	for _, mount := range connectMounts {
		mux.Handle(strings.TrimRight(mount.Path, "/")+"/", r)
	}
	for _, path := range []string{"/api/v1/browser/", "/ws", "/ws/", "/measures/", "/debug/performance/"} {
		mux.Handle(path, r)
	}
	checkpointCtx, cancelCheckpoints := context.WithCancel(context.Background())
	var stopPaneReceipts func()
	if paneStreamReceipts != nil && workspaceipc.PrivateEnabled() {
		var err error
		stopPaneReceipts, err = workspaceipc.ServePrivate(checkpointCtx, "device-control", "agent-manager", agentaccess.PrivatePaneReceiptHandler(paneStreamReceipts))
		if err != nil {
			log.WithError(err).Warn("Private browser pane receipt transport unavailable")
		}
	}

	var workers sync.WaitGroup
	if managedTargets != nil {
		workers.Go(func() { managedTargets.Run(checkpointCtx) })
	}
	workers.Go(func() { deps.SessionProfileService.RunCheckpoints(checkpointCtx, handler.CaptureSessionProfileState) })
	workers.Go(func() { retentionPlanner.RunAutomaticRetention(checkpointCtx) })
	workersDone := make(chan struct{})
	go func() {
		workers.Wait()
		close(workersDone)
	}()

	// A visual review may only use the existing local screenshot owner. A
	// remote object store or a hybrid fallback cannot join this path.
	screenshots, _ := deps.Storage.(*browserstorage.FileStorage)
	return &Runtime{
		Chrome:         chrome,
		Broker:         accessBroker,
		StudioPrograms: &StudioPrograms{agentBroker: accessBroker, screenshots: screenshots, frameIndex: repo, Clock: clock, WorkflowResolver: deps.CatalogService, Validator: workflowValidator, ExecutionService: deps.ExecutionService},
		Targets:        managedTargets,
		WebViews:       deps.WebViews,
		Workspace:      browsertargets.PrivateHandler(managedTargets, chromeSharing{tabs: chrome}),
		Close: func(ctx context.Context) error {
			chrome.Close()
			if stopPaneReceipts != nil {
				stopPaneReceipts()
			}
			cancelCheckpoints()
			if err := waitForOwner(ctx, workersDone, "browser background services"); err != nil {
				return err
			}
			if managedTargets != nil {
				managedTargets.Flush(ctx)
			}
			plan := apiCleanupPlan{
				schedulerStop:    clock.StopContext,
				cancelReconciler: stopSessionReconciler,
				reconcilerDone:   sessionReconcilerDone,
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
			if err := runAPICleanup(ctx, plan); err != nil {
				log.WithError(err).Error("API cleanup did not complete; process recovery will reconcile unresolved owners")
				return err
			}
			log.Info("Server stopped gracefully")
			return nil
		},
	}, nil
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

	// The storage owner validates the selected backend at construction.
	playwrightURL, endpointErr := driver.Endpoint()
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
				log.WithField("url", playwrightURL).Info("Playwright driver healthy")
			}
		}
	}

	if len(errors) > 0 {
		for _, e := range errors {
			log.Warn(" " + e)
		}
		return fmt.Errorf("%d startup health check(s) failed", len(errors))
	}

	return nil
}
