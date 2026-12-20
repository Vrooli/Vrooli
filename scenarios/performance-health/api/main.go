package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	internalbudgets "performance-health/internal/budgets"
	"performance-health/internal/modules"
	"performance-health/internal/packaged"
	"performance-health/internal/server"
	"performance-health/internal/trend"
	"performance-health/internal/workload"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/cli-core/cliutil"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	repocontract "github.com/vrooli/repo-contract-go"
	_ "modernc.org/sqlite"

	analysisH "performance-health/handlers/analysis"
	auditH "performance-health/handlers/audit"
	benchmarkH "performance-health/handlers/benchmark"
	budgetsH "performance-health/handlers/budgets"
	fleetH "performance-health/handlers/fleet"
	healthH "performance-health/handlers/health"
	lighthouseH "performance-health/handlers/lighthouse"
	startupH "performance-health/handlers/startup"
	sweepH "performance-health/handlers/sweep"
	trendH "performance-health/handlers/trend"
	validationH "performance-health/handlers/validation"
)

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "performance-health"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "performance-health",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	// Additive trend-store migration runs BEFORE EnsureSchemas: it brings an
	// older perf_samples table (the P4 scaffold shipped a narrower one) up to the
	// current column set so the declared CREATE TABLE block matches the on-disk
	// shape and the drift detector passes. It is a no-op on a fresh DB and never
	// drops or rewrites a persisted sample.
	if err := trend.EnsureColumns(context.Background(), db.Primary()); err != nil {
		log.Fatalf("trend store migration failed: %v", err)
	}

	schemas := append(modules.AllSchemas(), database.SchemaProviderFunc(packaged.Schema))
	if err := database.EnsureSchemas(context.Background(), db.Primary(), schemas...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}

	logger := log.Default()
	repoRoot, err := repocontract.ResolveRepoRoot()
	if err != nil {
		log.Fatalf("resolve repo root: %v", err)
	}

	// The trend store is the single concrete sample sink/source, constructed
	// once here at the composition root and injected into the producer domains
	// (analysis, benchmark, startup) and the budgets measurement source — so
	// those domains depend on narrow seams, never on the trend domain itself.
	trendStore := trend.NewStore(db.Primary())
	budgetConfig := internalbudgets.NewConfigStore(repoRoot, nil)
	packagedStore := packaged.NewStore(db.Primary())
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("resolve home directory for packaged evidence: %v", err)
	}
	evidenceRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyEvidence)
	if err != nil {
		log.Fatalf("resolve runtime-home evidence entry for packaged evidence: %v", err)
	}
	packagedService := packaged.NewService(packagedStore, &packaged.HTTPLauncher{BaseURL: os.Getenv("SCENARIO_TO_DESKTOP_API_URL"), Port: cliutil.DetectPortFromVrooli("scenario-to-desktop", "API_PORT")}, filepath.Join(evidenceRoot, "desktop-packaging", "E1")).WithBudgetSource(func(ctx context.Context, scenario string) (map[string]float64, error) {
		budget, _, err := budgetConfig.Get(ctx, scenario)
		if err != nil {
			return nil, err
		}
		return budget.Packaged["desktop"], nil
	})
	storageResolver, err := storage.NewResolver(storage.ResolverConfig{})
	if err != nil {
		log.Fatalf("workload storage resolver: %v", err)
	}
	paths, err := storageResolver.Resolve(storage.Options{ScenarioID: "performance-health"})
	if err != nil {
		log.Fatalf("workload storage: %v", err)
	}
	workloads := workload.NewService(repoRoot, filepath.Join(paths.TestRunsDir, "workloads"), workload.NewStore(db.Primary()))

	// The capture-sweep gate is a budgets service over the same config store +
	// flow-tagged sample source: it enumerates declared per-flow budgets and
	// checks each flow's latest flow-tagged sample. Shared shape with the budgets
	// handler, constructed here so the sweep can drive CheckFlow off the trend.
	sweepGate := internalbudgets.NewService(
		budgetConfig,
		internalbudgets.WithMeasurementSource(internalbudgets.NewSampleMeasurementSource(trendStore)),
	)

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: logger},
		healthH.Module(db, "performance-health-api", "1.0.0"),
		analysisH.Module(logger, repoRoot, trendStore),
		auditH.Module(logger, repoRoot),
		benchmarkH.Module(logger, repoRoot, trendStore),
		budgetsH.Module(logger, repoRoot, internalbudgets.NewSampleMeasurementSource(trendStore)),
		fleetH.Module(logger, repoRoot, db.Primary()),
		lighthouseH.Module(logger, repoRoot),
		startupH.Module(logger, db.Primary(), trendStore),
		sweepH.Module(logger, repoRoot, trendStore, sweepGate, workloads),
		trendH.Module(logger, db.Primary()),
		validationH.Module(logger, repoRoot, db.Primary(), workloads),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)
	rootMux.Handle("/api/v1/packaged/", packaged.NewHandler(packagedService))
	packagedRPCPath, packagedRPCHandler := packaged.NewRPCHandler(packagedService)
	rootMux.Handle(packagedRPCPath, packagedRPCHandler)

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)

	ownerSocket := ""
	if localhttp.Supported {
		ownerSocket = localhttp.ScenarioNamespace("performance-health")
	}
	if err := apiserver.Run(apiserver.Config{
		Handler:          handler,
		LocalOwnerSocket: ownerSocket,
		// audit/sweep RPCs synchronously restart the target scenario in profile
		// build mode (a full UI rebuild — minutes per CLAUDE.md) and drive a Device Control
		// browser capture before responding. The api-core default 30s WriteTimeout
		// severs the connection mid-handler, so the CLI sees `unexpected EOF`. Mirror
		// git-control-tower (same browser capture pattern) and give long synchronous
		// captures room. A packaged capture may contain ten multi-minute launches
		// plus a discarded warmup; health/CRUD routes still respond in ms.
		WriteTimeout: time.Hour,
		Cleanup:      func(ctx context.Context) error { return db.Close() },
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
