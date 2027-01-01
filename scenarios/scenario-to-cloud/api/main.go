package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	"scenario-to-cloud/agentmanager"
	"scenario-to-cloud/apphealth"
	"scenario-to-cloud/authz"
	"scenario-to-cloud/backup"
	"scenario-to-cloud/bundle"
	"scenario-to-cloud/closure"
	"scenario-to-cloud/computemanager"
	"scenario-to-cloud/credentials"
	"scenario-to-cloud/deployment"
	"scenario-to-cloud/deploymentsvc"
	"scenario-to-cloud/dns"
	"scenario-to-cloud/domain"
	stchealth "scenario-to-cloud/health"
	"scenario-to-cloud/identity"
	"scenario-to-cloud/instance"
	"scenario-to-cloud/investigation"
	"scenario-to-cloud/manageddns"
	"scenario-to-cloud/manifest"
	"scenario-to-cloud/onboarding"
	"scenario-to-cloud/operations"
	"scenario-to-cloud/operationsvc"
	"scenario-to-cloud/performance"
	"scenario-to-cloud/persistence"
	"scenario-to-cloud/qemusvc"
	"scenario-to-cloud/reach"
	bridgereach "scenario-to-cloud/reach/bridge"
	"scenario-to-cloud/reach/sshadapter"
	"scenario-to-cloud/releasesvc"
	"scenario-to-cloud/secrets"
	"scenario-to-cloud/sshidentity"
	"scenario-to-cloud/tasks"
	"scenario-to-cloud/tlsinfo"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"golang.org/x/crypto/ssh"
	_ "modernc.org/sqlite"

	vpspreflight "scenario-to-cloud/vps/preflight"
)

// ServerConfig holds minimal runtime configuration.
type ServerConfig struct {
	Port string
}

// Server wires the HTTP router.
// Fields marked with "// Seam:" are integration points that can be substituted
// for testing. If nil, defaults to the production implementation.
type Server struct {
	config           *ServerConfig
	router           *mux.Router
	db               *database.RoutedDB
	fileRoots        *filerouting.RoutedRoots
	repo             *persistence.Repository
	progressHub      *deployment.Hub
	agentSvc         *agentmanager.AgentService
	investigationSvc *investigation.Service
	taskSvc          *tasks.Service
	historyRecorder  deployment.HistoryRecorder
	orchestrator     *deployment.Orchestrator
	// operations is the durable operation owner (P07): the worker pool,
	// reconciler and wait/cancel contract over cloud_operations.
	operations *operations.Service
	// authz is the management boundary; every route passes through it.
	authz          *authz.Enforcer
	authzInstalled bool
	// testProvider is set only by newTestEnforcer so authorization tests can
	// change the principal between admission and effect.
	testProvider authn.Provider

	// Seam: SSH command execution for the bounded reach adapter (defaults to
	// sshadapter.ExecRunner)
	sshRunner sshadapter.Runner
	// Seam: SCP file transfer for the bounded reach adapter (defaults to
	// sshadapter.ExecSCPRunner)
	scpRunner sshadapter.SCPRunner
	// Seam: Secrets fetching (defaults to secrets.NewClient())
	secretsFetcher secrets.Fetcher
	// Seam: Secrets generation (defaults to secrets.NewGenerator())
	secretsGenerator secrets.GeneratorFunc
	// Seam: DNS services (defaults to dns.NewService(dns.NetResolver{}, dns.WithTimeout(...)))
	dnsService dns.Service
	// Seam: TLS probe service (defaults to tlsinfo.NewService(...))
	tlsService tlsinfo.Service
	// Seam: TLS ALPN runner (defaults to tlsinfo.DefaultALPNRunner)
	tlsALPNRunner tlsinfo.ALPNRunner
	// Seam: asks the public names who answers there (the zero value is ready)
	asker apphealth.Asker
	// Seam: Deployment repository (defaults to persistence.Repository)
	deploymentRepo DeploymentRepository
	// Reach: typed target access selected by the deployment binding.
	reach reach.Reach
	// onboardingHandoff is the owner-issued handoff seam. It is enabled only
	// when the deployment supplies the onboarding service credential; tests and
	// local installs retain the pure-plan fallback until that peer is available.
	onboardingHandoff onboarding.Issuer
	// Compute acquisition is delegated to Compute Manager. This client does not
	// implement a provider lifecycle and persists only the manager-owned ID.
	computeManager      qemusvc.Manager
	resolveStagingOwner func(context.Context, string) (string, error)
	// qemuReadiness configures the read-only host observation endpoint. It does
	// not own or mutate the local-QEMU provider lifecycle.
	qemuReadiness instance.ReadinessOptions
	// publicationDeps are the per-server governance seams (governor, receipt
	// signer, target pointer reader, release resolver); tests substitute fakes.
	publicationDeps *publicationDeps
	// certificationEvidenceOverride is a test seam. Production resolves the
	// evidence directory from the governed repository contract.
	certificationEvidenceOverride string
	healthSchedulerCancel         context.CancelFunc
	healthSchedulerDone           chan struct{}

	// Optional capabilities are constructed once per server. Keeping their
	// state here prevents one server instance (or test fixture) from sharing a
	// repository, closure catalog, or failure with another instance.
	releaseSvc            *releasesvc.Service
	releaseErr            error
	backupSvc             *backup.Service
	backupErr             error
	closureSvc            *closure.Service
	closureErr            error
	healthSvc             *stchealth.Alerter
	edgeListenersOverride func(context.Context, *domain.Deployment, domain.CloudManifest) ([]domain.ClosureListener, map[string]bool, error)
}

