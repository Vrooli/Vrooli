package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	osexec "os/exec"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	gorillahandlers "github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	_ "modernc.org/sqlite"

	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/preflight"
	apicoreserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"

	"workspace-sandbox/internal/audit"
	"workspace-sandbox/internal/blobstore"
	"workspace-sandbox/internal/config"
	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/fsmount"
	"workspace-sandbox/internal/gc"
	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/lifecyclecontrol"
	"workspace-sandbox/internal/logging"
	"workspace-sandbox/internal/metrics"
	"workspace-sandbox/internal/namespace"
	"workspace-sandbox/internal/policy"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/repository"
	"workspace-sandbox/internal/runtime"
	"workspace-sandbox/internal/sandbox"
	"workspace-sandbox/internal/server"

	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"

	"github.com/vrooli/api-core/schedule"
)

// Server wires the HTTP router, database, and services.
type Server struct {
	config              config.Config
	db                  *sql.DB
	pools               *database.RoutedDB
	router              *mux.Router
	driver              driver.Driver
	handlers            *handlers.Handlers
	logger              *logging.Logger
	clock               schedule.Clock   // Wall-clock seam (Round 4 Phase 2). Threads through middleware.
	processTracker      *process.Tracker // OT-P0-008: Process/Session Tracking
	gcService           *gc.Service      // OT-P1-003: GC/Prune Operations
	lifecycleRecon      *sandbox.Runner
	metricsCollector    *metrics.Collector // OT-P1-008: Metrics/Observability
	lifecycleControl    *lifecyclecontrol.Server
	lifecycleControlDir string
}

