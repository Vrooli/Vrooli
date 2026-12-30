package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nutrition-planner/internal/access"
	internalAssistance "nutrition-planner/internal/assistance"
	"nutrition-planner/internal/capabilities"
	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/starter"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/eventpublisher"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/timerequests"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	_ "modernc.org/sqlite"

	artworkH "nutrition-planner/handlers/artwork"
	capsH "nutrition-planner/handlers/capabilities"
	captureH "nutrition-planner/handlers/capture"
	catalogH "nutrition-planner/handlers/catalog"
	cookingH "nutrition-planner/handlers/cooking"
	costH "nutrition-planner/handlers/cost"
	diagnosticsH "nutrition-planner/handlers/diagnostics"
	eligibilityH "nutrition-planner/handlers/eligibility"
	fastingH "nutrition-planner/handlers/fasting"
	healthH "nutrition-planner/handlers/health"
	inventoryH "nutrition-planner/handlers/inventory"
	jobsH "nutrition-planner/handlers/jobs"
	liveH "nutrition-planner/handlers/live"
	nutritionH "nutrition-planner/handlers/nutrition"
	planningH "nutrition-planner/handlers/planning"
	portabilityH "nutrition-planner/handlers/portability"
	profileH "nutrition-planner/handlers/profile"
	recipeH "nutrition-planner/handlers/recipe"
	routineH "nutrition-planner/handlers/routine"
	supplementH "nutrition-planner/handlers/supplement"
	timingH "nutrition-planner/handlers/timing"
	workspaceH "nutrition-planner/handlers/workspace"
	internalArtwork "nutrition-planner/internal/artwork"
	internalCost "nutrition-planner/internal/cost"
	internalEntitlements "nutrition-planner/internal/entitlements"
	internalFeedback "nutrition-planner/internal/feedback"
	internalInventory "nutrition-planner/internal/inventory"
	internalJobs "nutrition-planner/internal/jobs"
	internalNutrition "nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	"nutrition-planner/internal/plannerlink"
	internalPlanning "nutrition-planner/internal/planning"
	internalPortability "nutrition-planner/internal/portability"
	internalProfile "nutrition-planner/internal/profile"
	internalRecipe "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/reminders"
	"nutrition-planner/internal/routedblob"
	internalShopping "nutrition-planner/internal/shopping"
	internalTiming "nutrition-planner/internal/timing"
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
	// Every leased test workspace runs the same migrations and livechange
	// trigger installation before it becomes visible to routed requests.
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return modules.InitializeDatabase(ctx, pool)
	})
	if err := starter.EnsureDefault(context.Background(), db, schedule.System()); err != nil {
		log.Fatalf("starter library initialization failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)
	artworkBlobs := routedblob.New(fileRoots, "artwork")
	importImageBlobs := routedblob.New(fileRoots, "recipe-imports")
	if err := internalAssistance.MigrateLegacyImportImages(context.Background(), db, importImageBlobs); err != nil {
		log.Fatalf("recipe import image migration failed: %v", err)
	}

	activeDatasetID, err := internalWorkspace.LoadActiveDatasetID(primaryFileRoots.ConfigDir)
	if err != nil {
		log.Fatalf("local recovery selection is invalid: %v", err)
	}
	workspaceRepo := internalWorkspace.NewSQLiteRepository(db, schedule.System())
	localDatasets, err := workspaceRepo.List(context.Background(), internalWorkspace.LocalOwnerSubject)
	if err != nil {
		log.Fatalf("local dataset discovery failed: %v", err)
	}
	if activeDatasetID == "" && len(localDatasets) > 1 {
		slog.Warn("multiple legacy local datasets are retained; using the newest dataset and leaving the others untouched; see the migration-only recovery procedure in the Nutrition Planner runbook", "retained_dataset_count", len(localDatasets))
	}
	workspaceService, err := internalWorkspace.NewLocalServiceForRecovery(context.Background(), workspaceRepo, activeDatasetID)
	if err != nil {
		log.Fatalf("local dataset initialization failed: %v", err)
	}
	recipeService := internalRecipe.NewService(internalRecipe.NewSQLiteRepository(db, schedule.System()))
	artworkService := internalArtwork.NewService(internalArtwork.NewSQLite(db), internalArtwork.NewImageTools(), schedule.System(), artworkBlobs)
	artworkService.SetPromptConfigPath(filepath.Join(primaryFileRoots.ConfigDir, "artwork-prompts.json"))
	if err := artworkService.MigrateLegacyImages(context.Background()); err != nil {
		log.Fatalf("artwork image migration failed: %v", err)
	}
	profileService := internalProfile.NewService(internalProfile.NewSQLiteRepository(db, schedule.System()))
	clock := schedule.System()
	planRepo := internalPlanning.NewSQLiteRepository(db, clock)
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
	// Publish reminders as the "nutrition-planner-event-publisher" principal
	// once the operator issues it; until then they go out unauthenticated
	// and Settings shows whether vrooli-events accepted them.
	eventbus.UsePublisherCredentials(func(ctx context.Context, source string) (string, error) {
		return credentialauthority.ServiceCredential(eventpublisher.CredentialIdentity(source), eventpublisher.CredentialField)(ctx)
	})
	timingService := &timingH.Service{
		Timing:    internalTiming.NewStore(db),
		Links:     plannerlink.NewStore(db),
		Syncer:    plannerlink.Syncer{Store: plannerlink.NewStore(db), Client: newPlannerClient()},
		Reminders: reminders.NewStore(db),
		Sender:    reminders.Sender{Store: reminders.NewStore(db), Publisher: eventbus.NewDiscoveredClient(context.Background())},
		Plans:     planRepo,
		Prep:      planningHandler.ProjectPreparation,
		Intakes:   internalNutrition.NewMealIntakeRepository(db),
		Clock:     clock,
		BaseURL:   noticeBaseURL,
	}
	captureConfig := captureH.Config{
		FoodDataAPIKey:   strings.TrimSpace(os.Getenv("NUTRITION_FDC_API_KEY")),
		AIGatewayURL:     strings.TrimSpace(os.Getenv("AI_GATEWAY_URL")),
		ImportImageBlobs: importImageBlobs,
	}
	handler := server.NewHTTPHandler(
		db,
		fileRoots,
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
		fastingH.Module(db, schedule.System(), log.Default()),
		workspaceH.ModuleWithService(workspaceService, profileService, log.Default()),
		recipeH.ModuleWithService(recipeService, workspaceService, log.Default(), db, clock),
		portabilityH.ModuleWithSchedules(recipeService, workspaceService, planRepo, shoppingRepo, coverageService.Targets, profileService, coverageService.Intakes, coverageService.Supplements, internalPortability.NewSQLiteRestorer(db, schedule.System()), log.Default(), coverageService, db, costRepo, planningHandler.ProjectPreparation),
		profileH.ModuleWithServices(profileService, workspaceService, recipeService, log.Default(), planReviews),
		eligibilityH.ModuleWithWorkspace(workspaceService, log.Default()),
		liveH.Module(db, workspaceService),
		jobHandler.ModuleWithWeekly(weeklyDrafts, clock),
		planningHandler.ModuleWithCoverage(coverageService),
		timingH.Module(timingService, workspaceService),
	)

	// The routing control plane and test-mode markers are host-local only. The
	// kitchen API keeps local anonymous use on this computer, while forwarded
	// callers must present the verified installation owner.
	authConfig, err := access.AuthConfig(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}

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

	timingDone := make(chan struct{})
	go func() {
		defer close(timingDone)
		timingService.Run(ctx, func(ctx context.Context) ([]string, error) {
			owned, err := workspaceService.List(ctx, internalWorkspace.LocalOwnerSubject)
			ids := make([]string, 0, len(owned))
			for _, item := range owned {
				ids = append(ids, item.ID)
			}
			return ids, err
		})
	}()

	if err := apiserver.Run(apiserver.Config{
		Handler:        handler,
		Authentication: &authConfig,
		Cleanup: func(ctx context.Context) error {
			stopWeekly()
			for _, done := range []chan struct{}{weeklyDone, timingDone} {
				select {
				case <-done:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return db.Close()
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// newPlannerClient asks Personal Planner for time as the
// "nutrition-planner-time-requests" service principal. The credential is read
// on every call, so a grant issued while the app runs takes effect without a
// restart; until then every call reports the planner unavailable and the app
// reminds the person itself.
func newPlannerClient() plannerlink.Client {
	const app = "nutrition-planner"
	return plannerlink.NewTimeRequests(app, credentialauthority.ServiceCredential(timerequests.CredentialIdentity(app), timerequests.CredentialField))
}

// noticeBaseURL resolves the person-facing Nooch URL for links in planner
// blocks and reminders; "" when discovery cannot say.
func noticeBaseURL(ctx context.Context) string {
	base, err := discovery.ResolveExternalURLForNotice(ctx, "nutrition-planner")
	if err != nil {
		return ""
	}
	return base
}
