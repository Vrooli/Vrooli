package work

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

func lifecycleDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

const workAllocations = "SELECT id FROM calendar_allocations WHERE work_item_id=?"
const workProposals = `SELECT id FROM placement_proposals WHERE work_item_id=?
	UNION SELECT proposal_id FROM schedule_proposal_placements WHERE work_item_id=?`

// Delete from dependents to roots inside the owner-routed transaction. Derived
// data is regenerated from the remaining evidence by its normal read path.
func deleteWorkPayloads(ctx context.Context, tx *sql.Tx, id string) error {
	if err := redactCreateReceipts(ctx, tx, id); err != nil {
		return err
	}
	statements := []string{
		`DELETE FROM calendar_schedule_commands
			WHERE target_id=? OR target_id IN (` + workAllocations + `) OR target_id IN (` + workProposals + `)
		       OR EXISTS(SELECT 1 FROM json_tree(CASE WHEN json_valid(request_json) THEN request_json END) WHERE type='text' AND atom=?)
		       OR EXISTS(SELECT 1 FROM json_tree(CASE WHEN json_valid(response_json) THEN response_json END) WHERE type='text' AND atom=?)`,
		`DELETE FROM calendar_proposal_undos WHERE proposal_id IN (` + workProposals + `)`,
		`DELETE FROM calendar_proposal_days WHERE proposal_id IN (` + workProposals + `)`,
		`DELETE FROM calendar_proposal_inputs WHERE work_item_id=?`,
		`DELETE FROM calendar_proposal_policy_revisions WHERE work_item_id=?`,
		`DELETE FROM placement_proposals WHERE work_item_id=?`,
		`DELETE FROM schedule_proposal_setup WHERE placement_id IN (SELECT id FROM schedule_proposal_placements WHERE work_item_id=?)`,
		`DELETE FROM schedule_proposal_placements WHERE work_item_id=?`,
		`DELETE FROM schedule_proposals WHERE NOT EXISTS(
			SELECT 1 FROM schedule_proposal_placements p WHERE p.proposal_id=schedule_proposals.id)`,
		`DELETE FROM focus_actual_command_receipts WHERE actual_id IN (
			SELECT id FROM manual_actuals WHERE work_item_id=? UNION
			SELECT e.actual_id FROM focus_actual_evidence e JOIN focus_sessions s ON s.id=e.session_id WHERE s.work_item_id=?)`,
		`UPDATE focus_actual_evidence SET session_id='',attribution=CASE WHEN attribution='replace_session' THEN 'exclusive' ELSE attribution END
			WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM review_learning_evidence WHERE work_item_id=? OR actual_id IN (SELECT id FROM manual_actuals WHERE work_item_id=?)`,
		`DELETE FROM actual_corrections WHERE actual_id IN (SELECT id FROM manual_actuals WHERE work_item_id=?)`,
		`DELETE FROM focus_actual_evidence WHERE actual_id IN (SELECT id FROM manual_actuals WHERE work_item_id=?)`,
		`DELETE FROM manual_actuals WHERE work_item_id=?`,
		`UPDATE manual_actuals SET allocation_id='' WHERE allocation_id IN (` + workAllocations + `)`,
		`DELETE FROM focus_pause_events WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_session_notes WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_command_receipts WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_session_segments WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_session_timers WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_session_actual_reviews WHERE session_id IN (SELECT id FROM focus_sessions WHERE work_item_id=?)`,
		`DELETE FROM focus_sessions WHERE work_item_id=?`,
		`DELETE FROM reschedule_history WHERE allocation_id IN (` + workAllocations + `)`,
		`DELETE FROM allocation_carry_forwards WHERE source_allocation_id IN (` + workAllocations + `) OR carried_allocation_id IN (` + workAllocations + `)`,
		`UPDATE calendar_allocation_details SET parent_allocation_id='' WHERE parent_allocation_id IN (` + workAllocations + `)`,
		`DELETE FROM calendar_allocation_details WHERE allocation_id IN (` + workAllocations + `)`,
		`DELETE FROM calendar_allocation_locks WHERE allocation_id IN (` + workAllocations + `)`,
		`DELETE FROM calendar_allocations WHERE work_item_id=?`,
		`DELETE FROM work_item_estimation_changes WHERE work_item_id=?`,
		`DELETE FROM work_item_completion_history WHERE work_item_id=?`,
		`DELETE FROM work_item_snoozes WHERE work_item_id=?`,
		`DELETE FROM work_item_steps WHERE work_item_id=?`,
		`DELETE FROM work_item_events WHERE work_item_id=?`,
		`DELETE FROM work_undo_records WHERE work_item_id=?`,
		// Inbox receipts name the work; a decision that converted an outside
		// item stays (it is not taken again) without the erased work's id.
		`DELETE FROM inbox_triage_records WHERE work_item_id=?`,
		`UPDATE inbox_decisions SET work_item_id='' WHERE work_item_id=?`,
		`DELETE FROM milestone_work_links WHERE work_item_id=?`,
		`DELETE FROM work_item_archives WHERE work_item_id=?`,
		`DELETE FROM work_dependency_commands WHERE work_item_id=? OR work_item_id IN (SELECT work_item_id FROM work_dependencies WHERE predecessor_id=?)`,
		`DELETE FROM work_dependencies WHERE work_item_id=?`,
		`DELETE FROM work_dependency_sets WHERE work_item_id=?`,
		`DELETE FROM work_session_policies WHERE work_item_id=?`,
		`DELETE FROM work_items WHERE id=?`,
		`DELETE FROM forecast_change_records`,
		`DELETE FROM forecast_snapshot_accounting`,
		`DELETE FROM forecast_snapshots`,
	}
	for _, stmt := range statements {
		params := make([]any, strings.Count(stmt, "?"))
		for i := range params {
			params[i] = id
		}
		if _, err := tx.ExecContext(ctx, stmt, params...); err != nil {
			return fmt.Errorf("erase work record dependencies: %w", err)
		}
	}
	return nil
}

func redactCreateReceipts(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, `DELETE FROM work_item_create_receipts
		WHERE json_extract(CASE WHEN json_valid(result_json) THEN result_json END,'$.ID')=? RETURNING idempotency_key`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var hashes []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return errors.Join(err, rows.Close())
		}
		hashes = append(hashes, lifecycleDigest(key))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	captures, err := tx.QueryContext(ctx, `DELETE FROM work_capture_receipts WHERE work_item_id=? RETURNING idempotency_key`, id)
	if err != nil {
		return err
	}
	for captures.Next() {
		var key string
		if err := captures.Scan(&key); err != nil {
			return errors.Join(err, captures.Close())
		}
		hashes = append(hashes, lifecycleDigest(key))
	}
	if err := errors.Join(captures.Err(), captures.Close()); err != nil {
		return err
	}
	for _, digest := range hashes {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deleted_work_create_keys(key_digest) VALUES(?)`, digest); err != nil {
			return err
		}
	}
	return nil
}
