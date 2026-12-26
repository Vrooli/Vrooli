package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"workflow-health/internal/execution"
	"workflow-health/internal/execution/seeds"
	"workflow-health/internal/modules"
	"workflow-health/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	repocontract "github.com/vrooli/repo-contract-go"
	searchregister "github.com/vrooli/searchregister-go"
	_ "modernc.org/sqlite"

	healthH "workflow-health/handlers/health"
	validationH "workflow-health/handlers/validation"
	workflowsH "workflow-health/handlers/workflows"
)

func retireTargetSessionConfig(logger *log.Logger) {
	const name = "WORKFLOW_HEALTH_TARGET_LOCAL_SESSION_TOKEN_FILE"
	if _, present := os.LookupEnv(name); present {
		// Do not read the file, expose its path or pass a retired setting to
		// child processes. Browser-wide headers cannot enforce target scope.
		_ = os.Unsetenv(name)
		logger.Printf("%s is ignored. Remove this setting from Workflow Health. Use an isolated test fixture or a user-authorized session in Device Control for authenticated targets.", name)
	}
}

func main() {
	retireTargetSessionConfig(log.Default())
	if handled, code := seeds.RunWorker(os.Args[1:], os.Stderr); handled {
		os.Exit(code)
	}
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "workflow-health"}) {
		return
	}
	ownerDir, err := seeds.DefaultOwnerDir()
	if err != nil {
		log.Fatalf("seed owner path resolution failed: %v", err)
	}
	seedOwner, err := seeds.OpenOwner(context.Background(), ownerDir)
	if err != nil {
		log.Fatalf("seed owner initialization failed: %v", err)
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "workflow-health",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		_ = seedOwner.Close(context.Background())
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	if err := validationH.RecoverInterrupted(context.Background(), db); err != nil {
		log.Printf("recover interrupted durable validation runs: %v", err)
	}

	repoRoot, repoErr := repocontract.ResolveRepoRoot()
	if repoErr != nil {
		log.Printf("repo root resolution failed; workflow validation will report targets as unresolvable: %v", repoErr)
	}
	seedCoordinator := execution.NewNativeSeedCoordinator(seedOwner, repoRoot)
	if err := seedCoordinator.Recover(context.Background()); err != nil {
		_ = db.Close()
		_ = seedOwner.Close(context.Background())
		log.Fatalf("workflow-health seed lease recovery failed: %v", err)
	}
	syncCtx, cancelSearchRegistration := context.WithCancel(context.Background())
	if repoRoot != "" {
		searchJSONPath := filepath.Join(repoRoot, "scenarios", "workflow-health", ".vrooli", "search.json")
		go searchregister.Register(syncCtx, searchregister.Config{
			ScenarioID:     "workflow-health",
			SearchFilePath: searchJSONPath,
			Logger:         log.Default(),
		})
	}

	if err := startRunArtifactRetention(syncCtx, db, repoRoot, log.Default()); err != nil {
		log.Printf("run artifact retention disabled: %v", err)
	}

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "workflow-health-api", "1.0.0"),
		validationH.Module(log.Default(), repoRoot, db, seedCoordinator),
		workflowsH.Module(log.Default()),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)

	// WaitValidationRun is the sole intentionally blocking provider endpoint.
	// Its 15-minute Workflow phase budget receives one minute of bounded
	// transport headroom; Start/Get/Abort return promptly and do not rely on it.
	if err := apiserver.Run(apiserver.Config{
		Handler:          handler,
		LocalOwnerSocket: localhttp.ScenarioNamespace("workflow-health"),
		// Workflow Health installs its own durable validation-work fence and
		// admission guard in the validation handlers.
		LifecycleConfiguredExternally: true,
		WriteTimeout:                  16 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			cancelSearchRegistration()
			return errors.Join(seedOwner.Close(ctx), db.Close())
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
