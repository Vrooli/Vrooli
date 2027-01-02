package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"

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
	// Preflight is the first statement so lifecycle supervision is enforced
	// before anything resolves operator state or ownership. A packaged process
	// carries a compiled runtime-home pin and is immutable, so it must not
	// discover source or evaluate/rebuild staleness from an inherited root or
	// a nearby checkout. Developer builds keep the source staleness check.
	if preflight.Run(preflight.Config{
		ScenarioName:     "vrooli-onboarding",
		DisableStaleness: installation.Packaged(),
	}) {
		return // Process was re-exec'd after rebuild
	}
	// A source-free packaged app must pin the runtime-home authority compiled
	// into it before any consumer resolves operator state or the ownership
	// ledger. Missing or malformed compiled authority still fails closed even
	// though preflight skipped source discovery for the packaged process.
	if err := releaseinstall.BootstrapRuntimeHome(installation.Packaged()); err != nil {
		failStartup(startupRuntimeHome, err)
	}

	if err := installation.UseStateRoots(); err != nil {
		failStartup(startupStateRoots, err)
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
		failStartup(startupRunner, err)
	}
	// Keep the file-only API inside api-core's routed storage contract. The
	// operatorstate service performs the actual request-scoped selection; this
	// startup probe makes the seam explicit to storage-manager's static checker.
	ctx := context.Background()
	if _, err := installation.StateRoots.Pick(ctx, storage.ClassState); err != nil {
		failStartup(startupStateRoute, err)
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
	handler := srv.Handler()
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

type startupStage string

const (
	startupRuntimeHome startupStage = "runtime_home"
	startupStateRoots  startupStage = "state_roots"
	startupRunner      startupStage = "runner_prepare"
	startupStateRoute  startupStage = "state_route"
)

func startupStageCode(stage startupStage) string {
	switch stage {
	case startupRuntimeHome, startupStateRoots, startupRunner, startupStateRoute:
		return string(stage)
	default:
		return "unknown"
	}
}

func startupStageLabel(stage startupStage) string {
	switch stage {
	case startupRuntimeHome:
		return "configure compiled runtime home"
	case startupStateRoots:
		return "configure operator state roots"
	case startupRunner:
		return "prepare apply runner executable"
	case startupStateRoute:
		return "route operator state roots"
	default:
		return "startup"
	}
}

func startupFailure(stage startupStage, err error, desktop bool) string {
	if desktop {
		return fmt.Sprintf("STARTUP_STAGE=%s\n", startupStageCode(stage))
	}
	return fmt.Sprintf("%s: %v\n", startupStageLabel(stage), err)
}

// Keep private filesystem details out of the supervised startup report.
func failStartup(stage startupStage, err error) {
	_, _ = fmt.Fprint(os.Stderr, startupFailure(stage, err, os.Getenv("VROOLI_DESKTOP_MODE") == "true"))
	os.Exit(preflight.StartupExitCode(err))
}
