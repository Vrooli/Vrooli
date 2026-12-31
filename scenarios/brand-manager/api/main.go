package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"brand-manager/handlers/alerts"
	"brand-manager/handlers/guides"
	"brand-manager/internal/agentpolicy"
	"brand-manager/internal/catalog"
	"brand-manager/internal/delivery"
	"brand-manager/internal/generation"
	guideStore "brand-manager/internal/guides"
	"brand-manager/internal/intake"
	"brand-manager/internal/modules"
	"brand-manager/internal/server"
	"brand-manager/internal/workspace"
	"time"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"

	applyH "brand-manager/handlers/apply"
	assetsH "brand-manager/handlers/assets"
	assignmentsH "brand-manager/handlers/assignments"
	brandsH "brand-manager/handlers/brands"
	candidatesH "brand-manager/handlers/candidates"
	designH "brand-manager/handlers/design"
	discoveryH "brand-manager/handlers/discovery"
	generationH "brand-manager/handlers/generation"
	healthH "brand-manager/handlers/health"
	stylesH "brand-manager/handlers/styles"
	validationH "brand-manager/handlers/validation"
)

// Allow an explicit asset volume. Otherwise keep original artwork with the library.
func assetsBaseDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("ASSETS_PATH")); dir != "" {
		return dir, nil
	}
	root, err := workspace.Root()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "assets"), nil
}

// scenariosBaseDir resolves the directory that contains scenario source trees
// the apply domain writes brand files into (one subdirectory per scenario).
// Resolution order:
//
//  1. SCENARIOS_PATH env — the canonical override.
//  2. SCENARIOS_DIR env — alias accepted for symmetry with the old REST surface.
//  3. "scenarios" relative to the working directory — the repo's scenarios root
//     when the control plane runs apply from the repository root.
//
// Apply guards every write to stay within the resolved target scenario's
// directory (see internal/apply/workspace.go), so a missing or misconfigured
// root simply yields "scenario not found" rather than an unsafe write.
func scenariosBaseDir() string {
	for _, key := range []string{"SCENARIOS_PATH", "SCENARIOS_DIR"} {
		if dir := strings.TrimSpace(os.Getenv(key)); dir != "" {
			return dir
		}
	}
	// Anchor to the repo root when the lifecycle provides it: the process CWD is
	// the api/ directory, so a bare "scenarios" would resolve to
	// scenarios/brand-manager/api/scenarios and never find a target scenario.
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Join(root, "scenarios")
	}
	return "scenarios"
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "brand-manager"}) {
		return
	}

	if err := intake.ApplyPending(); err != nil {
		log.Printf("Library change failed, keeping prior workspace: %v", err)
	}
	assetsDir, err := assetsBaseDir()
	if err != nil {
		log.Fatalf("assets configuration failed: %v", err)
	}

	dsn, err := workspace.IndexDSN()
	if err != nil {
		log.Fatalf("workspace index: %v", err)
	}
	db, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn,
		Scenario:     "brand-manager",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}

	stylesSvc, err := buildStylesService(db, schedule.System())
	if err != nil {
		log.Fatalf("styles seed failed: %v", err)
	}
	candidatesSvc, assetsSvc, brandsSvc := buildCandidatesService(db, schedule.System(), assetsDir, log.Default(), stylesSvc)

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "brand-manager-api", "1.0.0"),
		assetsH.Module(db, schedule.System(), log.Default(), assetsDir),
		assignmentsH.Module(db, schedule.System(), log.Default()),
		brandsH.Module(db, schedule.System(), log.Default()),
		candidatesH.Module(db, schedule.System(), log.Default(), candidatesSvc),
		stylesH.Module(stylesSvc, log.Default()),
		// Generation owns no table; it composes the brands + assets domains
		// behind two adapters and writes generated images into the same assets
		// tree (hence assetsDir). The provider chain is built from the
		// environment (OLLAMA_ROLE, OPENROUTER_API_KEY, …).
		generationH.Module(db, schedule.System(), log.Default(), assetsDir),
		// Apply owns no table; it composes the brands + assets + assignments
		// domains and writes brand files into a target scenario's source tree
		// (scenariosDir) using the same assets blob root (assetsDir) for image
		// bytes.
		applyH.Module(db, schedule.System(), log.Default(), scenariosBaseDir(), assetsDir),
		// Discovery owns no table; it scans a scenario's source tree
		// (scenariosDir) for branding state and imports the inferred draft as a
		// new brand through the brands domain.
		discoveryH.Module(db, schedule.System(), log.Default(), scenariosBaseDir()),
		// Design owns no table; it composes the brands domain behind one adapter
		// and renders a brand into a canonical DESIGN.md document (read-only).
		designH.Module(db, schedule.System(), log.Default()),
		// Branding validation: the served ScenarioValidationService test-genie's
		// `branding` delegated phase calls. brand-manager both authors and
		// validates branding, so the provider lives in this one scenario.
		validationH.Module(),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)
	if err := workspace.Register(rootMux, db.Primary()); err != nil {
		log.Fatal(err)
	}
	stopCatalog := catalog.Register(rootMux)
	delivery.Register(rootMux)
	intake.Register(rootMux)
	stopBackups := intake.StartBackups()
	guides.Register(rootMux, guideStore.Shares{Root: workspace.Root, Now: time.Now})
	alerts.Register(rootMux, workspace.Settings)
	generationH.RegisterVoice(rootMux, generation.NewOllamaProvider(""))

	// Logo page binary endpoints (candidate thumbnails, the brand mark). Exact
	// paths so the Connect catch-all below still owns every RPC.
	registerLogoAssetRoutes(rootMux, logoAssetsHandler{candidates: candidatesSvc, assets: assetsSvc, brands: brandsSvc})

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(agentpolicy.Middleware(rootMux))

	if err := apiserver.Run(apiserver.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error { stopCatalog(); stopBackups(); return db.Close() },
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
