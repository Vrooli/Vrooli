package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git-control-tower/internal/baseline"
	"git-control-tower/internal/config"
	"git-control-tower/internal/logx"
	"git-control-tower/internal/policygate"
	"git-control-tower/internal/proposals"
	"git-control-tower/internal/releasedesk"
	"git-control-tower/internal/stagedmessages"
	worktreeD "git-control-tower/internal/worktree"
	"git-control-tower/ssh"

	gorillahandlers "github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
	_ "modernc.org/sqlite" // Pure-Go SQLite driver (CGO-free, enables static builds)
)

// Config holds minimal runtime configuration
type Config struct {
	Port string
}

// Server wires the HTTP router and database connection
type Server struct {
	httpDoer               HTTPDoer
	Logger                 Logger
	config                 *Config
	policy                 config.Config
	db                     *database.RoutedDB
	router                 *mux.Router
	git                    GitRunner
	stagedMessageGitReader stagedmessages.GitCommandReader
	repoLock               *RepoLock
	audit                  AuditLogger
	sandbox                WorkspaceSandboxAPI
	capabilities           *CapabilityRegistry
	sshDeps                ssh.SSHDeps
	repos                  *RepoService
	worktrees              worktreeD.Inspector
	precommit              *PrecommitService
	// candidateSecurity remains unset until the RH2 commit-policy proposal is approved.
	candidateSecurity    *CandidateSecurityClient
	commitChecks         *CommitCheckStore
	commitAttempts       *SQLiteCommitAttemptStore
	credStore            *CredentialsStore
	storageResolver      *storage.Resolver
	fileRoots            *filerouting.RoutedRoots
	basClient            *BrowserAutomationClient
	visualCaptureStorage *VisualCaptureStorage
	periodicCapture      *PeriodicCapture
	testGenieClient      *TestGenieClient
	testGenieEligibility *TestGenieEligibilityClient
	isolationCache       *IsolationCache
	tidinessClient       TidinessManagerAPI
	agentManagerClient   *AgentManagerClient
	auditorClient        *AuditorClient
	scenarioLocator      *ScenarioLocator
	envelopeCache        *EnvelopeCache
	reviewJobStore       *ReviewJobStore
	configCache          *GitConfigCache
	statusCache          *RepoStatusCache
	statusPageCache      *RepoStatusPageCache
	sourceDistributions  SourceDistributionReader
	sourceMirrorStore    *SourceMirrorStore
	baselineService      *baseline.Service
	authVerifier         policygate.PrincipalVerifier
	authConfig           authn.Config
	intentService        *policygate.IntentService
	proposalService      *proposals.Service
	stagedMessages       *stagedmessages.Service
	releaseDesk          *releasedesk.Service
	notifier             *gctNotifier
}

type serverOptions struct {
	gitRunner              GitRunner
	gitCommandReader       stagedmessages.GitCommandReader
	startBackgroundWorkers bool
}

// NewServer initializes the production server with its live Git adapter and
// background workers.
func NewServer() (*Server, error) {
	return newServerWithOptions(serverOptions{
		gitRunner:              &ExecGitRunner{GitPath: "git"},
		gitCommandReader:       stagedmessages.ExecGitCommandReader(),
		startBackgroundWorkers: true,
	})
}

