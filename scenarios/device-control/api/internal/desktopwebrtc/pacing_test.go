package desktopwebrtc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCapturePacingSubtractsCaptureTime(t *testing.T) {
	start := time.Unix(100, 0)
	target := time.Second / 60
	require.Equal(t, target-5*time.Millisecond, captureDelay(start, start.Add(5*time.Millisecond), target))
	require.Zero(t, captureDelay(start, start.Add(25*time.Millisecond), target))
	require.Equal(t, 33*time.Millisecond, captureInterval(0))
}

func TestCaptureSampleDurationTracksActualFramesAndResetsAfterLongGap(t *testing.T) {
	start := time.Unix(100, 0)
	target := time.Second / 60
	require.Equal(t, target, captureSampleDuration(time.Time{}, start, target))
	require.Equal(t, 42*time.Millisecond, captureSampleDuration(start, start.Add(42*time.Millisecond), target))
	require.Equal(t, target, captureSampleDuration(start, start.Add(2*time.Second), target))
}
