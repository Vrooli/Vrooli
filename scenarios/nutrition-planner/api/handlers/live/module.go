// Package live mounts the shared generated live change feed for the active
// Nutrition Planner workspace.
package live

import (
	"context"
	"errors"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/livechange"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/workspace"
)

var errNoWorkspace = errors.New("live changes: no owned workspace")

type handler struct {
	db         *database.RoutedDB
	workspaces workspace.Service
}

// Module mounts the shared generated ChangeFeedService on the normal Connect
// ingress. Scope is always the server-derived local owner's active workspace;
// the generated request carries only the previous cursor.
func Module(db *database.RoutedDB, workspaces workspace.Service) module.Module {
	h := &handler{db: db, workspaces: workspaces}
	path, liveHandler := livechange.NewHandler(h.cursor)
	return module.Module{Name: "live", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: liveHandler})
	}}
}

func (h *handler) cursor(ctx context.Context) (string, error) {
	if h == nil || h.db == nil || h.workspaces == nil {
		return "", errNoWorkspace
	}
	items, err := h.workspaces.List(ctx, workspace.LocalOwnerSubject)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", errNoWorkspace
	}
	// The workspace service returns the active local dataset first. Scoping
	// the opaque cursor by workspace keeps revisions from different datasets
	// from being compared as the same change stream.
	workspaceID := items[0].ID
	pool, err := h.db.PoolForContext(ctx)
	if err != nil {
		return "", err
	}
	datasetCursor, err := livechange.SQLiteCursor(ctx, pool)
	if err != nil {
		return "", err
	}
	return livechange.ScopedCursor(workspaceID, datasetCursor), nil
}