// newServerWithOptions keeps tests on explicit, isolated dependencies. Tests
// that exercise HTTP composition can disable background workers and inject a
// fake Git runner so no asynchronous path can reach the host repository.
func newServerWithOptions(options serverOptions) (*Server, error) {
	if options.gitRunner == nil {
		return nil, fmt.Errorf("Git runner is required")
	}
	cfg := &Config{
		Port: requireEnv("API_PORT"),
	}

	db, auditLogger, err := initDatabase()
	if err != nil {
		return nil, err
	}

	// Agent-access policy config (from <scenarioDir>/.vrooli/config.json
	// `policy` block). Missing file / missing key falls back to
	// DefaultConfig (confirm + broad + standard override flag).
	policyCfg, err := loadPolicyConfig()
	if err != nil {
		return nil, fmt.Errorf("load policy config: %w", err)
	}

	srv := &Server{
		httpDoer:               ownerHTTPClient(60 * time.Second),
		Logger:                 logx.NewStandard(log.Default()),
		config:                 cfg,
		policy:                 policyCfg,
		db:                     db,
		router:                 mux.NewRouter(),
		git:                    options.gitRunner,
		stagedMessageGitReader: options.gitCommandReader,
		repoLock:               NewRepoLock(),
		audit:                  auditLogger,
		sandbox:                NewWorkspaceSandboxClient(5 * time.Second),
		capabilities:           NewCapabilityRegistry(projectedCapabilities(), newStatusCheckers(), 30*time.Second),
		sshDeps:                ssh.SSHDeps{Platform: ssh.DefaultPlatform()},
		authVerifier:           policygate.NewJWTVerifier(policygate.DefaultAuthenticatorConfig()),
	}
	srv.authConfig, err = buildAuthenticationConfig(srv.authVerifier)
	if err != nil {
		return nil, fmt.Errorf("configure request authentication: %w", err)
	}
	srv.intentService = policygate.NewIntentService(policygate.NewSQLIntentStore(db.Primary()))
	srv.sourceMirrorStore = NewSourceMirrorStore(db)
	srv.repos = NewRepoService(NewSQLiteRepoStore(db), srv.git)
	srv.precommit = NewPrecommitService(db)
	srv.commitChecks = NewCommitCheckStore(db)
	srv.commitAttempts, err = NewSQLiteCommitAttemptStore(db)
	if err != nil {
		return nil, err
	}
	srv.configCache = NewGitConfigCache(60 * time.Second)
	srv.statusCache = NewRepoStatusCache(5 * time.Second)
	srv.statusPageCache = NewRepoStatusPageCache(repoStatusPageCacheMaxBytes, repoStatusPageCacheMaxEntries)
	srv.statusCache.SetPageSnapshots(srv.statusPageCache)
	srv.repos.SetStatusCache(srv.statusCache)
	SetDefaultRepoStatusCache(srv.statusCache)

	if err := srv.initClients(); err != nil {
		return nil, err
	}

	srv.initServices(options.startBackgroundWorkers)
	srv.setupRoutes()
	return srv, nil
}

func projectedCapabilities() []CapabilityDef {
	overlays := make(map[string]capabilityregistry.Overlay, len(capabilityFeatures))
	for id, features := range capabilityFeatures {
		overlays[id] = capabilityregistry.Overlay{ID: id, Features: append([]string(nil), features...)}
	}
	defs, err := capabilityregistry.ProjectManifest(filepath.Join("..", ".vrooli", "service.json"), overlays)
	if err != nil {
		panic("git-control-tower capability manifest invalid: " + err.Error())
	}
	for i := range defs {
		if defs[i].DependencyKind == capabilityregistry.DependencyScenario {
			defs[i].ActionKind = capabilityregistry.ActionKindOwnerGuidance
			defs[i].OperatorCommand = "vrooli scenario start " + defs[i].DependencySlug
		}
	}
	return defs
}

var capabilityFeatures = map[string][]string{
	"ai-gateway":                {"Tool-free Release Desk generation"},
	"program-runtime":           {"Governed Release Desk text workflows"},
	"workspace-sandbox":         {"Approved changes panel", "Commit preview filtering"},
	"browser-automation-studio": {"Visual capture", "Screenshot history", "Periodic snapshots"},
	"test-genie":                {"Test execution", "Test history", "Phase-based testing"},
	"tidiness-manager":          {"Code quality score", "Lint/type issues", "File metrics", "Light scanning"},
	"agent-manager":             {"Agent runs", "Multi-turn conversations", "Change approval"},
	"scenario-auditor":          {"Standards checks", "Rule violations", "Automated fixes", "Multi-source rules"},
}

func initDatabase() (*database.RoutedDB, AuditLogger, error) {
	dsn, err := sqliteDSN()
	if err != nil {
		return nil, nil, fmt.Errorf("sqlite configuration failed: %w", err)
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		TestDriver:   database.DriverSQLite,
		DSN:          dsn,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("database connection failed: %w", err)
	}

	if err := ensureAuditSchema(db.Primary()); err != nil {
		return nil, nil, fmt.Errorf("audit schema initialization failed: %w", err)
	}
	if err := ensureRepoSchema(db.Primary()); err != nil {
		return nil, nil, fmt.Errorf("repo schema initialization failed: %w", err)
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		if err := ensureAuditSchema(pool); err != nil {
			return err
		}
		return ensureRepoSchema(pool)
	})

	var auditLogger AuditLogger
	if db != nil {
		auditLogger = NewSQLiteAuditLogger(db)
	}
	if auditLogger == nil {
		auditLogger = &NoOpAuditLogger{}
	}

	return db, auditLogger, nil
}

