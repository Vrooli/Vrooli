package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sharedruns "test-genie/internal/shared/runs"
)

var (
	ErrDeletedRunHistoryIncomplete  = sharedruns.ErrDeletedRunHistoryIncomplete
	ErrDeletedRunHistoryChanged     = sharedruns.ErrDeletedRunHistoryChanged
	ErrDeletedRunCursorNotFound     = sharedruns.ErrDeletedRunCursorNotFound
	ErrTooManyIncompleteDeletedRuns = sharedruns.ErrTooManyIncompleteDeletions
)

const (
	DeletedRunStatusUnknown    = sharedruns.DeletedRunStatusUnknown
	DeletedRunStatusQueued     = sharedruns.DeletedRunStatusQueued
	DeletedRunStatusInProgress = sharedruns.DeletedRunStatusInProgress
	DeletedRunStatusPassed     = sharedruns.DeletedRunStatusPassed
	DeletedRunStatusFailed     = sharedruns.DeletedRunStatusFailed
	DeletedRunStatusAborted    = sharedruns.DeletedRunStatusAborted
	MaxDeletedRunHistoryPage   = sharedruns.MaxDeletedRunHistoryPage
	MaxIncompleteDeletedRuns   = sharedruns.MaxIncompleteDeletedRuns
)

type DeletedRunHistoryRecord = sharedruns.DeletedRunHistoryRecord
type DeletedRunHistoryPage = sharedruns.DeletedRunHistoryPage
type DeletedRunHistoryStore = sharedruns.DeletedRunHistoryStore

func (r *SuiteExecutionRepository) BeginDeletedRun(ctx context.Context, artifactScope, runID, reason, status string) error {
	scope, err := normalizeDeletedRunArtifactScope(artifactScope)
	if err != nil {
		return err
	}
	runID = strings.TrimSpace(runID)
	reason = strings.TrimSpace(reason)
	status = strings.TrimSpace(status)
	if runID == "" || reason == "" {
		return errors.New("artifact scope, run id, and reason are required")
	}
	if !validDeletedRunStatus(status) {
		return fmt.Errorf("unsupported deleted-run status %q", status)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var existingReason, existingStatus string
	err = tx.QueryRowContext(ctx, `
SELECT reason, status FROM deleted_run_history
WHERE artifact_scope = ? AND run_id = ?`, scope, runID).Scan(&existingReason, &existingStatus)
	switch {
	case err == nil:
		if existingReason != reason || existingStatus != status {
			return fmt.Errorf("deleted-run history already has different metadata for %s", runID)
		}
		// Repeated begin after a crash or completed deletion is idempotent.
		return tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO deleted_run_history (artifact_scope, run_id, reason, status, started_at, completed_at)
VALUES (?, ?, ?, ?, ?, NULL)`, scope, runID, reason, status, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := bumpDeletedRunHistoryGeneration(ctx, tx, scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SuiteExecutionRepository) CompleteDeletedRun(ctx context.Context, artifactScope, runID string, completedAt time.Time) error {
	scope, err := normalizeDeletedRunArtifactScope(artifactScope)
	if err != nil {
		return err
	}
	runID = strings.TrimSpace(runID)
	if runID == "" || completedAt.IsZero() {
		return errors.New("artifact scope, run id, and non-zero completion time are required")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `
UPDATE deleted_run_history SET completed_at = ?
WHERE artifact_scope = ? AND run_id = ? AND completed_at IS NULL`,
		completedAt.UTC().Format(time.RFC3339Nano), scope, runID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		var exists int
		var existingCompleted sql.NullString
		if err := tx.QueryRowContext(ctx, `
SELECT 1, completed_at FROM deleted_run_history
WHERE artifact_scope = ? AND run_id = ?`, scope, runID).Scan(&exists, &existingCompleted); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("cannot complete unknown deleted run %s", runID)
			}
			return err
		}
		if !existingCompleted.Valid {
			return fmt.Errorf("deleted-run completion did not update %s", runID)
		}
		// Completion is idempotent; preserve the original durable completion time.
		return tx.Commit()
	}
	if err := bumpDeletedRunHistoryGeneration(ctx, tx, scope); err != nil {
		return err
	}
	return tx.Commit()
}

// ListIncompleteDeletedRuns returns the bounded recovery batch for one
// artifact scope. The partial index keeps the lookup independent of completed
// history size; the extra row detects an invariant breach without returning an
// unbounded recovery set to retention.
func (r *SuiteExecutionRepository) ListIncompleteDeletedRuns(ctx context.Context, artifactScope string) ([]DeletedRunHistoryRecord, error) {
	scope, err := normalizeDeletedRunArtifactScope(artifactScope)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT run_id, reason, status
FROM deleted_run_history
WHERE artifact_scope = ? AND completed_at IS NULL
ORDER BY run_id
LIMIT ?`, scope, MaxIncompleteDeletedRuns+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]DeletedRunHistoryRecord, 0)
	for rows.Next() {
		var record DeletedRunHistoryRecord
		if err := rows.Scan(&record.RunID, &record.Reason, &record.Status); err != nil {
			return nil, err
		}
		record.ArtifactScope = scope
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) > MaxIncompleteDeletedRuns {
		return nil, fmt.Errorf("%w: limit is %d", ErrTooManyIncompleteDeletedRuns, MaxIncompleteDeletedRuns)
	}
	return result, nil
}

