package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"deployment-manager/shared"
)

func (r *SQLRepository) InsertOperation(ctx context.Context, operation *Operation) error {
	return insertOperation(ctx, r.db, operation)
}

func insertOperation(ctx context.Context, db shared.DBTX, operation *Operation) error {
	now := time.Now().UTC()
	operation.CreatedAt, operation.UpdatedAt = now, now
	if operation.Status == "" {
		operation.Status = OperationQueued
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO release_operations
			(id, release_id, profile_id, idempotency_key, request_snapshot, status, active_stage, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
	`, operation.ID, operation.ReleaseID, operation.ProfileID, nullString(operation.IdempotencyKey), nullString(string(operation.RequestSnapshot)), operation.Status, nullString(operation.ActiveStage), now)
	return err
}

func (r *SQLRepository) GetOperation(ctx context.Context, operationID string) (*Operation, error) {
	operation := &Operation{}
	var idempotencyKey, requestSnapshot, stage, errMsg sql.NullString
	var completedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, `
		SELECT id, release_id, profile_id, idempotency_key, request_snapshot, status, active_stage, error, created_at, updated_at, completed_at
		FROM release_operations WHERE id = $1
	`, operationID).Scan(&operation.ID, &operation.ReleaseID, &operation.ProfileID, &idempotencyKey, &requestSnapshot, &operation.Status, &stage, &errMsg, &operation.CreatedAt, &operation.UpdatedAt, &completedAt)
	if err != nil {
		return nil, err
	}
	operation.IdempotencyKey, operation.ActiveStage, operation.Error = idempotencyKey.String, stage.String, errMsg.String
	operation.RequestSnapshot = json.RawMessage(requestSnapshot.String)
	if completedAt.Valid {
		value := completedAt.Time
		operation.CompletedAt = &value
	}
	return operation, nil
}

func (r *SQLRepository) UpdateOperationSnapshot(ctx context.Context, operationID string, snapshot json.RawMessage) error {
	if err := validateSnapshotInput(operationID, snapshot); err != nil {
		return err
	}
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != operationID {
		return fmt.Errorf("operation snapshot update requires its fenced operation lease")
	}
	var current sql.NullString
	if err := r.db.QueryRowContext(ctx, `SELECT request_snapshot FROM release_operations WHERE id = $1`, operationID).Scan(&current); err != nil {
		return fmt.Errorf("read release operation snapshot before update: %w", err)
	}
	if err := validateSnapshotUpdate(operationID, current, snapshot); err != nil {
		return err
	}
	query := `UPDATE release_operations SET request_snapshot=$2, updated_at=$3 WHERE id=$1 AND request_snapshot IS NULL AND EXISTS (SELECT 1 FROM release_operation_leases WHERE operation_id=$1 AND owner=$4 AND fence=$5 AND lease_until>CURRENT_TIMESTAMP)`
	args := []interface{}{operationID, string(snapshot), time.Now().UTC(), lease.Owner, lease.Fence}
	if current.Valid {
		query = `UPDATE release_operations SET request_snapshot=$2, updated_at=$3 WHERE id=$1 AND request_snapshot=$6 AND EXISTS (SELECT 1 FROM release_operation_leases WHERE operation_id=$1 AND owner=$4 AND fence=$5 AND lease_until>CURRENT_TIMESTAMP)`
		args = append(args, current.String)
	}
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("persist reconciled release request snapshot: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("release operation %q snapshot changed or its fence is no longer current", operationID)
	}
	return nil
}

func (r *SQLRepository) ListActiveOperations(ctx context.Context) ([]*Operation, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, release_id, profile_id, idempotency_key, request_snapshot, status, active_stage, error, created_at, updated_at, completed_at
		FROM release_operations WHERE status IN ($1, $2, $3) ORDER BY created_at
	`, OperationQueued, OperationRunning, OperationAmbiguous)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var operations []*Operation
	for rows.Next() {
		operation := &Operation{}
		var idempotencyKey, requestSnapshot, stage, errMsg sql.NullString
		var completedAt sql.NullTime
		if err := rows.Scan(&operation.ID, &operation.ReleaseID, &operation.ProfileID, &idempotencyKey, &requestSnapshot, &operation.Status, &stage, &errMsg, &operation.CreatedAt, &operation.UpdatedAt, &completedAt); err != nil {
			return nil, err
		}
		operation.IdempotencyKey, operation.ActiveStage, operation.Error = idempotencyKey.String, stage.String, errMsg.String
		operation.RequestSnapshot = json.RawMessage(requestSnapshot.String)
		if completedAt.Valid {
			value := completedAt.Time
			operation.CompletedAt = &value
		}
		operations = append(operations, operation)
	}
	return operations, rows.Err()
}

func (r *SQLRepository) UpdateOperation(ctx context.Context, operationID, status, stage, errMsg string) error {
	now := time.Now().UTC()
	var completed interface{}
	if status == OperationComplete || status == OperationFailed || status == OperationCanceled || status == OperationAmbiguous {
		completed = now
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE release_operations
		SET status = $2, active_stage = $3, error = $4, updated_at = $5,
		    completed_at = CASE WHEN $2 IN ('queued', 'running') THEN NULL ELSE COALESCE($6, completed_at) END
		WHERE id = $1
	`, operationID, status, nullString(stage), nullString(errMsg), now, completed)
	return err
}

func (r *SQLRepository) AcquireOperationLease(ctx context.Context, operationID, owner string, duration time.Duration) (*OperationLease, bool, error) {
	if duration <= 0 {
		duration = 2 * time.Minute
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback() //nolint:errcheck // best effort after commit
	expiresAt := time.Now().UTC().Add(duration)
	result, err := tx.ExecContext(ctx, `
		INSERT INTO release_operation_leases (operation_id, owner, fence, lease_until)
		VALUES ($1, $2, 1, $3)
		ON CONFLICT (operation_id) DO UPDATE SET
			owner = excluded.owner,
			fence = release_operation_leases.fence + 1,
			lease_until = excluded.lease_until
		WHERE release_operation_leases.lease_until <= CURRENT_TIMESTAMP
	`, operationID, owner, expiresAt)
	if err != nil {
		return nil, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if rows == 0 {
		return nil, false, tx.Rollback()
	}
	var fence uint64
	var storedExpiry time.Time
	if err := tx.QueryRowContext(ctx, `
		SELECT fence, lease_until FROM release_operation_leases WHERE operation_id = $1
	`, operationID).Scan(&fence, &storedExpiry); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &OperationLease{OperationID: operationID, Owner: owner, Fence: fence, ExpiresAt: storedExpiry}, true, nil
}

func (r *SQLRepository) RenewOperationLease(ctx context.Context, lease *OperationLease, duration time.Duration) error {
	if lease == nil || lease.OperationID == "" || lease.Owner == "" || lease.Fence == 0 {
		return fmt.Errorf("operation lease identity is incomplete")
	}
	if duration <= 0 {
		duration = 2 * time.Minute
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE release_operation_leases
		SET lease_until = $4, updated_at = CURRENT_TIMESTAMP
		WHERE operation_id = $1 AND owner = $2 AND fence = $3 AND lease_until > CURRENT_TIMESTAMP
	`, lease.OperationID, lease.Owner, lease.Fence, time.Now().UTC().Add(duration))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("operation lease expired or was replaced")
	}
	return nil
}

