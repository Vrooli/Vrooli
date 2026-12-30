package livechange

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

const (
	longPollTimeout = 8 * time.Second
	pollInterval    = 400 * time.Millisecond
	maxAfterBytes   = 512
)

var (
	errUnavailable  = errors.New("live change watch unavailable")
	errCanceled     = errors.New("live change watch canceled")
	errDeadline     = errors.New("live change watch deadline exceeded")
	errInvalidAfter = errors.New("after cursor is too long")
)

type changeFeedService struct {
	read     func(context.Context) (string, error)
	timeout  time.Duration
	interval time.Duration
}

// NewHandler builds the generated Connect ChangeFeedService handler and its
// mount path. The caller mounts the handler behind the scenario's existing
// authentication and scope middleware.
//
// WatchChanges accepts only the caller's last observed cursor. An absent or
// different cursor returns the current scoped cursor immediately; an unchanged
// cursor holds for at most eight seconds, re-reading sequentially at roughly
// 400ms intervals. The read callback receives the request context with the
// poll deadline, and only the cursor is ever returned. Responses carry
// Cache-Control: no-store.
func NewHandler(read func(context.Context) (string, error), opts ...connect.HandlerOption) (string, http.Handler) {
	return newHandler(read, longPollTimeout, pollInterval, opts...)
}

func newHandler(read func(context.Context) (string, error), timeout, interval time.Duration, opts ...connect.HandlerOption) (string, http.Handler) {
	svc := &changeFeedService{read: read, timeout: timeout, interval: interval}
	path, handler := livechangev1connect.NewChangeFeedServiceHandler(svc, opts...)
	return path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		handler.ServeHTTP(w, r)
	})
}

func (s *changeFeedService) WatchChanges(ctx context.Context, req *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	if s == nil || s.read == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errUnavailable)
	}
	after := ""
	if req != nil && req.Msg != nil {
		after = req.Msg.GetAfter()
	}
	if len(after) > maxAfterBytes {
		return nil, connect.NewError(connect.CodeInvalidArgument, errInvalidAfter)
	}
	if err := ctx.Err(); err != nil {
		return nil, contextConnectError(err)
	}

	pollCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	current, err := s.read(pollCtx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, contextConnectError(ctx.Err())
		}
		return nil, readConnectError(err)
	}
	if after == "" || current != after {
		return watchResponse(current), nil
	}

	timer := time.NewTimer(s.interval)
	defer timer.Stop()
	for {
		select {
		case <-pollCtx.Done():
			if err := ctx.Err(); err != nil {
				return nil, contextConnectError(err)
			}
			return watchResponse(current), nil
		case <-timer.C:
			next, err := s.read(pollCtx)
			if err != nil {
				if pollCtx.Err() != nil {
					if err := ctx.Err(); err != nil {
						return nil, contextConnectError(err)
					}
					return watchResponse(current), nil
				}
				return nil, readConnectError(err)
			}
			if next != current {
				return watchResponse(next), nil
			}
			timer.Reset(s.interval)
		}
	}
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
		return errors.New("authentication required")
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
