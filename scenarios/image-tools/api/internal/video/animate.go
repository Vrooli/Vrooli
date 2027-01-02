package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os/exec"

	"image-tools/internal/opid"
)

const AnimateOperation = opid.ImageToVideo
const animatedFrameCount = 25

// ConditionedGeneration uses an operator-qualified VACE model.
func ConditionedGeneration(operation string) bool {
	return operation == ContinueOperation || operation == AnimateOperation
}

func (t Tools) AnimateStill(ctx context.Context, output string, request Continuation, worker func(context.Context) *exec.Cmd) (result Info, err error) {
	if err := request.Validate(); err != nil {
		return Info{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := worker(ctx)
	var diagnostic processLogTail
	cmd.Stderr = &diagnostic
	responses, err := cmd.StdoutPipe()
	if err != nil {
		return Info{}, err
	}
	if err := cmd.Start(); err != nil {
		return Info{}, err
	}
	defer func() {
		stopProcess(cancel, cmd)
		if err != nil {
			err = fmt.Errorf("animate still: %w: %s", err, diagnostic)
		}
	}()

	first, err := readPacket(responses)
	if err != nil {
		return Info{}, err
	}
	geometry, err := png.DecodeConfig(bytes.NewReader(first))
	if err != nil || min(geometry.Width, geometry.Height) < 128 || max(geometry.Width, geometry.Height) > 480 ||
		geometry.Width%16 != 0 || geometry.Height%16 != 0 {
		return Info{}, errors.New("worker returned invalid still animation geometry")
	}
	return t.encodeFrameSequence(ctx, output, request.FPS, geometry.Width, geometry.Height, animatedFrameCount,
		func(_ context.Context, visit func([]byte) error) error {
			if err := visit(first); err != nil {
				return err
			}

			size := image.Pt(geometry.Width, geometry.Height)
			for range animatedFrameCount - 1 {
				frame, err := readWorkerFrame(responses, size)
				if err != nil {
					return err
				}
				if err := visit(frame); err != nil {
					return err
				}
			}
			return finishFrameWorker(cmd, responses)
		})
}
