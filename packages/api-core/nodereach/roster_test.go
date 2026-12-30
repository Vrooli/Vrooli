package nodereach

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
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type rosterFeed struct {
	livechangev1connect.UnimplementedChangeFeedServiceHandler
	calls  atomic.Int32
	mu     sync.Mutex
	after  string
	auth   string
	cursor string
	err    error
}

func (f *rosterFeed) WatchChanges(_ context.Context, request *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	f.calls.Add(1)
	f.mu.Lock()
	f.after = request.Msg.GetAfter()
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(&livechangev1.WatchChangesResponse{Cursor: f.cursor}), nil
}

func (f *rosterFeed) observedAfter() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.after
}

func (f *rosterFeed) observedAuth() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.auth
}

func rosterServer(t *testing.T, feed *rosterFeed) *httptest.Server {
	t.Helper()
	path, handler := livechangev1connect.NewChangeFeedServiceHandler(feed)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		feed.mu.Lock()
		feed.auth = r.Header.Get("Authorization")
		feed.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func forwardRoster(t *testing.T, watch func(context.Context, string) (string, error)) livechangev1connect.ChangeFeedServiceClient {
	t.Helper()
	path, handler := livechange.NewForwardingHandler(watch)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
}

func TestWatchRosterForwardsOwnerCredentialCursorAndDeadlineOnce(t *testing.T) {
	feed := &rosterFeed{cursor: "lc1-next"}
	server := rosterServer(t, feed)
	var sawDeadline atomic.Bool
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		deadline, ok := request.Context().Deadline()
		if ok && time.Until(deadline) > 0 && time.Until(deadline) <= rosterWatchPatience {
			sawDeadline.Store(true)
		}
		return server.Client().Transport.RoundTrip(request)
	})}
	client := New(Config{BridgeURL: server.URL, HTTPClient: httpClient, Token: "owner-credential"})

	cursor, err := client.WatchRoster(context.Background(), "lc1-old")
	if err != nil {
		t.Fatalf("WatchRoster: %v", err)
	}
	if cursor != "lc1-next" {
		t.Fatalf("cursor = %q, want lc1-next", cursor)
	}
	if got := feed.observedAfter(); got != "lc1-old" {
		t.Fatalf("after = %q, want lc1-old", got)
	}
	if got := feed.observedAuth(); got != "Bearer owner-credential" {
		t.Fatalf("Authorization = %q, want Bearer owner-credential", got)
	}
	if feed.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", feed.calls.Load())
	}
	if !sawDeadline.Load() {
		t.Fatal("WatchRoster did not bound the upstream request with the roster deadline")
	}
}

func TestWatchRosterReturnsUnchangedCursorAfterOneUpstreamCall(t *testing.T) {
	feed := &rosterFeed{cursor: "lc1-same"}
	server := rosterServer(t, feed)
	client := New(Config{BridgeURL: server.URL, HTTPClient: server.Client(), Token: "owner-credential"})

	start := time.Now()
	cursor, err := client.WatchRoster(context.Background(), "lc1-same")
	if err != nil {
		t.Fatalf("WatchRoster: %v", err)
	}
	if cursor != "lc1-same" {
		t.Fatalf("cursor = %q, want lc1-same", cursor)
	}
	if feed.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1 (no local polling)", feed.calls.Load())
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("unchanged cursor took %v; WatchRoster must not poll locally", elapsed)
	}
}

func TestWatchRosterPreservesTypedDenialThroughForwardingHandler(t *testing.T) {
	feed := &rosterFeed{err: connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace"))}
	server := rosterServer(t, feed)
	client := New(Config{BridgeURL: server.URL, HTTPClient: server.Client(), Token: "owner-credential"})
	forwarded := forwardRoster(t, client.WatchRoster)

	_, err := forwarded.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: "lc1-old"}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied (err=%v)", connect.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v, want sanitized permission denied", err)
	}
	if feed.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", feed.calls.Load())
	}
	if got := feed.observedAfter(); got != "lc1-old" {
		t.Fatalf("after = %q, want lc1-old", got)
	}
}

func TestWatchRosterOfflineIsTypedTransportAndSafeUnavailable(t *testing.T) {
	offline := httptest.NewServer(http.NotFoundHandler())
	url := offline.URL
	offline.Close()
	client := New(Config{BridgeURL: url, Token: "owner-credential"})

	_, err := client.WatchRoster(context.Background(), "")
	if !IsKind(err, ErrTransport) {
		t.Fatalf("error = %v, want typed transport failure", err)
	}
	forwarded := forwardRoster(t, client.WatchRoster)
	_, err = forwarded.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("code = %v, want unavailable (err=%v)", connect.CodeOf(err), err)
	}
	if strings.Contains(err.Error(), url) || !strings.Contains(err.Error(), "live change watch unavailable") {
		t.Fatalf("error = %v, want safe unavailable without upstream address", err)
	}
}

func TestWatchRosterCarriesAgentRunBesideOwnerCredential(t *testing.T) {
	var mu sync.Mutex
	var agent, bearer string
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		agent, bearer = req.Header.Get(cliutil.HeaderAgentIdentityToken), req.Header.Get("Authorization")
		mu.Unlock()
		http.NotFound(w, req)
	}))
	defer bridge.Close()
	client := New(Config{BridgeURL: bridge.URL, Token: "owner-credential"})

	inbound := provenance.Middleware(provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-a"}}, nil
	}))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = client.WatchRoster(r.Context(), "lc1-old")
	}))
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	request.Header.Set(cliutil.HeaderAgentIdentityToken, "run-a-credential")
	inbound.ServeHTTP(httptest.NewRecorder(), request)

	mu.Lock()
	defer mu.Unlock()
	if bearer != "Bearer owner-credential" {
		t.Fatalf("Authorization = %q, want owner credential", bearer)
	}
	if agent != "run-a-credential" {
		t.Fatalf("agent identity = %q, want run-a-credential", agent)
	}
}

func TestWatchRosterAbsentBridge(t *testing.T) {
	var client *Client
	cursor, err := client.WatchRoster(context.Background(), "")
	if cursor != "" || !IsKind(err, ErrBridgeUnavailable) {
		t.Fatalf("absent Bridge watch = (%q, %v)", cursor, err)
	}
}
