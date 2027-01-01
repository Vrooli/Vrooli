package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/modules"
	"channel-manager/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	"channel-manager/handlers/assistance"
	channelManagerH "channel-manager/handlers/channelmanager"
	healthH "channel-manager/handlers/health"
	"channel-manager/handlers/settings"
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
	scenarioID, err := storage.ScenarioNamespace("channel-manager")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve channel-manager storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

// fileRootPath is the template's mandatory file-store seam. Domain stores
// compose their relative paths from it rather than retaining startup root
// strings, so X-Vrooli-Test-Mode is honored independently per request.
func fileRootPath(ctx context.Context, roots *filerouting.RoutedRoots, class storage.Class, rel string) (string, error) {
	root, err := roots.Pick(ctx, class)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, rel), nil
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "channel-manager"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "channel-manager",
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
	dataRoot := strings.TrimSpace(os.Getenv("CHANNEL_MANAGER_DATA_DIR"))
	if dataRoot == "" {
		log.Fatal("CHANNEL_MANAGER_DATA_DIR is required; configure the immutable descriptor directory through the scenario lifecycle")
	}
	platforms, programs, err := core.LoadDescriptors(dataRoot)
	if err != nil {
		log.Fatalf("load channel-manager descriptors: %v", err)
	}
	clock := schedule.System()
	channelService, err := core.NewWithClock(platforms, programs, clock)
	if err != nil {
		log.Fatalf("validate channel-manager descriptors: %v", err)
	}
	declarationPath := strings.TrimSpace(os.Getenv("CHANNEL_MANAGER_DEVICE_CONTROL_DECLARATION_PATH"))
	if declarationPath == "" {
		declarationPath = filepath.Join(filepath.Dir(dataRoot), ".vrooli", "device-control", "consumer-declaration.json")
	}
	browserProfiles, err := core.LoadBrowserProfileDeclarations(declarationPath)
	if err != nil {
		log.Fatalf("load Channel Manager browser consumer declaration: %v", err)
	}
	channelService.SetBrowserProfileDeclarations(browserProfiles)
	channelStore := core.NewStore(db)
	if _, err := channelStore.Snapshot(context.Background(), channelService); err != nil {
		log.Fatalf("load channel-manager state: %v", err)
	}

	srv := server.New(
		server.Deps{Clock: clock, Logger: log.Default()},
		healthH.Module(db, "channel-manager-api", "1.0.0"),
		channelManagerH.ModuleWithClock(channelService, channelStore, clock),
		settings.Module(),
		assistance.Module(),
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

	authentication, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("Channel Manager authentication: %v", err)
	}
	config := apiserver.Config{
		Authentication: &authentication,
		Handler:        handler,
		Cleanup:        func(ctx context.Context) error { return db.Close() },
	}
	if localhttp.Supported {
		config.LocalOwnerSocket = localhttp.ScenarioNamespace("channel-manager")
	}
	if err := apiserver.Run(config); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
