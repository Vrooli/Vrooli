// Package recovery owns the durable vault recovery epoch transition.
package recovery

import (
	"context"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
)

const InitialEpoch uint64 = 1

var ErrEpochConflict = errors.New("recovery epoch changed; reload recovery state")

// Activate commits the new epoch and invalidates durable capabilities in one transaction.
func Activate(ctx context.Context, db *database.RoutedDB, workspace string, expectedEpoch uint64) (uint64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin recovery activation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO pm_recovery_state(workspace_id,epoch) VALUES($1,$2) ON CONFLICT (workspace_id) DO NOTHING`, workspace, InitialEpoch); err != nil {
		return 0, fmt.Errorf("initialize recovery epoch: %w", err)
	}
	var current int64
	if err := tx.QueryRowContext(ctx, `SELECT epoch FROM pm_recovery_state WHERE workspace_id=$1`, workspace).Scan(&current); err != nil {
		return 0, fmt.Errorf("read recovery epoch: %w", err)
	}
	if current < int64(InitialEpoch) || current == int64(^uint64(0)>>1) {
		return 0, fmt.Errorf("stored recovery epoch is invalid or exhausted")
	}
	if expectedEpoch != 0 && uint64(current) != expectedEpoch {
		return 0, ErrEpochConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE pm_recovery_state SET epoch=epoch+1,updated_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND epoch=$2`, workspace, current)
	if err != nil {
		return 0, fmt.Errorf("advance recovery epoch: %w", err)
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return 0, ErrEpochConflict
	}
	next := uint64(current + 1)
	if _, err := tx.ExecContext(ctx, `UPDATE pm_broker_sessions SET status='recovery_invalidated' WHERE workspace_id=$1 AND status='active'`, workspace); err != nil {
		return 0, fmt.Errorf("invalidate broker sessions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pm_grants SET status='recovery_review' WHERE workspace_id=$1 AND status='active'`, workspace); err != nil {
		return 0, fmt.Errorf("quarantine restored grants: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pm_assurance_tokens SET consumed_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND consumed_at IS NULL`, workspace); err != nil {
		return 0, fmt.Errorf("invalidate action assurance: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pm_export_handles SET used_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND used_at IS NULL`, workspace); err != nil {
		return 0, fmt.Errorf("invalidate export capabilities: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit recovery activation: %w", err)
	}
	return next, nil
}