func newStatusCheckers() map[string]StatusChecker {
	slugs := []string{
		"workspace-sandbox",
		"browser-automation-studio",
		"test-genie",
		"tidiness-manager",
		"agent-manager",
		"scenario-auditor",
	}
	checkers := make(map[string]StatusChecker, len(slugs))
	for _, slug := range slugs {
		checkers[slug] = &ScenarioChecker{
			Slug:   slug,
			Client: &http.Client{Timeout: 3 * time.Second},
		}
	}
	return checkers
}

func (s *Server) initClients() error {
	credStore, err := NewCredentialsStore("")
	if err != nil {
		log.Printf("WARNING: credentials store initialization failed: %v (SSH/HTTPS auth for git operations will be unavailable)", err)
	} else {
		s.credStore = credStore
	}

	resolver, err := storage.NewResolver(storage.ResolverConfig{})
	if err != nil {
		return fmt.Errorf("storage resolver init failed: %w", err)
	}
	s.storageResolver = resolver
	if roots, rootsErr := scenarioStorageRoots(); rootsErr != nil {
		log.Printf("WARNING: file-routing roots unavailable: %v", rootsErr)
	} else {
		s.fileRoots = filerouting.New(roots)
	}

	s.basClient = NewBrowserAutomationClient(30 * time.Second)
	s.testGenieClient = NewTestGenieClient(600 * time.Second)
	s.testGenieEligibility = NewTestGenieEligibilityClient(15 * time.Second)
	s.isolationCache = NewIsolationCache(30 * time.Second)
	s.tidinessClient = NewTidinessManagerClient(30 * time.Second)
	s.agentManagerClient = NewAgentManagerClient(120 * time.Second)
	s.auditorClient = NewAuditorClient(120 * time.Second)
	s.sourceDistributions = NewSourceRampReader(os.Getenv("SCENARIO_TO_REPOSITORY_API_URL"))
	return nil
}

func (s *Server) initServices(startBackgroundWorkers bool) {
	// One durable baseline service is shared by request handlers and the
	// background projector, so completion does not depend on a client issuing a
	// wait/status command after Test Genie reaches terminal state.
	s.baselineService = s.newBaselineService()
	if durableReviewStore, err := NewReviewJobStoreWithDB(s.db); err != nil {
		// Review execution remains available as an explicitly degraded
		// capability, but do not pretend its lifecycle is durable.
		log.Printf("review durable store unavailable: %v", err)
		s.reviewJobStore = NewReviewJobStore()
	} else {
		s.reviewJobStore = durableReviewStore
	}
	s.initProposalService()
	s.initStagedMessages()
	if startBackgroundWorkers {
		s.startQueuedSuggestionProgression()
	}
	s.initReleaseDesk()
	if startBackgroundWorkers {
		s.startBaselineCollectionReconciler()
		s.startProposalDigest()
		s.startNotifications()
		s.reviewJobStore.StartCleanup(10 * time.Minute)
	}
	s.scenarioLocator = NewScenarioLocator(30 * time.Second)
	s.envelopeCache = NewEnvelopeCache(60 * time.Second)
	s.visualCaptureStorage = NewVisualCaptureStorage(s.storageResolver, OSFileIO{})
	// One-shot, idempotent removal of the legacy workflow-captures data trees
	// the deleted workflow-capture stack left behind (Plan B Decision 5).
	cleanupOrphanedWorkflowCaptures(s.visualCaptureStorage)
	if startBackgroundWorkers {
		s.periodicCapture = NewPeriodicCapture(PeriodicCaptureConfig{
			Interval: 1 * time.Hour, MaxSnapshots: 10,
		}, s.capabilities, s.basClient, s.visualCaptureStorage, s.repos, s.git)
		s.periodicCapture.Start()
	}
}

const baselineCollectionReconcileInterval = 30 * time.Second

func (s *Server) startBaselineCollectionReconciler() {
	if s.baselineService == nil || s.repos == nil {
		return
	}
	go func() {
		reconcile := func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			repos, _, err := s.repos.List(ctx)
			if err != nil {
				log.Printf("warn: list repositories for collection-diff reconciliation: %v", err)
				return
			}
			for _, repo := range repos {
				if err := s.baselineService.ReconcileCollectionCaptures(ctx, repo.ID); err != nil {
					log.Printf("warn: reconcile collection captures for repo %d: %v", repo.ID, err)
				}
				if err := s.baselineService.ReconcileCollectionDiffOperations(ctx, repo.ID); err != nil {
					log.Printf("warn: reconcile collection diffs for repo %d: %v", repo.ID, err)
				}
			}
		}
		reconcile()
		ticker := time.NewTicker(baselineCollectionReconcileInterval)
		defer ticker.Stop()
		for range ticker.C {
			reconcile()
		}
	}()
}