// NewServer initializes configuration, database, and routes.
func NewServer() (*Server, error) {
	// Load unified configuration from environment
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return nil, fmt.Errorf("failed to load configuration: %w", err)
	}

	// Wall-clock seam (Round 4 Phase 2). Production wires
	// schedule.System() once and threads it through every constructor that
	// needs time. Tests construct equivalents with a FakeClock.
	clk := schedule.System()

	// Process exec seam (Round 4 Phase 7). OSExecStarter wraps os/exec
	// for every external-command invocation in driver, namespace,
	// fsmount, diff, policy hooks, and interactive handlers.
	starter := process.NewOSExecStarter()

	// Mount seam (Round 4 Phase 7). SystemMounter wraps syscall.Mount /
	// syscall.Unmount and the fuse-overlayfs subprocess; it depends on
	// starter for binary lookups and userspace fallbacks.
	mounter := fsmount.NewSystemMounter(starter)

	// driverDeps bundles the three seam dependencies every driver
	// constructor needs. Pass-through for SelectDriver, NewDriverFor,
	// and SwitchDriver so downstream code never sees raw nils.
	driverDeps := driver.Deps{Clock: clk, Mounter: mounter, Starter: starter}

	// Resolve the embedded SQLite database path through the authoritative
	// api-core/storage contract. Application-level path overrides are not
	// accepted, so every process uses the same service-owned location.
	dsn, err := resolveSQLiteDSN()
	if err != nil {
		return nil, fmt.Errorf("failed to resolve SQLite path: %w", err)
	}
	pools, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		DSN:          dsn,
		MaxOpenConns: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// SQLite serializes writes; cap the pool to a single connection so the
	// pragmas applied by the DSN govern every transaction.
	db := pools.Primary()
	pools.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error { return repository.EnsureSchema(ctx, pool, clk) })

	// EnsureSchema owns startup DDL: apply the embedded schema, run legacy
	// migrations, reconcile declared additive columns through api-core, and
	// stamp the version. Existing data is preserved; a database newer than
	// this binary is rejected before additive reconciliation.
	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		return nil, fmt.Errorf("failed to ensure schema: %w", err)
	}

	// Initialize driver with automatic selection and fallback
	// Respects saved preference if available, otherwise:
	// Priority: native overlayfs (in user namespace) > fuse-overlayfs > copy driver
	driverCfg := driver.Config{
		BaseDir:            cfg.Driver.BaseDir,
		HomeOverlayBaseDir: cfg.Driver.HomeOverlayBaseDir,
		MaxSandboxes:       cfg.Limits.MaxSandboxes,
		MaxSizeMB:          cfg.Limits.MaxSandboxSizeMB,
	}
	initialDriver, selectionReport, err := driver.SelectDriverWithPreference(context.Background(), driverCfg, driverDeps)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize driver: %w", err)
	}
	driver.LogSelectionReport(selectionReport)
	// Boot-time self-check: kernel overlayfs requires the launcher to place
	// the API inside a user namespace before main runs. Without that launch
	// shape, Mount() would fail at runtime; failing fatally at boot makes the
	// deployment-shape contract explicit.
	if initialDriver.ID() == driver.DriverOverlayfsUserNS && !driver.InUserNamespace() {
		log.Fatalf("driver overlayfs-userns selected but API is not running inside a user namespace; start through workspace-sandbox-launcher and ensure the workspace_sandbox_userns safeguard is satisfied")
	}
	// Hold the driver in an atomic.Pointer-backed slot so /api/v1/driver/select
	// can hot-swap without locking every Driver() call.
	driverSlot := driver.NewSlot(initialDriver)
	log.Printf("driver selected | id=%s version=%s", initialDriver.ID(), initialDriver.Version())

	// Initialize policies
	attributionPolicy, err := policy.NewDefaultAttributionPolicy(cfg.Policy)
	if err != nil {
		return nil, fmt.Errorf("failed to create attribution policy: %w", err)
	}

	// Initialize validation policy [OT-P1-005]
	// If validation hooks are configured, use HookValidationPolicy
	var validationPolicy policy.ValidationPolicy
	if len(cfg.Policy.ValidationHooks) > 0 {
		hooks := make([]policy.ValidationHook, len(cfg.Policy.ValidationHooks))
		for i, h := range cfg.Policy.ValidationHooks {
			hooks[i] = policy.ValidationHook{
				Name:        h.Name,
				Description: h.Description,
				Command:     h.Command,
				Args:        h.Args,
				Required:    h.Required,
			}
		}
		validationPolicy = policy.NewHookValidationPolicy(starter, hooks,
			policy.WithGlobalTimeout(cfg.Policy.ValidationTimeout),
		)
		log.Printf("validation hooks enabled | hooks=%d timeout=%v", len(hooks), cfg.Policy.ValidationTimeout)
	} else {
		validationPolicy = policy.NewNoOpValidationPolicy()
	}

	// Initialize teardown policy
	// If teardown hooks are configured, use HookTeardownPolicy to run
	// pre-teardown hooks before sandbox unmount/delete. This allows external
	// systems to evacuate processes from the sandbox's merged directory.
	var teardownPolicy policy.TeardownPolicy
	if len(cfg.Policy.TeardownHooks) > 0 {
		hooks := make([]policy.TeardownHook, len(cfg.Policy.TeardownHooks))
		for i, h := range cfg.Policy.TeardownHooks {
			hooks[i] = policy.TeardownHook{
				Name:        h.Name,
				Description: h.Description,
				Command:     h.Command,
				Args:        h.Args,
				Timeout:     h.Timeout,
			}
		}
		teardownPolicy = policy.NewHookTeardownPolicy(starter, hooks,
			policy.WithTeardownGlobalTimeout(cfg.Policy.TeardownTimeout),
		)
		log.Printf("teardown hooks enabled | hooks=%d timeout=%v", len(hooks), cfg.Policy.TeardownTimeout)
	} else {
		teardownPolicy = policy.NewNoOpTeardownPolicy()
	}

	// Initialize repository and service
	repo := repository.NewSandboxRepository(db, clk)
	archiveRepo := repository.NewArchiveRepository(db, clk)

	// Diff-archive blob store. Resolves under api-core/storage's
	// ClassData root, sharing the same data tree as the SQLite database
	// so archive metadata + content travel together for backup/restore.
	blobsResolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create blobstore resolver: %w", err)
	}
	blobs, err := blobstore.New(blobsResolver)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize blobstore: %w", err)
	}

	// Audit emitter — single seam for sandbox audit-log writes (Round
	// 4 Phase 6). Wraps repo.LogAuditEvent and stamps EventTime via the
	// shared clock so reconcilers, GC, and the Service all share a
	// deterministic timestamp source.
	auditEmitter := audit.NewRepoEmitter(repo.LogAuditEvent, clk)
	svcCfg := sandbox.ServiceConfig{
		DefaultProjectRoot:            cfg.Driver.ProjectRoot,
		MaxSandboxes:                  cfg.Limits.MaxSandboxes,
		DefaultTTL:                    cfg.Lifecycle.DefaultTTL,
		DefaultNoLock:                 cfg.Policy.DefaultNoLock,
		AgentManagerURL:               cfg.Integration.AgentManagerURL,
		AgentManagerSyncEnabled:       cfg.Integration.AgentManagerSyncEnabled,
		AgentManagerSyncTimeout:       cfg.Integration.AgentManagerSyncTimeout,
		CommitResolutionBatchLimit:    cfg.Lifecycle.CommitResolutionBatchLimit,
		CommitResolutionHorizon:       cfg.Lifecycle.CommitResolutionHorizon,
		UnresolvedProvenanceRetention: cfg.Lifecycle.UnresolvedProvenanceRetention,
	}
	// Metrics collector is constructed here so the Service can record
	// daemon-reaped events via WithMetrics; handlers reuse the same
	// instance below, exposing it on /metrics.
	metricsCollector := metrics.NewCollector()
	processTracker := process.NewTrackerWithConfig(process.TrackerConfig{
		GracePeriod: cfg.Lifecycle.ProcessGracePeriod,
		KillWait:    cfg.Lifecycle.ProcessKillWait,
	}, clk)
	disposableScenarioManager := handlers.NewDisposableScenarioManager(repository.NewDisposableScenarioStore(db, clk), starter)
	if _, err := disposableScenarioManager.ReconcileAfterRestart(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("reconcile disposable scenario state after API restart: %w", err)
	}

	svc := sandbox.NewService(repo, driverSlot, svcCfg, clk, auditEmitter, starter,
		sandbox.WithAttributionPolicy(attributionPolicy),
		sandbox.WithValidationPolicy(validationPolicy),
		sandbox.WithTeardownPolicy(teardownPolicy),
		sandbox.WithMetrics(metricsCollector),
		sandbox.WithArchive(archiveRepo, blobs),
		sandbox.WithProcessDrainer(processTracker),
		sandbox.WithDisposableScenarioTeardown(disposableScenarioManager.StopSandbox),
	)
	healCfg := sandbox.HealConfig{
		IdleGracePeriod:        cfg.Lifecycle.AutoHealIdleGrace,
		MaxConsecutiveFailures: cfg.Lifecycle.AutoHealMaxRetries,
		BaseBackoff:            cfg.Lifecycle.AutoHealBaseBackoff,
	}

	// Diff-archive retention store. Seeds from the env-derived defaults
	// so first-boot retention matches Default()/LoadFromEnv; subsequent
	// runtime PUTs to /config/retention persist to a JSON file under
	// ClassConfig that takes over as the source of truth on next boot.
	retentionStore, err := config.NewFileRetentionStore(cfg.Retention)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize retention store: %w", err)
	}
	retentionProvider := func() sandbox.RetentionPolicy {
		rc := retentionStore.Get()
		return sandbox.RetentionPolicy{
			MaxArchiveAgeDays:     rc.MaxArchiveAgeDays,
			MaxArchiveSizeBytes:   rc.MaxArchiveSizeBytes,
			MaxArchivesPerProject: rc.MaxArchivesPerProject,
		}
	}

	lifecycleRecon := sandbox.DefaultRunner(svc, cfg.Lifecycle.GCInterval, cfg.Lifecycle.ManualReviewTTL, cfg.Lifecycle.CommitReconcileInterval, healCfg, retentionProvider)

	// Initialize process logger (Phase 2)
	processLogger := process.NewLogger(process.DefaultLogConfig(cfg.Driver.BaseDir), clk)

	// Initialize profile store for isolation profiles.
	scenarioDir, err := resolveWorkspaceSandboxScenarioDir()
	if err != nil {
		return nil, err
	}
	profileStore, err := config.NewFileProfileStore(scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize profile store: %w", err)
	}

	// Behavior is loaded from <scenarioDir>/.vrooli/config.json's `behavior`
	// key. Missing file or missing key resolves to DefaultBehavior() — the
	// runtime evaluator falls back to its hardcoded messages in that case.
	// A malformed config is a startup error so the operator sees it loudly.
	behavior, err := config.LoadBehavior(scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("failed to load behavior config: %w", err)
	}
	// Snapshot the profile registry once at startup so the request-path
	// resolver is detached from the underlying file (Round 4 Phase 9).
	// Admin Save/Delete handlers refresh the snapshot via
	// Handlers.RefreshProfileSnapshot — file-system mutations to
	// profiles.json are intentionally ignored after boot.
	profileSnapshot, err := runtime.LoadProfiles(profileStore)
	if err != nil {
		return nil, fmt.Errorf("failed to load profile snapshot: %w", err)
	}

	// Initialize GC service (OT-P1-003)
	gcCfg := gc.Config{
		DefaultMaxAge:        cfg.Lifecycle.DefaultTTL,
		DefaultIdleTimeout:   cfg.Lifecycle.IdleTimeout,
		DefaultTerminalDelay: cfg.Lifecycle.TerminalCleanupDelay,
		DefaultLimit:         100,
		MaxTotalSizeBytes:    cfg.Limits.MaxTotalSizeMB * 1024 * 1024,
	}
	gcService := gc.NewService(repo, driverSlot, gcCfg, clk, auditEmitter)

	// Check if we're in a user namespace via /proc/self/uid_map.
	// driver.InUserNamespace is the canonical probe; it agrees with the
	// boot-time self-check above so the handlers and the driver layer
	// see the same answer.
	inUserNS := driver.InUserNamespace()

	// Create handlers with injected dependencies
	h := &handlers.Handlers{
		ProviderIncarnationID:     uuid.NewString(),
		Service:                   svc,
		CompanionStore:            repo,
		DisposableScenarioManager: disposableScenarioManager,
		DriverSlot:                driverSlot,
		DB:                        db,
		Config:                    cfg,
		Behavior:                  behavior,
		StatsGetter:               repo, // Repository implements StatsGetter
		ProcessTracker:            processTracker,
		ProcessLogger:             processLogger,
		GCService:                 gcService,
		ProfileStore:              profileStore,
		InUserNamespace:           inUserNS,
		Reconcilers:               lifecycleRecon,
		RetentionStore:            retentionStore,
		Clock:                     clk,
		Mounter:                   mounter,
		Starter:                   starter,
	}
	if vrooliPath, pathErr := osexec.LookPath("vrooli"); pathErr == nil {
		h.CompanionServices = handlers.N8NCompanionServiceRouter{
			Postgres:   handlers.N8NCompanionServiceProvider{Owner: handlers.N8NCompanionCLI{Binary: vrooliPath}},
			HTTPMock:   handlers.N8NHTTPMockServiceProvider{Owner: handlers.N8NHTTPMockCLI{Binary: vrooliPath}},
			VirtualAPI: handlers.N8NVirtualAPIServiceProvider{Owner: handlers.N8NVirtualAPICLI{N8NHTTPMockCLI: handlers.N8NHTTPMockCLI{Binary: vrooliPath}}},
		}
	}
	if err := h.ConfigureLifecycle(context.Background(), repo, "workspace-sandbox", "workspace-sandbox", h.ProviderIncarnationID); err != nil {
		return nil, fmt.Errorf("failed to initialize lifecycle fence: %w", err)
	}
	h.SetProfileSnapshot(profileSnapshot)

	// Initialize structured logger
	logger := logging.New("workspace-sandbox-api", logging.WithClock(clk))

	srv := &Server{
		config:           cfg,
		db:               db,
		pools:            pools,
		router:           mux.NewRouter(),
		driver:           driverSlot,
		handlers:         h,
		logger:           logger,
		clock:            clk,
		processTracker:   processTracker,
		gcService:        gcService,
		lifecycleRecon:   lifecycleRecon,
		metricsCollector: metricsCollector,
	}

	srv.setupRoutes()
	controlDir, err := lifecycleControlDirectory()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create private lifecycle control directory: %w", err)
	}
	if err := os.Chmod(controlDir, 0700); err != nil {
		_ = os.RemoveAll(controlDir)
		_ = db.Close()
		return nil, err
	}
	controlPath := filepath.Join(controlDir, "control.sock")
	control, err := lifecyclecontrol.Listen(controlPath, processTracker, h.LifecycleControlHandler())
	if err != nil {
		_ = os.RemoveAll(controlDir)
		_ = db.Close()
		return nil, fmt.Errorf("initialize private lifecycle control: %w", err)
	}
	h.LifecycleControlSocket = control.Path()
	srv.lifecycleControl = control
	srv.lifecycleControlDir = controlDir

	logger.Info("server.initialized", "Server initialized successfully", map[string]interface{}{
		"port":         cfg.Server.Port,
		"driver":       driverSlot.ID(),
		"maxSandboxes": cfg.Limits.MaxSandboxes,
	})

	return srv, nil
}

