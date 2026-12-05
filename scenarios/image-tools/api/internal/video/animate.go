package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os/exec"
)

const AnimateOperation = "image_to_video"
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
	var diagnostic bytes.Buffer
	cmd.Stderr = &limitedBuffer{buffer: &diagnostic, remaining: 4096}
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
			err = fmt.Errorf("animate still: %w: %s", err, diagnostic.String())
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
			for range animatedFrameCount - 1 {
				frame, err := readPacket(responses)
				if err != nil {
					return err
				}
				cfg, err := png.DecodeConfig(bytes.NewReader(frame))
				if err != nil || cfg.Width != geometry.Width || cfg.Height != geometry.Height {
					return errors.New("worker returned an invalid animation frame")
				}
				if err := visit(frame); err != nil {
					return err
				}
			}
			var extra [1]byte
			if _, err := io.ReadFull(responses, extra[:]); !errors.Is(err, io.EOF) {
				return errors.New("worker emitted excess or unreadable output")
			}
			return cmd.Wait()
		})
}
