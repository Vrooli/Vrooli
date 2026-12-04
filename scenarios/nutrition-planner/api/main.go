package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"nutrition-planner/internal/capabilities"
	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/starter"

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

	artworkH "nutrition-planner/handlers/artwork"
	capsH "nutrition-planner/handlers/capabilities"
	captureH "nutrition-planner/handlers/capture"
	catalogH "nutrition-planner/handlers/catalog"
	cookingH "nutrition-planner/handlers/cooking"
	costH "nutrition-planner/handlers/cost"
	diagnosticsH "nutrition-planner/handlers/diagnostics"
	eligibilityH "nutrition-planner/handlers/eligibility"
	healthH "nutrition-planner/handlers/health"
	inventoryH "nutrition-planner/handlers/inventory"
	jobsH "nutrition-planner/handlers/jobs"
	nutritionH "nutrition-planner/handlers/nutrition"
	planningH "nutrition-planner/handlers/planning"
	portabilityH "nutrition-planner/handlers/portability"
	profileH "nutrition-planner/handlers/profile"
	recipeH "nutrition-planner/handlers/recipe"
	routineH "nutrition-planner/handlers/routine"
	supplementH "nutrition-planner/handlers/supplement"
	workspaceH "nutrition-planner/handlers/workspace"
	internalArtwork "nutrition-planner/internal/artwork"
	internalCost "nutrition-planner/internal/cost"
	internalEntitlements "nutrition-planner/internal/entitlements"
	internalFeedback "nutrition-planner/internal/feedback"
	internalInventory "nutrition-planner/internal/inventory"
	internalJobs "nutrition-planner/internal/jobs"
	internalNutrition "nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	internalPlanning "nutrition-planner/internal/planning"
	internalPortability "nutrition-planner/internal/portability"
	internalProfile "nutrition-planner/internal/profile"
	internalRecipe "nutrition-planner/internal/recipe"
	internalShopping "nutrition-planner/internal/shopping"
	internalWorkspace "nutrition-planner/internal/workspace"
)

// scenarioStorageRoots resolves all filesystem storage classes once at
// startup. Domain file stores receive the routed roots and select the
// request-appropriate class at their own storage seam.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("nutrition-planner")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve nutrition-planner storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "nutrition-planner"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "nutrition-planner",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := modules.InitializeDatabase(context.Background(), db); err != nil {
		log.Fatalf("database initialization failed: %v", err)
	}
	if err := starter.EnsureDefault(context.Background(), db, schedule.System()); err != nil {
		log.Fatalf("starter library initialization failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)

	workspaceService := internalWorkspace.NewService(internalWorkspace.NewSQLiteRepository(db, schedule.System()))
	recipeService := internalRecipe.NewService(internalRecipe.NewSQLiteRepository(db, schedule.System()))
	artworkService := internalArtwork.NewService(internalArtwork.NewSQLite(db), internalArtwork.NewImageTools(), schedule.System())
	profileService := internalProfile.NewService(internalProfile.NewSQLiteRepository(db, schedule.System()))
	clock := schedule.System()
	planRepo := internalPlanning.NewSQLiteHandoffRepository(db, clock)
	shoppingRepo := internalShopping.NewSQLiteRepository(db, clock)
	costRepo := internalCost.NewSQLiteRepository(db)
	planningHandler := planningH.NewConnectHandler(workspaceService, recipeService, profileService, planRepo, shoppingRepo, internalFeedback.NewSQLiteRepository(db, clock), log.Default(), internalShopping.Evidence{
		Inventory: internalInventory.NewSQLiteRepository(db), Costs: costRepo, Now: clock.Now,
	})
	weeklyDrafts := internalJobs.NewWeeklyStore(db)
	jobHandler := jobsH.NewConnectHandler(internalJobs.NewSQLiteRepository(db, clock), workspaceService, log.Default(), internalEntitlements.NewSQLiteRepository(db))
	coverageService := internalNutrition.NewSQLiteCoverageService(db, schedule.System(), recipeService)
	planReviews := eligibilityH.NewSavedPlanReviews(planRepo, clock, planeligibility.Scanner{
		Recipes: recipeService, Intakes: coverageService.MealIntakes, Prepared: coverageService.PreparedIntakes,
	})
	planningHandler.WithSavedPlanReviews(planReviews).WithPlanFacts(db)
	captureConfig := captureH.Config{
		FoodDataAPIKey: strings.TrimSpace(os.Getenv("NUTRITION_FDC_API_KEY")),
		AIGatewayURL:   strings.TrimSpace(os.Getenv("AI_GATEWAY_URL")),
	}
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "nutrition-planner-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		captureH.Module(db, clock, workspaceService, captureConfig),
		diagnosticsH.Module(db, workspaceService, artworkService, diagnosticsH.Config{
			Clock: clock, FoodLookupConfigured: captureConfig.FoodDataAPIKey != "", AIGatewayConfigured: captureConfig.AIGatewayURL != "",
			PersonalPlannerUIURL: os.Getenv("PERSONAL_PLANNER_UI_URL"), ResolveExternalURL: discovery.ResolveExternalURL,
		}),
		artworkH.Module(artworkService, workspaceService),
		catalogH.Module(db, schedule.System(), log.Default()),
		costH.Module(db, schedule.System(), log.Default()),
		cookingH.Module(db, schedule.System(), recipeService, workspaceService, log.Default()),
		inventoryH.Module(db, schedule.System(), log.Default()),
		nutritionH.ModuleWithCoverage(coverageService, planRepo, workspaceService, log.Default()),
		supplementH.Module(db, schedule.System(), log.Default()),
		routineH.Module(db, schedule.System(), log.Default()),
		workspaceH.ModuleWithService(workspaceService, log.Default()),
		recipeH.ModuleWithService(recipeService, workspaceService, log.Default(), db, clock),
		portabilityH.ModuleWithSchedules(recipeService, workspaceService, planRepo, shoppingRepo, coverageService.Targets, profileService, coverageService.Intakes, coverageService.Supplements, internalPortability.NewSQLiteRestorer(db, schedule.System()), log.Default(), coverageService, db, costRepo, planningHandler.ProjectPreparation),
		profileH.ModuleWithServices(profileService, workspaceService, recipeService, log.Default(), planReviews),
		eligibilityH.ModuleWithWorkspace(workspaceService, log.Default()),
		jobHandler.ModuleWithWeekly(weeklyDrafts, clock),
		planningHandler.ModuleWithCoverage(coverageService),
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

	ctx, stopWeekly := context.WithCancel(context.Background())
	defer stopWeekly()
	weeklyDone := make(chan struct{})
	generator := planningHandler.RecurringGenerator(coverageService.Routines)
	go func() {
		defer close(weeklyDone)
		ticker := clock.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := weeklyDrafts.RunDue(ctx, clock.Now(), generator); err != nil && ctx.Err() == nil {
				slog.Error("Weekly plan draft run failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C():
			}
		}
	}()

	if err := apiserver.Run(apiserver.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error {
			stopWeekly()
			select {
			case <-weeklyDone:
				return db.Close()
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
