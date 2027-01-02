//go:build linux

package desktopvideo

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
)

// PipeWireFrames reads fixed-size RGBA frames from one portal-granted stream.
// The caller owns remote and the portal session. Closing this reader terminates
// its GStreamer process without closing the caller's descriptor or session.
type PipeWireFrames struct {
	cmd       *exec.Cmd
	output    io.ReadCloser
	readMu    sync.Mutex
	closeOnce sync.Once
	width     int
	height    int
}

// StartPipeWireFrames consumes the already-granted PipeWire remote. A serial
// targets the stable PipeWire object when present; older portals supply only a
// session-scoped node ID. Width and height are explicitly bounded output size.
func StartPipeWireFrames(ctx context.Context, remote *os.File, node uint32, serial uint64, width, height int) (*PipeWireFrames, error) {
	if remote == nil || node == 0 || !validFrameSize(width, height) || ctx == nil || ctx.Err() != nil {
		return nil, ErrEncode
	}
	target := "path=" + strconv.FormatUint(uint64(node), 10)
	if serial != 0 {
		target = "target-object=" + strconv.FormatUint(serial, 10)
	}
	caps := fmt.Sprintf("video/x-raw,format=RGBA,width=%d,height=%d", width, height)
	// Keepalive frames bound an idle desktop observation wait. Twenty frames
	// per second matches the 20 fps preview ceiling and keeps local desktop
	// observation fast enough to sustain input above 10 actions/s even when
	// the screen is static.
	cmd := exec.CommandContext(ctx, "gst-launch-1.0", "-q", "pipewiresrc", "fd=3", target, "keepalive-time=50", "!", "queue", "max-size-buffers=1", "max-size-bytes=0", "max-size-time=0", "leaky=downstream", "!", "videoconvert", "!", "videoscale", "!", caps, "!", "fdsink", "fd=1", "sync=false")
	cmd.ExtraFiles = []*os.File{remote}
	return startRawFrames(cmd, width, height)
}

func validFrameSize(width, height int) bool {
	return width > 0 && height > 0 && width <= 8192 && height <= 8192 && width*height <= maxFrameBytes/4
}

func startRawFrames(cmd *exec.Cmd, width, height int) (*PipeWireFrames, error) {
	if cmd == nil || !validFrameSize(width, height) {
		return nil, ErrEncode
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = output.Close()
		return nil, err
	}
	return &PipeWireFrames{cmd: cmd, output: output, width: width, height: height}, nil
}

// Next returns a complete frame. Cancellation stops the capture process so no
// unfinished read can consume bytes from a later request.
func (s *PipeWireFrames) Next(ctx context.Context) ([]byte, error) {
	if s == nil || ctx == nil {
		return nil, ErrEncode
	}
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		frame []byte
		err   error
	}
	done := make(chan result, 1)
	go func() {
		frame := make([]byte, s.width*s.height*4)
		_, err := io.ReadFull(s.output, frame)
		done <- result{frame, err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			return nil, res.err
		}
		return res.frame, nil
	case <-ctx.Done():
		_ = s.Close()
		<-done
		return nil, ctx.Err()
	}
}

func (s *PipeWireFrames) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		_ = s.cmd.Process.Kill()
		_ = s.output.Close()
		_ = s.cmd.Wait()
	})
	return nil
}
