package neighbours

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

type bridgeRosterFeed struct {
	livechangev1connect.UnimplementedChangeFeedServiceHandler
	calls  atomic.Int32
	mu     sync.Mutex
	after  string
	auth   string
	cursor string
	err    error
}

func (f *bridgeRosterFeed) WatchChanges(_ context.Context, request *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	f.calls.Add(1)
	f.mu.Lock()
	f.after = request.Msg.GetAfter()
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(&livechangev1.WatchChangesResponse{Cursor: f.cursor}), nil
}

func (f *bridgeRosterFeed) observedAfter() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.after
}

func (f *bridgeRosterFeed) observedAuth() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.auth
}

func serveBridgeRoster(t *testing.T, feed *bridgeRosterFeed) Bridge {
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
	return Bridge{Reach: nodereach.New(nodereach.Config{BridgeURL: server.URL, HTTPClient: server.Client(), Token: "owner-credential"})}
}

func TestBridgeWatchRosterForwardsOwnerCredentialAndCursorOnce(t *testing.T) {
	feed := &bridgeRosterFeed{cursor: "lc1-next"}
	bridge := serveBridgeRoster(t, feed)

	cursor, err := bridge.WatchRoster(context.Background(), "lc1-old")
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
}

func TestBridgeWatchRosterKeepsTypedDenial(t *testing.T) {
	feed := &bridgeRosterFeed{err: connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace"))}
	bridge := serveBridgeRoster(t, feed)

	_, err := bridge.WatchRoster(context.Background(), "lc1-old")
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied (err=%v)", connect.CodeOf(err), err)
	}
	if feed.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", feed.calls.Load())
	}
}
