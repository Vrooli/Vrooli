package planning

import (
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"

	"nutrition-planner/internal/cost"
	feedback "nutrition-planner/internal/feedback"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	profile "nutrition-planner/internal/profile"
	recipe "nutrition-planner/internal/recipe"
	shopping "nutrition-planner/internal/shopping"
	workspace "nutrition-planner/internal/workspace"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	h := NewConnectHandler(workspace.NewService(workspace.NewSQLiteRepository(db, clock)), recipes, profile.NewService(profile.NewSQLiteRepository(db, clock)), internal.NewSQLiteHandoffRepository(db, clock), shopping.NewSQLiteRepository(db, clock), feedback.NewSQLiteRepository(db, clock), logger, shopping.Evidence{Inventory: inventory.NewSQLiteRepository(db), Costs: cost.NewSQLiteRepository(db), Now: clock.Now})
	return h.WithPlanFacts(db).ModuleWithCoverage(nutrition.NewSQLiteCoverageService(db, clock, recipes))
}

func (h *connectHandler) WithPlanFacts(db database.SQLExecutor) *connectHandler {
	h.planFacts = db
	return h
}

func ModuleWithServices(workspaces workspace.Service, recipes recipe.Service, profiles profile.Service, plans internal.Repository, shoppingRepo shopping.Repository, feedbackRepo feedback.Repository, logger *log.Logger, evidence ...shopping.Evidence) module.Module {
	return ModuleWithCoverage(workspaces, recipes, profiles, plans, shoppingRepo, feedbackRepo, logger, nil, evidence...)
}

func ModuleWithCoverage(workspaces workspace.Service, recipes recipe.Service, profiles profile.Service, plans internal.Repository, shoppingRepo shopping.Repository, feedbackRepo feedback.Repository, logger *log.Logger, coverage *nutrition.CoverageService, evidence ...shopping.Evidence) module.Module {
	return NewConnectHandler(workspaces, recipes, profiles, plans, shoppingRepo, feedbackRepo, logger, evidence...).ModuleWithCoverage(coverage)
}

func (h *connectHandler) ModuleWithCoverage(coverage *nutrition.CoverageService) module.Module {
	h.coverage = coverage
	path, handler := connect.NewPlanningServiceHandler(h)
	return module.Module{Name: "planning", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}
func Schema() string { return internal.Schema() + "\n" + shopping.Schema() + "\n" + feedback.Schema() }