// devRoutingMux adapts gorilla/mux's fluent registration API to api-core's
// intentionally tiny mounting interface. Mount is important here: Connect
// RPC handlers own a service-prefix subtree rather than one exact path.
type devRoutingMux struct {
	router *mux.Router
}

func (m devRoutingMux) Handle(pattern string, handler http.Handler) {
	m.router.Handle(pattern, handler)
}

func (m devRoutingMux) Mount(pattern string, handler http.Handler) {
	m.router.PathPrefix(pattern).Handler(handler)
}

// NewServer initializes configuration, database, and routes
func NewServer() (*Server, error) {
	cfg := &ServerConfig{
		Port: requireEnv("API_PORT"),
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		return nil, fmt.Errorf("resolve file storage roots: %w", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)

	// Connect to database
	db, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverPostgres,
		// Test Genie provisions an isolated SQLite lease for routed workflow
		// runs; production traffic remains on PostgreSQL.
		TestDriver: database.DriverSQLite,
	})
	if err != nil {
		return nil, err
	}

	// Initialize repository and schema
	repo := persistence.NewRepository(db)
	// Keep the api-core schema contract active even though this scenario still
	// owns a migration-rich repository schema. This also makes the routed
	// primary/test-pool boundary explicit to storage-health.
	if err := database.EnsureSchemas(context.Background(), db.Primary()); err != nil {
		db.Close()
		return nil, err
	}
	if err := repo.InitSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		if err := database.EnsureSchemas(ctx, pool); err != nil {
			return err
		}
		return repo.InitSchemaOnDialect(ctx, pool, database.DriverSQLite)
	})

	progressHub := deployment.NewHub()

	// Initialize agent-manager integration
	agentEnabled := os.Getenv("AGENT_MANAGER_ENABLED") != "false"
	agentSvc := agentmanager.NewAgentService(agentmanager.AgentServiceConfig{
		ProfileName: getEnvDefault("AGENT_MANAGER_PROFILE_NAME", "scenario-to-cloud-investigator"),
		ProfileKey:  getEnvDefault("AGENT_MANAGER_PROFILE_KEY", "scenario-to-cloud-investigator"),
		Timeout:     30 * time.Second,
		Enabled:     agentEnabled,
	})

	// Initialize agent profile if enabled (non-blocking, log warnings)
	if agentEnabled {
		initCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := agentSvc.Initialize(initCtx, agentmanager.DefaultProfileConfig()); err != nil {
			log.Printf("[agent-manager] Warning: failed to initialize profile: %v", err)
		}
		cancel()
	}

	// Initialize seams with production implementations
	secretsFetcher := secrets.NewClient()
	secretsGenerator := secrets.NewGenerator()
	dnsService := dns.NewService(dns.NetResolver{}, dns.WithTimeout(10*time.Second))
	verifyMode := strings.ToLower(strings.TrimSpace(os.Getenv("TLS_VERIFY_MODE")))
	verifyFull := verifyMode == "full" || verifyMode == "true"
	tlsService := tlsinfo.NewService(
		tlsinfo.WithTimeout(10*time.Second),
		tlsinfo.WithVerify(verifyFull),
	)
	tlsALPNRunner := tlsinfo.DefaultALPNRunner

	authConfig, err := authz.FromEnvironment(os.Getenv)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("management authorization: %w", err)
	}

	capacityOwner := computemanager.New()
	srv := &Server{
		config:           cfg,
		router:           mux.NewRouter(),
		db:               db,
		fileRoots:        fileRoots,
		repo:             repo,
		deploymentRepo:   repo,
		progressHub:      progressHub,
		historyRecorder:  repo,
		agentSvc:         agentSvc,
		investigationSvc: investigation.NewService(repo, agentSvc, progressHub),
		taskSvc:          tasks.NewService(repo, agentSvc, progressHub),
		secretsFetcher:   secretsFetcher,
		secretsGenerator: secretsGenerator,
		dnsService:       dnsService,
		tlsService:       tlsService,
		tlsALPNRunner:    tlsALPNRunner,
		asker:            apphealth.Asker{Timeout: appHealthTimeout, Patience: appHealthPatience},
		computeManager:   capacityOwner,
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("VROOLI_ONBOARDING_HANDOFF_ENABLED")), "true") {
		srv.onboardingHandoff = onboarding.NewClient()
	}
	srv.taskSvc.Website = srv.websiteAnswers
	authConfig.Logger = srv.log
	enforcer, err := authz.New(authConfig, targetResolver{repo: repo})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("management authorization: %w", err)
	}
	srv.authz = enforcer

	// Initialize manifest refresher for rebuild operations. The closure
	// service (P05) is the only dependency source; a failure to build it is a
	// startup error rather than a silent fallback.
	closureSvc, err := newDefaultClosureService()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("closure service: %w", err)
	}
	srv.closureSvc = closureSvc
	releaseSvc, releaseErr := newDefaultReleaseService()
	srv.releaseSvc, srv.releaseErr = releaseSvc, releaseErr
	if releaseSvc != nil {
		releaseSvc.WithClosureTemplate(closureSvc)
	}
	srv.backupSvc, srv.backupErr = srv.newDefaultBackupService()
	detection, detectionSource := stchealth.LoadDetection()
	srv.log("deployment alerting configured", map[string]interface{}{"budgets": detectionSource, "stale_after_seconds": detection.StaleObservationAfterSeconds, "certificate_warning_days": detection.CertificateExpiryWarningDays})
	srv.healthSvc = stchealth.NewAlerter(eventbus.NewDiscoveredClient(context.Background()), detection, srv.log).
		WithStateStore(persistence.NewHealthAlertStateStore(repo.DB()))
	manifestRefresher := deployment.NewManifestRefresher(deployment.ManifestRefresherConfig{
		SecretsFetcher: secretsFetcher,
		Closure:        closureSvc,
		PortsFetcher:   &deployment.DefaultPortsFetcher{},
		Logger:         srv.log,
	})

	// Reach: the deployment's target binding selects the transport. Bridge
	// reach needs an operator token for the Bridge API; without one the
	// bridge path is a typed reach_unavailable, never an SSH fallback. An
	// explicit ssh transport binding is served by the one bounded SSH
	// adapter, whose connection policy resolves the deployment's
	// credential-authority key binding. Every target effect of a plan (verbs
	// and artifact delivery) goes through this router.
	sshRunner := srv.sshRunner
	if sshRunner == nil {
		sshRunner = sshadapter.ExecRunner{}
	}
	scpRunner := srv.scpRunner
	if scpRunner == nil {
		scpRunner = sshadapter.ExecSCPRunner{}
	}
	sshAdapter := &sshadapter.Adapter{Runner: sshRunner, SCP: scpRunner, Config: srv.sshConfigForTarget}
	targetReach := newProductionTargetReach(nil, sshAdapter)
	if token := strings.TrimSpace(os.Getenv("VROOLI_BRIDGE_API_TOKEN")); token != "" {
		// Keep the owner request on the Bridge origin selected by discovery.
		bridgeClient := nodereach.New(nodereach.Config{Token: token, HTTPClient: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}})
		capacityOwner.Bindings = bridgereach.NewBindingReader(bridgeClient)
		targetReach.Bridge = &bridgereach.Adapter{Client: bridgeClient, Artifacts: bridgereach.NewArtifactClient(bridgeClient), Bindings: capacityOwner.Bindings}
	}
	targetReach.LocalQEMU = &computemanager.VerifiedLocalQEMUReach{
		Manager: srv.computeManager,
		SSH:     sshAdapter,
	}
	srv.reach = targetReach

	// Initialize the deployment orchestrator with all dependencies
	srv.orchestrator = deployment.NewOrchestrator(deployment.OrchestratorConfig{
		Repo:              repo,
		ProgressHub:       progressHub,
		Reach:             targetReach,
		ReleaseBuilder:    srv.releaseBuilder(),
		Credentials:       srv.credentialBinder(),
		Backups:           srv.recoveryPointRecorder(),
		ManagedDNS:        manageddns.New(os.Getenv("VROOLI_TUNNEL_MANAGER_URL")),
		SecretsFetcher:    secretsFetcher,
		SecretsGenerator:  secretsGenerator,
		DNSService:        dnsService,
		HistoryRecorder:   repo,
		ManifestRefresher: manifestRefresher,
		Logger:            srv.log,
	})

	// Durable operation owner: the worker pool executes admitted plans
	// through the orchestrator; receipts are read back from the target's
	// native owner before any unknown outcome is replayed. Startup
	// reconciliation reacquires every unowned or expired record.
	opsCfg := operations.DefaultConfig()
	opsCfg.Logger = srv.log
	hostMax, budgetsSource := stchealth.LoadHostConcurrencyLimit()
	repo.SetHostConcurrencyLimit(hostMax)
	srv.log("operation admission bounds configured", map[string]interface{}{"effectful_operations_per_host_max": hostMax, "budgets": budgetsSource})
	srv.operations = operations.NewService(opsCfg, repo, srv.orchestrator, &deployment.ReachTargetReceipts{Reach: targetReach, Repo: repo}, srv.orchestrator)
	srv.operations.Start()
	reconcileCtx, cancelReconcile := context.WithTimeout(context.Background(), 30*time.Second)
	taken, rerr := srv.operations.Reconcile(reconcileCtx)
	cancelReconcile()
	if rerr != nil {
		srv.log("startup operation reconciliation failed", map[string]interface{}{"error": rerr.Error()})
	} else {
		srv.log("startup operation reconciliation complete", map[string]interface{}{"worker_id": srv.operations.WorkerID(), "acquired": len(taken), "operation_ids": taken})
	}

	srv.setupRoutes()
	return srv, nil
}

