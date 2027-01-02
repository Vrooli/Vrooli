package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"seo-optimizer-api/internal/planning"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/workspace"
)

// Read the approved revision under the project lock. Never take the
// destination, owner service address or article body from the command.
func registerPlanningRoutes(db *sql.DB) {
	planningRoutes(http.DefaultServeMux, db, planning.Connected())
}

func planningRoutes(mux *http.ServeMux, db *sql.DB, owners planning.Owners) {
	mux.HandleFunc("POST /api/v1/planning", requireSameOrigin(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := workspaceActor(w, r)
		if !ok {
			return
		}
		var cmd planning.Command
		if workspaceInput(w, r, &cmd) != nil || cmd.Owner() == "" {
			workspaceReply(w, nil, errWorkspaceBody)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		tx, p, err := workspace.Begin(ctx, db, actor, cmd.Project)
		if err != nil {
			workspaceReply(w, nil, err)
			return
		}
		defer tx.Rollback()
		if settings.Allows(ctx, tx, p, cmd.Owner()) != nil {
			workspaceJSON(w, 403, map[string]string{"error": "Enable this connection in site settings first."})
			return
		}
		rec, err := workspace.Get(ctx, tx, p, "planning", "board")
		if err != nil {
			workspaceReply(w, nil, err)
			return
		}
		var board planning.Board
		if rec.Revision != cmd.Revision || p.ScopeChangedAt.After(rec.UpdatedAt) || planning.Validate(rec.Data) != nil || json.Unmarshal(rec.Data, &board) != nil {
			workspaceJSON(w, 409, map[string]string{"error": "The plan or site has changed. Refresh and review this brief."})
			return
		}
		for _, t := range board.Tasks {
			if t.ID != cmd.Task {
				continue
			}
			result, err := owners.Run(ctx, cmd, p.URL, t)
			if err != nil {
				workspaceJSON(w, 502, map[string]string{"error": err.Error()})
				return
			}
			workspaceJSON(w, 200, result)
			return
		}
		workspaceReply(w, nil, sql.ErrNoRows)
	}))
}
