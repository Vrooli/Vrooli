package recipe

import (
	"context"
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"

	foodcatalog "nutrition-planner/internal/catalog"
	"nutrition-planner/internal/module"
	internal "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
	workspace "nutrition-planner/internal/workspace"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	s := internal.NewService(internal.NewSQLiteRepository(db, clock))
	w := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	return ModuleWithService(s, w, logger, db, clock)
}

func ModuleWithService(s internal.CollectionService, w workspace.Service, logger *log.Logger, db database.SQLTxExecutor, clock schedule.Clock) module.Module {
	handler := NewConnectHandler(s, w, logger).withCatalog(foodcatalog.NewSQLiteRepository(db, clock))
	handler.saveStarter = func(ctx context.Context, workspaceID, key string, revision int64) (internal.Recipe, error) {
		return starter.SaveRecipe(ctx, db, clock, workspaceID, key, revision)
	}
	p, h := connect.NewRecipeServiceHandler(handler)
	return module.Module{Name: "recipe", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: p, Handler: h}) }, Endpoints: Endpoints}
}
func Schema() string { return internal.Schema() }
