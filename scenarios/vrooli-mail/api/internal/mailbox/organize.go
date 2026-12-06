package mailbox

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

var ErrOrganizeDenied = errors.New("mail organization unavailable")
var ErrOrganizeUncertain = errors.New("mail organization outcome unknown; synchronize before retrying")

type MessageModifier interface {
	Modify(context.Context, string, string, string) (gmail.ModifyReceipt, error)
}

// Organizer performs one explicit owner-requested action on a captured message.
// Provider labels in the local capture remain unchanged until synchronization;
// the returned labels are the provider's response, not a local cache update.
type Organizer struct {
	DB       MessageDB
	Messages ReadService
	Accounts AccountReader
	Grants   ReadGrant
	Bindings accounts.BindingResolver
	Provider MessageModifier
	Now      func() time.Time
}

func (s Organizer) authorize(ctx context.Context, account, message, action string) (accounts.Account, error) {
	if s.DB == nil || s.Accounts == nil || s.Grants == nil || s.Bindings == nil || s.Provider == nil || s.Now == nil || !valid(account, 128) || !valid(message, 256) || !organizationAction(action) {
		return accounts.Account{}, ErrOrganizeDenied
	}
	p, err := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.message.organize", "vrooli-mail:account/"+account)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return accounts.Account{}, ErrOrganizeDenied
	}
	if p.IsHuman() {
		human, e := authn.RequireIndependentHuman(ctx)
		if e != nil || human.Subject != p.Subject || human.Source != p.Source || human.Issuer != p.Issuer || human.OwnerSubject() != p.OwnerSubject() {
			return accounts.Account{}, ErrOrganizeDenied
		}
	} else if p.Kind != identity.ActorAgent || p.Source != identity.SourceAgentProvenance {
		return accounts.Account{}, ErrOrganizeDenied
	}

	// The existing read boundary verifies the exact captured account/message and
	// its current local and provider binding without disclosing foreign content.
	if _, err = s.Messages.Get(ctx, account, message); err != nil {
		return accounts.Account{}, ErrOrganizeDenied
	}
	a, err := s.Accounts.Get(ctx, account)
	if err != nil || a.ID != account || a.Provider != "gmail" {
		return accounts.Account{}, ErrOrganizeDenied
	}
	var owner, connection, binding string
	err = s.DB.QueryRowContext(ctx, `SELECT b.owner_subject,b.connection_id,b.binding_id FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.account_id=?`, account).Scan(&owner, &connection, &binding)
	if err != nil || owner != p.OwnerSubject() || binding != a.BindingID {
		return accounts.Account{}, ErrOrganizeDenied
	}
	live, err := s.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil || live.OwnerSubject != owner || live.ConnectionID != connection || live.BindingID != binding || live.Provider != a.Provider || live.ProviderAccountID != a.ProviderAccountID || live.Address != a.Address || !live.ModifyEnabled {
		return accounts.Account{}, ErrOrganizeDenied
	}
	// Resolver calls can outlive grants or a rebind. Recheck both locally and via
	// the ordinary account read authorization immediately before the provider.
	var found int
	err = s.DB.QueryRowContext(ctx, `SELECT 1 FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.account_id=? AND b.owner_subject=? AND b.connection_id=? AND b.binding_id=? AND a.provider=? AND a.provider_account_id=? AND a.address=?`, account, owner, connection, binding, a.Provider, a.ProviderAccountID, a.Address).Scan(&found)
	if err != nil || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return accounts.Account{}, ErrOrganizeDenied
	}
	allowed, err := s.Grants.CanRead(ctx, p, account)
	if err != nil || !allowed {
		return accounts.Account{}, ErrOrganizeDenied
	}
	// Revalidate the shared operation proof after external binding resolution.
	if _, err := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.message.organize", "vrooli-mail:account/"+account); err != nil {
		return accounts.Account{}, ErrOrganizeDenied
	}
	return a, nil
}

func (s Organizer) Modify(ctx context.Context, account, message, action string) (gmail.ModifyReceipt, error) {
	a, err := s.authorize(ctx, account, message, action)
	if err != nil {
		return gmail.ModifyReceipt{}, err
	}
	receipt, err := s.Provider.Modify(ctx, a.BindingID, message, action)
	if err != nil {
		return gmail.ModifyReceipt{}, ErrOrganizeUncertain
	}
	if receipt.MessageID != message {
		return gmail.ModifyReceipt{}, ErrOrganizeUncertain
	}
	return receipt, nil
}
func organizationAction(action string) bool {
	switch action {
	case "archive", "unarchive", "mark_read", "mark_unread", "star", "unstar":
		return true
	}
	return false
}
