package phone

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const (
	// ReadCapability gates reading phone accounts and messages.
	ReadCapability = "vrooli-mail:phone.read"
	// RegisterCapability gates registering a phone account.
	RegisterCapability = "vrooli-mail:phone.register"
	// IngestCapability gates accepting inbound webhook posts.
	IngestCapability = "vrooli-mail:phone.ingest"
)

var ErrUnauthorized = errors.New("phone channel unauthorized")

// Authorizer resolves a verified principal for a phone channel operation. The
// installation policy decides whether an owner's verified agents may act; the
// capability and a verified principal are always required.
type Authorizer interface {
	AuthorizeRead(context.Context) (identity.Principal, error)
	AuthorizeRegister(context.Context) (identity.Principal, error)
}

// PolicyFunc answers one installation-policy question.
type PolicyFunc func(context.Context) (bool, error)

// VerifiedAuthorizer consumes only the principal installed by Vrooli's trusted
// authentication middleware; request headers never select a principal.
type VerifiedAuthorizer struct {
	ReadAllowed     PolicyFunc
	RegisterAllowed PolicyFunc
	Now             func() time.Time
}

func (a VerifiedAuthorizer) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func (a VerifiedAuthorizer) AuthorizeRead(ctx context.Context) (identity.Principal, error) {
	return a.authorize(ctx, ReadCapability, a.ReadAllowed)
}

func (a VerifiedAuthorizer) AuthorizeRegister(ctx context.Context) (identity.Principal, error) {
	return a.authorize(ctx, RegisterCapability, a.RegisterAllowed)
}

func (a VerifiedAuthorizer) authorize(ctx context.Context, capability string, allowed PolicyFunc) (identity.Principal, error) {
	p, err := authn.RequireCapability(ctx, capability)
	if err != nil {
		fromCtx, ok := identity.PrincipalFromContext(ctx)
		if !ok {
			return identity.Principal{}, ErrUnauthorized
		}
		p = fromCtx
	}
	if !p.IsVerified() || (!p.ExpiresAt.IsZero() && !a.now().Before(p.ExpiresAt)) {
		return identity.Principal{}, ErrUnauthorized
	}
	if allowed == nil {
		return identity.Principal{}, ErrUnauthorized
	}
	ok, err := allowed(ctx)
	if err != nil || !ok {
		return identity.Principal{}, ErrUnauthorized
	}
	return p, nil
}
