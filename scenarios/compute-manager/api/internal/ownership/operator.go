package ownership

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/provenance"
)

// OwnerCapability is what a Cloudflare Access identity must be granted to
// count as this installation's owner.
const OwnerCapability = "compute-manager:write"

// RequireProviderOperator guards money and the whole provider account: only a
// verified person who runs this installation. Unauthenticated means a sign-in
// would help. Where a request comes from never counts.
func RequireProviderOperator(ctx context.Context, header http.Header) error {
	if provenance.FromContext(ctx).IsAgent() || len(header.Values("X-Agent-Identity-Token")) != 0 {
		return connect.NewError(connect.CodePermissionDenied, errors.New("an agent cannot act as the person who runs this installation"))
	}
	p, err := authn.RequireHuman(ctx)
	if err != nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to show this is you"))
	}
	if !authn.ProvenOwner(p, OwnerCapability) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("only the person who runs this installation can do that; sign in with their password"))
	}
	return nil
}

// Owns reports whether the signed-in person runs this installation.
func Owns(ctx context.Context) bool {
	p, err := authn.RequireHuman(ctx)
	return err == nil && !provenance.FromContext(ctx).IsAgent() && authn.ProvenOwner(p, OwnerCapability)
}
