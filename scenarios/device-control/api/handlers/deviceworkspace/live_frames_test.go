package deviceworkspace

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceFrameHubSharesCaptureAndKeepsOnlyLatest(t *testing.T) {
	feeds := make(chan func(strategy.Frame), 4)
	leave := make(chan struct{}, 4)
	hub := Viewers{
		streams: make(map[string]*workspaceFrameCapture),
		produce: func(ctx context.Context, _ string, publish func(strategy.Frame)) error {
			feeds <- publish
			<-ctx.Done()
			leave <- struct{}{}
			return ctx.Err()
		},
	}
	first, oldFrames, leaveFirst, err := hub.subscribe("target", nil)
	require.NoError(t, err)
	defer leaveFirst()
	second, newFrames, leaveSecond, err := hub.subscribe("target", nil)
	require.NoError(t, err)
	defer leaveSecond()
	require.Same(t, first, second)
	var publish func(strategy.Frame)
	select {
	case publish = <-feeds:
	case <-time.After(time.Second):
		t.Fatal("capture did not start")
	}
	for i := 1; i <= 4; i++ {
		publish(strategy.Frame{Width: i, Timestamp: time.Now()})
	}
	require.Len(t, oldFrames, 1)
	require.Len(t, newFrames, 1)
	require.Equal(t, 4, (<-oldFrames).Width)
	require.Equal(t, 4, (<-newFrames).Width)

	leaveFirst()
	select {
	case <-leave:
		t.Fatal("capture stopped with an active viewer")
	default:
	}
	leaveSecond()
	select {
	case <-first.done:
	case <-time.After(time.Second):
		t.Fatal("capture was not stopped after the last viewer left")
	}
	require.ErrorIs(t, first.err, context.Canceled)
	require.Empty(t, feeds)
}

func TestWorkspaceFrameHubDoesNotServeFrameAfterCaptureStopped(t *testing.T) {
	done := make(chan struct{})
	close(done)
	capture := &workspaceFrameCapture{
		cancel: func() {}, done: done, err: errors.New("capture stopped"),
		viewers: map[chan strategy.Frame]struct{}{make(chan strategy.Frame, 1): {}},
		latest:  strategy.Frame{Width: 10, Height: 10, Bytes: []byte("old frame"), Timestamp: time.Now()},
	}
	hub := Viewers{streams: map[string]*workspaceFrameCapture{"target": capture}}
	w := httptest.NewRecorder()
	hub.ServeFrames(w, httptest.NewRequest("GET", "/", nil), "target")
	require.NotEqual(t, "application/octet-stream", w.Header().Get("Content-Type"))
	require.NotContains(t, w.Body.String(), "old frame")
}

func TestWorkspaceFrameHubRejectsPublicSubscriberToPrivateDesktop(t *testing.T) {
	capture := &workspaceFrameCapture{
		desktop: &control.DesktopStream{},
		done:    make(chan struct{}),
		viewers: map[chan strategy.Frame]struct{}{make(chan strategy.Frame, 1): {}},
		latest:  strategy.Frame{Width: 1, Height: 1, Timestamp: time.Now(), Bytes: []byte("private")},
	}
	hub := Viewers{streams: map[string]*workspaceFrameCapture{"desktop": capture}}
	w := httptest.NewRecorder()
	hub.ServeFrames(w, httptest.NewRequest("GET", "/", nil), "desktop")
	require.NotEqual(t, 200, w.Code)
	require.NotContains(t, w.Body.String(), "private")
	require.Len(t, capture.viewers, 1)
	w = httptest.NewRecorder()
	hub.ServeDesktop(w, httptest.NewRequest("GET", "/", nil), &control.DesktopViewer{}, "")
	require.NotEqual(t, 200, w.Code)
	require.NotContains(t, w.Body.String(), "private")
}

func TestStreamCancellationReleasesActiveEncodersBeforeFirstFrame(t *testing.T) {
	for _, mode := range []string{"jpeg", "h264"} {
		t.Run(mode, func(t *testing.T) {
			started, stopped := make(chan struct{}), make(chan struct{})
			wait := func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				close(stopped)
				return ctx.Err()
			}
			hub := Viewers{streams: make(map[string]*workspaceFrameCapture),
				produce: func(ctx context.Context, _ string, _ func(strategy.Frame)) error { return wait(ctx) },
				produceH264: func(ctx context.Context, _ string, _ func(androidadb.WorkspaceH264Picture) error) error {
					return wait(ctx)
				},
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
			serve := hub.ServeFrames
			if mode == "h264" {
				serve = hub.ServeH264
			}
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				serve(httptest.NewRecorder(), req, "phone")
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("encoder never started")
			}
			cancel()
			for _, done := range []chan struct{}{returned, stopped} {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("viewer cancellation waited for a frame or disconnect")
				}
			}
		})
	}
}
