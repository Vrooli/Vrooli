package maintenance

import (
	"context"
	"database/sql"
	"fmt"
)

// Schema is owned next to its interpreter and installed through EnsureSchemas.
func Schema() string {
	return `
CREATE TABLE IF NOT EXISTS maintenance_admission (
 singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
 closed INTEGER NOT NULL CHECK (closed IN (0,1)),
 revision INTEGER NOT NULL,
 owner TEXT NOT NULL,
 reason TEXT NOT NULL
);
INSERT INTO maintenance_admission(singleton,closed,revision,owner,reason)
 VALUES(1,0,0,'','') ON CONFLICT(singleton) DO NOTHING;
CREATE TABLE IF NOT EXISTS maintenance_operations (
 operation_id TEXT PRIMARY KEY,
 prepared_revision INTEGER NOT NULL UNIQUE,
 fence_token TEXT NOT NULL,
 authority TEXT NOT NULL,
 reason TEXT NOT NULL,
 checkpointed INTEGER NOT NULL DEFAULT 0 CHECK (checkpointed IN (0,1)),
 released_revision INTEGER
);
`
}

type Database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Repository struct{ db Database }

func NewRepository(db Database) *Repository { return &Repository{db: db} }

func (r *Repository) Load(ctx context.Context) (State, error) {
	var state State
	err := r.db.QueryRowContext(ctx, `SELECT closed,revision,owner,reason FROM maintenance_admission WHERE singleton=1`).Scan(&state.Closed, &state.Revision, &state.Owner, &state.Reason)
	if err != nil {
		return State{}, fmt.Errorf("load maintenance fence: %w", err)
	}
	return state, nil
}

func (r *Repository) Save(ctx context.Context, state State, revision int64) error {
	return saveFence(ctx, r.db, state, revision)
}

type fenceWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func saveFence(ctx context.Context, db fenceWriter, state State, revision int64) error {
	result, err := db.ExecContext(ctx, `UPDATE maintenance_admission SET closed=?,revision=?,owner=?,reason=? WHERE singleton=1 AND revision=?`, state.Closed, state.Revision, state.Owner, state.Reason, revision)
	if err != nil {
		return fmt.Errorf("persist maintenance fence: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

func (r *Repository) operation(ctx context.Context, id string, revision int64) (operationReceipt, error) {
	var receipt operationReceipt
	var released sql.NullInt64
	const fields = `SELECT operation_id,prepared_revision,fence_token,authority,reason,checkpointed,released_revision FROM maintenance_operations`
	query, arg := fields+` WHERE operation_id=?`, any(id)
	if id == "" {
		query, arg = fields+` WHERE prepared_revision=?`, revision
	}
	err := r.db.QueryRowContext(ctx, query, arg).Scan(&receipt.ID, &receipt.Revision, &receipt.Token, &receipt.Authority, &receipt.Reason, &receipt.Checkpointed, &released)
	if err == sql.ErrNoRows {
		return operationReceipt{}, nil
	}
	receipt.ReleasedRevision = released.Int64
	return receipt, err
}

func (r *Repository) saveOperation(ctx context.Context, current, next State, receipt operationReceipt) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := saveFence(ctx, tx, next, current.Revision); err != nil {
		return err
	}
	if receipt.ReleasedRevision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO maintenance_operations(operation_id,prepared_revision,fence_token,authority,reason) VALUES(?,?,?,?,?)`, receipt.ID, receipt.Revision, receipt.Token, receipt.Authority, receipt.Reason)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, `UPDATE maintenance_operations SET released_revision=? WHERE operation_id=? AND prepared_revision=? AND fence_token=? AND released_revision IS NULL`, receipt.ReleasedRevision, receipt.ID, receipt.Revision, receipt.Token)
		if err == nil {
			err = requireOneOperation(result)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) checkpointOperation(ctx context.Context, receipt operationReceipt) error {
	result, err := r.db.ExecContext(ctx, `UPDATE maintenance_operations SET checkpointed=1
		WHERE operation_id=? AND prepared_revision=? AND fence_token=? AND released_revision IS NULL
		AND EXISTS(SELECT 1 FROM maintenance_admission WHERE singleton=1 AND revision=? AND closed=1)`,
		receipt.ID, receipt.Revision, receipt.Token, receipt.Revision)
	if err != nil {
		return err
	}
	return requireOneOperation(result)
}

func requireOneOperation(result sql.Result) error {
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrConflict
	}
	return nil
}
