package main

import (
	"context"
	"database/sql"
	"fmt"

	"web-console/internal/dbx"
	"web-console/internal/sessionstore"
)

// A terminal recovery replaces the pane, not the conversation. Move the
// revisioned goal with the recovery edge so stale workers cannot save over it.
// Built-in goals come from the harness and must be observed there instead.
func moveRecoveredGoal(ctx context.Context, tx *sql.Tx, from, to string) error {
	c := &conversationGoals{db: tx}
	r, err := c.load(ctx, from)
	if err != nil || r.Goal == nil || r.Goal.Mode != "managed" {
		return err
	}
	old, err := sessionstore.GetTx(ctx, tx, from)
	if err != nil {
		return err
	}
	next, err := sessionstore.GetTx(ctx, tx, to)
	if err != nil {
		return err
	}
	if !old.RecoveredAs(next) ||
		old.LaunchMode != sessionstore.LaunchModeTerminalPTY || next.LaunchMode != sessionstore.LaunchModeTerminalPTY ||
		r.Binding != goalBinding(old, "", old.AgentSessionID) {
		return nil
	}
	// A goal already created on the replacement always wins.
	result, err := tx.ExecContext(ctx, "UPDATE OR IGNORE conversation_goals SET session_id=? WHERE session_id=?", to, from)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	r.Binding = goalBinding(next, "", next.AgentSessionID)
	if err := c.save(ctx, to, &r); err != nil {
		return err
	}

	// Keep both sides of handoffs navigable after either endpoint recovers.
	related := map[string]bool{r.Goal.ParentID: true}
	for _, link := range r.Goal.Links {
		related[link.SessionID] = true
	}
	for id := range related {
		if id == "" || id == from || id == to {
			continue
		}
		other, err := c.load(ctx, id)
		if err != nil {
			return err
		}
		if other.Goal == nil {
			continue
		}
		changed := false
		if other.Goal.ParentID == from {
			other.Goal.ParentID = to
			changed = true
		}
		for i, link := range other.Goal.Links {
			if link.SessionID == from {
				other.Goal.Links[i].SessionID = to
				changed = true
			}
		}
		if changed {
			if err := c.save(ctx, id, &other); err != nil {
				return err
			}
		}
	}
	return nil
}

// Replay only recorded recovery edges for goals stranded by older builds.
// Check every hop, including intermediate replacements that later crashed.
func repairRecoveredGoals(ctx context.Context, db dbx.Handle) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT g.session_id FROM conversation_goals g
		JOIN sessions s ON s.id=g.session_id
		WHERE s.recovered_into<>'' AND json_extract(g.record,'$.Goal.mode')='managed'`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		seen := map[string]bool{}
		for id != "" && !seen[id] {
			seen[id] = true
			var to string
			err := tx.QueryRowContext(ctx, `SELECT s.recovered_into FROM sessions s
				JOIN conversation_goals g ON s.id=g.session_id
				JOIN sessions dest ON dest.id=s.recovered_into
				WHERE s.id=? AND NOT EXISTS (SELECT 1 FROM conversation_goals WHERE session_id=dest.id)`, id).Scan(&to)
			if err == sql.ErrNoRows {
				break
			}
			if err != nil {
				return err
			}
			if err := moveRecoveredGoal(ctx, tx, id, to); err != nil {
				return fmt.Errorf("recover goal %s: %w", id, err)
			}
			id = to
		}
	}
	return tx.Commit()
}
