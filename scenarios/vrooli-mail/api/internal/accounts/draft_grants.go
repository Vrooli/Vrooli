package accounts

import (
	"context"
	"errors"
	"time"
)

var ErrDraftGrant = errors.New("draft grant unavailable")

type DraftGrantManager struct {
	DB       SendGrantDB
	Bindings BindingResolver
	Now      func() time.Time
}

// Grant permits the human owner to work on drafts for a bound account.
func (m DraftGrantManager) Grant(ctx context.Context, accountID string, expires time.Time) error {
	if m.DB == nil || m.Bindings == nil || m.Now == nil || !validConnectionID(accountID) {
		return ErrDraftGrant
	}
	now := m.Now()
	if !expires.After(now) || expires.After(now.Add(30*24*time.Hour)) {
		return ErrDraftGrant
	}
	p, err := grantOwner(ctx, accountID, now, "mail.account.grant_draft")
	if err != nil {
		return ErrDraftGrant
	}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(m.DB), DB: m.DB, Bindings: m.Bindings}
	if ok, err := policy.CanRead(ctx, p, accountID); err != nil || !ok {
		return ErrDraftGrant
	}
	account, err := NewSQLRepository(m.DB).Get(ctx, accountID)
	if err != nil || account.ID != accountID {
		return ErrDraftGrant
	}
	var owner, connection, binding string
	if err = m.DB.QueryRowContext(ctx, `SELECT owner_subject,connection_id,binding_id FROM mail_account_bindings WHERE account_id=?`, accountID).Scan(&owner, &connection, &binding); err != nil || owner != p.OwnerSubject() || binding != account.BindingID {
		return ErrDraftGrant
	}
	current, err := m.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil || current.OwnerSubject != owner || current.ConnectionID != connection || current.BindingID != binding || current.Provider != account.Provider || current.ProviderAccountID != account.ProviderAccountID || current.Address != account.Address {
		return ErrDraftGrant
	}
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return ErrDraftGrant
	}
	defer tx.Rollback()
	now = m.Now()
	if !expires.After(now) {
		return ErrDraftGrant
	}
	if _, err = grantOwner(ctx, accountID, now, "mail.account.grant_draft"); err != nil {
		return ErrDraftGrant
	}
	var existing int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_account_read_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE g.account_id=? AND g.actor_kind=? AND g.actor_source=? AND g.actor_issuer=? AND g.actor_subject=? AND g.expires_at_unix>? AND b.owner_subject=? AND b.connection_id=? AND b.binding_id=? AND a.provider=? AND a.provider_account_id=? AND a.address=?`, accountID, string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Unix(), owner, connection, binding, account.Provider, account.ProviderAccountID, account.Address).Scan(&existing); err != nil {
		return ErrDraftGrant
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO mail_account_draft_grants (account_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?,?) ON CONFLICT (account_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject) DO UPDATE SET expires_at_unix=excluded.expires_at_unix WHERE mail_account_draft_grants.expires_at_unix=excluded.expires_at_unix`, accountID, owner, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expires.Unix())
	if err != nil {
		return ErrDraftGrant
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return ErrDraftGrant
	}
	if err = tx.Commit(); err != nil {
		return ErrDraftGrant
	}
	return nil
}
func (m DraftGrantManager) Revoke(ctx context.Context, accountID string) error {
	if m.DB == nil || m.Now == nil || !validConnectionID(accountID) {
		return ErrDraftGrant
	}
	p, err := grantOwner(ctx, accountID, m.Now(), "mail.account.grant_draft")
	if err != nil {
		return ErrDraftGrant
	}
	_, err = m.DB.ExecContext(ctx, `DELETE FROM mail_account_draft_grants WHERE account_id=? AND owner_subject=? AND actor_kind=? AND actor_source=? AND actor_issuer=? AND actor_subject=? AND EXISTS (SELECT 1 FROM mail_account_bindings WHERE account_id=? AND owner_subject=?)`, accountID, p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, accountID, p.OwnerSubject())
	if err != nil {
		return ErrDraftGrant
	}
	return nil
}
