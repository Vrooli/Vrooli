package main

import (
	"context"
	"database/sql"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"architecture-cartographer/internal/aisearch"
	"architecture-cartographer/internal/app"
	"architecture-cartographer/internal/audit"
	"architecture-cartographer/internal/config"
	"architecture-cartographer/internal/graph"
	"architecture-cartographer/internal/modules"
	"architecture-cartographer/internal/observability"
	"github.com/vrooli/api-core/module"

	"github.com/vrooli/api-core/schedule"

	aisearchpkg "github.com/vrooli/ai-go/search"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	apiserver "github.com/vrooli/api-core/server"
	repocontract "github.com/vrooli/repo-contract-go"
	searchregister "github.com/vrooli/searchregister-go"
	_ "modernc.org/sqlite"

	searchH "architecture-cartographer/handlers/search"
	searchcontrolH "architecture-cartographer/handlers/searchcontrol"
)

// domainMapProviderID is the provider id architecture-cartographer owns in its
// search.json SSOT — the leaf search-hub flips ACTIVE on self-registration.
const domainMapProviderID = "architecture-cartographer.domain-map"

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "architecture-cartographer"}) {
		return
	}

	dsn, err := app.SQLiteDSN()
	if err != nil {
		log.Fatalf("sqlite configuration failed: %v", err)
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		DSN:          dsn,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := prepareDatabase(context.Background(), db.Primary()); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}

	clk := schedule.System()
	logger := log.Default()
	repoRoot, repoErr := repocontract.FindRepoRootFromEnvOrCWD()
	if repoErr != nil {
		log.Printf("cartographer: repo root resolution failed: %v", repoErr)
	}

	// Cartographer-global control surface (tunable levers; no per-scenario
	// config). Misconfigured levers degrade to defaults with a logged
	// diagnostic rather than failing startup.
	cfg, cfgDiags := config.Load(os.Getenv)
	for _, d := range cfgDiags {
		log.Printf("cartographer config: %s: %s", d.Key, d.Message)
	}

	// Snapshot retention. graph_snapshots is the table that filled the host disk
	// on 2026-07-31: a unique index on (scenario, content_hash) retains every
	// distinct code state permanently, so without retention the table grows
	// forever by construction.
	//
	// The budget is declared in .vrooli/service.json and enforced by the shared
	// framework engine. Only the SELECTION rule lives here, registered as a
	// custom pruner: keep the newest N snapshots per scenario, which no generic
	// age rule can express without deleting the only snapshot of a stable
	// scenario. Retention being unavailable is not fatal: a scenario that cannot
	// reclaim space still serves graphs correctly.
	retentionManager, retentionErr := startRetention(db, clk, slog.Default())
	if retentionErr != nil {
		log.Printf("cartographer: retention unavailable, graph_snapshots will grow unbounded: %v", retentionErr)
	} else {
		retentionManager.Start(context.Background())
		defer retentionManager.Stop()
	}

	// Domain-map AI search wiring. The corpus is the DERIVED domain map of every
	// scenario (one document per domain). The shared engine (packages/ai-go/search)
	// provides embedding + Qdrant + reconcile + sync loop; LoadConfig supplies only
	// OPERATIONAL wiring (Qdrant address, sync cadence, parallelism, reranker
	// endpoints). The scenario-owned `.vrooli/search.json` is the SSOT for the
	// search tuning factors and is read here at boot. Search is an ADDED capability:
	// every failure below degrades gracefully (text fallback over in-process
	// derivation) rather than killing the API the cartographer's other domains need.
	searchModules := searchModules(logger, clk, cfg, repoRoot)

	handler := apihttp.NewScenarioModuleHandler(
		clk, logger,
		append(app.Modules(db, repoRoot, cfg), searchModules.modules...)...,
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)
	observability.RegisterPprof(rootMux, cfg.PprofEnabled)
	rootMux.Handle("/", handler)

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler = apihttp.TestModeMiddleware(rootMux)

	if err := apiserver.Run(apiserver.Config{
		Handler:      handler,
		WriteTimeout: 5 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			searchModules.cancel()
			if retentionManager != nil {
				retentionManager.Stop()
			}
			return db.Close()
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func prepareDatabase(ctx context.Context, db *sql.DB) error {
	if err := sqlitemaintenance.Initialize(ctx, db); err != nil {
		return err
	}
	if err := graph.MigrateSchema(ctx, db); err != nil {
		return err
	}
	return database.EnsureSchemas(ctx, db, modules.AllSchemas()...)
}

// searchBundle carries the assembled search/searchcontrol modules plus the
// cancel func that stops the sync loop + self-registration goroutine at shutdown.
type searchBundle struct {
	modules []module.Module
	cancel  context.CancelFunc
}

// searchModules assembles the domain-map search provider: the corpus Source over
// the in-process domain derivation, the tuned engine (from search.json), the
// reconcile sync loop, the token-gated control plane, and the search-hub
// self-registration. Every failure degrades gracefully.
func searchModules(logger *log.Logger, clk schedule.Clock, cfg config.Config, repoRoot string) searchBundle {
	searchJSONPath := filepath.Join(repoRoot, "scenarios", "architecture-cartographer", ".vrooli", "search.json")

	searchCfg := aisearchpkg.LoadConfig("ARCHITECTURE_CARTOGRAPHER")
	engineDeps := aisearchpkg.EngineDeps{
		QdrantURL:     searchCfg.QdrantURL,
		QdrantAPIKey:  searchCfg.QdrantAPIKey,
		Collection:    aisearch.DefaultCollection,
		EmbedRole:     searchCfg.EmbedRole,
		RerankerURL:   searchCfg.RerankerURL,
		RerankerModel: searchCfg.RerankerModel,
		RerankRole:    searchCfg.RerankRole,
	}
	policyCtx, cancelPolicy := context.WithTimeout(context.Background(), 5*time.Second)
	resolved, err := aisearchpkg.ResolveEngineDepsEmbedding(policyCtx, engineDeps)
	cancelPolicy()
	if err != nil {
		// Ollama policy unreachable at boot: AI mode stays unavailable until the
		// next reconcile resolves it; search still serves via the text fallback.
		logger.Printf("[architecture-cartographer] embedding policy resolve failed (degraded to text search): %v", err)
	} else {
		engineDeps = resolved
	}

	resolver := discovery.NewResolver(discovery.ResolverConfig{})
	domainsSvc := app.DomainsService(repoRoot, clk, cfg, resolver)
	lister := audit.NewDirScenarioLister(repoRoot)

	tuning := loadSearchTuning(logger, searchJSONPath, domainMapProviderID)
	aiService := aisearch.NewTunedService(tuning, aisearch.TunedOptions{
		Provider:         domainsSvc,
		Lister:           lister,
		Parallelism:      searchCfg.ReconcileParallelism,
		MaxEmbedsPerTick: searchCfg.MaxEmbedsPerTick,
		EngineDeps:       engineDeps,
		LifecyclePath:    filepath.Join(repoRoot, "scenarios", "architecture-cartographer", ".vrooli", "embedding-lifecycle.json"),
	})
	if err := aiService.RestoreLifecycle(); err != nil {
		logger.Printf("[architecture-cartographer] embedding lifecycle restore failed (serving configured default): %v", err)
	}
	for _, generation := range aiService.GenerationCensus() {
		logger.Printf("[architecture-cartographer] owner vector-generation census: collection=%s generation=%s state=%s pointer_epoch=%d activation_epoch=%d build_job=%s build_state=%s model=%s role=%s dimensions=%d policy_schema=%s recipe=%s recipe_identity=%s sentinel=%s sentinel_identity=%s durability=%s restart_recovery=%s physical_state=%s", generation.Collection, generation.GenerationID, generation.LifecycleState, generation.PointerEpoch, generation.ActivationEpoch, generation.BuildJobID, generation.BuildJobState, generation.Model, generation.Role, generation.Dimensions, generation.PolicySchemaVersion, generation.RecipeID, generation.RecipeIdentityState, generation.SentinelID, generation.SentinelIdentityState, generation.Durability, generation.RestartRecovery, generation.PhysicalState)
	}

	// EnsureCollection is best-effort: if qdrant is unreachable at boot, the
	// scenario still serves text-fallback search and a degraded status.
	if err := aiService.EnsureCollection(context.Background()); err != nil {
		logger.Printf("[architecture-cartographer] qdrant collection ensure failed (continuing with degraded search): %v", err)
	}

	// Sync loop drives periodic reconcile against qdrant. Resolve the reconciler
	// each tick (not bound once) so a live ApplyTuning swap re-points the loop.
	syncCtx, cancelSync := context.WithCancel(context.Background())
	syncLoop := aisearchpkg.NewSyncLoopFunc("architecture-cartographer", aiService.Reconciler, searchCfg)
	go syncLoop.Start(syncCtx)

	// The control token gates the query-time override channel AND the shared
	// reindex/config-write plane. search-hub mints it at registration and is its
	// only holder, so the token alone gates the mutating verbs.
	controlToken := searchH.NewTokenHolder()
	overrideGate := &searchH.OverrideGate{Token: controlToken.Get}
	controlGate := &searchcontrolH.Gate{Token: controlToken.Get}

	// Self-register the domain-map provider AND its evaluation corpus with
	// search-hub from the same `.vrooli/search.json` SSOT. This flips the
	// `architecture-cartographer.domain-map` registry leaf from capability_gap to
	// ACTIVE. search-hub is OPTIONAL, so this runs in the background with bounded
	// retry and degrades gracefully.
	go searchregister.Register(syncCtx, searchregister.Config{
		ScenarioID:     "architecture-cartographer",
		SearchFilePath: searchJSONPath,
		Logger:         logger,
		OnControlToken: func(_ string, token string) { controlToken.Set(token) },
		ControlToken:   func(string) string { return controlToken.Get() },
	})

	return searchBundle{
		cancel: cancelSync,
		modules: []module.Module{
			searchH.Module(logger, aiService, overrideGate),
			searchcontrolH.Module(logger, searchcontrolH.Deps{
				Logger:       logger,
				Reindexer:    searchcontrolH.ServiceAdapter{Service: aiService},
				ConfigWriter: searchcontrolH.FileConfigWriter{Path: searchJSONPath},
				CorpusWriter: searchcontrolH.FileCorpusWriter{Path: searchJSONPath},
				Gate:         controlGate,
			}),
		},
	}
}

// loadSearchTuning reads the search tuning for a provider from the scenario-owned
// `.vrooli/search.json` (the SSOT). A missing/malformed file or absent provider
// degrades to package defaults (logged) rather than killing the API — search is
// an added capability, not the cartographer's reason to exist.
func loadSearchTuning(logger *log.Logger, path, providerID string) aisearchpkg.TuningConfig {
	file, err := aisearchpkg.LoadSearchFile(path)
	if err != nil {
		logger.Printf("[architecture-cartographer] load search tuning (%s): %v — using defaults", path, err)
		return aisearchpkg.TuningConfig{}.WithDefaults()
	}
	provider, ok := file.Provider(providerID)
	if !ok {
		logger.Printf("[architecture-cartographer] provider %q not in %s — using defaults", providerID, path)
		return aisearchpkg.TuningConfig{}.WithDefaults()
	}
	return provider.ResolvedTuning()
}

// startRetention registers the keep-newest-N-per-scenario pruner under the
// budget declared in .vrooli/service.json and builds the framework engine over
// it.
//
// The framework owns whether graph_snapshots is within its declared budget and
// reports which bound bound it; the pruner registered here owns which rows die.
// A budget naming a pruner nothing registered fails at construction rather than
// silently falling back to a generic age rule.
func startRetention(db *database.RoutedDB, clk schedule.Clock, logger *slog.Logger) (*retention.Manager, error) {
	registry := retention.NewRegistry()
	pruner := graph.NewSnapshotPruner(
		graph.NewSQLiteRepository(db.Primary(), clk),
		graph.RetentionPolicy{},
	)
	if err := registry.Register(graph.SnapshotBudgetName, pruner); err != nil {
		return nil, err
	}
	return retention.NewForScenario(retention.ScenarioConfig{
		Scenario:   "architecture-cartographer",
		Registry:   registry,
		RunOnStart: true,
		Logger:     logger,
		OnFinding: func(f retention.Finding) {
			logger.Warn("retention finding", "detail", f.String(), "budget", f.Budget, "keep_per_scenario", pruner.KeepPerScenario())
		},
	})
}
