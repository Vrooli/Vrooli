package database

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PendingErasure is a receipt for one already selected terminal execution.
// The fingerprint binds the selection to its owner path and execution metadata.
// The receipt never contains page contents, file names or a deletion target.
type PendingErasure struct {
	ID          uuid.UUID
	Fingerprint string
}

func (r *repository) RememberErasure(ctx context.Context, entry *ExecutionIndex, fingerprint string) error {
	result, err := r.db.ExecContext(ctx, `INSERT INTO execution_erasures(execution_id,fingerprint)
 SELECT id,? FROM executions WHERE id=? AND workflow_id=? AND status=? AND COALESCE(result_path,'')=?
 AND status IN ('completed','failed','cancelled')
 ON CONFLICT(execution_id) DO UPDATE SET fingerprint=excluded.fingerprint`, fingerprint, entry.ID, entry.WorkflowID, entry.Status, entry.ResultPath)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("execution changed before removal")
	}
	return nil
}

func (r *repository) ForgetErasure(ctx context.Context, id uuid.UUID, key string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM execution_erasures WHERE execution_id=? AND fingerprint=?", id, key)
	return err
}

// PendingErasures returns one exact selection or a bounded reconciliation batch.
func (r *repository) PendingErasures(ctx context.Context, id uuid.UUID, limit int) ([]PendingErasure, error) {
	query := "SELECT execution_id,fingerprint FROM execution_erasures"
	args := []any{}
	if id != uuid.Nil {
		query += " WHERE execution_id=?"
		args = append(args, id)
	}
	rows, err := r.db.QueryContext(ctx, query+" ORDER BY execution_id LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []PendingErasure
	for rows.Next() {
		var item PendingErasure
		if err := rows.Scan(&item.ID, &item.Fingerprint); err != nil {
			return nil, err
		}
		pending = append(pending, item)
	}
	return pending, rows.Err()
}