// lifecycleControlDirectory keeps the private host control socket under the
// managed runtime state tree. /tmp may be cleaned while this long-lived API
// process is still serving requests, leaving every later sandbox launch
// unable to bind the required socket.
func lifecycleControlDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve runtime home: %w", err)
	}
	stateDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", fmt.Errorf("resolve managed runtime state: %w", err)
	}
	base := filepath.Join(stateDir, "workspace-sandbox")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", fmt.Errorf("create managed lifecycle-control directory: %w", err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		return "", fmt.Errorf("secure managed lifecycle-control directory: %w", err)
	}
	dir, err := os.MkdirTemp(base, "control-")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (s *Server) setupRoutes() {
	// Apply cross-cutting middleware. Round 4 Phase 3 extracted these
	// into internal/server so the live-HTTP test harness exercises the
	// exact same wrappers — closing the gap that let the 2026-04-28 SSE
	// flusher bug ship.
	server.Middleware{
		Logger:             s.logger,
		Clock:              s.clock,
		CORSAllowedOrigins: s.config.Server.CORSAllowedOrigins,
	}.Apply(s.router)
	path, lifecycleHandler := commonconnect.NewLifecycleMaintenanceServiceHandler(s.handlers.LifecycleService())
	connectx.RegisterServices(s.router, connectx.ServiceMount{Path: path, Handler: lifecycle.LoopbackOnly(lifecycleHandler)})

	// Health endpoint using api-core/health for standardized response format
	healthHandler := health.New().
		Version("1.0.0").
		Check(health.DB(s.db), health.Critical).
		Check(health.Func("lifecycle_control_socket", func(context.Context) error {
			if s.lifecycleControl == nil {
				return errors.New("private lifecycle control socket is not configured")
			}
			return checkLifecycleControlSocket(s.lifecycleControl.Path())
		}), health.Critical).
		Handler()
	s.router.HandleFunc("/health", healthHandler).Methods("GET")
	s.router.HandleFunc("/api/v1/health", healthHandler).Methods("GET")
	s.router.HandleFunc("/api/v1/identity", s.handlers.Identity).Methods("GET")
	connectPath, connectHandler := workspaceconnect.NewWorkspaceSandboxServiceHandler(handlers.NewConnectHandler(s.handlers.Service, s.handlers))
	connectx.RegisterServices(s.router, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})

	// Delegate remaining route registration to handlers package
	// This centralizes route knowledge with the handlers and makes the API surface explicit
	s.handlers.RegisterRoutes(s.router, s.metricsCollector)
}

