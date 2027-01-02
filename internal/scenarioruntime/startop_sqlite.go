package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) SetStartOperationFenceOperationID(ctx context.Context, operationID, fenceOperationID string) error {
	operationID = strings.TrimSpace(operationID)
	fenceOperationID = strings.TrimSpace(fenceOperationID)
	if operationID == "" || fenceOperationID == "" {
		return fmt.Errorf("link start operation fence: both operation IDs are required")
	}
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var status StartOperationStatus
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT status, fence_operation_id FROM runtime_start_operations WHERE operation_id = ?`, operationID).Scan(&status, &current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("read start operation before fence link: %w", err)
		}
		if status != StartOperationStatusRunning {
			return fmt.Errorf("start operation %q is %s; provider fence link requires a running attempt", operationID, status)
		}
		if current == fenceOperationID {
			return nil
		}
		if current != "" {
			return fmt.Errorf("start operation %q already links provider fence %q", operationID, current)
		}
		result, err := tx.ExecContext(ctx, `UPDATE runtime_start_operations SET fence_operation_id = ? WHERE operation_id = ? AND status = ? AND fence_operation_id = ''`, fenceOperationID, operationID, StartOperationStatusRunning)
		if err != nil {
			return fmt.Errorf("write provider fence link: %w", err)
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("confirm provider fence link: %w", err)
		}
		if updated != 1 {
			return fmt.Errorf("start operation %q changed while linking provider fence", operationID)
		}
		return nil
	})
}

// NewStartOperationID reserves an opaque identity before the target lock
// announces it. The registry record alone establishes admission.
func NewStartOperationID() string { return newID("startop") }

func (s *SQLiteStore) BeginStartOperation(ctx context.Context, op StartOperation) (StartOperation, error) {
	if strings.TrimSpace(op.Scenario) == "" {
		return StartOperation{}, fmt.Errorf("begin start operation: scenario is required")
	}
	if strings.TrimSpace(op.OperationID) == "" {
		op.OperationID = NewStartOperationID()
	}
	op.Variant = InstanceKey{Scenario: op.Scenario, Variant: op.Variant}.Normalize().Variant
	if op.Operation == "" {
		op.Operation = LifecycleOperationStart
	}
	op.Status = StartOperationStatusRunning
	// Bound provenance here rather than trusting callers, so the invariant
	// holds for every writer.
	op.InitiatorArgv = truncateInitiatorText(op.InitiatorArgv)
	op.InitiatorParentArgv = truncateInitiatorText(op.InitiatorParentArgv)
	op.InitiatorScope = truncateInitiatorText(op.InitiatorScope)
	now := s.now()
	if op.StartedAt.IsZero() {
		op.StartedAt = now
	}
	op.UpdatedAt = now

	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		// Supersede any prior running record: only one live orchestration per
		// instance can exist (the scenario lock enforces it); a lingering
		// running row is a crashed predecessor.
		rows, err := tx.QueryContext(ctx, `
SELECT operation_id, status, error, current_step, steps_json
FROM runtime_start_operations
WHERE scenario = ? AND variant = ? AND status = ?`,
			op.Scenario, op.Variant, StartOperationStatusRunning)
		if err != nil {
			return fmt.Errorf("read superseded start operations: %w", err)
		}
		var superseded []StartOperation
		for rows.Next() {
			var prior StartOperation
			if err := rows.Scan(&prior.OperationID, &prior.Status, &prior.Error, &prior.CurrentStep, &prior.StepsJSON); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan superseded start operation: %w", err)
			}
			superseded = append(superseded, prior)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read superseded start operations: %w", err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("close superseded start operation rows: %w", err)
		}
		for _, prior := range superseded {
			reason := prior.Error
			if reason == "" {
				reason = "superseded by a newer start"
			}
			if err := prior.abandon(reason, now); err != nil {
				return fmt.Errorf("abandon superseded start operation %s: %w", prior.OperationID, err)
			}
			if err := persistAbandonedStartOperation(ctx, tx, prior); err != nil {
				return fmt.Errorf("abandon superseded start operation %s: %w", prior.OperationID, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO runtime_start_operations (
  operation_id, fence_operation_id, scenario, variant, operation, status, verdict, error, initiator_pid,
  initiator_argv, initiator_parent_pid, initiator_parent_argv, initiator_scope,
  started_at, updated_at, finished_at, current_step, dependency_current,
  dependency_index, dependency_total, steps_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			op.OperationID, op.FenceOperationID, op.Scenario, op.Variant, op.Operation, op.Status, op.Verdict, op.Error,
			sqliteutil.OptionalIntValue(op.InitiatorPID), op.InitiatorArgv, sqliteutil.OptionalIntValue(op.InitiatorParentPID),
			op.InitiatorParentArgv, op.InitiatorScope,
			formatTime(op.StartedAt), formatTime(op.UpdatedAt),
			formatOptionalTime(op.FinishedAt), op.CurrentStep, op.DependencyCurrent,
			op.DependencyIndex, op.DependencyTotal, op.StepsJSON); err != nil {
			return fmt.Errorf("insert start operation: %w", err)
		}
		// Keep bounded ordinary history plus at most one latest linked terminal
		// owner. Repeated failed preparations must not prune the recovery proof
		// for a fence still closed in a replacement provider.
		if _, err := tx.ExecContext(ctx, `
DELETE FROM runtime_start_operations
WHERE scenario = ? AND variant = ? AND status != ?
  AND operation_id NOT IN (
    SELECT operation_id FROM runtime_start_operations
    WHERE scenario = ? AND variant = ? AND status != ?
    ORDER BY rowid DESC
    LIMIT ?)
  AND operation_id NOT IN (
    SELECT operation_id FROM runtime_start_operations
    WHERE scenario = ? AND variant = ? AND status != ? AND fence_operation_id != ''
    ORDER BY rowid DESC LIMIT 1)`,
			op.Scenario, op.Variant, StartOperationStatusRunning,
			op.Scenario, op.Variant, StartOperationStatusRunning,
			StartOperationKeepTerminal,
			op.Scenario, op.Variant, StartOperationStatusRunning); err != nil {
			return fmt.Errorf("prune start operation history: %w", err)
		}
		return nil
	})
	if err != nil {
		return StartOperation{}, err
	}
	return op, nil
}

func (s *SQLiteStore) UpdateStartOperation(ctx context.Context, op StartOperation) (StartOperation, error) {
	if strings.TrimSpace(op.OperationID) == "" {
		return StartOperation{}, fmt.Errorf("update start operation: operation_id is required")
	}
	op.UpdatedAt = s.now()
	var affected int64
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		// `status = running` guard: terminal records are immutable, so a
		// flush racing the signal-handler abandon (or a takeover's
		// supersede) cannot resurrect an abandoned record to running.
		res, err := tx.ExecContext(ctx, `
UPDATE runtime_start_operations
SET status = ?, verdict = ?, error = ?, updated_at = ?, finished_at = ?,
    current_step = ?, dependency_current = ?, dependency_index = ?,
    dependency_total = ?, steps_json = ?
WHERE operation_id = ? AND status = ?`,
			op.Status, op.Verdict, op.Error, formatTime(op.UpdatedAt), formatOptionalTime(op.FinishedAt),
			op.CurrentStep, op.DependencyCurrent, op.DependencyIndex,
			op.DependencyTotal, op.StepsJSON, op.OperationID, StartOperationStatusRunning)
		if err != nil {
			return fmt.Errorf("update start operation: %w", err)
		}
		affected, err = res.RowsAffected()
		if err != nil {
			return fmt.Errorf("update start operation: %w", err)
		}
		return nil
	})
	if err != nil {
		return StartOperation{}, err
	}
	if affected == 0 {
		return StartOperation{}, ErrNotFound
	}
	return op, nil
}

func (s *SQLiteStore) GetLatestStartOperation(ctx context.Context, scenario, variant string) (StartOperation, error) {
	variant = InstanceKey{Scenario: scenario, Variant: variant}.Normalize().Variant
	row := s.db.QueryRowContext(ctx, `
SELECT operation_id, fence_operation_id, scenario, variant, operation, status, verdict, error, initiator_pid,
       initiator_argv, initiator_parent_pid, initiator_parent_argv, initiator_scope,
       started_at, updated_at, finished_at, current_step, dependency_current,
       dependency_index, dependency_total, steps_json
FROM runtime_start_operations
WHERE scenario = ? AND variant = ?
ORDER BY rowid DESC
LIMIT 1`, scenario, variant)
	return scanStartOperation(row)
}

func (s *SQLiteStore) GetStartOperationFenceRecoveryOwner(ctx context.Context, scenario, variant string) (StartOperation, error) {
	variant = InstanceKey{Scenario: scenario, Variant: variant}.Normalize().Variant
	row := s.db.QueryRowContext(ctx, `
SELECT operation_id, fence_operation_id, scenario, variant, operation, status, verdict, error, initiator_pid,
       initiator_argv, initiator_parent_pid, initiator_parent_argv, initiator_scope,
       started_at, updated_at, finished_at, current_step, dependency_current,
       dependency_index, dependency_total, steps_json
FROM runtime_start_operations
WHERE scenario = ? AND variant = ? AND fence_operation_id != '' AND status != ?
ORDER BY rowid DESC LIMIT 1`, scenario, variant, StartOperationStatusRunning)
	op, err := scanStartOperation(row)
	if err != nil {
		return StartOperation{}, err
	}
	if op.Status != StartOperationStatusFailed && op.Status != StartOperationStatusAbandoned {
		return StartOperation{}, ErrNotFound
	}
	return op, nil
}

func (s *SQLiteStore) GetStartOperationFenceOwner(ctx context.Context, scenario, variant, fenceOperationID string) (StartOperation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT operation_id, fence_operation_id, scenario, variant, operation, status, verdict, error, initiator_pid,
       initiator_argv, initiator_parent_pid, initiator_parent_argv, initiator_scope,
       started_at, updated_at, finished_at, current_step, dependency_current,
       dependency_index, dependency_total, steps_json
FROM runtime_start_operations
WHERE scenario = ? AND variant = ? AND fence_operation_id = ?
	ORDER BY rowid DESC LIMIT 1`, scenario, (InstanceKey{Scenario: scenario, Variant: variant}).Normalize().Variant, strings.TrimSpace(fenceOperationID))
	return scanStartOperation(row)
}

