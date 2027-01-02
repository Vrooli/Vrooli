package commerce

import (
	"context"
	"database/sql"

	"github.com/vrooli/api-core/database"
)

// RequestRoutedStripeStore keeps Stripe persistence inside the commerce
// domain while allowing request-scoped operations to use api-core's installed
// pool. Context-taking methods follow the request's routing partition.
// Legacy/background methods remain explicitly bound to the primary pool.
type RequestRoutedStripeStore struct {
	primary *sql.DB
	routed  *database.RoutedDB
}

var _ StripeStore = (*RequestRoutedStripeStore)(nil)

func NewRequestRoutedStripeStore(primary *sql.DB, routed *database.RoutedDB) *RequestRoutedStripeStore {
	return &RequestRoutedStripeStore{primary: primary, routed: routed}
}

func (s *RequestRoutedStripeStore) QueryRow(query string, args ...any) *sql.Row {
	return s.primary.QueryRow(query, args...)
}
func (s *RequestRoutedStripeStore) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return s.routed.QueryRowContext(ctx, query, args...)
}
func (s *RequestRoutedStripeStore) Exec(query string, args ...any) (sql.Result, error) {
	return s.primary.Exec(query, args...)
}
func (s *RequestRoutedStripeStore) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.routed.ExecContext(ctx, query, args...)
}
func (s *RequestRoutedStripeStore) Begin() (*sql.Tx, error) { return s.primary.Begin() }
func (s *RequestRoutedStripeStore) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	return s.routed.BeginTx(ctx, opts)
}
