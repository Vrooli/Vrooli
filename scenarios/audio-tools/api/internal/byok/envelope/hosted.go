package envelope

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsbatch"
)

var (
	ErrHostedBatchUnavailable     = errors.New("hosted audio processing is unavailable")
	ErrHostedBatchPending         = errors.New("hosted audio is still processing. Retry to check this operation")
	ErrHostedBatchInvalid         = errors.New("invalid hosted audio batch")
	ErrHostedBatchUnauthenticated = errors.New("hosted audio processing requires a verified account session")
	ErrHostedBatchForbidden       = errors.New("hosted audio processing entitlement is unavailable")
	ErrHostedBatchConflict        = errors.New("hosted audio operation is no longer available or has a different input")
)

// HostedBatchIdentity authenticates the selected Vrooli route and its caller's
// retry key. Legacy X-Audio credential and identity headers are ignored.
func HostedBatchIdentity(ctx context.Context, header http.Header, operationID string) (token, actor string, err error) {
	id, parseErr := uuid.Parse(operationID)
	if parseErr != nil || id.String() != operationID || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("hosted processing requires a canonical UUIDv4 operation ID"))
	}
	return HostedSessionIdentity(ctx, header)
}

// HostedSessionIdentity requires the verified LPBS consumer session used by
// hosted speech, independently of an operation ID.
func HostedSessionIdentity(ctx context.Context, header http.Header) (token, actor string, err error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	token = consumeridentity.RequestAccessToken(&http.Request{Header: header})
	if !ok || !principal.Verified || principal.Kind != identity.ActorHuman || principal.Source != identity.SourceConsumerAccessToken || principal.Subject == "" || token == "" {
		return "", "", connect.NewError(connect.CodeUnauthenticated, ErrHostedBatchUnauthenticated)
	}
	return token, principal.Subject, nil
}

func MapHostedBatchError(err, insufficient error) error {
	switch {
	case errors.Is(err, insufficient):
		return connect.NewError(connect.CodeResourceExhausted, insufficient)
	case errors.Is(err, ErrHostedBatchInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, ErrHostedBatchUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, ErrHostedBatchUnauthenticated)
	case errors.Is(err, ErrHostedBatchForbidden):
		return connect.NewError(connect.CodePermissionDenied, ErrHostedBatchForbidden)
	case errors.Is(err, ErrHostedBatchConflict):
		return connect.NewError(connect.CodeFailedPrecondition, ErrHostedBatchConflict)
	case errors.Is(err, ErrHostedBatchPending):
		pending := connect.NewError(connect.CodeUnavailable, ErrHostedBatchPending)
		pending.Meta().Set(lpbsbatch.StateHeader, lpbsbatch.StatePending)
		return pending
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	default:
		return connect.NewError(connect.CodeUnavailable, ErrHostedBatchUnavailable)
	}
}
