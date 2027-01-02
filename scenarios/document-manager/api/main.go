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

	"document-manager/internal/capabilities"
	"document-manager/internal/contentaccess"
	"document-manager/internal/corpus"
	"document-manager/internal/intake"
	"document-manager/internal/modules"
	internalretrieval "document-manager/internal/retrieval"
	"document-manager/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	capsH "document-manager/handlers/capabilities"
	contentH "document-manager/handlers/contentaccess"
	corpusH "document-manager/handlers/corpus"
	enrichmentH "document-manager/handlers/enrichment"
	healthH "document-manager/handlers/health"
	intakeH "document-manager/handlers/intake"
	retrievalH "document-manager/handlers/retrieval"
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
	scenarioID, err := storage.ScenarioNamespace("document-manager")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve document-manager storage namespace: %w", err)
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
	clean := filepath.Clean(rel)
	if filepath.IsAbs(rel) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("relative storage path escapes the selected root: %q", rel)
	}
	return filepath.Join(root, clean), nil // #nosec G703 -- clean is rejected when it escapes the routed storage root.
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "document-manager"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "document-manager",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return database.EnsureSchemas(ctx, pool, modules.AllSchemas()...)
	})
	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)

	intakeService := intake.NewService(intake.NewSQLiteRepository(db), intake.RoutedFileStore{Roots: fileRoots, RootPath: func(ctx context.Context, key string) (string, error) {
		return fileRootPath(ctx, fileRoots, storage.ClassData, filepath.Join("documents", key))
	}}, intake.CommandPDFClassifier{})
	corpusService := corpus.NewService(corpus.NewSQLiteRepository(db))
	grants := contentaccess.SQLGrants{DB: db, Now: time.Now}
	contentHandler := contentH.Handler{
		Ingest: contentaccess.OwnedIngest{Intake: intakeService, Grants: grants, Now: time.Now},
		Content: contentaccess.Service{Documents: contentaccess.IntakeMetadata{Intake: intakeService}, Originals: contentaccess.RoutedOriginals{Directory: func(ctx context.Context) (string, error) {
			return fileRootPath(ctx, fileRoots, storage.ClassData, "documents")
		}}, Grants: grants, Now: time.Now},
	}
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	authConfig = authConfig.WithScenarioAuthenticator("document-manager")

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "document-manager-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		intakeH.ModuleWithService(intakeService, &corpusService),
		contentH.Module(contentHandler),
		corpusH.Module(db),
		enrichmentH.Module(db),
		retrievalH.Module(db),
	)
	internalretrieval.Register(context.Background(), filepath.Join("..", ".vrooli", "search.json"), log.Default())

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	testRouting := devrouting.NewService(db, fileRoots)
	devrouting.RegisterWithFileRootsService(rootMux, db, fileRoots, testRouting)

	rootMux.Handle("/", srv.Handler())

	// Bind marked requests to the exact paired database and file lease.
	handler := testRouting.PinnedTestModeMiddleware(rootMux)

	if err := apiserver.Run(apiserver.Config{
		Handler:        handler,
		Authentication: &authConfig,
		Cleanup:        func(ctx context.Context) error { return db.Close() },
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
