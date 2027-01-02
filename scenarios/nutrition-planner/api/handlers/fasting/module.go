package fasting

import (
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/fasting/fasting_v1connect"
	internal "nutrition-planner/internal/fasting"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/workspace"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	repo := internal.NewSQLiteRepository(db, clock)
	ws := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	path, handler := connect.NewFastingServiceHandler(NewConnectHandler(repo, ws, logger))
	return module.Module{Name: "fasting", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}, Endpoints: Endpoints}
}

func Schema() string { return internal.Schema() }
