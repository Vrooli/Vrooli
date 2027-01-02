package main

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"graphics-studio/internal/capabilities"
	internalcatalog "graphics-studio/internal/catalog"
	"graphics-studio/internal/imageengine"
	"graphics-studio/internal/modules"
	internalrelease "graphics-studio/internal/release"
	internalrender "graphics-studio/internal/render"
	"graphics-studio/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	capsH "graphics-studio/handlers/capabilities"
	catalogH "graphics-studio/handlers/catalog"
	composeH "graphics-studio/handlers/compose"
	generatorsH "graphics-studio/handlers/generators"
	healthH "graphics-studio/handlers/health"
	legibilityH "graphics-studio/handlers/legibility"
	postersH "graphics-studio/handlers/posters"
	releaseH "graphics-studio/handlers/release"
	renderH "graphics-studio/handlers/render"
	scaffoldH "graphics-studio/handlers/scaffold"
	surfacesH "graphics-studio/handlers/surfaces"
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
	scenarioID, err := storage.ScenarioNamespace("graphics-studio")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve graphics-studio storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "graphics-studio"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "graphics-studio",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	if err := internalcatalog.NewStore(db.Primary()).Seed(context.Background()); err != nil {
		log.Fatalf("catalog seed failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)
	imageClient := imageengine.NewClient()
	// The render store reaches authored generators through the catalog, which
	// is the single authority on what a generator is. A style bound to one that
	// is absent or unvalidated is refused by name rather than substituted.
	renderStore := internalrender.NewStoreWithGenerator(imageClient, imageClient).
		WithGeneratorStore(internalcatalog.NewStore(db.Primary()))
	// The release path's asset-studio capability. It resolves lazily so a
	// scenario that is not running becomes a named missing capability at the
	// moment of release rather than a startup failure — and so a model-backed
	// release refuses with that name instead of quietly shipping an
	// undisclosed synthetic image.
	assetPublisher := &internalrelease.AssetStudioPublisher{
		Resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "asset-studio")
		},
	}
	// The render store is the provenance source: a candidate's model, prompt
	// and seed are read from the render that produced them, never from the
	// caller asking for the release.
	releaseStore := internalrelease.NewStoreWithPublisherAndRoots(assetPublisher, renderStore, fileRoots, renderStore)

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "graphics-studio-api", "1.0.0", internalcatalog.NewStore(db.Primary()).AppliedSeedVersion),
		capsH.Module(capabilities.NewRegistry()),
		catalogH.Module(db.Primary()),
		composeH.Module(db.Primary()),
		renderH.Module(db.Primary(), renderStore),
		legibilityH.Module(),
		releaseH.Module(releaseStore),
		scaffoldH.Module(db.Primary()),
		generatorsH.Module(db.Primary()),
		surfacesH.Module(db.Primary()),
		postersH.Module(fileRoots),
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
