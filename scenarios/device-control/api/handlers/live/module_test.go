package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/provenance"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

type watchFunc func(context.Context, string) (string, error)

func (f watchFunc) WatchChanges(ctx context.Context, after string) (string, error) {
	return f(ctx, after)
}

type liveFixture struct {
	client livechangev1connect.ChangeFeedServiceClient
}

func newLiveFixture(t *testing.T, watcher Watcher, inject ...func(*http.Request) *http.Request) *liveFixture {
	t.Helper()
	router := mux.NewRouter()
	Module(watcher).Mount(router)
	next := operator.Open(router)
	handler := http.Handler(next)
	if len(inject) > 0 && inject[0] != nil {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, inject[0](r))
		})
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &liveFixture{
		client: livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL),
	}
}

func TestAuthorizedWatchForwardsOneCallAndNoStore(t *testing.T) {
	var calls atomic.Int32
	watcher := watchFunc(func(_ context.Context, after string) (string, error) {
		calls.Add(1)
		require.Equal(t, "previous-cursor", after)
		return "next-cursor", nil
	})
	f := newLiveFixture(t, watcher)
	resp, err := f.client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: "previous-cursor"}))
	require.NoError(t, err)
	require.Equal(t, "next-cursor", resp.Msg.GetCursor())
	require.Equal(t, int32(1), calls.Load(), "one bounded watch is one downstream call")
	require.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
}

func TestDeniedCallersNeverReachDownstream(t *testing.T) {
	var calls atomic.Int32
	watcher := watchFunc(func(context.Context, string) (string, error) {
		calls.Add(1)
		return "unexpected", nil
	})
	cases := []struct {
		name   string
		inject func(*http.Request) *http.Request
		code   connect.Code
	}{
		{
			name: "cross-site browser",
			inject: func(r *http.Request) *http.Request {
				r.Header.Set("Sec-Fetch-Site", "cross-site")
				return r
			},
			code: connect.CodePermissionDenied,
		},
		{
			name: "verified agent",
			inject: func(r *http.Request) *http.Request {
				ctx := provenance.NewContext(r.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-agent"})
				return r.WithContext(ctx)
			},
			code: connect.CodePermissionDenied,
		},
		{
			name: "test mode",
			inject: func(r *http.Request) *http.Request {
				return r.WithContext(coredb.WithTestMode(r.Context()))
			},
			code: connect.CodeFailedPrecondition,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLiveFixture(t, watcher, tc.inject)
			_, err := f.client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
			require.Equal(t, tc.code, connect.CodeOf(err), "%v", err)
		})
	}
	require.Zero(t, calls.Load(), "denied callers never watch Bridge")
}

func TestWatchValidatesAfterLengthBeforeDownstream(t *testing.T) {
	var calls atomic.Int32
	watcher := watchFunc(func(context.Context, string) (string, error) {
		calls.Add(1)
		return "", nil
	})
	f := newLiveFixture(t, watcher)
	after := strings.Repeat("a", 513)
	_, err := f.client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.NotContains(t, err.Error(), after)
	require.Zero(t, calls.Load())
}

func TestWatchMapsDownstreamFailuresWithoutLeakingDetails(t *testing.T) {
	cases := []struct {
		name    string
		down    error
		code    connect.Code
		message string
	}{
		{name: "unauthenticated", down: connect.NewError(connect.CodeUnauthenticated, errors.New("secret bearer detail")), code: connect.CodeUnauthenticated, message: "authentication required"},
		{name: "permission denied", down: connect.NewError(connect.CodePermissionDenied, errors.New("secret workspace detail")), code: connect.CodePermissionDenied, message: "permission denied"},
		{name: "wrapped permission denied", down: fmt.Errorf("bridge: %w", connect.NewError(connect.CodePermissionDenied, errors.New("secret wrapped detail"))), code: connect.CodePermissionDenied, message: "permission denied"},
		{name: "unavailable", down: connect.NewError(connect.CodeUnavailable, errors.New("secret endpoint detail")), code: connect.CodeUnavailable, message: "live change watch unavailable"},
		{name: "unimplemented older server", down: connect.NewError(connect.CodeUnimplemented, errors.New("secret old server detail")), code: connect.CodeUnimplemented, message: "unimplemented"},
		{name: "wrapped unimplemented older server", down: fmt.Errorf("bridge: %w", connect.NewError(connect.CodeUnimplemented, errors.New("secret wrapped old server detail"))), code: connect.CodeUnimplemented, message: "unimplemented"},
		{name: "plain failure", down: errors.New("secret transport detail"), code: connect.CodeUnavailable, message: "live change watch unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLiveFixture(t, watchFunc(func(context.Context, string) (string, error) { return "", tc.down }))
			_, err := f.client.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
			require.Equal(t, tc.code, connect.CodeOf(err), "%v", err)
			require.Contains(t, err.Error(), tc.message)
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestWatchCancellationPropagatesToDownstream(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	f := newLiveFixture(t, watchFunc(func(ctx context.Context, _ string) (string, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return "", ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := f.client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{}))
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("downstream watch did not start")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("downstream watch did not observe cancellation")
	}
	select {
	case err := <-result:
		require.Equal(t, connect.CodeCanceled, connect.CodeOf(err), "%v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not return after cancellation")
	}
}

func TestWatchDeadlineMapsToDeadlineExceeded(t *testing.T) {
	canceled := make(chan struct{})
	f := newLiveFixture(t, watchFunc(func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		close(canceled)
		return "", ctx.Err()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := f.client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{}))
	require.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err), "%v", err)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("downstream watch did not observe deadline")
	}
}
