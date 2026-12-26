package safety

import (
	"context"
	"database/sql"
)

// SQLExecutor is the narrow database surface the decisions service depends on
// (satisfied by both *sql.DB in tests and *database.RoutedDB in production).
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