// Router returns the HTTP handler for use with server.Run
func (s *Server) Router() http.Handler {
	var handler http.Handler = s.router
	if s.pools != nil {
		handler = devrouting.WithIsolatedRoutes(handler, s.pools, func(ws devrouting.Workspace) http.Handler {
			return handlers.InventoryRoutes(repository.NewSandboxRepository(ws.Database, s.clock).List, repository.NewArchiveRepository(ws.Database, s.clock).List)
		})
	}
	return gorillahandlers.RecoveryHandler()(handler)
}

// apiCoreServerConfig keeps the domain-specific persistent lifecycle service
// mounted by setupRoutes authoritative. api-core's default lifecycle provider
// is process-local and would shadow that durable Connect handler.
func apiCoreServerConfig(s *Server) apicoreserver.Config {
	return apicoreserver.Config{
		Handler:                       s.Router(),
		Port:                          s.config.Server.Port,
		ReadTimeout:                   s.config.Server.ReadTimeout,
		WriteTimeout:                  s.config.Server.WriteTimeout,
		IdleTimeout:                   s.config.Server.IdleTimeout,
		ShutdownTimeout:               s.config.Server.ShutdownTimeout,
		LifecycleConfiguredExternally: true,
		Cleanup: func(context.Context) error {
			return s.Cleanup()
		},
	}
}