func (r *SuiteExecutionRepository) ListDeletedRunsPage(ctx context.Context, artifactScope string, statuses []string, cursor, snapshotFingerprint string, pageSize int) (DeletedRunHistoryPage, error) {
	page := DeletedRunHistoryPage{Runs: []DeletedRunHistoryRecord{}}
	scope, err := normalizeDeletedRunArtifactScope(artifactScope)
	if err != nil {
		return page, err
	}
	if pageSize < 1 || pageSize > MaxDeletedRunHistoryPage {
		return page, fmt.Errorf("page size must be between 1 and %d", MaxDeletedRunHistoryPage)
	}
	cursor = strings.TrimSpace(cursor)
	snapshotFingerprint = strings.TrimSpace(snapshotFingerprint)
	if cursor != "" && snapshotFingerprint == "" {
		return page, errors.New("snapshot fingerprint is required with cursor")
	}
	statuses, err = normalizeDeletedRunStatuses(statuses)
	if err != nil {
		return page, err
	}

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()

	var incomplete int
	if err := tx.QueryRowContext(ctx, `
SELECT EXISTS(
  SELECT 1 FROM deleted_run_history
  WHERE artifact_scope = ? AND completed_at IS NULL
)`, scope).Scan(&incomplete); err != nil {
		return page, err
	}
	if incomplete != 0 {
		return page, ErrDeletedRunHistoryIncomplete
	}

	var generation int64
	if err := tx.QueryRowContext(ctx, `
SELECT generation FROM deleted_run_history_generations WHERE artifact_scope = ?`, scope).Scan(&generation); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return page, err
	}
	page.SnapshotFingerprint = deletedRunHistoryFingerprint(scope, generation, statuses)
	if snapshotFingerprint != "" && snapshotFingerprint != page.SnapshotFingerprint {
		return page, ErrDeletedRunHistoryChanged
	}

	if cursor != "" {
		query := `SELECT EXISTS(SELECT 1 FROM deleted_run_history WHERE artifact_scope = ? AND run_id = ? AND completed_at IS NOT NULL`
		args := []any{scope, cursor}
		query, args = appendDeletedRunStatusPredicate(query, args, statuses)
		query += ")"
		var found int
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&found); err != nil {
			return page, err
		}
		if found == 0 {
			return page, ErrDeletedRunCursorNotFound
		}
	}

	rows, err := readDeletedRunHistoryAfter(ctx, tx, scope, statuses, cursor, pageSize+1)
	if err != nil {
		return page, err
	}
	if len(rows) > pageSize {
		page.NextCursor = rows[pageSize-1].RunID
		rows = rows[:pageSize]
	}
	for i := range rows {
		rows[i].ArtifactScope = scope
	}
	page.Runs = rows
	if err := tx.Commit(); err != nil {
		return DeletedRunHistoryPage{Runs: []DeletedRunHistoryRecord{}}, err
	}
	return page, nil
}

