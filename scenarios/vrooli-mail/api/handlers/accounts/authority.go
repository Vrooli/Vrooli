package accounts

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	domain "vrooli-mail/internal/accounts"
)

const readCapability = "vrooli-mail:read"

// GrantReader is Mail's object-level authorization seam. Implementations must
// look up the verified actor and exact account; a provider OAuth grant alone is
// not a Mail account grant. Grant issuance and revocation remain owner actions.
type GrantReader interface {
	CanRead(context.Context, identity.Principal, string) (bool, error)
}

// VerifiedAuthority consumes only the principal installed by Vrooli's trusted
// authentication middleware. Request headers never select a principal or grant.
type VerifiedAuthority struct{ Grants GrantReader }

func (v VerifiedAuthority) Resolve(ctx context.Context, _ http.Header) (domain.ReadAuthorizer, error) {
	p, err := authn.RequireCapability(ctx, readCapability)
	if err != nil {
		var ok bool
		p, ok = identity.PrincipalFromContext(ctx)
		if !ok || p.Kind != identity.ActorAgent {
			return nil, errors.New("verified mail authority unavailable")
		}
	}
	if !p.IsVerified() || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) || v.Grants == nil {
		return nil, errors.New("verified mail authority unavailable")
	}
	return verifiedPolicy{principal: p, grants: v.Grants}, nil
}

type verifiedPolicy struct {
	principal identity.Principal
	grants    GrantReader
}

func (p verifiedPolicy) CanReadAccount(ctx context.Context, id string) (bool, error) {
	current, err := domain.RequireAccountCapability(ctx, readCapability, "mail.message.read", id)
	if err != nil || !current.IsVerified() || (!current.ExpiresAt.IsZero() && !time.Now().Before(current.ExpiresAt)) {
		return false, nil
	}
	if current.Kind != p.principal.Kind || current.Subject != p.principal.Subject || current.Source != p.principal.Source || current.Issuer != p.principal.Issuer {
		return false, nil
	}
	return p.grants.CanRead(ctx, current, id)
}
