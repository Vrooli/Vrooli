package androidadb

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Opt-in proof on attached equipment: how long a device takes to give its
// first H.264 picture. It reads picture sizes and timing only. Set
// DEVICE_CONTROL_H264_PROOF_SERIAL to an ADB serial or endpoint.
func TestH264FirstPictureProofOnAttachedEquipment(t *testing.T) {
	serial := os.Getenv("DEVICE_CONTROL_H264_PROOF_SERIAL")
	if serial == "" {
		t.Skip("set DEVICE_CONTROL_H264_PROOF_SERIAL to time the first picture of attached equipment")
	}
	adapter := NewWithConfig(Config{Serial: serial})
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	display, err := adapter.ReadWorkspaceDisplay(ctx)
	require.NoError(t, err)
	started := time.Now()
	var first time.Duration
	pictures, keyframes := 0, 0
	_ = adapter.CaptureWorkspaceH264Pictures(ctx, display, func(picture WorkspaceH264Picture) error {
		if pictures == 0 {
			first = time.Since(started)
		}
		pictures++
		if picture.Keyframe {
			keyframes++
		}
		return nil
	})
	t.Logf("%s %dx%d: first picture after %s, %d pictures (%d keyframes) in %s", serial, display.Width, display.Height, first.Round(time.Millisecond), pictures, keyframes, time.Since(started).Round(100*time.Millisecond))
	require.NotZero(t, pictures, "no picture was released")
	require.Less(t, first, 2*time.Second)
}
