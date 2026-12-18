package pins

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type sqlDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type sqliteRepository struct{ db sqlDB }

func NewSQLiteRepository(db sqlDB) Repository { return &sqliteRepository{db: db} }

func (r *sqliteRepository) List(ctx context.Context, owner string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT scenario FROM application_pins WHERE owner = ? ORDER BY pinned_at ASC, scenario ASC`, owner)
	if err != nil {
		return nil, fmt.Errorf("list application pins: %w", err)
	}
	defer rows.Close()
	var scenarios []string
	for rows.Next() {
		var scenario string
		if err := rows.Scan(&scenario); err != nil {
			return nil, fmt.Errorf("scan application pin: %w", err)
		}
		scenarios = append(scenarios, scenario)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate application pins: %w", err)
	}
	return scenarios, nil
}

func (r *sqliteRepository) Set(ctx context.Context, owner, scenario string, pinned bool, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin pin update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if pinned {
		if _, err = tx.ExecContext(ctx, `INSERT INTO application_pins(owner, scenario, pinned_at) VALUES(?, ?, ?) ON CONFLICT(owner, scenario) DO UPDATE SET pinned_at=excluded.pinned_at`, owner, scenario, now.Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("pin application: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM application_pins WHERE owner = ? AND scenario IN (SELECT scenario FROM application_pins WHERE owner = ? ORDER BY pinned_at DESC, scenario ASC LIMIT -1 OFFSET 100)`, owner, owner); err != nil {
			return fmt.Errorf("cap application pins: %w", err)
		}
	} else if _, err = tx.ExecContext(ctx, `DELETE FROM application_pins WHERE owner = ? AND scenario = ?`, owner, scenario); err != nil {
		return fmt.Errorf("unpin application: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit application pin: %w", err)
	}
	return nil
}