func (s *SQLiteStore) MarkStartOperationAbandoned(ctx context.Context, operationID string, reason string) (StartOperation, error) {
	if strings.TrimSpace(operationID) == "" {
		return StartOperation{}, fmt.Errorf("abandon start operation: operation_id is required")
	}
	now := s.now()
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var status StartOperationStatus
		var currentStep, stepsJSON string
		if err := tx.QueryRowContext(ctx, `
SELECT status, current_step, steps_json
FROM runtime_start_operations WHERE operation_id = ?`, operationID).Scan(&status, &currentStep, &stepsJSON); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("read start operation before abandonment: %w", err)
		}
		if status != StartOperationStatusRunning {
			return ErrNotFound
		}
		operation := StartOperation{
			OperationID: operationID,
			Status:      status,
			CurrentStep: currentStep,
			StepsJSON:   stepsJSON,
		}
		if err := operation.abandon(reason, now); err != nil {
			return err
		}
		return persistAbandonedStartOperation(ctx, tx, operation)
	})
	if err != nil {
		return StartOperation{}, err
	}
	return s.getStartOperation(ctx, operationID)
}

func persistAbandonedStartOperation(ctx context.Context, tx *sql.Tx, operation StartOperation) error {
	if strings.TrimSpace(operation.OperationID) == "" || operation.Status != StartOperationStatusAbandoned || operation.FinishedAt == nil {
		return errors.New("persist abandoned start operation: incomplete terminal state")
	}
	result, err := tx.ExecContext(ctx, `
UPDATE runtime_start_operations
SET status = ?, error = ?, updated_at = ?, finished_at = ?, steps_json = ?
WHERE operation_id = ? AND status = ?`,
		operation.Status, operation.Error, formatTime(operation.UpdatedAt), formatOptionalTime(operation.FinishedAt), operation.StepsJSON,
		operation.OperationID, StartOperationStatusRunning)
	if err != nil {
		return fmt.Errorf("persist abandoned start operation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("persist abandoned start operation: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) getStartOperation(ctx context.Context, operationID string) (StartOperation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT operation_id, fence_operation_id, scenario, variant, operation, status, verdict, error, initiator_pid,
       initiator_argv, initiator_parent_pid, initiator_parent_argv, initiator_scope,
       started_at, updated_at, finished_at, current_step, dependency_current,
       dependency_index, dependency_total, steps_json
FROM runtime_start_operations
WHERE operation_id = ?`, operationID)
	return scanStartOperation(row)
}

func (s *SQLiteStore) GetStartOperation(ctx context.Context, operationID string) (StartOperation, error) {
	return s.getStartOperation(ctx, operationID)
}
