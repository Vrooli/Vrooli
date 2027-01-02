package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

type bridgeRoundTripFunc func(*http.Request) (*http.Response, error)

func (f bridgeRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type bridgeWatchStub struct {
	livechangev1connect.UnimplementedChangeFeedServiceHandler
	mu      sync.Mutex
	calls   int
	after   []string
	cursor  string
	err     error
	block   bool
	started chan struct{}
	cancel  chan struct{}
}

func (s *bridgeWatchStub) WatchChanges(ctx context.Context, req *connect.Request[livechangev1.WatchChangesRequest]) (*connect.Response[livechangev1.WatchChangesResponse], error) {
	s.mu.Lock()
	s.calls++
	s.after = append(s.after, req.Msg.GetAfter())
	block, started, canceled, err, cursor := s.block, s.started, s.cancel, s.err, s.cursor
	s.mu.Unlock()
	if block {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&livechangev1.WatchChangesResponse{Cursor: cursor}), nil
}

func (s *bridgeWatchStub) snapshot() (int, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, append([]string(nil), s.after...)
}

func newBridgeWatchTest(t *testing.T, stub *bridgeWatchStub) (ChangeWatcher, *[]string, *[]string) {
	t.Helper()
	t.Setenv("VROOLI_OPERATOR_SESSION_DIR", t.TempDir())
	mux := http.NewServeMux()
	path, handler := livechangev1connect.NewChangeFeedServiceHandler(stub)
	mux.Handle(path, handler)
	var mu sync.Mutex
	var paths, auths []string
	base := bridgeRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		paths = append(paths, req.URL.Path)
		auths = append(auths, req.Header.Get("Authorization"))
		mu.Unlock()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	})
	tokenPath := filepath.Join(t.TempDir(), "bridge-owner-token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("fixture-owner-token"), 0o600))
	watcher := NewBridgeChangeWatcher(&http.Client{Transport: base, Timeout: 30 * time.Second}, func(_ context.Context, scenario string) (string, error) {
		require.Equal(t, "vrooli-bridge", scenario)
		return "http://bridge.fixture", nil
	}, BridgeCredentialConfig{OwnerTokenFile: tokenPath})
	return watcher, &paths, &auths
}

func TestBridgeChangeWatcherMakesOneOwnerSessionCall(t *testing.T) {
	stub := &bridgeWatchStub{cursor: "bridge-cursor"}
	watcher, paths, auths := newBridgeWatchTest(t, stub)
	cursor, err := watcher.WatchChanges(context.Background(), "previous")
	require.NoError(t, err)
	require.Equal(t, "bridge-cursor", cursor)
	calls, after := stub.snapshot()
	require.Equal(t, 1, calls)
	require.Equal(t, []string{"previous"}, after)
	require.Equal(t, []string{livechangev1connect.ChangeFeedServiceWatchChangesProcedure}, *paths)
	require.Equal(t, []string{"Bearer fixture-owner-token"}, *auths)
}

func TestBridgeChangeWatcherPreservesTypedAuthError(t *testing.T) {
	stub := &bridgeWatchStub{err: connect.NewError(connect.CodePermissionDenied, context.Canceled)}
	watcher, _, _ := newBridgeWatchTest(t, stub)
	_, err := watcher.WatchChanges(context.Background(), "")
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestBridgeChangeWatcherPropagatesCancellation(t *testing.T) {
	stub := &bridgeWatchStub{block: true, started: make(chan struct{}), cancel: make(chan struct{})}
	watcher, _, _ := newBridgeWatchTest(t, stub)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := watcher.WatchChanges(ctx, "")
		result <- err
	}()
	select {
	case <-stub.started:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge watch did not start")
	}
	cancel()
	select {
	case <-stub.cancel:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge watch did not observe cancellation")
	}
	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not return after cancellation")
	}
}
