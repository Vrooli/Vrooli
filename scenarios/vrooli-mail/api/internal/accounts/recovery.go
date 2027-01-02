package accounts

import (
	"context"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// RecoveryAccount is local registration evidence, not a live binding or a
// mailbox read grant. Only an independently authenticated owner can list it.
type RecoveryAccount struct{ AccountID, BindingID, ConnectionID, Address, Provider string }

func (r Registrar) ListRecoveryAccounts(ctx context.Context, after string, limit int) ([]RecoveryAccount, string, error) {
	if r.DB == nil || r.Now == nil || limit < 1 || limit > 100 || (after != "" && !validConnectionID(after)) {
		return nil, "", ErrRegistration
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !r.Now().Before(p.ExpiresAt)) {
		return nil, "", ErrRegistration
	}
	actual, err := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.account.recovery.list", "vrooli-mail:owner/"+p.OwnerSubject())
	if err != nil || !actual.IsHuman() || actual.Subject != p.Subject || actual.Issuer != p.Issuer || actual.Source != p.Source {
		return nil, "", ErrRegistration
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", ErrRegistration
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT a.id,b.binding_id,b.connection_id,a.address,a.provider FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.owner_subject=? AND a.id>? ORDER BY a.id LIMIT ?`, p.OwnerSubject(), after, limit+1)
	if err != nil {
		return nil, "", ErrRegistration
	}
	items := make([]RecoveryAccount, 0, limit+1)
	for rows.Next() {
		var item RecoveryAccount
		if rows.Scan(&item.AccountID, &item.BindingID, &item.ConnectionID, &item.Address, &item.Provider) != nil {
			rows.Close()
			return nil, "", ErrRegistration
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || (!p.ExpiresAt.IsZero() && !r.Now().Before(p.ExpiresAt)) {
		return nil, "", ErrRegistration
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1].AccountID
	}
	return items, next, nil
}
