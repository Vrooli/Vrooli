package library

import (
	"context"
	"database/sql"
	"errors"
)

// Every library mutation checks ownership on the snapshot receiving the edit.
func (r *SQLRepository) writeLibrary(ctx context.Context, owner, lib string, apply func(*sql.Tx) error) error {
	return r.writeTx(ctx, func(tx *sql.Tx) error {
		if err := requireLibraryOwner(ctx, tx, owner, lib); err != nil {
			return err
		}
		return apply(tx)
	})
}

// A receipt is valid only once all writes, including the audit, commit.
func withLibraryTx[T any](ctx context.Context, r *SQLRepository, owner, lib string, apply func(*sql.Tx) (T, error)) (T, error) {
	var result T
	err := r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		var err error
		result, err = apply(tx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// Queue and recovery work derives the owner from an existing durable row.
// For owner-initiated writes use writeLibrary or withLibraryTx above.
func (r *SQLRepository) writeTx(ctx context.Context, apply func(*sql.Tx) error) error {
	db, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}
