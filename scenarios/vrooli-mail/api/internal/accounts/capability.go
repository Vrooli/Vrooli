package accounts

import (
	"context"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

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