// newProductionTargetReach installs the explicit-transport adapters a target
// binding may name. A target selects exactly one transport; a transport whose
// adapter or authority is unavailable is a typed reach_unavailable, never a
// fallback to another transport. Compute Manager-owned local-QEMU targets are
// routed separately through LocalQEMU and never reach the generic SSH adapter.
func newProductionTargetReach(bridgeAdapter, sshAdapter reach.Reach) *reach.Router {
	return &reach.Router{Bridge: bridgeAdapter, SSH: sshAdapter}
}

// DOC: docs/reference/api-endpoints.md — complete endpoint reference
func (s *Server) setupRoutes() {
	if s.authz == nil {
		panic("scenario-to-cloud: routes cannot be registered without the authorization boundary")
	}
	if !s.authzInstalled {
		s.router.Use(loggingMiddleware, s.authz.Middleware)
		s.authzInstalled = true
	}
	gate := s.authz.EffectGate
	// Health endpoint at both root (for infrastructure) and /api/v1 (for clients)
	healthHandler := health.Handler(health.Func("database", func(ctx context.Context) error {
		if s.db == nil {
			return fmt.Errorf("database not configured")
		}
		return s.db.PingContext(ctx)
	}))
	s.router.HandleFunc("/health", healthHandler).Methods("GET")

	api := s.router.PathPrefix("/api/v1").Subrouter()
	api.HandleFunc("/health", healthHandler).Methods("GET")
	api.HandleFunc("/authz/matrix", authz.MatrixHandler()).Methods("GET")
	api.HandleFunc("/scenarios", s.handleListScenarios).Methods("GET")
	api.HandleFunc("/scenarios/{id}/ports", s.handleScenarioPorts).Methods("GET")
	api.HandleFunc("/scenarios/{id}/dependencies", s.handleScenarioDependencies).Methods("GET")
	api.HandleFunc("/validate/reachability", s.handleReachabilityCheck).Methods("POST")
	api.HandleFunc("/manifest/schema", s.handleManifestSchema).Methods("GET")
	api.HandleFunc("/manifest/template", s.handleManifestTemplate).Methods("GET")
	api.HandleFunc("/manifest/init", s.handleManifestInit).Methods("POST")
	api.HandleFunc("/manifest/doctor", s.handleManifestDoctor).Methods("POST")
	api.HandleFunc("/manifest/fix", s.handleManifestFix).Methods("POST")
	api.HandleFunc("/manifest/validate", s.handleManifestValidate).Methods("POST")
	api.HandleFunc("/bundle/build", s.handleBundleBuild).Methods("POST")
	api.HandleFunc("/bundles", bundle.HandleListBundles()).Methods("GET")
	api.HandleFunc("/bundles/stats", bundle.HandleBundleStats()).Methods("GET")
	api.HandleFunc("/bundles/cleanup", gate(authz.EffectHost, bundle.HandleBundleCleanup())).Methods("POST")
	api.HandleFunc("/bundles/{sha256}", gate(authz.EffectHost, bundle.HandleDeleteBundle())).Methods("DELETE")

	// Deployment-scoped VPS bundle cache (recommended, selector-first via deployment resolve).
	api.HandleFunc("/deployments/{id}/bundles/vps", s.handleListDeploymentVPSBundles).Methods("GET")
	api.HandleFunc("/deployments/{id}/bundles/vps/gc", gate(authz.EffectHost, s.handleGCDeploymentVPSBundles)).Methods("POST")
	api.HandleFunc("/preflight", vpspreflight.HandlePreflight(vpspreflight.HandlerDeps{
		Reach:             s.targetReach(),
		DNSService:        s.dnsService,
		ValidateManifest:  manifest.ValidateAndNormalize,
		HasBlockingIssues: manifest.HasBlockingIssues,
	})).Methods("POST")
	api.HandleFunc("/preflight/requirements", vpspreflight.HandleRequirements()).Methods("GET")
	api.HandleFunc("/preflight/capacity", s.handleCapacityReview).Methods("GET")
	api.HandleFunc("/secrets/{scenario}", secrets.HandleGetSecrets(s.secretsFetcher)).Methods("GET")
	api.HandleFunc("/vps/setup/plan", s.handleVPSSetupPlan).Methods("POST")
	api.HandleFunc("/vps/setup/apply", gate(authz.EffectHost, s.handleVPSSetupApply)).Methods("POST")
	api.HandleFunc("/vps/deploy/plan", s.handleVPSDeployPlan).Methods("POST")
	api.HandleFunc("/vps/deploy/apply", gate(authz.EffectWorkloadMutation, s.handleVPSDeployApply)).Methods("POST")
	api.HandleFunc("/vps/inspect/plan", s.handleVPSInspectPlan).Methods("POST")
	api.HandleFunc("/vps/inspect/apply", s.handleVPSInspectApply).Methods("POST")
	api.HandleFunc("/instances/readiness", s.handleInstanceReadiness).Methods("GET")

	// Deployment management. The selector route is registered before the
	// {id} route so "resolve" is never read as a deployment id.
	api.HandleFunc("/deployments/resolve", s.handleResolveDeployment).Methods("GET")
	api.HandleFunc("/deployments", s.handleListDeployments).Methods("GET")
	api.HandleFunc("/deployments", s.handleCreateDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}", s.handleGetDeployment).Methods("GET")
	api.HandleFunc("/deployments/{id}/receipt", s.handleGetDeploymentReceipt).Methods("GET")
	api.HandleFunc("/deployments/{id}/recovery", s.handleRecoverDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}/recovery/{operation_id}", s.handleGetCloudRecoveryOperation).Methods("GET")
	api.HandleFunc("/deployments/{id}", s.handleDeleteDeployment).Methods("DELETE")
	api.HandleFunc("/deployments/{id}/execute", s.handleExecuteDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}/progress", s.handleDeploymentProgress).Methods("GET")
	api.HandleFunc("/deployments/{id}/inspect", s.handleInspectDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}/stop", s.handleStopDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}/start", s.handleStartDeployment).Methods("POST")

	// Live state inspection (Ground Truth Redesign - Phase 1)
	api.HandleFunc("/deployments/{id}/live-state", s.handleGetLiveState).Methods("GET")
	api.HandleFunc("/deployments/{id}/metrics-debug", s.handleGetMetricsDebug).Methods("GET")
	api.HandleFunc("/deployments/{id}/files", s.handleGetFiles).Methods("GET")
	api.HandleFunc("/deployments/{id}/files/content", s.handleGetFileContent).Methods("GET")
	api.HandleFunc("/deployments/{id}/drift", s.handleGetDrift).Methods("GET")
	api.HandleFunc("/deployments/{id}/health", s.handleGetDeploymentHealth).Methods("GET")
	api.HandleFunc("/deployments/{id}/actions/kill", gate(authz.EffectHost, s.handleKillProcess)).Methods("POST")
	api.HandleFunc("/deployments/{id}/actions/restart", gate(authz.EffectHost, s.handleRestartProcess)).Methods("POST")
	api.HandleFunc("/deployments/{id}/actions/process", gate(authz.EffectHost, s.handleProcessControl)).Methods("POST")
	api.HandleFunc("/deployments/{id}/actions/vps", gate(authz.EffectHost, s.handleVPSAction)).Methods("POST")

	// History & Logs (Ground Truth Redesign - Phase 7)
	api.HandleFunc("/deployments/{id}/history", s.handleGetHistory).Methods("GET")
	api.HandleFunc("/deployments/{id}/history", s.handleAddHistoryEvent).Methods("POST")
	api.HandleFunc("/deployments/{id}/logs", s.handleGetLogs).Methods("GET")

	// VPS Secrets Management (Post-deployment secret CRUD)
	secretsMgmtDeps := secrets.ManagementDeps{Repo: s.repo, Reach: s.targetReach()}
	api.HandleFunc("/deployments/{id}/secrets", gate(authz.EffectSecret, secrets.HandleListVPSSecrets(secretsMgmtDeps))).Methods("GET")
	api.HandleFunc("/deployments/{id}/secrets", gate(authz.EffectSecret, secrets.HandleCreateVPSSecret(secretsMgmtDeps))).Methods("POST")
	api.HandleFunc("/deployments/{id}/secrets/{key}", gate(authz.EffectSecret, secrets.HandleGetVPSSecret(secretsMgmtDeps))).Methods("GET")
	api.HandleFunc("/deployments/{id}/secrets/{key}", gate(authz.EffectSecret, secrets.HandleUpdateVPSSecret(secretsMgmtDeps))).Methods("PUT")
	api.HandleFunc("/deployments/{id}/secrets/{key}", gate(authz.EffectSecret, secrets.HandleDeleteVPSSecret(secretsMgmtDeps))).Methods("DELETE")

	// Expected Secrets (secrets defined in scenario's service.json)
	api.HandleFunc("/deployments/{id}/expected-secrets", s.handleGetExpectedSecrets).Methods("GET")

	// Terminal (Ground Truth Redesign - Phase 8)
	api.HandleFunc("/deployments/{id}/terminal", s.handleTerminalWebSocket).Methods("GET")

	// Edge/TLS Management (Ground Truth Redesign - Enhancement)
	api.HandleFunc("/deployments/{id}/edge/dns-check", s.handleDNSCheck).Methods("GET")
	api.HandleFunc("/deployments/{id}/edge/dns-records", s.handleDNSRecords).Methods("GET")
	api.HandleFunc("/deployments/{id}/edge/caddy", gate(authz.EffectHost, s.handleCaddyControl)).Methods("POST")
	api.HandleFunc("/deployments/{id}/edge/tls", s.handleTLSInfo).Methods("GET")
	api.HandleFunc("/deployments/{id}/edge/tls/renew", gate(authz.EffectHost, s.handleTLSRenew)).Methods("POST")

	// Documentation
	api.HandleFunc("/docs/manifest", s.handleGetDocsManifest).Methods("GET")
	api.HandleFunc("/docs/content", s.handleGetDocContent).Methods("GET")

	// Preflight fix actions: every one is an owner operation through the
	// bounded reach adapter (privilege broker actions, lifecycle stops,
	// observation programs). Host key custody is the credential binding's
	// and enrollment is vrooli-bridge onboard; there is no /ssh surface.
	api.HandleFunc("/preflight/fix/firewall", gate(authz.EffectHost, vpspreflight.HandleOpenFirewallPorts(s.adHocReach))).Methods("POST")
	api.HandleFunc("/preflight/fix/stop-processes", gate(authz.EffectHost, vpspreflight.HandleStopScenarioProcesses(s.adHocReach))).Methods("POST")

	// Investigation endpoints (agent-manager integration) - legacy, kept for backward compatibility
	api.HandleFunc("/deployments/{id}/investigate", s.handleInvestigateDeployment).Methods("POST")
	api.HandleFunc("/deployments/{id}/investigations", s.handleListInvestigations).Methods("GET")
	api.HandleFunc("/deployments/{id}/investigations/{invId}", s.handleGetInvestigation).Methods("GET")
	api.HandleFunc("/deployments/{id}/investigations/{invId}/stop", s.handleStopInvestigation).Methods("POST")
	api.HandleFunc("/deployments/{id}/investigations/{invId}/apply-fixes", gate(authz.EffectHost, s.handleApplyFixes)).Methods("POST")
	api.HandleFunc("/agent-manager/status", s.handleCheckAgentManagerStatus).Methods("GET")

	// New unified task endpoints
	s.registerTaskRoutes(api)

	// Dependency closure (P05) and typed health (P16).
	s.registerClosureRoutes(api)
	s.registerHealthRoutes(api)
	s.registerReleaseRoutes(api)
	s.registerCredentialRoutes(api)
	s.registerEdgeRoutes(api)
	s.registerBackupRoutes(api)
	s.registerCertificationRoutes(api)
	// Evidence, exact review binding and governed publication (P17).
	s.registerPublicationRoutes(api)

	// Executable plans (P06): REST preview/apply plus the Connect PlansService.
	s.registerPlanRoutes(api)
	if s.repo != nil {
		path, handler := s.PlansService().Handler()
		s.router.PathPrefix(path).Handler(handler)
	}
	path, handler := qemusvc.New(s.computeManager, s.resolveOperatorQEMUPublicKey).Handler()
	s.router.PathPrefix(path).Handler(handler)

	// Durable operations (P07): REST wait/status/cancel plus the Connect
	// OperationsService.
	s.registerOperationRoutes(api)
	s.registerReconcileRoutes(api)
	if s.repo != nil {
		path, handler := operationsvc.New(s.operations, s.repo, s.authz).Handler()
		s.router.PathPrefix(path).Handler(handler)
	}

	// Typed DeploymentsService (Connect) beside the REST routes. Later phases
	// migrate the remaining slices onto generated contracts.
	if s.repo != nil {
		path, handler := deploymentsvc.New(s.repo, s.createDeploymentForConnect, s).WithUpdatePreview(s).WithUpdateApply(s).WithPerformance(s.repo).Handler()
		s.router.PathPrefix(path).Handler(handler)
	}

	// Deployment performance measures (deployment.duration, deployment.downtime,
	// deployment.summary) served through the measures-go registry at /measures,
	// the conventional mount the measures-health probe and the search-hub
	// execution proxy execute against. The compute funcs share one query path
	// with the DeploymentsService performance RPCs.
	if s.repo != nil {
		if reg, err := performance.NewRegistry(s.repo, time.Now); err != nil {
			s.log("failed to build deployment performance measures", map[string]interface{}{"error": err.Error()})
		} else {
			s.router.PathPrefix("/measures").Handler(reg.Handler())
		}
	}
}

