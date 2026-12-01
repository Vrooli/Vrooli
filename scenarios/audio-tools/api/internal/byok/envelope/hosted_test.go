package envelope

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestHostedBatchIdentityIgnoresLegacyCredentials(t *testing.T) {
	principal := identity.Principal{
		Kind: identity.ActorHuman, Subject: "verified-actor", Source: identity.SourceConsumerAccessToken, Verified: true,
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	const operation = "3d17ac53-055c-4e4d-9769-561f2c8cad68"
	header := http.Header{}
	header.Set(HeaderLPBSToken, "unverified-token")
	header.Set(HeaderUserIdentity, "unverified-actor")
	_, _, err := HostedBatchIdentity(ctx, header, operation)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	header.Set("Authorization", "Bearer verified-fixture")
	_, _, err = HostedBatchIdentity(t.Context(), header, operation)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	for _, id := range []string{"", "3D17AC53-055C-4E4D-9769-561F2C8CAD68", "3d17ac53-055c-1e4d-9769-561f2c8cad68"} {
		_, _, err := HostedBatchIdentity(ctx, header, id)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}

	token, actor, err := HostedBatchIdentity(ctx, header, operation)
	require.NoError(t, err)
	require.Equal(t, "verified-fixture", token)
	require.Equal(t, principal.Subject, actor)
	header.Del("Authorization")
	header.Set("Cookie", "access_token=verified-cookie")
	token, actor, err = HostedBatchIdentity(ctx, header, operation)
	require.NoError(t, err)
	require.Equal(t, "verified-cookie", token)
	require.Equal(t, principal.Subject, actor)
}

func TestMapHostedBatchErrorRedactsUpstreamDetails(t *testing.T) {
	insufficient := errors.New("insufficient fixture credits")
	for _, tc := range []struct {
		err  error
		code connect.Code
	}{
		{insufficient, connect.CodeResourceExhausted},
		{ErrHostedBatchUnauthenticated, connect.CodeUnauthenticated},
		{ErrHostedBatchForbidden, connect.CodePermissionDenied},
		{ErrHostedBatchConflict, connect.CodeFailedPrecondition},
		{context.Canceled, connect.CodeCanceled},
		{context.DeadlineExceeded, connect.CodeDeadlineExceeded},
		{errors.New("transport failure"), connect.CodeUnavailable},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			err := MapHostedBatchError(fmt.Errorf("sensitive response body: %w", tc.err), insufficient)
			require.Equal(t, tc.code, connect.CodeOf(err))
			require.NotContains(t, err.Error(), "sensitive response body")
		})
	}
}
