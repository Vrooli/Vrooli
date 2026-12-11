package accounts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var ErrAccountActorUnavailable = errors.New("mail account actor unavailable")

// ValidAccountActor is the common identity floor for account-scoped Mail
// operations. Operation grants, account grants, and binding checks remain
// separate decisions at their respective owners.
func ValidAccountActor(p identity.Principal, now time.Time) bool {
	return p.IsVerified() && p.Source != "" && p.Source != identity.SourceUnknown && p.Source != identity.SourceUIFailOpen && strings.TrimSpace(p.OwnerSubject()) != "" && (p.ExpiresAt.IsZero() || now.Before(p.ExpiresAt))
}

// RequireAccountActor composes the exact account operation check with the
// shared identity floor. Account grants and provider bindings remain separate.
func RequireAccountActor(ctx context.Context, capability, operation, accountID string, now time.Time) (identity.Principal, error) {
	p, err := RequireAccountCapability(ctx, capability, operation, accountID)
	if err != nil || !ValidAccountActor(p, now) {
		return identity.Principal{}, ErrAccountActorUnavailable
	}
	return p, nil
}

// RequireAccountActorForOwner additionally binds the verified actor to the
// owner already established by the caller's proposal or send scope.
func RequireAccountActorForOwner(ctx context.Context, capability, operation, accountID, owner string, now time.Time) (identity.Principal, error) {
	p, err := RequireAccountActor(ctx, capability, operation, accountID, now)
	if err != nil || p.OwnerSubject() != owner {
		return identity.Principal{}, ErrAccountActorUnavailable
	}
	return p, nil
}

// RequireAccountCapability preserves ordinary scoped access while allowing a
// paired Agent Manager operation proof to supply only its exact account action.
// The caller must still enforce the account's owner and binding policy.
func RequireAccountCapability(ctx context.Context, capability, operation, accountID string) (identity.Principal, error) {
	p, err := authn.RequireCapability(ctx, capability)
	if err == nil {
		return p, nil
	}
	if accountID == "" {
		return identity.Principal{}, err
	}
	return authn.RequireOperation(ctx, capability, operation, "vrooli-mail:account/"+accountID)
}