// Router returns the HTTP handler for use with server.Run
func (s *Server) Router() http.Handler {
	rootMux := http.NewServeMux()
	// Test-genie uses leased shadow database and file roots in development. The
	// registration is deliberately dev-only inside api-core and is never
	// exposed in production.
	if s.db != nil && s.fileRoots != nil {
		devrouting.RegisterWithFileRoots(rootMux, s.db, s.fileRoots)
	}
	rootMux.Handle("/", s.router)
	return apihttp.TestModeMiddleware(handlers.RecoveryHandler()(securityHeadersMiddleware(rootMux)))
}

// scenarioStorageRoots resolves the scenario-owned filesystem classes once at
// startup. Request-scoped writers select a class through fileRootPath so a
// leased test request cannot fall back to the live tree.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("scenario-to-cloud")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve scenario storage namespace: %w", err)
	}
	return storage.EnsureAllDirs(resolver, storage.Options{ScenarioID: scenarioID}, 0o755)
}

func fileRootPath(ctx context.Context, roots *filerouting.RoutedRoots, class storage.Class, rel string) (string, error) {
	// RoutedRoots.Pick(ctx, class) is the request-scoped file isolation seam.
	root, err := roots.Pick(ctx, class)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, rel), nil
}

// securityHeadersMiddleware centralizes the baseline browser boundary for
// every API response. HSTS is included because the API is also deployed
// behind the HTTPS edge; local development remains functional because this
// header is only honored by browsers after a secure response.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) log(msg string, fields map[string]interface{}) {
	if len(fields) == 0 {
		log.Println(msg)
		return
	}
	log.Printf("%s | %v", msg, fields)
}

