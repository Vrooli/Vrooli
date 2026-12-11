package inference

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrRunBudgetExceeded       = errors.New("Agent Manager run inference budget is exhausted")
	ErrRunBudgetPolicyConflict = errors.New("Agent Manager run inference budget changed during the run")
	ErrRunBudgetOperationReuse = errors.New("root operation id was already used for a different or completed run budget reservation")
)

// RunBudgetLedger atomically reserves a typed inference operation against one
// Agent Manager run's cumulative ceiling. Uncertain reservations stay charged
// until an owner receipt resolves them.
type RunBudgetLedger interface {
	Reserve(context.Context, string, string, string, int64, int64) (bool, error)
	Settle(context.Context, string, int64) error
	Release(context.Context, string) error
}

type SQLRunBudgetLedger struct{ db *sql.DB }

func NewSQLRunBudgetLedger(db *sql.DB) *SQLRunBudgetLedger {
	return &SQLRunBudgetLedger{db: db}
}

func (l *SQLRunBudgetLedger) Reserve(ctx context.Context, runID, rootOperationID, requestDigest string, limitMicros, reserveMicros int64) (bool, error) {
	if l == nil || l.db == nil || strings.TrimSpace(runID) == "" || !validRootOperationID(rootOperationID) || len(requestDigest) != 64 || limitMicros <= 0 || reserveMicros <= 0 || reserveMicros > limitMicros {
		return false, errors.New("invalid Agent Manager run inference budget reservation")
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_gateway_agent_run_budgets(run_id,limit_micros) VALUES($1,$2) ON CONFLICT(run_id) DO NOTHING`, runID, limitMicros); err != nil {
		return false, err
	}
	var savedLimit int64
	if err := tx.QueryRowContext(ctx, `SELECT limit_micros FROM ai_gateway_agent_run_budgets WHERE run_id=$1`, runID).Scan(&savedLimit); err != nil {
		return false, err
	}
	if savedLimit != limitMicros {
		return false, ErrRunBudgetPolicyConflict
	}
	var savedRunID, savedDigest, state string
	var savedReservation int64
	err = tx.QueryRowContext(ctx, `SELECT run_id,request_sha256,reserved_micros,state FROM ai_gateway_agent_run_budget_operations WHERE root_operation_id=$1`, rootOperationID).Scan(&savedRunID, &savedDigest, &savedReservation, &state)
	if err == nil {
		if savedRunID != runID || savedDigest != requestDigest || savedReservation != reserveMicros {
			return false, ErrRunBudgetOperationReuse
		}
		if state == "settled" {
			var attemptExists int
			if err := tx.QueryRowContext(ctx, `SELECT 1 FROM ai_gateway_inference_roots WHERE root_operation_id=$1`, rootOperationID).Scan(&attemptExists); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return false, ErrRunBudgetOperationReuse
				}
				return false, err
			}
		} else if state != "reserved" {
			return false, ErrRunBudgetOperationReuse
		}
		return false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	// Subtraction form avoids signed integer overflow in SQLite when validating
	// large but otherwise valid policy values.
	updated, err := tx.ExecContext(ctx, `UPDATE ai_gateway_agent_run_budgets SET reserved_micros=reserved_micros+$1
WHERE run_id=$2 AND reserved_micros<=limit_micros-$1 AND settled_micros<=limit_micros-reserved_micros-$1`, reserveMicros, runID)
	if err != nil {
		return false, err
	}
	rows, err := updated.RowsAffected()
	if err != nil {
		return false, err
	}
	if rows != 1 {
		return false, ErrRunBudgetExceeded
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_gateway_agent_run_budget_operations(root_operation_id,run_id,request_sha256,reserved_micros,state)
VALUES($1,$2,$3,$4,'reserved')`, rootOperationID, runID, requestDigest, reserveMicros); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (l *SQLRunBudgetLedger) Settle(ctx context.Context, rootOperationID string, chargedMicros int64) error {
	if l == nil || l.db == nil || !validRootOperationID(rootOperationID) || chargedMicros < 0 {
		return errors.New("invalid Agent Manager run inference settlement")
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var runID, state string
	var reserved int64
	var savedCharge sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT run_id,reserved_micros,state,charged_micros FROM ai_gateway_agent_run_budget_operations WHERE root_operation_id=$1`, rootOperationID).Scan(&runID, &reserved, &state, &savedCharge); err != nil {
		return err
	}
	if state == "settled" {
		if savedCharge.Valid && savedCharge.Int64 == chargedMicros {
			return tx.Commit()
		}
		return ErrRunBudgetOperationReuse
	}
	if state != "reserved" {
		return fmt.Errorf("cannot settle Agent Manager run budget operation in state %q", state)
	}
	// Preserve the authoritative operation charge while saturating the aggregate
	// at the run ceiling. If actual cost exceeds the reservation, later calls
	// remain denied without risking integer overflow or losing the receipt.
	budgetResult, err := tx.ExecContext(ctx, `UPDATE ai_gateway_agent_run_budgets
SET reserved_micros=reserved_micros-$1,
    settled_micros=CASE WHEN $2 >= limit_micros-settled_micros THEN limit_micros ELSE settled_micros+$2 END
	WHERE run_id=$3 AND reserved_micros >= $1 AND settled_micros <= limit_micros`, reserved, chargedMicros, runID)
	if err != nil {
		return err
	}
	if rows, err := budgetResult.RowsAffected(); err != nil || rows != 1 {
		if err != nil {
			return err
		}
		return errors.New("Agent Manager run inference reservation is missing")
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_gateway_agent_run_budget_operations
SET charged_micros=$1,state='settled',updated_at=CURRENT_TIMESTAMP
WHERE root_operation_id=$2 AND state='reserved'`, chargedMicros, rootOperationID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrRunBudgetOperationReuse
	}
	return tx.Commit()
}

func (l *SQLRunBudgetLedger) Release(ctx context.Context, rootOperationID string) error {
	if l == nil || l.db == nil || !validRootOperationID(rootOperationID) {
		return errors.New("invalid Agent Manager run inference release")
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var runID, state string
	var reserved int64
	if err := tx.QueryRowContext(ctx, `SELECT run_id,reserved_micros,state FROM ai_gateway_agent_run_budget_operations WHERE root_operation_id=$1`, rootOperationID).Scan(&runID, &reserved, &state); err != nil {
		return err
	}
	if state == "released" {
		return tx.Commit()
	}
	if state != "reserved" {
		return fmt.Errorf("cannot release Agent Manager run budget operation in state %q", state)
	}
	budgetResult, err := tx.ExecContext(ctx, `UPDATE ai_gateway_agent_run_budgets SET reserved_micros=reserved_micros-$1 WHERE run_id=$2 AND reserved_micros >= $1`, reserved, runID)
	if err != nil {
		return err
	}
	if rows, err := budgetResult.RowsAffected(); err != nil || rows != 1 {
		if err != nil {
			return err
		}
		return errors.New("Agent Manager run inference reservation is missing")
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_gateway_agent_run_budget_operations SET state='released',updated_at=CURRENT_TIMESTAMP WHERE root_operation_id=$1 AND state='reserved'`, rootOperationID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrRunBudgetOperationReuse
	}
	return tx.Commit()
}
