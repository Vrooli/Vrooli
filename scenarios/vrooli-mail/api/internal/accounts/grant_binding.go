package accounts

import (
	"context"
	"database/sql"
	"errors"

	"github.com/vrooli/api-core/identity"
)

type grantAccountSnapshot struct {
	Account    Account
	Owner      string
	Connection string
	BindingID  string
	HubBinding Binding
}

// grantableAccount applies the common owner-read and current-binding checks
// used when an owner creates a more specific account grant. The grant manager
// still owns the additional consent, provider, and persistence rules.
func (g BindingAwareGrants) grantableAccount(ctx context.Context, principal identity.Principal, accountID string, requireSend bool) (grantAccountSnapshot, error) {
	snapshot, allowed, err := g.accountBinding(ctx, principal, accountID, requireSend, func() (bool, error) {
		return g.Local.CanRead(ctx, principal, accountID)
	})
	if err != nil || !allowed {
		return grantAccountSnapshot{}, ErrBindingUnavailable
	}
	return snapshot, nil
}

func (g BindingAwareGrants) accountBinding(ctx context.Context, principal identity.Principal, accountID string, requireSend bool, local func() (bool, error)) (grantAccountSnapshot, bool, error) {
	if g.Local == nil || g.DB == nil || g.Bindings == nil {
		return grantAccountSnapshot{}, false, ErrBindingUnavailable
	}
	allowed, err := local()
	if err != nil || !allowed {
		return grantAccountSnapshot{}, false, err
	}

	var snapshot grantAccountSnapshot
	err = g.DB.QueryRowContext(ctx, `SELECT b.owner_subject,b.connection_id,b.binding_id,a.id,a.provider,a.provider_account_id,a.binding_id,a.display_name,a.address FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.account_id=?`, accountID).Scan(
		&snapshot.Owner, &snapshot.Connection, &snapshot.BindingID,
		&snapshot.Account.ID, &snapshot.Account.Provider, &snapshot.Account.ProviderAccountID,
		&snapshot.Account.BindingID, &snapshot.Account.DisplayName, &snapshot.Account.Address,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return grantAccountSnapshot{}, false, nil
	}
	if err != nil {
		return grantAccountSnapshot{}, false, err
	}
	if snapshot.Owner != principal.OwnerSubject() || snapshot.Account.ID != accountID || snapshot.Account.BindingID != snapshot.BindingID {
		return grantAccountSnapshot{}, false, nil
	}

	snapshot.HubBinding, err = g.Bindings.Resolve(ctx, snapshot.Owner, snapshot.Connection, snapshot.BindingID)
	if err != nil {
		return grantAccountSnapshot{}, false, err
	}
	if !matchingAccountBinding(snapshot) || (requireSend && !snapshot.HubBinding.SendEnabled) {
		return grantAccountSnapshot{}, false, nil
	}

	var present int
	err = g.DB.QueryRowContext(ctx, `SELECT 1 FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.account_id=? AND b.owner_subject=? AND b.connection_id=? AND b.binding_id=? AND a.provider=? AND a.provider_account_id=? AND a.address=?`, accountID, snapshot.Owner, snapshot.Connection, snapshot.BindingID, snapshot.Account.Provider, snapshot.Account.ProviderAccountID, snapshot.Account.Address).Scan(&present)
	if errors.Is(err, sql.ErrNoRows) {
		return grantAccountSnapshot{}, false, nil
	}
	if err != nil {
		return grantAccountSnapshot{}, false, err
	}
	allowed, err = local()
	if err != nil || !allowed {
		return grantAccountSnapshot{}, false, err
	}
	return snapshot, true, nil
}

func matchingAccountBinding(snapshot grantAccountSnapshot) bool {
	binding := snapshot.HubBinding
	account := snapshot.Account
	return binding.OwnerSubject == snapshot.Owner && binding.ConnectionID == snapshot.Connection &&
		binding.BindingID == snapshot.BindingID && binding.Provider == account.Provider &&
		binding.ProviderAccountID == account.ProviderAccountID && binding.Address == account.Address
}
