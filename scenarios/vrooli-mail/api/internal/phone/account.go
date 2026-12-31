// Package phone is the second communications channel: inbound SMS/iMessage
// that a person's own phone received. It mirrors the provider-agnostic mail
// account shape (accounts.Account) so the two channels share one concept, and
// it reuses the verification-code extraction pattern from mailbox/codes.go.
//
// Nothing here stores a credential. A phone account's BindingID is an opaque
// pointer resolved by the owning credential store, exactly as for mail.
package phone

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Platform values describe how inbound messages reach the channel.
const (
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
	PlatformUnknown = "unknown"
)

// NormalizePlatform maps free-form input onto the closed platform vocabulary.
func NormalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PlatformIOS, "iphone", "ipad", "macos", "imessage":
		return PlatformIOS
	case PlatformAndroid, "sms", "android-sms":
		return PlatformAndroid
	default:
		return PlatformUnknown
	}
}

// Account is a local phone channel identity. It carries no credential.
type Account struct {
	ID                string
	Provider          string
	ProviderAccountID string
	BindingID         string
	DisplayName       string
	Address           string
	Platform          string
}

var ErrInvalidAccount = errors.New("phone account identity and binding are required")

// ErrInvalidAddress means a caller tried to store an empty account address.
var ErrInvalidAddress = errors.New("phone account address is required")

// Repository deliberately exposes no token or credential operations.
type Repository interface {
	Create(context.Context, Account) error
	Get(context.Context, string) (Account, error)
	List(context.Context) ([]Account, error)
	// SetAddress corrects the account's address (the channel's own number) in
	// place. It carries no credential: an address is public routing metadata.
	SetAddress(ctx context.Context, id, address string) error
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
	platform := NormalizePlatform(a.Platform)
	_, err := r.db.ExecContext(ctx, `INSERT INTO phone_accounts (id, provider, provider_account_id, binding_id, display_name, address, platform, created_unix_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Provider, a.ProviderAccountID, a.BindingID, a.DisplayName, a.Address, platform, nowUnixMS())
	if err != nil {
		return fmt.Errorf("create phone account: %w", err)
	}
	return nil
}

func scanAccount(row interface{ Scan(...any) error }) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Provider, &a.ProviderAccountID, &a.BindingID, &a.DisplayName, &a.Address, &a.Platform)
	return a, err
}

func (r *SQLRepository) Get(ctx context.Context, id string) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx, `SELECT id, provider, provider_account_id, binding_id, display_name, address, platform FROM phone_accounts WHERE id = ?`, id))
}

// SetAddress corrects the account's stored address (the channel's own number)
// in place. It touches only the address column, so it cannot alter the account
// identity or its credential binding.
func (r *SQLRepository) SetAddress(ctx context.Context, id, address string) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(address) == "" {
		return ErrInvalidAddress
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE phone_accounts SET address = ? WHERE id = ?`, address, id); err != nil {
		return fmt.Errorf("set phone account address: %w", err)
	}
	return nil
}

func (r *SQLRepository) List(ctx context.Context) ([]Account, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, provider, provider_account_id, binding_id, display_name, address, platform FROM phone_accounts ORDER BY id`)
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
