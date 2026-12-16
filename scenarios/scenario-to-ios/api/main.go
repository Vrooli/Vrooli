package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"scenario-to-ios/internal/builds"
	"scenario-to-ios/internal/capabilities"
	"scenario-to-ios/internal/distribution"
	"scenario-to-ios/internal/journeys"
	"scenario-to-ios/internal/modules"
	"scenario-to-ios/internal/readiness"
	"scenario-to-ios/internal/releases"
	"scenario-to-ios/internal/server"
	"scenario-to-ios/internal/targets"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/operatorsession"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	validationmatrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	_ "modernc.org/sqlite"

	buildsH "scenario-to-ios/handlers/builds"
	capsH "scenario-to-ios/handlers/capabilities"
	distributionH "scenario-to-ios/handlers/distribution"
	healthH "scenario-to-ios/handlers/health"
	journeysH "scenario-to-ios/handlers/journeys"
	readinessH "scenario-to-ios/handlers/readiness"
	releasesH "scenario-to-ios/handlers/releases"
	targetsH "scenario-to-ios/handlers/targets"
)

// scenarioStorageRoots resolves all filesystem storage classes once at
// startup. File writers must select their class through fileRootPath so a
// test-mode request uses the lease-owned root instead of the live tree.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("scenario-to-ios")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve scenario-to-ios storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "scenario-to-ios"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "scenario-to-ios",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)
	matrixStore, err := validationmatrix.NewFileStore(filepath.Join(primaryFileRoots.DataDir, "validation-matrices"))
	if err != nil {
		log.Fatalf("validation matrix storage configuration failed: %v", err)
	}
	prober := targets.Prober{GOOS: runtime.GOOS}
	// No Apple toolchain runs on Linux, so a macOS bridge node is this ramp's
	// normal execution path rather than a fallback. Without a bridge source the
	// inventory can only ever answer "no registered macOS bridge node",
	// regardless of what the fleet actually holds.
	bridgeToken := os.Getenv("VROOLI_BRIDGE_API_TOKEN")
	// Discovery can use this machine's enrolled operator session for the
	// fixed host probe. Release execution keeps its own configured authority.
	inventoryClient := validationmatrix.NewClient("", bridgeToken, nil,
		validationmatrix.WithPlatform("ios"),
		validationmatrix.WithTokenProvider(operatorsession.LocalOwnerTokenProvider()))
	bridgeSources := []deliveryramp.BridgeSource{inventoryClient}
	bridgeClient := validationmatrix.NewClient("", bridgeToken, nil, validationmatrix.WithPlatform("ios"))
	discoverTargets := func(ctx context.Context) (deliveryramp.Inventory, error) {
		return targets.Discover(ctx, prober, bridgeSources...)
	}
	builder := builds.Builder{GOOS: runtime.GOOS}
	iosPlan := journeys.Plan()
	journeySelection := validationmatrix.JourneySelection{
		JourneyID:     iosPlan.ID,
		DisplayName:   "iOS generated-app conformance",
		SourcePath:    "internal/journeys/plan.go",
		ExecutionMode: "platform",
		Required:      true,
		Category:      "ios",
		Requirements:  []string{"macOS simulator or iOS bridge", "device-control lease", "BAS WebView flow"},
		Safety:        validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true},
	}
	journeyRunner := func(ctx context.Context, request deliveryramp.DriverRequest) (deliveryramp.JourneyResult, error) {
		return (journeys.Driver{GOOS: runtime.GOOS}).Execute(ctx, request)
	}
	matrixExecutor := releases.MirrorReleaseGuard{Next: releases.Executor{JourneyPlan: iosPlan, RunJourney: journeyRunner}}
	// The bridge executor must not be the local one. A Linux host cannot build
	// or boot an iOS simulator, so running a "bridge" cell locally could only
	// fail or, worse, attribute a local result to a remote target.
	executors := validationmatrix.Executors{Local: matrixExecutor}
	if bridgeClient != nil {
		executors.Bridge = releases.MirrorReleaseGuard{Next: bridgeClient}
	}
	matrixService := validationmatrix.NewService(
		matrixStore,
		executors,
		validationmatrix.WithCatalogResolver(releases.Catalog{Probe: prober, Journey: journeySelection}),
	)
	matrixService.RecoverStale()
	matrixHandler := validationmatrix.NewHandler(matrixService)
	readinessProbe := readiness.Probe{
		// External Apple prerequisites must come from an owner-produced
		// readiness receipt. Caller-controlled environment booleans are not proof
		// of enrollment, identity, signing, TestFlight access, or store review.
		// The build-host rung is derived from live fleet state rather than an
		// environment flag. A remembered flag can claim a macOS host that is not
		// there, which is exactly what the ladder exists to prevent.
		ObserveBuildHost: readiness.BuildHostObserver(discoverTargets),
	}
	distributor := distribution.Distributor{
		DeveloperProgram: readinessProbe.DeveloperProgram,
		SigningReference: readinessProbe.SigningReference,
		TestFlightAccess: readinessProbe.TestFlightAccess,
		AppStoreListing:  readinessProbe.AppStoreListing,
	}

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "scenario-to-ios-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		buildsH.Module(builder),
		targetsH.Module(prober, bridgeSources...),
		journeysH.Module(),
		readinessH.Module(readinessProbe),
		distributionH.Module(distributor),
		releasesH.Module([]*validationmatrix.Handler{matrixHandler}, releasesH.Surface{
			Probe:        discoverTargets,
			ChapterCount: len(iosPlan.Steps),
		}),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)

	if err := apiserver.Run(apiserver.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error { return db.Close() },
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