// StartServices starts background services (call before server.Run)
func (s *Server) StartServices() {
	if s.lifecycleControl != nil {
		s.lifecycleControl.Start()
	}
	if s.lifecycleRecon != nil {
		s.lifecycleRecon.Start()
	}
}

// Cleanup releases resources when the server shuts down
func (s *Server) Cleanup() error {
	var cleanupErr error
	if s.lifecycleControl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := s.lifecycleControl.Close(ctx); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("close private lifecycle control: %w", err))
		}
		cancel()
	}
	if s.lifecycleControlDir != "" {
		_ = os.RemoveAll(s.lifecycleControlDir)
	}
	if s.lifecycleRecon != nil {
		s.lifecycleRecon.Stop()
	}
	if s.pools != nil {
		cleanupErr = errors.Join(cleanupErr, s.pools.Close())
	} else if s.db != nil {
		cleanupErr = errors.Join(cleanupErr, s.db.Close())
	}
	return cleanupErr
}

// resolveSQLiteDSN returns the DSN for workspace-sandbox's own database.
//
// _txlock=immediate is the one deviation that matters here: BeginTx takes the
// SQLite reserved lock up front, so the write-ordered Create +
// CheckScopeOverlap flow cannot upgrade a read transaction mid-flight and lose
// the race under contention.
//
// This also picks up variant-aware scoping, which the previous hand-rolled
// resolution lacked — it passed the bare slug as the scenario ID, so a shadow
// instance would have opened live's database.
func resolveSQLiteDSN() (string, error) {
	dsn, err := storage.SQLiteDSN(storage.SQLiteConfig{
		Scenario: "workspace-sandbox",
		Tuning:   storage.SQLiteTuning{TxLock: "immediate"},
	})
	if err != nil {
		return "", err
	}
	log.Printf("workspace-sandbox: using SQLite database %s", dsn)
	return dsn, nil
}

