package cooking

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/vrooli/api-core/database"
)

// ReplaceSessions replaces this workspace's session history inside the caller's
// restore transaction. Old operation receipts belong to the previous session
// state and must not short-circuit updates to the restored state.
func ReplaceSessions(ctx context.Context, tx *sql.Tx, workspaceID string, sessions []Session) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM cooking_session_events WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cooking_sessions WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	for _, session := range sessions {
		session.WorkspaceID = workspaceID
		if err := insertSession(ctx, tx, session); err != nil {
			return err
		}
	}
	return nil
}

func insertSession(ctx context.Context, db database.SQLExecutor, s Session) error {
	completed, err := json.Marshal(s.CompletedSteps)
	if err != nil {
		return err
	}
	timers, err := json.Marshal(s.Timers)
	if err != nil {
		return err
	}
	finished := ""
	if !s.FinishedAt.IsZero() {
		finished = stamp(s.FinishedAt)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO cooking_sessions(
		workspace_id,session_id,recipe_id,recipe_revision,method_id,scale,current_step_index,completed_steps_json,
		timers_json,status,actual_yield,yield_unit,version,started_at,updated_at,finished_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, s.WorkspaceID, s.ID, s.RecipeID, s.RecipeRevision, s.MethodID,
		s.Scale, s.CurrentStepIndex, string(completed), string(timers), s.Status, s.ActualYield, s.YieldUnit,
		s.Version, stamp(s.StartedAt), stamp(s.UpdatedAt), finished)
	return err
}
