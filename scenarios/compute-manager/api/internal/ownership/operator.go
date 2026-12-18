package ownership

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// ProviderOperator guards RPCs whose effects span every tenant of a provider.
// A tenant grant cannot authorize inventory, credential probes or settlement.
func ProviderOperator(public ...string) connect.HandlerOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			for _, path := range public {
				if req.Spec().Procedure == path {
					return next(ctx, req)
				}
			}
			if err := RequireProviderOperator(ctx, req.Header()); err != nil {
				return nil, err
			}
			return next(ctx, req)
		}
	}))
}

// RequireProviderOperator also guards direct charges to the configured provider account.
func RequireProviderOperator(ctx context.Context, header http.Header) error {
	p, err := authn.RequireHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source != identity.SourcePersonalLocal || provenance.FromContext(ctx).IsAgent() || len(header.Values("X-Agent-Identity-Token")) != 0 {
		return connect.NewError(connect.CodePermissionDenied, errors.New("provider administration requires a verified local operator"))
	}
	return nil
}
