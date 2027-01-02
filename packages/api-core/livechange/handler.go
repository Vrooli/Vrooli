package livechange

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

const (
	longPollTimeout = WaitTimeout
	// Renew remote watches through the usual authorization boundary.
	remoteHoldLimit = 2 * time.Second
	forwardTimeout  = WaitTimeout + time.Second
	pollInterval    = WaitInterval
	maxAfterBytes   = 512
)

var (
	errUnavailable            = errors.New("live change watch unavailable")
	errCanceled               = errors.New("live change watch canceled")
	errDeadline               = errors.New("live change watch deadline exceeded")
	errInvalidAfter           = errors.New("after cursor is too long")
	errAuthenticationRequired = errors.New("authentication required")
)

type changeFeedService struct {
	read     func(context.Context) (string, error)
	timeout  time.Duration
	interval time.Duration
}

type forwardingChangeFeedService struct {
	watch   func(context.Context, string) (string, error)
	timeout time.Duration
}

// NewHandler builds the generated Connect ChangeFeedService handler and its
// mount path. The caller mounts the handler behind the scenario's existing
// authentication and scope middleware.
//
// An unchanged cursor holds for up to eight seconds locally or two seconds
// for verified callers outside the personal-local session. The next request
// passes through ingress again. Expiration also bounds the current request.
// Handlers return only an opaque cursor with Cache-Control set to no-store.
func NewHandler(read func(context.Context) (string, error), opts ...connect.HandlerOption) (string, http.Handler) {
	return newHandler(read, longPollTimeout, pollInterval, opts...)
}

func newHandler(read func(context.Context) (string, error), timeout, interval time.Duration, opts ...connect.HandlerOption) (string, http.Handler) {
	svc := &changeFeedService{read: read, timeout: timeout, interval: interval}
	path, handler := livechangev1connect.NewChangeFeedServiceHandler(svc, opts...)
	return path, noStore(handler)
}

// NewForwardingHandler builds the generated Connect ChangeFeedService handler
// and its mount path for a gateway that forwards each watch to the
// authoritative owner in exactly one call. It applies the same after limit,
// typed error sanitization, request cancellation, and no-store policy as
// NewHandler without polling locally. The watch callback receives a bounded
// context with margin for the owner's own eight-second hold, and its cursor is
// returned without parsing.
func NewForwardingHandler(watch func(context.Context, string) (string, error), opts ...connect.HandlerOption) (string, http.Handler) {
	return newForwardingHandler(watch, forwardTimeout, opts...)
}

func newForwardingHandler(watch func(context.Context, string) (string, error), timeout time.Duration, opts ...connect.HandlerOption) (string, http.Handler) {
	svc := &forwardingChangeFeedService{watch: watch, timeout: timeout}
	path, handler := livechangev1connect.NewChangeFeedServiceHandler(svc, opts...)
	return path, noStore(handler)
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *changeFeedService) WatchChanges(ctx context.Context, req *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	if s == nil || s.read == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errUnavailable)
	}
	after, err := requestAfter(req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, contextConnectError(err)
	}

	// Keep the credential deadline outside the ordinary polling window.
	// A normal timeout returns the old cursor. Expired access returns none.
	watchCtx, read, timeout := ctx, s.read, s.timeout
	principal, verified := identity.PrincipalFromContext(ctx)
	if verified && principal.Source != identity.SourcePersonalLocal && (timeout <= 0 || timeout > remoteHoldLimit) {
		timeout = remoteHoldLimit
	}
	expiry := principal.ExpiresAt
	if verified && !expiry.IsZero() {
		var cancel context.CancelFunc
		watchCtx, cancel = context.WithDeadline(ctx, expiry)
		defer cancel()
		read = func(poll context.Context) (string, error) {
			if !time.Now().Before(expiry) {
				return "", errAuthenticationRequired
			}
			return s.read(poll)
		}
	}

	result, err := WaitForChange(watchCtx, after, read, WaitOptions{Timeout: timeout, Interval: s.interval})
	if ctx.Err() != nil {
		return nil, contextConnectError(ctx.Err())
	}
	// A reader may finish after its deadline even if it ignored cancellation.
	if verified && !expiry.IsZero() && !time.Now().Before(expiry) {
		return nil, connect.NewError(connect.CodeUnauthenticated, errAuthenticationRequired)
	}
	if err != nil {
		return nil, readConnectError(err)
	}
	return watchResponse(result.Cursor), nil
}

func (s *forwardingChangeFeedService) WatchChanges(ctx context.Context, req *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	if s == nil || s.watch == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errUnavailable)
	}
	after, err := requestAfter(req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, contextConnectError(err)
	}
	watchCtx := ctx
	if s.timeout > 0 {
		var cancel context.CancelFunc
		watchCtx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}
	cursor, err := s.watch(watchCtx, after)
	if err != nil {
		if ctx.Err() != nil {
			return nil, contextConnectError(ctx.Err())
		}
		return nil, readConnectError(err)
	}
	return watchResponse(cursor), nil
}

func requestAfter(req *connect.Request[livechangev1.WatchChangesRequest]) (string, error) {
	after := ""
	if req != nil && req.Msg != nil {
		after = req.Msg.GetAfter()
	}
	return after, ValidateAfter(after)
}

// ValidateAfter bounds cursor input before a Connect handler starts a read or hold.
// An empty cursor asks for the initial snapshot.
func ValidateAfter(after string) error {
	if len(after) > maxAfterBytes {
		return connect.NewError(connect.CodeInvalidArgument, errInvalidAfter)
	}
	return nil
}

func watchResponse(cursor string) *connect.Response[livechangev1.WatchChangesResponse] {
	return connect.NewResponse(&livechangev1.WatchChangesResponse{Cursor: cursor})
}

func contextConnectError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errDeadline)
	}
	return connect.NewError(connect.CodeCanceled, errCanceled)
}

func readConnectError(err error) error {
	if errors.Is(err, context.Canceled) {
		return contextConnectError(context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return contextConnectError(context.DeadlineExceeded)
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		code := connectErr.Code()
		switch code {
		case connect.CodeUnknown, connect.CodeInternal, connect.CodeUnavailable:
			code = connect.CodeUnavailable
		}
		return connect.NewError(code, safeErrorMessage(code))
	}
	return connect.NewError(connect.CodeUnavailable, errUnavailable)
}

func safeErrorMessage(code connect.Code) error {
	switch code {
	case connect.CodeCanceled:
		return errCanceled
	case connect.CodeDeadlineExceeded:
		return errDeadline
	case connect.CodeUnauthenticated:
		return errAuthenticationRequired
	case connect.CodePermissionDenied:
		return errors.New("permission denied")
	case connect.CodeInvalidArgument:
		return errors.New("invalid request")
	case connect.CodeNotFound:
		return errors.New("not found")
	case connect.CodeFailedPrecondition:
		return errors.New("precondition failed")
	case connect.CodeAborted:
		return errors.New("request aborted")
	case connect.CodeResourceExhausted:
		return errors.New("resource exhausted")
	case connect.CodeUnimplemented:
		return errors.New("unimplemented")
	case connect.CodeOutOfRange:
		return errors.New("out of range")
	case connect.CodeDataLoss:
		return errors.New("data loss")
	case connect.CodeAlreadyExists:
		return errors.New("already exists")
	default:
		return errUnavailable
	}
}