func readDeletedRunHistoryAfter(ctx context.Context, tx *sql.Tx, scope string, statuses []string, cursor string, limit int) ([]DeletedRunHistoryRecord, error) {
	if len(statuses) <= 1 {
		query := `SELECT run_id, reason, status, completed_at FROM deleted_run_history WHERE artifact_scope = ? AND completed_at IS NOT NULL`
		args := []any{scope}
		query, args = appendDeletedRunStatusPredicate(query, args, statuses)
		if cursor != "" {
			query += " AND run_id > ?"
			args = append(args, cursor)
		}
		query += " ORDER BY run_id LIMIT ?"
		args = append(args, limit)
		return scanDeletedRunHistoryRows(ctx, tx, query, args...)
	}

	// Multiple statuses have separate status-leading indexes. Read at most one
	// bounded slice per selected status, then merge by run_id in memory so the
	// database never sorts or materializes the full filtered history.
	merged := make([]DeletedRunHistoryRecord, 0, len(statuses)*limit)
	for _, status := range statuses {
		rows, err := scanDeletedRunHistoryRows(ctx, tx, `
SELECT run_id, reason, status, completed_at FROM deleted_run_history
WHERE artifact_scope = ? AND status = ? AND completed_at IS NOT NULL AND run_id > ?
ORDER BY run_id LIMIT ?`, scope, status, cursor, limit)
		if err != nil {
			return nil, err
		}
		merged = append(merged, rows...)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].RunID < merged[j].RunID })
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged, nil
}

func scanDeletedRunHistoryRows(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]DeletedRunHistoryRecord, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []DeletedRunHistoryRecord
	for rows.Next() {
		var record DeletedRunHistoryRecord
		var deletedAt string
		if err := rows.Scan(&record.RunID, &record.Reason, &record.Status, &deletedAt); err != nil {
			return nil, err
		}
		record.DeletedAt, err = time.Parse(time.RFC3339Nano, deletedAt)
		if err != nil {
			return nil, fmt.Errorf("parse deleted-run completion time for %s: %w", record.RunID, err)
		}
		result = append(result, record)
	}
	return result, rows.Err()
}

func appendDeletedRunStatusPredicate(query string, args []any, statuses []string) (string, []any) {
	if len(statuses) == 0 {
		return query, args
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",")
	query += " AND status IN (" + placeholders + ")"
	for _, status := range statuses {
		args = append(args, status)
	}
	return query, args
}

func normalizeDeletedRunStatuses(statuses []string) ([]string, error) {
	seen := make(map[string]struct{}, len(statuses))
	normalized := make([]string, 0, len(statuses))
	for _, status := range statuses {
		status = strings.TrimSpace(status)
		if !validDeletedRunStatus(status) {
			return nil, fmt.Errorf("unsupported deleted-run status %q", status)
		}
		if _, ok := seen[status]; !ok {
			seen[status] = struct{}{}
			normalized = append(normalized, status)
		}
	}
	sort.Strings(normalized)
	return normalized, nil
}

func validDeletedRunStatus(status string) bool {
	switch status {
	case DeletedRunStatusUnknown, DeletedRunStatusQueued, DeletedRunStatusInProgress, DeletedRunStatusPassed, DeletedRunStatusFailed, DeletedRunStatusAborted:
		return true
	default:
		return false
	}
}

func normalizeDeletedRunArtifactScope(scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "", errors.New("artifact scope is required")
	}
	abs, err := filepath.Abs(scope)
	if err != nil {
		return "", fmt.Errorf("resolve artifact scope: %w", err)
	}
	return filepath.Clean(abs), nil
}

func deletedRunHistoryFingerprint(scope string, generation int64, statuses []string) string {
	material := fmt.Sprintf("deleted-run-history-v1\x00%s\x00%d\x00%s", scope, generation, strings.Join(statuses, "\x00"))
	digest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(digest[:])
}

func bumpDeletedRunHistoryGeneration(ctx context.Context, tx *sql.Tx, scope string) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO deleted_run_history_generations (artifact_scope, generation) VALUES (?, 1)
ON CONFLICT(artifact_scope) DO UPDATE SET generation = generation + 1`, scope)
	return err
}
