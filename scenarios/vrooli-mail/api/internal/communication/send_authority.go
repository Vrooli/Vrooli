package communication

import (
	"context"
	"net/mail"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

type SendGrants interface {
	CanSend(context.Context, identity.Principal, string) (bool, error)
	IsVerifiedSender(context.Context, string, string, string) (bool, error)
}
type AccountLookup interface {
	Get(context.Context, string) (accounts.Account, error)
}

// AccountSendAuthority enforces local send policy and a current, provider-
// attested sender alias. Provider credentials remain in Integration Hub.
// Grant and alias provisioning require separate authorized operations.
type AccountSendAuthority struct {
	Grants   SendGrants
	Accounts AccountLookup
}

func (a AccountSendAuthority) AuthorizeSend(ctx context.Context, scope ProposalScope, bindingID string, snapshot Snapshot) error {
	if a.Grants == nil || a.Accounts == nil || !scope.valid() || !validLocalAccountID(scope.AccountID) || scope.AccountID != snapshot.AccountID || bindingID == "" || bindingID != snapshot.BindingID {
		return ErrSendNotAuthorized
	}
	if _, err := snapshot.Digest(); err != nil {
		return ErrSendNotAuthorized
	}
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:write", "mail.send.approved", scope.AccountID)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || p.OwnerSubject() != scope.OwnerSubject || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return ErrSendNotAuthorized
	}
	allowed, err := a.Grants.CanSend(ctx, p, scope.AccountID)
	if err != nil || !allowed {
		return ErrSendNotAuthorized
	}
	account, err := a.Accounts.Get(ctx, scope.AccountID)
	if err != nil || account.ID != snapshot.AccountID || account.Provider != snapshot.ProviderID || account.ProviderAccountID != snapshot.ProviderAccountID || account.BindingID != bindingID {
		return ErrSendNotAuthorized
	}
	from, err := mail.ParseAddress(snapshot.Sender)
	if err != nil {
		return ErrSendNotAuthorized
	}
	allowed, err = a.Grants.IsVerifiedSender(ctx, scope.AccountID, bindingID, from.Address)
	if err != nil || !allowed {
		return ErrSendNotAuthorized
	}
	return nil
}
