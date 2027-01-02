package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	corestorage "github.com/vrooli/api-core/storage"
)

// Frame edits feed raw RGBA. Workers exchange PNG packets. Both own the
// same bounded encoder process, output, audio clock and verification.
type frameStream struct {
	ctx    context.Context
	cancel context.CancelFunc
	path   string
	cmd    *exec.Cmd
	log    processLogTail
	pipe   io.WriteCloser
	size   image.Point
}

func (s *frameStream) start(cmd *exec.Cmd) error {
	cmd.Stderr = &s.log
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		_ = input.Close()
		return err
	}
	s.cmd, s.pipe = cmd, input
	return nil
}

func (s *frameStream) encode(feed func(*frameStream) (int, error)) (int, error) {
	defer s.cancel()
	count, err := feed(s)
	if s.cmd == nil {
		if err == nil {
			err = errors.New("video emitted no frames")
		}
		return 0, err
	}
	if err == nil {
		err = s.pipe.Close()
	}
	if err != nil {
		stopProcess(s.cancel, s.cmd)
		return 0, fmt.Errorf("render frames: %w: %s", err, s.log)
	}
	if err = s.cmd.Wait(); err != nil {
		return 0, fmt.Errorf("encode frames: %w: %s", err, s.log)
	}
	return count, nil
}

// Mux against the actual encoded frame count. Using -shortest can drop
// the final AAC packet. Scratch and partial outputs must never be reused.
func (t Tools) renderFrames(ctx context.Context, input, output string, fps int, startMS int64, audioFilter string, feed func(*frameStream) (int, error)) (result Info, err error) {
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return Info{}, err
		}
		return Info{}, errors.New("frame rendering requires an unused output path")
	}
	s := frameStream{path: output}
	audio := audioFilter != ""
	if audio {
		dir, mkdirErr := corestorage.CreateTempDir(filepath.Dir(output), ".video-audio-")
		if mkdirErr != nil {
			return Info{}, mkdirErr
		}
		s.path = filepath.Join(dir, "video.mp4")
	}
	defer func() {
		if audio {
			err = frameCleanup(err, corestorage.RemoveTree(filepath.Dir(s.path)))
		}
		if err != nil {
			err = frameCleanup(err, corestorage.RemoveFile(output))
		}
	}()
	s.ctx, s.cancel = context.WithCancel(ctx)
	count, err := s.encode(feed)
	if err != nil {
		return Info{}, err
	}
	if audio {
		if err = t.muxFrameAudio(ctx, s.path, input, output, count, fps, startMS, audioFilter); err != nil {
			return Info{}, err
		}
	}
	return t.verifyFrameRender(ctx, output, count, fps, s.size.X, s.size.Y, audio)
}

func frameCleanup(prior, err error) error {
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return prior
	}
	return errors.Join(prior, fmt.Errorf("%w: %w", ErrFrameCleanup, err))
}
