package main

import (
	"context"
	"database/sql"
)

type sqlRow interface{ Scan(...any) error }

type sqlQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func querySQLRows[T any](ctx context.Context, db sqlQueryer, scan func(sqlRow) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collectSQLRows(rows, scan, []T{})
}

// collectSQLRows owns the cursor. The initial slice preserves the caller's
// choice of an empty array or null when a query produces no rows.
func collectSQLRows[T any](rows *sql.Rows, scan func(sqlRow) (T, error), result []T) ([]T, error) {
	defer rows.Close()

	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
