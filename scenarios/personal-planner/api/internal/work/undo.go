package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"personal-planner/internal/calendar"
)

const (
	commandCapture    = "capture"
	commandComplete   = "complete"
	commandReschedule = "reschedule"

	// Undo is an immediate affordance (a toast, the one-at-a-time stack), not
	// a durable history; older records are pruned on the next write.
	undoRetention = 7 * 24 * time.Hour
)

// saveUndo records the inverse of the command just applied. It must run after
// the command advanced the work revision.
func (s *Store) saveUndo(ctx context.Context, tx *sql.Tx, id, command string, payload any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	now := s.clock.Now().UTC()
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_undo_records WHERE created_at<?`, now.Add(-undoRetention).Format(time.RFC3339Nano)); err != nil {
		return "", err
	}
	token := s.newID()
	_, err = tx.ExecContext(ctx, `INSERT INTO work_undo_records(token,work_item_id,command,payload_json,revision_after,created_at)
		SELECT ?,id,?,?,revision,? FROM work_items WHERE id=?`, token, command, string(raw), now.Format(time.RFC3339Nano), id)
	return token, err
}

func (s *Store) Undo(ctx context.Context, token string) (WorkItem, error) {
	var out WorkItem
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.UndoTx(ctx, tx, token)
		return err
	})
	return out, err
}

// UndoTx reverses one command while the work is unchanged since it. Capture
// undo removes the work entirely and returns its last state.
func (s *Store) UndoTx(ctx context.Context, tx *sql.Tx, token string) (WorkItem, error) {
	if token == "" {
		return WorkItem{}, ErrInvalidWorkItem{"undo_token", "required"}
	}
	var id, command, payload string
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT work_item_id,command,payload_json,revision_after FROM work_undo_records WHERE token=?`, token).
		Scan(&id, &command, &payload, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrUndoUnavailable
	}
	if err != nil {
		return WorkItem{}, err
	}
	item, err := loadItem(ctx, tx, id)
	var missing ErrWorkItemNotFound
	if errors.As(err, &missing) {
		return WorkItem{}, ErrUndoUnavailable
	}
	if err != nil {
		return WorkItem{}, err
	}
	if item.Revision != revision {
		return WorkItem{}, ErrUndoUnavailable
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_undo_records WHERE token=?`, token); err != nil {
		return WorkItem{}, err
	}
	switch command {
	case commandCapture:
		var record captureUndo
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return WorkItem{}, err
		}
		return item, s.discardCapture(ctx, tx, item, record)
	case commandComplete:
		var record completion
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return WorkItem{}, err
		}
		if err := s.reopenTx(ctx, tx, id, record); err != nil {
			return WorkItem{}, err
		}
	case commandReschedule:
		var record reschedule
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return WorkItem{}, err
		}
		if err := s.revertReschedule(ctx, tx, item, record); err != nil {
			return WorkItem{}, err
		}
	default:
		return WorkItem{}, ErrUndoUnavailable
	}
	return loadItem(ctx, tx, id)
}

func (s *Store) revertReschedule(ctx context.Context, tx *sql.Tx, item WorkItem, record reschedule) error {
	if err := discardSlots(ctx, tx, record.Created); err != nil {
		return err
	}
	// Restore each released slot Calendar still accepts. A slot taken or
	// changed since stays released and the work keeps the rest of its
	// previous state.
	for _, allocation := range record.Released {
		if err := calendar.RestoreWorkSlots(ctx, tx, s.clock, []string{allocation}); err != nil && !(ErrPlacement{err}).Refused() {
			return err
		}
	}
	status := string(item.Status)
	if record.PreviousStatus != "" {
		status = record.PreviousStatus
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status=?,snoozed_until=?,triage_decision=?,goal_id=? WHERE id=?`,
		status, record.PreviousSnoozed, string(record.PreviousDecision), record.PreviousGoal, item.ID); err != nil {
		return err
	}
	if record.SnoozeRecord != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM work_item_snoozes WHERE id=?`, record.SnoozeRecord); err != nil {
			return err
		}
	}
	if record.PreviousStatus != "" && record.PreviousStatus != string(item.Status) {
		if err := s.recordEvent(ctx, tx, item.ID, eventRestored, struct{}{}); err != nil {
			return err
		}
	}
	if record.PreviousGoal != item.GoalID {
		if err := s.recordEvent(ctx, tx, item.ID, eventGoalChanged, goalChange{GoalID: record.PreviousGoal}); err != nil {
			return err
		}
	}
	return s.touch(ctx, tx, item.ID)
}

func discardSlots(ctx context.Context, tx *sql.Tx, ids []string) error {
	err := calendar.DiscardWorkSlots(ctx, tx, ids)
	var changed calendar.ErrAllocationRevisionConflict
	if errors.As(err, &changed) {
		return ErrUndoUnavailable
	}
	return err
}

// discardCapture removes work that was just captured, unless something else
// (focus, actuals, links, other commands) already refers to it.
func (s *Store) discardCapture(ctx context.Context, tx *sql.Tx, item WorkItem, record captureUndo) error {
	var referenced bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_sessions WHERE work_item_id=?1)
		OR EXISTS(SELECT 1 FROM manual_actuals WHERE work_item_id=?1)
		OR EXISTS(SELECT 1 FROM milestone_work_links WHERE work_item_id=?1)
		OR EXISTS(SELECT 1 FROM commitment_work_items WHERE work_item_id=?1)
		OR EXISTS(SELECT 1 FROM work_dependencies WHERE work_item_id=?1 OR predecessor_id=?1)
		OR EXISTS(SELECT 1 FROM calendar_allocations WHERE work_item_id=?1 AND id NOT IN (SELECT value FROM json_each(?2)))`,
		item.ID, mustJSON(record.Allocations)).Scan(&referenced); err != nil {
		return err
	}
	if referenced {
		return ErrUndoUnavailable
	}
	if err := discardSlots(ctx, tx, record.Allocations); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM work_item_steps WHERE work_item_id=?`,
		`DELETE FROM work_item_events WHERE work_item_id=?`,
		`DELETE FROM work_undo_records WHERE work_item_id=?`,
		`DELETE FROM work_capture_receipts WHERE work_item_id=?`,
		`DELETE FROM work_session_policies WHERE work_item_id=?`,
		`DELETE FROM work_dependency_sets WHERE work_item_id=?`,
		`DELETE FROM work_items WHERE id=?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, item.ID); err != nil {
			return err
		}
	}
	// A late retry of the undone capture must not bring it back.
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deleted_work_create_keys(key_digest) VALUES(?)`, record.KeyDigest)
	return err
}

func mustJSON(value []string) string {
	if value == nil {
		return "[]"
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}
