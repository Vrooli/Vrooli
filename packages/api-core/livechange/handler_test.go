package livechange

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

type ctxKey string

type headerCapture struct {
	mu sync.Mutex
	h  http.Header
}

func (c *headerCapture) set(h http.Header) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.h = h.Clone()
}

func (c *headerCapture) get(key string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.Get(key)
}

func testClient(t *testing.T, read func(context.Context) (string, error), timeout, interval time.Duration) (livechangev1connect.ChangeFeedServiceClient, *httptest.Server, *headerCapture) {
	t.Helper()
	path, handler := newHandler(read, timeout, interval)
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
	httpClient := &http.Client{Transport: transport}
	client := livechangev1connect.NewChangeFeedServiceClient(httpClient, server.URL)
	return client, server, headers
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func watch(t *testing.T, client livechangev1connect.ChangeFeedServiceClient, after string) *connect.Response[livechangev1.WatchChangesResponse] {
	t.Helper()
	resp, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if err != nil {
		t.Fatalf("WatchChanges(%q): %v", after, err)
	}
	if resp.Msg.GetCursor() == "" {
		t.Fatal("WatchChanges returned empty cursor")
	}
	return resp
}

func TestNewHandlerReturnsGeneratedConnectPathAndDefaults(t *testing.T) {
	if longPollTimeout != 8*time.Second || pollInterval != 400*time.Millisecond {
		t.Fatalf("defaults = %v/%v, want 8s/400ms", longPollTimeout, pollInterval)
	}
	path, handler := NewHandler(func(context.Context) (string, error) { return "cursor", nil })
	if path != livechangev1connect.ChangeFeedServiceWatchChangesProcedure[:strings.LastIndex(livechangev1connect.ChangeFeedServiceWatchChangesProcedure, "/")+1] {
		t.Fatalf("path = %q", path)
	}
	if handler == nil {
		t.Fatal("NewHandler returned nil handler")
	}
}

func TestWatchChangesGeneratedClientImmediateAndNoStore(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after string
		want  string
	}{
		{name: "absent", after: "", want: "cursor-current"},
		{name: "changed", after: "cursor-old", want: "cursor-current"},
		{name: "different scope opaque", after: "not-a-lc1-cursor", want: "cursor-current"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client, _, headers := testClient(t, func(context.Context) (string, error) {
				calls.Add(1)
				return "cursor-current", nil
			}, 2*time.Second, 10*time.Millisecond)
			start := time.Now()
			resp := watch(t, client, tc.after)
			if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
				t.Fatalf("immediate response took %v", elapsed)
			}
			if resp.Msg.GetCursor() != tc.want {
				t.Fatalf("cursor = %q, want %q", resp.Msg.GetCursor(), tc.want)
			}
			if calls.Load() != 1 {
				t.Fatalf("read calls = %d, want 1", calls.Load())
			}
			if got := headers.get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}

func TestWatchChangesRejectsOverlongAfterWithoutEcho(t *testing.T) {
	var calls atomic.Int32
	client, _, headers := testClient(t, func(context.Context) (string, error) {
		calls.Add(1)
		return "cursor-current", nil
	}, 2*time.Second, 10*time.Millisecond)
	after := strings.Repeat("malformed", maxAfterBytes)
	_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if err == nil {
		t.Fatal("WatchChanges accepted overlong after")
	}
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("code = %v, want invalid_argument", got)
	}
	if strings.Contains(err.Error(), "malformed") {
		t.Fatalf("error echoed after cursor: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("read calls = %d, want 0 for invalid cursor", calls.Load())
	}
	if got := headers.get("Cache-Control"); got != "no-store" {
		t.Fatalf("error Cache-Control = %q, want no-store", got)
	}
}

func TestWatchChangesUnchangedHoldsThenReturnsSameWithGeneratedClient(t *testing.T) {
	var calls atomic.Int32
	var inFlight atomic.Int32
	var overlapped atomic.Bool
	client, _, _ := testClient(t, func(context.Context) (string, error) {
		if inFlight.Add(1) != 1 {
			overlapped.Store(true)
		}
		defer inFlight.Add(-1)
		calls.Add(1)
		time.Sleep(2 * time.Millisecond)
		return "same", nil
	}, 80*time.Millisecond, 15*time.Millisecond)

	start := time.Now()
	resp := watch(t, client, "same")
	elapsed := time.Since(start)
	if elapsed < 60*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("hold duration = %v, want ~80ms", elapsed)
	}
	if resp.Msg.GetCursor() != "same" {
		t.Fatalf("cursor = %q, want same", resp.Msg.GetCursor())
	}
	if calls.Load() < 2 {
		t.Fatalf("read calls = %d, want polling", calls.Load())
	}
	if overlapped.Load() {
		t.Fatal("read callbacks overlapped")
	}
}

