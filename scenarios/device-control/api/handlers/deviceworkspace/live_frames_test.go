package deviceworkspace

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"device-control/strategy"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceFrameHubSharesCaptureAndKeepsOnlyLatest(t *testing.T) {
	feeds := make(chan func(strategy.Frame), 4)
	leave := make(chan struct{}, 4)
	hub := workspaceFrameHub{
		streams: make(map[string]*workspaceFrameCapture),
		produce: func(ctx context.Context, _ string, publish func(strategy.Frame)) error {
			feeds <- publish
			<-ctx.Done()
			leave <- struct{}{}
			return ctx.Err()
		},
	}
	first, oldFrames, leaveFirst, err := hub.subscribe("target")
	require.NoError(t, err)
	defer leaveFirst()
	second, newFrames, leaveSecond, err := hub.subscribe("target")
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
	hub := workspaceFrameHub{streams: map[string]*workspaceFrameCapture{"target": capture}}
	w := httptest.NewRecorder()
	hub.serve(w, httptest.NewRequest("GET", "/", nil), "", "target", "")
	require.NotEqual(t, "application/octet-stream", w.Header().Get("Content-Type"))
	require.NotContains(t, w.Body.String(), "old frame")
}
