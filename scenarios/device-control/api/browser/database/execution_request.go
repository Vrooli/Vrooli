package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// ExecutionKey addresses a single operation in one verified owner partition.
// Neither the raw idempotency key nor the workflow inputs belong in this table.
type ExecutionKey struct {
	Owner, OperationDigest string
}

type ExecutionRequest struct {
	ExecutionKey
	RequestDigest string
}

type ExecutionBinding struct {
	ExecutionID   uuid.UUID
	RequestDigest string
	Status        string
}

type ExecutionRequestReader interface {
	LookupExecutionRequest(context.Context, ExecutionKey) (ExecutionBinding, error)
}

func (request *ExecutionRequest) claim(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	if len(request.Owner) != 64 || len(request.OperationDigest) != 64 || len(request.RequestDigest) != 64 || id == uuid.Nil {
		return errors.New("invalid workflow execution claim")
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO workflow_execution_requests (owner_key, operation_digest, request_digest, execution_id)
		VALUES (?, ?, ?, ?) ON CONFLICT(owner_key, operation_digest) DO NOTHING`,
		request.Owner, request.OperationDigest, request.RequestDigest, id.String())
	if err != nil {
		return fmt.Errorf("claim workflow execution request: %w", err)
	}
	if inserted, err := result.RowsAffected(); err != nil {
		return err
	} else if inserted == 0 {
		return ErrRequestClaimed
	}
	return nil
}

// LookupExecutionRequest deliberately retains the original ID after retention.
// A missing execution index means inconclusive evidence, never a free key.
func (db *DB) LookupExecutionRequest(ctx context.Context, key ExecutionKey) (ExecutionBinding, error) {
	var binding ExecutionBinding
	err := db.QueryRowContext(ctx, `
		SELECT r.execution_id, r.request_digest, COALESCE(e.status, '')
		FROM workflow_execution_requests r LEFT JOIN executions e ON e.id = r.execution_id
		WHERE r.owner_key = ? AND r.operation_digest = ?`, key.Owner, key.OperationDigest).
		Scan(&binding.ExecutionID, &binding.RequestDigest, &binding.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return ExecutionBinding{}, ErrNotFound
	}
	return binding, err
}