func TestWatchChangesTwoConcurrentClientsWakeOnChange(t *testing.T) {
	var current atomic.Value
	current.Store("old")
	var calls atomic.Int32
	client, _, _ := testClient(t, func(context.Context) (string, error) {
		calls.Add(1)
		return current.Load().(string), nil
	}, 2*time.Second, 15*time.Millisecond)

	type result struct {
		cursor string
		err    error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			resp, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: "old"}))
			if err != nil {
				results <- result{err: err}
				return
			}
			results <- result{cursor: resp.Msg.GetCursor()}
		}()
	}
	deadline := time.After(2 * time.Second)
	for calls.Load() < 2 {
		select {
		case <-deadline:
			t.Fatalf("waiters did not begin polling, calls=%d", calls.Load())
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	current.Store("new")
	for i := range 2 {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatalf("waiter %d: %v", i, result.err)
			}
			if result.cursor != "new" {
				t.Fatalf("waiter %d cursor = %q, want new", i, result.cursor)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d did not wake after change", i)
		}
	}
}

func TestWatchChangesTimeoutDuringPollReadReturnsSameCursor(t *testing.T) {
	var calls atomic.Int32
	client, _, _ := testClient(t, func(ctx context.Context) (string, error) {
		if calls.Add(1) == 1 {
			return "same", nil
		}
		<-ctx.Done()
		return "", ctx.Err()
	}, 60*time.Millisecond, 10*time.Millisecond)

	start := time.Now()
	resp := watch(t, client, "same")
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout poll took %v", elapsed)
	}
	if resp.Msg.GetCursor() != "same" {
		t.Fatalf("cursor = %q, want same", resp.Msg.GetCursor())
	}
}

func TestWatchChangesCancellationAndRequestContext(t *testing.T) {
	t.Run("blocked read observes cancellation", func(t *testing.T) {
		readCanceled := make(chan struct{})
		client, _, _ := testClient(t, func(ctx context.Context) (string, error) {
			<-ctx.Done()
			if errors.Is(ctx.Err(), context.Canceled) {
				close(readCanceled)
			}
			return "", ctx.Err()
		}, 2*time.Second, 10*time.Millisecond)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{}))
			done <- err
		}()
		time.Sleep(40 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("canceled WatchChanges succeeded")
			}
		case <-time.After(time.Second):
			t.Fatal("client did not return after cancellation")
		}
		select {
		case <-readCanceled:
		case <-time.After(time.Second):
			t.Fatal("read callback did not observe request cancellation")
		}
	})

	t.Run("read cancellation maps to canceled", func(t *testing.T) {
		client, _, _ := testClient(t, func(context.Context) (string, error) {
			return "", context.Canceled
		}, time.Second, 10*time.Millisecond)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if got := connect.CodeOf(err); got != connect.CodeCanceled {
			t.Fatalf("code = %v, want canceled (err=%v)", got, err)
		}
	})

	t.Run("request values and bounded deadline reach read", func(t *testing.T) {
		var sawValue bool
		var hadDeadline bool
		path, handler := newHandler(func(ctx context.Context) (string, error) {
			sawValue = ctx.Value(ctxKey("request")) == "value"
			deadline, ok := ctx.Deadline()
			hadDeadline = ok && time.Until(deadline) <= longPollTimeout
			return "current", nil
		}, longPollTimeout, pollInterval)
		mux := http.NewServeMux()
		mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), ctxKey("request"), "value")
			handler.ServeHTTP(w, r.WithContext(ctx))
		}))
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		client := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
		resp, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if err != nil {
			t.Fatalf("WatchChanges: %v", err)
		}
		if resp.Msg.GetCursor() != "current" {
			t.Fatalf("cursor = %q", resp.Msg.GetCursor())
		}
		if !sawValue {
			t.Fatal("read did not receive request context values")
		}
		if !hadDeadline {
			t.Fatal("read did not receive bounded poll deadline")
		}
	})
}

