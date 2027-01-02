package supplement

import (
	"context"
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement/supplement_v1connect"
	"nutrition-planner/internal/module"
	internal "nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	h := NewConnectHandler(internal.NewSQLiteRepository(db, clock), workspace.NewService(workspace.NewSQLiteRepository(db, clock)), logger)
	intakes := internal.NewIntakeRepository(db)
	h.intakes = &intakes
	h.recordIntake = func(ctx context.Context, item internal.Intake) (internal.Intake, error) {
		return internal.RecordIntake(ctx, db, clock, item)
	}
	return configModule(h)
}

func ModuleWithRepository(repo internal.Repository, ws workspace.Service, logger *log.Logger) module.Module {
	return configModule(NewConnectHandler(repo, ws, logger))
}

func configModule(h *connectHandler) module.Module {
	path, handler := connect.NewSupplementServiceHandler(h)
	return module.Module{Name: "supplement", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}
func Schema() string { return internal.Schema() }
