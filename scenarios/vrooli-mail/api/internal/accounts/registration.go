package accounts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var ErrRegistration = errors.New("mail account registration unavailable")

type BindingResolver interface {
	Resolve(context.Context, string, string, string) (Binding, error)
}
type TransactionDB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}
type Registrar struct {
	DB       TransactionDB
	Bindings BindingResolver
	Now      func() time.Time
}

// Register derives ownership from the independently verified human, resolves a
// current read-only Hub binding and atomically records the account, evidence,
// and explicit time-limited read grant. It never grants draft or send access.
// It is not mounted until the service credential and live checks are wired.
func (r Registrar) Register(ctx context.Context, connectionID string, expires time.Time) (Account, error) {
	if r.DB == nil || r.Bindings == nil || r.Now == nil || !validConnectionID(connectionID) {
		return Account{}, ErrRegistration
	}
	now := r.Now()
	if expires.IsZero() || !expires.After(now) || expires.After(now.Add(366*24*time.Hour)) {
		return Account{}, ErrRegistration
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) {
		return Account{}, ErrRegistration
	}
	actual, err := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.account.register", "vrooli-mail:connection/"+connectionID)
	if err != nil || !actual.IsHuman() || actual.Subject != p.Subject || actual.Issuer != p.Issuer || actual.Source != p.Source {
		return Account{}, ErrRegistration
	}
	owner := p.OwnerSubject()
	if strings.TrimSpace(owner) == "" {
		return Account{}, ErrRegistration
	}
	binding, err := r.Bindings.Resolve(ctx, owner, connectionID, "")
	if err != nil || binding.OwnerSubject != owner || binding.ConnectionID != connectionID || binding.Provider != "gmail" || binding.BindingID == "" || binding.ProviderAccountID == "" {
		return Account{}, ErrRegistration
	}
	address, err := mail.ParseAddress(binding.Address)
	if err != nil || address.Address != binding.Address {
		return Account{}, ErrRegistration
	}
	key, _ := json.Marshal([]string{owner, connectionID, binding.BindingID})
	digest := sha256.Sum256(key)
	id := "mail-" + hex.EncodeToString(digest[:16])
	account := Account{ID: id, Provider: binding.Provider, ProviderAccountID: binding.ProviderAccountID, BindingID: binding.BindingID, DisplayName: binding.Address, Address: binding.Address}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, ErrRegistration
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_accounts (id,provider,provider_account_id,binding_id,display_name,address) VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, account.ID, account.Provider, account.ProviderAccountID, account.BindingID, account.DisplayName, account.Address)
	if err != nil {
		return Account{}, ErrRegistration
	}
	existing, err := scanAccount(tx.QueryRowContext(ctx, `SELECT id,provider,provider_account_id,binding_id,display_name,address FROM mail_accounts WHERE id=?`, id))
	if err != nil || existing != account {
		return Account{}, ErrRegistration
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_account_bindings (account_id,owner_subject,connection_id,binding_id) VALUES (?,?,?,?) ON CONFLICT(account_id) DO NOTHING`, id, owner, connectionID, binding.BindingID)
	if err != nil {
		return Account{}, ErrRegistration
	}
	var existingOwner, existingConnection, existingBinding string
	err = tx.QueryRowContext(ctx, `SELECT owner_subject,connection_id,binding_id FROM mail_account_bindings WHERE account_id=?`, id).Scan(&existingOwner, &existingConnection, &existingBinding)
	if err != nil || existingOwner != owner || existingConnection != connectionID || existingBinding != binding.BindingID {
		return Account{}, ErrRegistration
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_account_read_grants (account_id,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?) ON CONFLICT DO NOTHING`, id, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expires.Unix())
	if err != nil {
		return Account{}, ErrRegistration
	}
	if err = tx.Commit(); err != nil {
		return Account{}, ErrRegistration
	}
	return account, nil
}
func validConnectionID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// BindingAwareGrants rechecks the exact Hub binding for each granted operation.
// It never discloses binding metadata for a caller lacking the local grant.
type BindingAwareGrants struct {
	Local    *SQLGrantReader
	DB       SQLExecutor
	Bindings BindingResolver
}

func (g BindingAwareGrants) CanRead(ctx context.Context, p identity.Principal, accountID string) (bool, error) {
	return g.authorize(ctx, p, accountID, func() (bool, error) { return g.Local.CanRead(ctx, p, accountID) })
}

func (g BindingAwareGrants) CanDraft(ctx context.Context, p identity.Principal, accountID string) (bool, error) {
	return g.authorize(ctx, p, accountID, func() (bool, error) { return g.Local.CanDraft(ctx, p, accountID) })
}

func (g BindingAwareGrants) CanSend(ctx context.Context, p identity.Principal, accountID string) (bool, error) {
	return g.authorizeBinding(ctx, p, accountID, true, func() (bool, error) { return g.Local.CanSend(ctx, p, accountID) })
}

func (g BindingAwareGrants) IsVerifiedSender(ctx context.Context, accountID, bindingID, address string) (bool, error) {
	if g.Local == nil {
		return false, ErrBindingUnavailable
	}
	return g.Local.IsVerifiedSender(ctx, accountID, bindingID, address)
}

