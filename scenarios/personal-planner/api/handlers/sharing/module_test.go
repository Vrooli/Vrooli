package sharing

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	"google.golang.org/protobuf/proto"

	"personal-planner/internal/sharing"
	"personal-planner/internal/workspaceaccess"
)

const testOwnerCode = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type projectionReaderFunc func(context.Context) (*v.ViewerProjection, error)

func (f projectionReaderFunc) ViewGranted(ctx context.Context, _, _, _ string) (*v.ViewerProjection, error) {
	return f(ctx)
}

func testProjection(result string) *v.ViewerProjection {
	return &v.ViewerProjection{Commitments: []*v.SharedCommitment{{Result: proto.String(result)}}}
}

func testViewerContext(now time.Time, expires time.Time) context.Context {
	p := identity.Principal{
		Kind:      identity.ActorHuman,
		Subject:   "shared-viewer-fixture",
		Verified:  true,
		Source:    identity.SourceScenarioAuthenticator,
		ExpiresAt: expires,
	}
	return identity.WithPrincipal(context.Background(), p)
}

func testViewerHandler(reader grantedProjectionReader, clock schedule.Clock, wait livechange.WaitOptions) viewerHandler {
	return viewerHandler{
		reader: reader,
		clock:  clock,
		logger: log.New(io.Discard, "", 0),
		wait:   wait,
	}
}

func TestProjectionCursorUsesOnlyScopedVisibleProjection(t *testing.T) {
	recipient := workspaceaccess.PartitionKey("scenario_authenticator", "", "recipient")
	grantID := uuid.NewString()
	base, err := projectionCursor(recipient, testOwnerCode, grantID, testProjection("Visible result"))
	require.NoError(t, err)
	again, err := projectionCursor(recipient, testOwnerCode, grantID, testProjection("Visible result"))
	require.NoError(t, err)
	require.Equal(t, base, again)
	require.NotContains(t, base, recipient)
	require.NotContains(t, base, testOwnerCode)
	require.NotContains(t, base, grantID)

	for _, other := range []string{
		mustCursor(t, workspaceaccess.PartitionKey("scenario_authenticator", "", "other"), testOwnerCode, grantID, testProjection("Visible result")),
		mustCursor(t, recipient, strings.Repeat("b", 64), grantID, testProjection("Visible result")),
		mustCursor(t, recipient, testOwnerCode, uuid.NewString(), testProjection("Visible result")),
		mustCursor(t, recipient, testOwnerCode, grantID, testProjection("Changed result")),
	} {
		require.NotEqual(t, base, other)
	}
}

func mustCursor(t *testing.T, recipient, owner, grantID string, projection *v.ViewerProjection) string {
	t.Helper()
	cursor, err := projectionCursor(recipient, owner, grantID, projection)
	require.NoError(t, err)
	return cursor
}

func TestViewGrantedRecordsRejectsOversizedCursorBeforeReading(t *testing.T) {
	now := time.Unix(1_000, 0)
	ctx := testViewerContext(now, now.Add(time.Hour))
	handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
		t.Fatal("oversized cursor reached the workspace")
		return nil, nil
	}), schedule.NewFake(now), livechange.WaitOptions{})
	_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
		OwnerCode: testOwnerCode, GrantId: uuid.NewString(), After: strings.Repeat("x", 513),
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestViewGrantedRecordsHoldsAndWakesOnVisibleChange(t *testing.T) {
	now := time.Unix(1_000, 0)
	fakeClock := schedule.NewFake(now)
	ctx := testViewerContext(now, now.Add(time.Hour))
	first := testProjection("First")
	second := testProjection("Second")
	grantID := uuid.NewString()
	initialCursor := mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, first)

	var mu sync.Mutex
	current := first
	calls := 0
	handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return current, nil
	}), fakeClock, livechange.WaitOptions{Timeout: 200 * time.Millisecond, Interval: 5 * time.Millisecond})

	done := make(chan *connect.Response[v.ViewGrantedRecordsResponse], 1)
	errs := make(chan error, 1)
	go func() {
		res, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
		}))
		if err != nil {
			errs <- err
			return
		}
		done <- res
	}()
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls >= 1
	}, time.Second, time.Millisecond)
	mu.Lock()
	current = second
	mu.Unlock()

	select {
	case err := <-errs:
		require.NoError(t, err)
	case res := <-done:
		require.Equal(t, "Second", res.Msg.GetProjection().GetCommitments()[0].GetResult())
		require.Equal(t, mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, second), res.Msg.GetCursor())
		require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
		require.Equal(t, "no-referrer", res.Header().Get("Referrer-Policy"))
	case <-time.After(time.Second):
		t.Fatal("held view did not wake for visible change")
	}
}

func TestViewGrantedRecordsImmediateForEmptyOrDifferentAfter(t *testing.T) {
	now := time.Unix(1_000, 0)
	ctx := testViewerContext(now, now.Add(time.Hour))
	projection := testProjection("Current")
	grantID := uuid.NewString()
	for _, after := range []string{"", "different-cursor"} {
		var calls int
		handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
			calls++
			return projection, nil
		}), schedule.NewFake(now), livechange.WaitOptions{Timeout: time.Second, Interval: time.Millisecond})
		res, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: after,
		}))
		require.NoError(t, err)
		require.Equal(t, 1, calls)
		require.Equal(t, mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, projection), res.Msg.GetCursor())
	}
}

