package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	searchregister "github.com/vrooli/searchregister-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/engine"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/server"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	_ "modernc.org/sqlite"
)

func main() {
	// A source-free packaged app must pin the runtime-home authority compiled
	// into it before any consumer resolves operator state or the ownership
	// ledger. Source/developer builds carry no compiled authority and keep
	// resolving from their source contract.
	if err := releaseinstall.BootstrapRuntimeHome(installation.Packaged()); err != nil {
		failStartup("configure compiled runtime home", err)
	}
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "vrooli-onboarding",
	}) {
		return // Process was re-exec'd after rebuild
	}

	if err := installation.UseStateRoots(); err != nil {
		failStartup("configure operator state roots", err)
	}

	// Runner mode executes one accepted apply run and exits. It is deliberately
	// ahead of every server concern below: a runner opens no listener, claims
	// no port, and registers no routes, so an apply in flight never competes
	// with the API it was spawned from.
	if id, ok := engine.RunnerRequest(os.Args[1:]); ok {
		if err := engine.Run(context.Background(), id); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "apply runner: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := engine.PrepareRunner(); err != nil {
		failStartup("prepare apply runner executable", err)
	}
	// Keep the file-only API inside api-core's routed storage contract. The
	// operatorstate service performs the actual request-scoped selection; this
	// startup probe makes the seam explicit to storage-manager's static checker.
	ctx := context.Background()
	if _, err := installation.StateRoots.Pick(ctx, storage.ClassState); err != nil {
		failStartup("route operator state roots", err)
	}
	if err := engine.Tidy(); err != nil {
		slog.Default().Warn("onboarding apply retention cleanup unavailable", "error", err)
	}
	// The onboarding API is file-authoritative, but test-genie still needs the
	// standard routed control surface to prove destructive workflows cannot use
	// a live pool. This private in-memory pool stores no onboarding state.
	routingDB, err := database.Open(ctx, database.Config{
		Driver:       database.DriverSQLite,
		DSN:          "file:vrooli-onboarding-routing?mode=memory&cache=shared",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		panic("configure onboarding test routing: " + err.Error())
	}
	if err := database.EnsureSchemas(ctx, routingDB.Primary()); err != nil {
		panic("configure onboarding test schemas: " + err.Error())
	}
	srv := server.New(signin.Config())
	devrouting.RegisterWithFileRoots(srv, routingDB, installation.StateRoots)
	handler := apihttp.TestModeMiddleware(srv.Handler())
	if repoRoot, err := repocontract.ResolveRepoRoot(); err == nil {
		go searchregister.Register(ctx, searchregister.Config{
			ScenarioID:     "vrooli-onboarding",
			SearchFilePath: filepath.Join(repoRoot, "scenarios", "vrooli-onboarding", ".vrooli", "search.json"),
			Logger:         log.Default(),
		})
	} else {
		slog.Default().Warn("configuration search registration skipped", "scenario", "vrooli-onboarding", "error", err)
	}

	working, stopWork := context.WithCancel(ctx)
	go srv.Work(working)

	// Start server with graceful shutdown (port from API_PORT env var)
	if err := apiserver.Run(apiserver.Config{
		Handler:        handler,
		Authentication: nil,
		// A move that is cut off here goes on from its journal at the next start.
		Cleanup: func(context.Context) error { stopWork(); return routingDB.Close() },
	}); err != nil {
		panic("onboarding server failed: " + err.Error())
	}
}

// Keep private filesystem details out of the supervised startup report.
func failStartup(stage string, err error) {
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		fmt.Fprintf(os.Stderr, "%s failed\n", stage)
	} else {
		fmt.Fprintf(os.Stderr, "%s: %v\n", stage, err)
	}
	os.Exit(preflight.StartupExitCode(err))
}
