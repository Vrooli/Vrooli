package livechange

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

func forwardTestClient(t *testing.T, watch func(context.Context, string) (string, error), timeout time.Duration) (livechangev1connect.ChangeFeedServiceClient, *headerCapture) {
	t.Helper()
	path, handler := newForwardingHandler(watch, timeout)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	headers := &headerCapture{}
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := server.Client().Transport.RoundTrip(req)
		if resp != nil {
			headers.set(resp.Header)
		}
		return resp, err
	})
	client := livechangev1connect.NewChangeFeedServiceClient(&http.Client{Transport: transport}, server.URL)
	return client, headers
}

func TestNewForwardingHandlerUsesGeneratedProcedureAndDefaults(t *testing.T) {
	path, handler := NewForwardingHandler(func(context.Context, string) (string, error) { return "cursor", nil })
	if path != livechangev1connect.ChangeFeedServiceWatchChangesProcedure[:strings.LastIndex(livechangev1connect.ChangeFeedServiceWatchChangesProcedure, "/")+1] {
		t.Fatalf("path = %q", path)
	}
	if handler == nil {
		t.Fatal("NewForwardingHandler returned nil handler")
	}
	if forwardTimeout <= longPollTimeout {
		t.Fatalf("forwardTimeout = %v, want margin above %v", forwardTimeout, longPollTimeout)
	}
}

func TestForwardingWatchSingleCallSuccessAndNoStore(t *testing.T) {
	var calls atomic.Int32
	path, handler := newForwardingHandler(func(ctx context.Context, after string) (string, error) {
		calls.Add(1)
		if after != "previous" {
			t.Fatalf("after = %q, want previous", after)
		}
		if ctx.Value(ctxKey("request")) != "value" {
			t.Fatal("watch did not receive request context values")
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Fatal("watch did not receive bounded context deadline")
		}
		return "same", nil
	}, 2*time.Second)
	mux := http.NewServeMux()
	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey("request"), "value")))
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	headers := &headerCapture{}
	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := server.Client().Transport.RoundTrip(req)
		if resp != nil {
			headers.set(resp.Header)
		}
		return resp, err
	})}
	client := livechangev1connect.NewChangeFeedServiceClient(httpClient, server.URL)
	resp, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: "previous"}))
	if err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}
	if resp.Msg.GetCursor() != "same" {
		t.Fatalf("cursor = %q, want same", resp.Msg.GetCursor())
	}
	if calls.Load() != 1 {
		t.Fatalf("watch calls = %d, want 1", calls.Load())
	}
	if got := headers.get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestForwardingWatchRejectsOverlongAfterWithoutCall(t *testing.T) {
	var calls atomic.Int32
	client, headers := forwardTestClient(t, func(context.Context, string) (string, error) {
		calls.Add(1)
		return "cursor", nil
	}, time.Second)
	after := strings.Repeat("malformed", maxAfterBytes)
	_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code = %v, want invalid_argument (err=%v)", connect.CodeOf(err), err)
	}
	if strings.Contains(err.Error(), "malformed") {
		t.Fatalf("error echoed after: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("watch calls = %d, want 0", calls.Load())
	}
	if got := headers.get("Cache-Control"); got != "no-store" {
		t.Fatalf("error Cache-Control = %q", got)
	}
}

func TestForwardingWatchSanitizesTypedErrorsAndPreservesUnimplemented(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code connect.Code
		safe string
	}{
		{name: "permission denied", err: connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace")), code: connect.CodePermissionDenied, safe: "permission denied"},
		{name: "unauthenticated", err: connect.NewError(connect.CodeUnauthenticated, errors.New("secret token")), code: connect.CodeUnauthenticated, safe: "authentication required"},
		{name: "unimplemented older server", err: connect.NewError(connect.CodeUnimplemented, errors.New("secret old server")), code: connect.CodeUnimplemented, safe: "unimplemented"},
		{name: "internal becomes unavailable", err: connect.NewError(connect.CodeInternal, errors.New("secret internal")), code: connect.CodeUnavailable, safe: "live change watch unavailable"},
		{name: "plain error becomes unavailable", err: errors.New("secret transport"), code: connect.CodeUnavailable, safe: "live change watch unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, headers := forwardTestClient(t, func(context.Context, string) (string, error) { return "", tc.err }, time.Second)
			_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
			if connect.CodeOf(err) != tc.code {
				t.Fatalf("code = %v, want %v (err=%v)", connect.CodeOf(err), tc.code, err)
			}
			if !strings.Contains(err.Error(), tc.safe) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("error = %v, want safe %q without secret", err, tc.safe)
			}
			if got := headers.get("Cache-Control"); got != "no-store" {
				t.Fatalf("error Cache-Control = %q", got)
			}
		})
	}
}

func TestForwardingWatchCancellationAndTimeout(t *testing.T) {
	t.Run("request cancellation reaches watch", func(t *testing.T) {
		started := make(chan struct{})
		canceled := make(chan struct{})
		client, _ := forwardTestClient(t, func(ctx context.Context, _ string) (string, error) {
			close(started)
			<-ctx.Done()
			close(canceled)
			return "", ctx.Err()
		}, 2*time.Second)
		ctx, cancel := context.WithCancel(context.Background())
		errs := make(chan error, 1)
		go func() {
			_, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{}))
			errs <- err
		}()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("watch did not start")
		}
		cancel()
		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("watch did not observe cancellation")
		}
		select {
		case err := <-errs:
			if connect.CodeOf(err) != connect.CodeCanceled {
				t.Fatalf("code = %v, want canceled (err=%v)", connect.CodeOf(err), err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("watch did not return after cancellation")
		}
	})

	t.Run("bounded watch timeout maps to deadline exceeded", func(t *testing.T) {
		client, _ := forwardTestClient(t, func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		}, 50*time.Millisecond)
		start := time.Now()
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
			t.Fatalf("code = %v, want deadline_exceeded (err=%v)", connect.CodeOf(err), err)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("bounded timeout took %v", time.Since(start))
		}
	})

	t.Run("nil watch is unavailable", func(t *testing.T) {
		client, _ := forwardTestClient(t, nil, time.Second)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatalf("code = %v, want unavailable (err=%v)", connect.CodeOf(err), err)
		}
	})
}