// Router returns the HTTP handler for use with server.Run
func (s *Server) Router() http.Handler {
	rootMux := http.NewServeMux()
	var application http.Handler = s.router
	if s.fileRoots == nil {
		log.Printf("warn: file-routing roots unavailable")
	} else {
		// The same routing owner must install leases and pin their generation
		// onto application requests. In particular, background candidate checks
		// inherit this request context so their durable writes cannot fall back
		// to primary storage after the HTTP request returns.
		routing := devrouting.NewService(s.db, s.fileRoots)
		devrouting.RegisterWithFileRootsService(rootMux, s.db, s.fileRoots, routing)
		application = routing.PinnedTestModeMiddleware(application)
	}
	rootMux.Handle("/", authn.UIAvailabilityFallback(application))
	return gorillahandlers.RecoveryHandler()(securityHeadersMiddleware(apihttp.TestModeMiddleware(rootMux)))
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		next.ServeHTTP(w, r)
	})
}

// scenarioStorageRoots resolves the scenario-owned filesystem classes once so
// Test Genie can lease file roots alongside the routed database. Individual
// writers still resolve their class-relative paths through storageResolver.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("git-control-tower")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve git-control-tower storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

// NOTE: The old handleHealth with custom HealthChecks has been replaced by
// api-core/health for standardized responses. The DB check is now handled
// by the health package with Critical priority.

// loggingMiddleware prints simple request logs
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("[%s] %s %s", r.Method, r.RequestURI, time.Since(start))
	})
}

// loadPolicyConfig resolves the GCT scenario directory and loads its
// `.vrooli/config.json` `policy` block. Greenfield: missing file or
// missing key resolves to DefaultConfig; only malformed JSON or invalid
// values bubble up.
func loadPolicyConfig() (config.Config, error) {
	repoRoot, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		// Without a repo root we can't find the scenario dir; fall
		// back to defaults rather than failing boot.
		return config.DefaultConfig(), nil
	}
	scenarioDir, err := repocontract.ResolveScenarioPath(repoRoot, "git-control-tower")
	if err != nil {
		return config.DefaultConfig(), nil
	}
	return config.Load(scenarioDir)
}

func requireEnv(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		log.Fatalf("environment variable %s is required. Run the scenario via 'vrooli scenario run <name>' so lifecycle exports it.", key)
	}
	return value
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "git-control-tower",
	}) {
		return // Process was re-exec'd after rebuild
	}

	srv, err := NewServer()
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}

	if err := server.Run(server.Config{
		Handler:        srv.Router(),
		Authentication: &srv.authConfig,
		// Baseline CLI attachments have a 30m transport ceiling. Durable intents
		// survive longer queue/execution time; this margin prevents net/http from
		// manufacturing an EOF before the bounded attachment can return state.
		WriteTimeout: 31 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			srv.periodicCapture.Stop()
			if err := srv.precommit.ShutdownCandidateChecks(ctx); err != nil {
				_ = srv.db.Close()
				return err
			}
			return srv.db.Close()
		},
	}); err != nil {
		log.Fatalf("server stopped with error: %v", err)
	}
}

func buildAuthenticationConfig(local policygate.PrincipalVerifier) (authn.Config, error) {
	shared, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		return authn.Config{}, err
	}
	providers := make([]authn.Provider, 0, 1+len(shared.Providers))
	if strings.EqualFold(strings.TrimSpace(os.Getenv("VROOLI_AUTH_MODE")), "personal_local") {
		providers = append(providers, policygate.NewPersonalLocalProvider())
	}
	// Personal-local authority cannot cross a scenario boundary. Keep explicit
	// browser credentials verifiable in that mode so the execution owner can
	// independently authenticate the same immediate caller.
	providers = append(providers, policygate.NewSharedAuthenticatorProvider(local))
	providers = append(providers, shared.Providers...)
	shared.Providers = providers
	return shared.WithManagedCloudflare("git-control-tower"), nil
}
