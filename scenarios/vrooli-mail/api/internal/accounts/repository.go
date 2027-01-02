// Package accounts owns local mailbox identities and object grants, not credentials.
package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Account struct {
	ID, Provider, ProviderAccountID, BindingID, DisplayName, Address string
}

var ErrInvalidAccount = errors.New("account identity and binding are required")

// Repository deliberately exposes no token or credential operations.
type Repository interface {
	Create(context.Context, Account) error
	Get(context.Context, string) (Account, error)
	List(context.Context) ([]Account, error)
}

// SQLExecutor accepts both a routed runtime database and a fixture database.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type SQLRepository struct{ db SQLExecutor }

func NewSQLRepository(db SQLExecutor) *SQLRepository { return &SQLRepository{db: db} }

func (r *SQLRepository) Create(ctx context.Context, a Account) error {
	if strings.TrimSpace(a.ID) == "" || strings.TrimSpace(a.Provider) == "" || strings.TrimSpace(a.ProviderAccountID) == "" || strings.TrimSpace(a.BindingID) == "" {
		return ErrInvalidAccount
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO mail_accounts (id, provider, provider_account_id, binding_id, display_name, address) VALUES (?, ?, ?, ?, ?, ?)`, a.ID, a.Provider, a.ProviderAccountID, a.BindingID, a.DisplayName, a.Address)
	if err != nil {
		return fmt.Errorf("create mail account: %w", err)
	}
	return nil
}

func scanAccount(row interface{ Scan(...any) error }) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Provider, &a.ProviderAccountID, &a.BindingID, &a.DisplayName, &a.Address)
	return a, err
}

func (r *SQLRepository) Get(ctx context.Context, id string) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx, `SELECT id, provider, provider_account_id, binding_id, display_name, address FROM mail_accounts WHERE id = ?`, id))
}

func (r *SQLRepository) List(ctx context.Context) ([]Account, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, provider, provider_account_id, binding_id, display_name, address FROM mail_accounts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