func TestViewGrantedRecordsTimeoutRevalidatesBeforeReturning(t *testing.T) {
	now := time.Unix(1_000, 0)
	ctx := testViewerContext(now, now.Add(time.Hour))
	grantID := uuid.NewString()
	first := testProjection("Before timeout")
	second := testProjection("Changed at timeout")
	initialCursor := mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, first)

	t.Run("fresh visible projection", func(t *testing.T) {
		var calls int
		handler := testViewerHandler(projectionReaderFunc(func(readCtx context.Context) (*v.ViewerProjection, error) {
			calls++
			switch calls {
			case 1:
				return first, nil
			case 2:
				<-readCtx.Done()
				return nil, readCtx.Err()
			default:
				return second, nil
			}
		}), schedule.NewFake(now), livechange.WaitOptions{Timeout: 30 * time.Millisecond, Interval: 5 * time.Millisecond})
		res, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
		}))
		require.NoError(t, err)
		require.Equal(t, 3, calls)
		require.Equal(t, "Changed at timeout", res.Msg.GetProjection().GetCommitments()[0].GetResult())
		require.Equal(t, mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, second), res.Msg.GetCursor())
	})

	t.Run("revocation at timeout is not stale success", func(t *testing.T) {
		var calls int
		handler := testViewerHandler(projectionReaderFunc(func(readCtx context.Context) (*v.ViewerProjection, error) {
			calls++
			switch calls {
			case 1:
				return first, nil
			case 2:
				<-readCtx.Done()
				return nil, readCtx.Err()
			default:
				return nil, sharing.ErrUnavailable
			}
		}), schedule.NewFake(now), livechange.WaitOptions{Timeout: 30 * time.Millisecond, Interval: 5 * time.Millisecond})
		_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
		}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		require.Equal(t, 3, calls)
	})
}

func TestViewGrantedRecordsRevocationExpiryAndCancellation(t *testing.T) {
	now := time.Unix(1_000, 0)

	t.Run("mid-hold revocation is not stale success", func(t *testing.T) {
		ctx := testViewerContext(now, now.Add(time.Hour))
		grantID := uuid.NewString()
		first := testProjection("Visible")
		initialCursor := mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, first)
		var calls int
		handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
			calls++
			if calls == 1 {
				return first, nil
			}
			return nil, sharing.ErrUnavailable
		}), schedule.NewFake(now), livechange.WaitOptions{Timeout: 200 * time.Millisecond, Interval: 5 * time.Millisecond})
		_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
		}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		require.Contains(t, err.Error(), sharing.ErrUnavailable.Error())
	})

	t.Run("credential expiry stops the hold", func(t *testing.T) {
		fakeClock := schedule.NewFake(now)
		ctx := testViewerContext(now, now.Add(time.Hour))
		grantID := uuid.NewString()
		first := testProjection("Visible")
		initialCursor := mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, first)
		var calls int
		handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
			calls++
			if calls == 1 {
				fakeClock.Advance(2 * time.Hour)
			}
			return first, nil
		}), fakeClock, livechange.WaitOptions{Timeout: 200 * time.Millisecond, Interval: 5 * time.Millisecond})
		_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
		}))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		require.Equal(t, 1, calls)
	})

	t.Run("cancellation returns canceled without stale projection", func(t *testing.T) {
		ctx, cancel := context.WithCancel(testViewerContext(now, now.Add(time.Hour)))
		grantID := uuid.NewString()
		first := testProjection("Visible")
		initialCursor := mustCursor(t, mustRequestKey(t, ctx), testOwnerCode, grantID, first)
		started := make(chan struct{}, 1)
		handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			return first, nil
		}), schedule.NewFake(now), livechange.WaitOptions{Timeout: 200 * time.Millisecond, Interval: 5 * time.Millisecond})
		done := make(chan error, 1)
		go func() {
			_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
				OwnerCode: testOwnerCode, GrantId: grantID, After: initialCursor,
			}))
			done <- err
		}()
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("view did not start")
		}
		cancel()
		select {
		case err := <-done:
			require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
			require.Contains(t, err.Error(), errViewerCanceled.Error())
			require.NotContains(t, err.Error(), "context canceled")
		case <-time.After(time.Second):
			t.Fatal("canceled view did not stop")
		}
	})
}

func TestViewGrantedRecordsUniformNotFoundAndHeaders(t *testing.T) {
	now := time.Unix(1_000, 0)
	ctx := testViewerContext(now, now.Add(time.Hour))
	grantID := uuid.NewString()
	secret := errors.New("sqlite secret /private/path")
	handler := testViewerHandler(projectionReaderFunc(func(context.Context) (*v.ViewerProjection, error) {
		return nil, secret
	}), schedule.NewFake(now), livechange.WaitOptions{})
	_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
		OwnerCode: testOwnerCode, GrantId: grantID,
	}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	require.Contains(t, err.Error(), sharing.ErrUnavailable.Error())
	require.NotContains(t, err.Error(), "sqlite")
	require.NotContains(t, err.Error(), "private")

	bad := make(chan error, 1)
	go func() {
		_, err := handler.ViewGrantedRecords(ctx, connect.NewRequest(&v.ViewGrantedRecordsRequest{
			OwnerCode: testOwnerCode, GrantId: "not-a-grant",
		}))
		bad <- err
	}()
	select {
	case err := <-bad:
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		require.Contains(t, err.Error(), sharing.ErrUnavailable.Error())
	case <-time.After(time.Second):
		t.Fatal("invalid grant did not return immediately")
	}

	rec := httptest.NewRecorder()
	viewerHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ViewPath, nil))
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
}

func mustRequestKey(t *testing.T, ctx context.Context) string {
	t.Helper()
	key, err := workspaceaccess.RequestKey(ctx, nil)
	require.NoError(t, err)
	return key
}