// authorize checks the local grant first, avoiding disclosure of binding data
// to callers who lack the requested operation's object grant.
func (g BindingAwareGrants) authorize(ctx context.Context, p identity.Principal, accountID string, local func() (bool, error)) (bool, error) {
	return g.authorizeBinding(ctx, p, accountID, false, local)
}
func (g BindingAwareGrants) authorizeBinding(ctx context.Context, p identity.Principal, accountID string, requireSend bool, local func() (bool, error)) (bool, error) {
	if g.Local == nil || g.DB == nil {
		return false, ErrBindingUnavailable
	}
	allowed, err := local()
	if err != nil || !allowed {
		return false, err
	}
	if g.Bindings == nil {
		return false, ErrBindingUnavailable
	}
	var owner, connection, binding, provider, providerAccount, address string
	err = g.DB.QueryRowContext(ctx, `SELECT b.owner_subject,b.connection_id,b.binding_id,a.provider,a.provider_account_id,a.address FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id WHERE b.account_id=?`, accountID).Scan(&owner, &connection, &binding, &provider, &providerAccount, &address)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if owner != p.OwnerSubject() {
		return false, nil
	}
	current, err := g.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil {
		return false, err
	}
	return current.OwnerSubject == owner && current.ConnectionID == connection && current.BindingID == binding && current.Provider == provider && current.ProviderAccountID == providerAccount && current.Address == address && (!requireSend || current.SendEnabled), nil
}

// Rebind explicitly reconnects an existing mailbox to a new Hub binding for
// the same owner and provider identity. Old grants and alias attestations do
// not survive the change; only the independently authorized read grant is
// recreated. expectedBinding prevents a stale request replacing a newer bind.
func (r Registrar) Rebind(ctx context.Context, accountID, connectionID, expectedBinding string, expires time.Time) (Account, error) {
	if r.DB == nil || r.Bindings == nil || r.Now == nil || strings.TrimSpace(accountID) == "" || !validConnectionID(connectionID) || strings.TrimSpace(expectedBinding) == "" {
		return Account{}, ErrRegistration
	}
	now := r.Now()
	if expires.IsZero() || !expires.After(now) || expires.After(now.Add(366*24*time.Hour)) {
		return Account{}, ErrRegistration
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) {
		return Account{}, ErrRegistration
	}
	actual, err := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.account.rebind", "vrooli-mail:account/"+accountID)
	if err != nil || !actual.IsHuman() || actual.Subject != p.Subject || actual.Issuer != p.Issuer || actual.Source != p.Source || strings.TrimSpace(p.OwnerSubject()) == "" {
		return Account{}, ErrRegistration
	}
	owner := p.OwnerSubject()
	binding, err := r.Bindings.Resolve(ctx, owner, connectionID, "")
	if err != nil || binding.OwnerSubject != owner || binding.ConnectionID != connectionID || binding.Provider != "gmail" || binding.BindingID == "" || binding.BindingID == expectedBinding || binding.ProviderAccountID == "" {
		return Account{}, ErrRegistration
	}
	address, err := mail.ParseAddress(binding.Address)
	if err != nil || address.Address != binding.Address {
		return Account{}, ErrRegistration
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, ErrRegistration
	}
	defer tx.Rollback()
	var oldOwner, oldBinding string
	var account Account
	account, err = scanAccount(tx.QueryRowContext(ctx, `SELECT id,provider,provider_account_id,binding_id,display_name,address FROM mail_accounts WHERE id=?`, accountID))
	if err != nil || account.Provider != binding.Provider || account.ProviderAccountID != binding.ProviderAccountID || account.BindingID != expectedBinding {
		return Account{}, ErrRegistration
	}
	if err = tx.QueryRowContext(ctx, `SELECT owner_subject,binding_id FROM mail_account_bindings WHERE account_id=?`, accountID).Scan(&oldOwner, &oldBinding); err != nil || oldOwner != owner || oldBinding != expectedBinding {
		return Account{}, ErrRegistration
	}
	for _, query := range []string{
		`DELETE FROM mail_account_read_grants WHERE account_id=?`,
		`DELETE FROM mail_account_draft_grants WHERE account_id=?`,
		`DELETE FROM mail_account_send_grants WHERE account_id=?`,
		`DELETE FROM mail_verified_sender_aliases WHERE account_id=?`,
	} {
		if _, err = tx.ExecContext(ctx, query, accountID); err != nil {
			return Account{}, ErrRegistration
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mail_accounts SET binding_id=?,display_name=?,address=? WHERE id=? AND binding_id=?`, binding.BindingID, binding.Address, binding.Address, accountID, expectedBinding); err != nil {
		return Account{}, ErrRegistration
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mail_account_bindings SET connection_id=?,binding_id=? WHERE account_id=? AND owner_subject=? AND binding_id=?`, connectionID, binding.BindingID, accountID, owner, expectedBinding); err != nil {
		return Account{}, ErrRegistration
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO mail_account_read_grants (account_id,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?)`, accountID, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expires.Unix()); err != nil {
		return Account{}, ErrRegistration
	}
	if err = tx.Commit(); err != nil {
		return Account{}, ErrRegistration
	}
	account.BindingID, account.DisplayName, account.Address = binding.BindingID, binding.Address, binding.Address
	return account, nil
}