func requireEnv(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		log.Fatalf("environment variable %s is required. Run the scenario via 'vrooli scenario run <name>' so lifecycle exports it.", key)
	}
	return value
}

func getEnvDefault(key, defaultValue string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return defaultValue
	}
	return value
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "scenario-to-cloud",
	}) {
		return // Process was re-exec'd after rebuild
	}
	eventpublishing.Register()

	srv, err := NewServer()
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}
	srv.healthSchedulerCancel = startProductionHealthScheduler(srv)

	// P0: some VPS operations (setup/deploy) can take several minutes; keep the server-side
	// response path alive rather than forcing async during early iterations.
	authConfig := srv.authz.Config().Authn
	if err := server.Run(server.Config{
		Handler:        srv.Router(),
		Authentication: &authConfig,
		WriteTimeout:   35 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			if srv.healthSchedulerCancel != nil {
				srv.healthSchedulerCancel()
			}
			if srv.healthSchedulerDone != nil {
				select {
				case <-srv.healthSchedulerDone:
				case <-ctx.Done():
				}
			}
			if srv.db != nil {
				return srv.db.Close()
			}
			return nil
		},
	}); err != nil {
		log.Fatalf("server stopped with error: %v", err)
	}
}

// startProductionHealthScheduler observes deployed production targets by
// default. An operator can disable it in an isolated control-plane instance;
// the same typed health producer and transition alerter serve scheduled and
// interactive observations.
func startProductionHealthScheduler(srv *Server) context.CancelFunc {
	if srv == nil || srv.repo == nil || strings.EqualFold(strings.TrimSpace(os.Getenv("SCENARIO_TO_CLOUD_HEALTH_SCHEDULE_ENABLED")), "false") {
		return nil
	}
	interval := 60 * time.Second
	if raw := strings.TrimSpace(os.Getenv("SCENARIO_TO_CLOUD_HEALTH_SCHEDULE_INTERVAL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= time.Second {
			interval = parsed
		} else {
			slog.Warn("invalid health observation schedule interval; using default", "value", raw, "default", interval)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv.healthSchedulerDone = make(chan struct{})
	scheduler := stchealth.Scheduler{
		Interval: interval,
		Logger:   slog.Default(),
		Targets: func(ctx context.Context) ([]string, error) {
			environment := "production"
			status := domain.StatusDeployed
			deployments, err := srv.repo.ListDeployments(ctx, domain.ListFilter{Environment: &environment, Status: &status})
			if err != nil {
				return nil, err
			}
			ids := make([]string, 0, len(deployments))
			for _, deployment := range deployments {
				if deployment != nil {
					ids = append(ids, deployment.ID)
				}
			}
			return ids, nil
		},
		Observe: srv.Observe,
	}
	go func() {
		defer close(srv.healthSchedulerDone)
		scheduler.Run(ctx)
	}()
	slog.Info("production health observation schedule started", "interval", interval)
	return cancel
}

// targetResolver adapts the deployment repository to the authorization
// boundary. It hands back identity only (id, environment, target key); the
// locator never reaches a refused caller.
type targetResolver struct {
	repo DeploymentRepository
}

func (t targetResolver) ResolveTarget(ctx context.Context, id string) (authz.Target, bool, error) {
	if t.repo == nil {
		return authz.Target{}, false, fmt.Errorf("deployment repository not configured")
	}
	dep, err := t.repo.GetDeployment(ctx, id)
	if err != nil {
		return authz.Target{}, false, err
	}
	if dep == nil {
		return authz.Target{}, false, nil
	}
	return authz.Target{DeploymentID: dep.ID, Environment: dep.Environment, Key: dep.Target.Key()}, true, nil
}

// sshConfigForTarget resolves the SSH connection for an ssh-bound target:
// the locator from the binding, and the key file from the credential binding
// vrooli/scenario-to-cloud:ssh-key of the deployment bound to that host. No
// key bytes are read here; a target without a binding is reached with the
// operator's ambient identity (agent, default identity files).
func (s *Server) sshConfigForTarget(ctx context.Context, target identity.TargetRef) (sshadapter.ConnectionConfig, error) {
	if strings.TrimSpace(target.Locator.Host) == "" {
		return sshadapter.ConnectionConfig{}, fmt.Errorf("target binding has no host locator")
	}
	keyPath := ""
	if s.repo != nil {
		if strings.TrimSpace(target.ComputeManagerID) != "" {
			deployment, err := s.repo.GetDeploymentByComputeManagerID(ctx, target.ComputeManagerID)
			if err != nil {
				return sshadapter.ConnectionConfig{}, err
			}
			if deployment == nil {
				return sshadapter.ConnectionConfig{}, fmt.Errorf("no deployment is bound to Compute Manager instance %s", target.ComputeManagerID)
			}
			keyPath, err = credentials.ResolveSSHKeyPath(ctx, s.repo, deployment.ID)
			if err != nil {
				return sshadapter.ConnectionConfig{}, err
			}
			if strings.TrimSpace(keyPath) == "" {
				return sshadapter.ConnectionConfig{}, fmt.Errorf("Compute Manager QEMU deployment has no credential-authority SSH key binding")
			}
			return sshadapter.NewConfig(target.Locator.Host, target.Locator.Port, target.Locator.User, keyPath), nil
		}
		refs, err := s.repo.ResolveDeployments(ctx, identity.Selector{Host: target.Locator.Host})
		if err != nil {
			return sshadapter.ConnectionConfig{}, err
		}
		for _, ref := range refs {
			bound, err := credentials.ResolveSSHKeyPath(ctx, s.repo, ref.ID)
			if err != nil {
				return sshadapter.ConnectionConfig{}, err
			}
			if bound != "" {
				keyPath = bound
				break
			}
		}
	}
	return sshadapter.NewConfig(target.Locator.Host, target.Locator.Port, target.Locator.User, keyPath), nil
}

// resolveOperatorQEMUPublicKey derives only the public half of the operator's
// configured SSH identity. Credential Authority retains the private-key path;
// only the adjacent .pub contents cross into Compute Manager's guest bootstrap.
// This is the identity Scenario-to-Cloud later uses for its verified direct SSH
// reach to a local-QEMU target. Bridge's onboarding key serves Bridge-owned
// onboarding and is not a substitute for that direct SSH identity.
func (s *Server) resolveOperatorQEMUPublicKey(context.Context) (string, error) {
	authority, err := operatorCredentialAuthority()
	if err != nil {
		return "", fmt.Errorf("credential authority is unavailable")
	}
	keyPath, err := resolveOperatorSSHKeyPath(authority)
	if err != nil || strings.TrimSpace(keyPath) == "" {
		return "", fmt.Errorf("operator SSH key is not configured through credential authority")
	}
	publicKey, _, err := sshidentity.ReadPublicKeyAndFingerprint(keyPath)
	if err != nil || strings.TrimSpace(publicKey) == "" {
		return "", fmt.Errorf("operator SSH public key is unavailable from its configured key file")
	}
	publicKey = strings.TrimSpace(publicKey)
	parsedKey, _, _, rest, parseErr := ssh.ParseAuthorizedKey([]byte(publicKey))
	if parseErr != nil || parsedKey == nil || strings.TrimSpace(string(rest)) != "" {
		return "", fmt.Errorf("configured SSH identity has no valid public-key sidecar")
	}
	return publicKey, nil
}
