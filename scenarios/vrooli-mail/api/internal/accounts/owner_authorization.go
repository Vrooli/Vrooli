package accounts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var errOwnerOperation = errors.New("owner operation unavailable")

func requireIndependentOwnerOperation(ctx context.Context, now time.Time, operation, target string) (identity.Principal, error) {
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) || strings.TrimSpace(p.OwnerSubject()) == "" {
		return identity.Principal{}, errOwnerOperation
	}
	actual, err := authn.RequireOperation(ctx, "vrooli-mail:write", operation, target)
	if err != nil || !actual.IsHuman() || actual.Kind != p.Kind || actual.Subject != p.Subject || actual.Source != p.Source || actual.Issuer != p.Issuer || actual.OwnerSubject() != p.OwnerSubject() {
		return identity.Principal{}, errOwnerOperation
	}
	return p, nil
}
