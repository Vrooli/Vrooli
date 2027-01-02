package handlers

import (
	"context"
	"net/http"

	"workspace-sandbox/internal/types"
)

type sandboxList func(context.Context, *types.ListFilter) (*types.ListResult, error)
type archiveList func(context.Context, types.ArchiveListFilter) ([]*types.DiffArchive, int, error)

// InventoryRoutes exposes the ordinary inventory queries without a process
// starter, host driver, mounts, project roots or a sandbox mutation service.
// The browser can inspect an isolated inventory and open or cancel a dialog.
func InventoryRoutes(active sandboxList, history archiveList) http.Handler {
	h := &Handlers{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/sandboxes", func(w http.ResponseWriter, r *http.Request) { h.listSandboxes(w, r, active) })
	mux.HandleFunc("GET /api/v1/sandboxes/history", func(w http.ResponseWriter, r *http.Request) { h.listHistory(w, r, history) })
	return mux
}