func (r *SQLRepository) ReleaseOperationLease(ctx context.Context, lease *OperationLease) error {
	if lease == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE release_operation_leases
		SET lease_until = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE operation_id = $1 AND owner = $2 AND fence = $3
	`, lease.OperationID, lease.Owner, lease.Fence)
	return err
}

func (r *SQLRepository) UpdateOperationFenced(ctx context.Context, lease *OperationLease, status, stage, errMsg string) error {
	return updateOperationFenced(ctx, r.db, lease, status, stage, errMsg)
}

func updateOperationFenced(ctx context.Context, db shared.DBTX, lease *OperationLease, status, stage, errMsg string) error {
	if lease == nil {
		return fmt.Errorf("operation lease is required")
	}
	now := time.Now().UTC()
	var completed interface{}
	if status == OperationComplete || status == OperationFailed || status == OperationCanceled || status == OperationAmbiguous {
		completed = now
	}
	result, err := db.ExecContext(ctx, `
		UPDATE release_operations
		SET status = $2, active_stage = $3, error = $4, updated_at = $5,
		    completed_at = CASE WHEN $2 IN ('queued', 'running') THEN NULL ELSE COALESCE($6, completed_at) END
		WHERE id = $1 AND EXISTS (
			SELECT 1 FROM release_operation_leases
			WHERE operation_id = $1 AND owner = $7 AND fence = $8 AND lease_until > CURRENT_TIMESTAMP
		)
	`, lease.OperationID, status, nullString(stage), nullString(errMsg), now, completed, lease.Owner, lease.Fence)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("operation %q lease is stale", lease.OperationID)
	}
	return nil
}

func (r *SQLRepository) AppendOperationEvent(ctx context.Context, lease *OperationLease, status, stage, message string) error {
	return appendOperationEvent(ctx, r.db, lease, status, stage, message)
}

func appendOperationEvent(ctx context.Context, db shared.DBTX, lease *OperationLease, status, stage, message string) error {
	if lease == nil {
		return fmt.Errorf("operation lease is required")
	}
	eventID := fmt.Sprintf("%s-%d", lease.OperationID, time.Now().UnixNano())
	result, err := db.ExecContext(ctx, `
		INSERT INTO release_operation_events
			(event_id, operation_id, fence, status, active_stage, message, created_at)
		SELECT $1, $2, $3, $4, $5, $6, CURRENT_TIMESTAMP
		WHERE EXISTS (
			SELECT 1 FROM release_operation_leases
			WHERE operation_id = $2 AND owner = $7 AND fence = $3 AND lease_until > CURRENT_TIMESTAMP
		)
	`, eventID, lease.OperationID, lease.Fence, status, nullString(stage), nullString(message), lease.Owner)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("operation %q lease is stale", lease.OperationID)
	}
	return nil
}

func validateOrderEvidence(previous, nextRequest durableDeployRequest) error {
	if len(previous.CloudRetirementObservation) != 0 && string(previous.CloudRetirementObservation) != string(nextRequest.CloudRetirementObservation) {
		return fmt.Errorf("the original retirement observation cannot change")
	}
	if len(previous.CloudOrderRefusal) != 0 && string(previous.CloudOrderRefusal) != string(nextRequest.CloudOrderRefusal) {
		return fmt.Errorf("the confirmed refusal of a server order cannot change")
	}
	return nil
}

func validateReceiptAdvance(previous, nextRequest durableDeployRequest) error {
	if err := validateOrderEvidence(previous, nextRequest); err != nil {
		return err
	}
	if previous.CloudAcquireReceipt != nil && !sameCloudAcquireReceipt(previous.CloudAcquireReceipt, nextRequest.CloudAcquireReceipt) {
		return fmt.Errorf("persisted Compute Manager acquisition receipt is immutable")
	}
	if previous.CloudTeardownReceipt != nil && !validCloudTeardownAdvance(previous.CloudTeardownReceipt, nextRequest.CloudTeardownReceipt) {
		return fmt.Errorf("persisted cloud teardown identity is immutable or state transition is invalid")
	}
	if previous.CloudLeaseRenewalReceipt != nil && !validCloudLeaseRenewalAdvance(previous.CloudLeaseRenewalReceipt, nextRequest.CloudLeaseRenewalReceipt) {
		return fmt.Errorf("persisted cloud lease renewal identity is immutable or state transition is invalid")
	}
	return nil
}

func validateSnapshotAdvance(previous, nextRequest durableDeployRequest) error {
	if previous.CloudQualificationReceiptID != nextRequest.CloudQualificationReceiptID || previous.CloudTargetID != "" && previous.CloudTargetID != nextRequest.CloudTargetID || previous.ReleaseID != nextRequest.ReleaseID || previous.ProfileID != nextRequest.ProfileID || previous.CloudAcquireCompute != nextRequest.CloudAcquireCompute || previous.CloudAcquireIdempotencyKey != nextRequest.CloudAcquireIdempotencyKey || previous.CloudAcquireRegion != nextRequest.CloudAcquireRegion {
		return fmt.Errorf("release operation identity or acquisition intent is immutable")
	}
	if err := validateReceiptAdvance(previous, nextRequest); err != nil {
		return err
	}
	return nil
}

func validateSnapshotUpdate(operationID string, current sql.NullString, snapshot json.RawMessage) error {
	var nextRequest durableDeployRequest
	if err := json.Unmarshal(snapshot, &nextRequest); err != nil {
		return fmt.Errorf("decode updated release operation snapshot: %w", err)
	}
	if err := nextRequest.validateRefusal(operationID); err != nil {
		return err
	}
	if err := validateCloudAcquireReceipt(operationID, nextRequest); err != nil {
		return err
	}
	if err := validateCloudTeardownReceipt(operationID, nextRequest); err != nil {
		return err
	}
	if err := validateCloudLeaseRenewalReceipt(operationID, nextRequest); err != nil {
		return err
	}
	if current.Valid {
		var previous durableDeployRequest
		if err := json.Unmarshal([]byte(current.String), &previous); err != nil {
			return fmt.Errorf("decode current release operation snapshot: %w", err)
		}
		if err := validateSnapshotAdvance(previous, nextRequest); err != nil {
			return err
		}

	}
	return nil
}

func validateSnapshotInput(operationID string, snapshot json.RawMessage) error {
	if operationID == "" || len(snapshot) == 0 || !json.Valid(snapshot) {
		return fmt.Errorf("operation ID and valid request snapshot are required")
	}
	return nil
}