func TestWatchChangesTypedAuthorizationAndUnavailableErrors(t *testing.T) {
	t.Run("permission denied preserved without data", func(t *testing.T) {
		client, _, headers := testClient(t, func(context.Context) (string, error) {
			return "", connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace identifier"))
		}, time.Second, 10*time.Millisecond)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if got := connect.CodeOf(err); got != connect.CodePermissionDenied {
			t.Fatalf("code = %v, want permission_denied (err=%v)", got, err)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "workspace identifier") {
			t.Fatalf("error echoed scope data: %v", err)
		}
		if got := headers.get("Cache-Control"); got != "no-store" {
			t.Fatalf("error Cache-Control = %q", got)
		}
	})

	t.Run("unauthenticated preserved without data", func(t *testing.T) {
		client, _, _ := testClient(t, func(context.Context) (string, error) {
			return "", connect.NewError(connect.CodeUnauthenticated, errors.New("token detail"))
		}, time.Second, 10*time.Millisecond)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if got := connect.CodeOf(err); got != connect.CodeUnauthenticated {
			t.Fatalf("code = %v, want unauthenticated (err=%v)", got, err)
		}
		if strings.Contains(err.Error(), "token detail") {
			t.Fatalf("error echoed auth data: %v", err)
		}
	})

	t.Run("database error unavailable without leak", func(t *testing.T) {
		client, _, _ := testClient(t, func(context.Context) (string, error) {
			return "", errors.New("sqlite secret /private/path locked")
		}, time.Second, 10*time.Millisecond)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if got := connect.CodeOf(err); got != connect.CodeUnavailable {
			t.Fatalf("code = %v, want unavailable (err=%v)", got, err)
		}
		message := err.Error()
		if strings.Contains(message, "sqlite") || strings.Contains(message, "secret") || strings.Contains(message, "/private/path") || strings.Contains(message, "locked") {
			t.Fatalf("error leaked database detail: %v", err)
		}
	})

	t.Run("internal connect error becomes unavailable without leak", func(t *testing.T) {
		client, _, _ := testClient(t, func(context.Context) (string, error) {
			return "", connect.NewError(connect.CodeInternal, errors.New("pool exhausted at secret path"))
		}, time.Second, 10*time.Millisecond)
		_, err := client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		if got := connect.CodeOf(err); got != connect.CodeUnavailable {
			t.Fatalf("code = %v, want unavailable (err=%v)", got, err)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "pool") {
			t.Fatalf("error leaked internal detail: %v", err)
		}
	})
}

func TestWatchChangesOldGETRouteIsAbsent(t *testing.T) {
	path, handler := newHandler(func(context.Context) (string, error) { return "cursor", nil }, time.Second, 10*time.Millisecond)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	resp, err := server.Client().Get(server.URL + "/api/v1/live/changes")
	if err != nil {
		t.Fatalf("GET old route: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("old GET route status = %d, want 404", resp.StatusCode)
	}
}

func TestEndpointsUsesGeneratedConnectProcedureOnly(t *testing.T) {
	eps := Endpoints()
	if len(eps) != 1 {
		t.Fatalf("Endpoints len = %d, want 1", len(eps))
	}
	ep := eps[0]
	if ep.ID == "" || ep.Summary == "" || ep.Category == "" {
		t.Fatalf("endpoint descriptor incomplete: %+v", ep)
	}
	if ep.Path != livechangev1connect.ChangeFeedServiceWatchChangesProcedure {
		t.Fatalf("path = %q, want generated procedure", ep.Path)
	}
	if ep.Method != http.MethodPost {
		t.Fatalf("method = %q, want POST", ep.Method)
	}
	if ep.RESTException != nil {
		t.Fatalf("endpoint carries REST exception: %+v", ep.RESTException)
	}
	eps[0].ID = "mutated"
	if again := Endpoints(); again[0].ID == "mutated" {
		t.Fatal("Endpoints returned shared mutable slice")
	}
}
