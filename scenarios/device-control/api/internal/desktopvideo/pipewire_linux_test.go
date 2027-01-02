//go:build linux

package desktopvideo

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRawFramesReadCompleteLiveGStreamerFrames(t *testing.T) {
	if _, err := exec.LookPath("gst-launch-1.0"); err != nil {
		t.Skip("GStreamer unavailable")
	}
	cmd := exec.Command("gst-launch-1.0", "-q", "videotestsrc", "is-live=true", "pattern=ball", "!", "video/x-raw,format=RGBA,width=64,height=48,framerate=30/1", "!", "fdsink", "fd=1", "sync=false")
	source, err := startRawFrames(cmd, 64, 48)
	require.NoError(t, err)
	defer source.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, err := source.Next(ctx)
	require.NoError(t, err)
	second, err := source.Next(ctx)
	require.NoError(t, err)
	require.Len(t, first, 64*48*4)
	require.Len(t, second, 64*48*4)
	require.NotEqual(t, first, second, "live frames should show the moving test source")
}

func TestRawFramesCancellationStopsBlockedProducer(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep unavailable")
	}
	source, err := startRawFrames(exec.Command("sleep", "30"), 64, 48)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = source.Next(ctx)
	require.True(t, errors.Is(err, context.DeadlineExceeded))
	require.NoError(t, source.Close())
}

func TestPipeWireFramesRejectInvalidRequest(t *testing.T) {
	_, err := StartPipeWireFrames(context.Background(), nil, 1, 0, 64, 48)
	require.Error(t, err)
	_, err = startRawFrames(exec.Command("true"), 9000, 48)
	require.Error(t, err)
}