// standalonePreflight reports whether this process was invoked in standalone
// mode. Standalone invocations (the isolated source build and standalone skill)
// must skip preflight's checkout staleness rebuild and lifecycle guard. This is
// a pure read of the environment and is evaluated inside main's first statement
// so no service setup can run before preflight.
func standalonePreflight() bool {
	return os.Getenv("WORKSPACE_SANDBOX_STANDALONE") == "1"
}

func main() {
	// Preflight checks - must be first, before any initialization. The
	// rlimit-exec self-exec shim intercepts in init() (rlimit_shim.go) and
	// exec-replaces the process before this runs, so the shim never reaches
	// preflight's staleness rebuild or lifecycle guard.
	if preflight.Run(preflight.Config{
		ScenarioName:          "workspace-sandbox",
		DisableStaleness:      standalonePreflight(),
		DisableLifecycleGuard: standalonePreflight(),
	}) {
		return // Process was re-exec'd after rebuild
	}

	// User namespace + driver selection are decoupled from main's process
	// model. The portable launcher is responsible for placing the API inside
	// a user namespace when the saved/default driver requires it. NewServer's
	// boot self-check fails fatally if that launch shape is misconfigured, so
	// main never tries to re-exec itself.
	bootStarter := process.NewOSExecStarter()
	if driver.InUserNamespace() {
		log.Printf("running in user namespace | kernel=%s", namespace.Check(bootStarter).KernelVersion)
	} else {
		log.Printf("running in host namespace | kernel=%s", namespace.Check(bootStarter).KernelVersion)
	}

	srv, err := NewServer()
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}

	// Start background services before HTTP server
	srv.StartServices()

	// Forward server.* timeouts from local config so the SSE log-stream
	// endpoint isn't capped by api-core's 30s WriteTimeout default.
	// WriteTimeout is intentionally 0 (disabled) for this service —
	// see config.Default for the rationale.
	if err := apicoreserver.Run(apiCoreServerConfig(srv)); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
