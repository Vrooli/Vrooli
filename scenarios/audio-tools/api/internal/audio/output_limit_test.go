package audio

import (
	"context"
	"errors"
	"testing"
)

func TestCappedOutputLimitsBackingAllocation(t *testing.T) {
	const limit = 32 << 10
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := cappedOutput{budget: newOutputBudget(limit), stop: cancel}
	// Native stdout can arrive in arbitrary chunks. Doubling a skewed
	// backing capacity must not keep an allocation larger than the budget.
	piece := make([]byte, 9<<10)
	for _, chunk := range [][]byte{piece, piece, piece, piece[:5<<10]} {
		if n, err := out.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("writing %d bytes: %d, %v", len(chunk), n, err)
		}
	}
	data := out.buffer
	if len(data) != limit || cap(data) > limit {
		t.Fatalf("renderer output len=%d cap=%d, want len=%d and cap <= %d", len(data), cap(data), limit, limit)
	}
	if n, err := out.Write([]byte{1}); n != 0 || !errors.Is(err, ErrOutputLimit) || ctx.Err() == nil {
		t.Fatalf("overflow returned %d, %v and context %v", n, err, ctx.Err())
	}
}

func TestNativeRendererStopsAtOutputLimit(t *testing.T) {
	if !hasFfmpeg() {
		t.Skip("FFmpeg required")
	}
	ctx := WithOutputLimit(context.Background(), 1024)
	args := append(ffmpegBaseArgsAt("error"), "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono",
		"-t", "4", "-f", "s16le", "pipe:1")
	out, _, err := (execRunner{}).RunWithStderr(ctx, "ffmpeg", nil, args...)
	if !errors.Is(err, ErrOutputLimit) || len(out) != 0 {
		t.Fatalf("native render returned %d bytes with %v, want the output limit and no partial media", len(out), err)
	}
}
