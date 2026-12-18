package communication

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrDeniedProposal = errors.New("mail proposal authority denied")

// DraftGrants resolves object-level permission for the verified actor and
// account; it must not infer permission from provider OAuth scopes.
type DraftGrants interface {
	CanDraft(context.Context, identity.Principal, string) (bool, error)
}

// AuthorizeProposal derives ledger scope from trusted request identity. It
// does not grant send authority or approve a message. Calls must be repeated
// for each action so revocation and expiring delegation take effect.
func AuthorizeProposal(ctx context.Context, accountID string, grants DraftGrants) (ProposalScope, error) {
	if grants == nil || !validLocalAccountID(accountID) {
		return ProposalScope{}, ErrDeniedProposal
	}
	p, err := accounts.RequireAccountActor(ctx, "vrooli-mail:write", "mail.draft.write", accountID, time.Now())
	if err != nil {
		return ProposalScope{}, ErrDeniedProposal
	}
	allowed, err := grants.CanDraft(ctx, p, accountID)
	if err != nil {
		return ProposalScope{}, err
	}
	if !allowed {
		return ProposalScope{}, ErrDeniedProposal
	}
	return ProposalScope{OwnerSubject: p.OwnerSubject(), AccountID: accountID}, nil
}

func validLocalAccountID(id string) bool {
	return accounts.ValidLocalID(id)
}
