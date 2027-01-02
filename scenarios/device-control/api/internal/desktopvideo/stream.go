package desktopvideo

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
)

// VP8Encoder owns one bounded ffmpeg process. Frames are independently
// decodable so a new viewer can attach without waiting for a keyframe.
// Calls serialize to keep raw inputs and IVF output packets paired.
type VP8Encoder struct {
	mu            sync.Mutex
	cmd           *exec.Cmd
	input         io.WriteCloser
	output        io.ReadCloser
	width, height int
	headerRead    bool
	closed        bool
}

func (e *VP8Encoder) EncodeRGBA(ctx context.Context, width, height int, frame []byte) ([]byte, error) {
	if width <= 0 || height <= 0 || width > 8192 || height > 8192 || width*height > maxFrameBytes/4 || len(frame) != width*height*4 {
		return nil, ErrEncode
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || ctx.Err() != nil {
		return nil, ErrEncode
	}
	if e.cmd != nil && (e.width != width || e.height != height) {
		e.stop()
	}
	if e.cmd == nil {
		if err := e.start(width, height); err != nil {
			return nil, ErrEncode
		}
	}
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	input, output, headerRead := e.input, e.output, e.headerRead
	go func() {
		if n, err := input.Write(frame); err != nil || n != len(frame) {
			done <- result{err: ErrEncode}
			return
		}
		if !headerRead {
			var header [32]byte
			if _, err := io.ReadFull(output, header[:]); err != nil || string(header[:4]) != "DKIF" || string(header[8:12]) != "VP80" {
				done <- result{err: ErrEncode}
				return
			}
		}
		var header [12]byte
		if _, err := io.ReadFull(output, header[:]); err != nil {
			done <- result{err: err}
			return
		}
		size := binary.LittleEndian.Uint32(header[:4])
		if size == 0 || size > maxFrameBytes {
			done <- result{err: ErrEncode}
			return
		}
		data := make([]byte, int(size))
		_, err := io.ReadFull(output, data)
		done <- result{data: data, err: err}
	}()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case res := <-done:
		if res.err != nil {
			e.stop()
			return nil, ErrEncode
		}
		e.headerRead = true
		return res.data, nil
	case <-ctx.Done():
		e.stop()
		<-done
		return nil, ctx.Err()
	case <-timer.C:
		e.stop()
		<-done
		return nil, ErrEncode
	}
}

func (e *VP8Encoder) start(width, height int) error {
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "rawvideo", "-pixel_format", "rgba", "-video_size", fmt.Sprintf("%dx%d", width, height), "-framerate", "30", "-i", "pipe:0", "-an", "-vf", "format=yuv420p", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-lag-in-frames", "0", "-g", "1", "-threads", "4", "-flush_packets", "1", "-f", "ivf", "pipe:1"}
	cmd := exec.Command(hosttools.Binary("ffmpeg"), args...)
	cmd.Stderr = io.Discard
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		return err
	}
	e.cmd, e.input, e.output, e.width, e.height, e.headerRead = cmd, input, output, width, height, false
	return nil
}

// stop is called with the encoder lock held. Killing the process also wakes
// blocked pipe I/O, including when a context expires during a frame.
func (e *VP8Encoder) stop() {
	if e.cmd == nil {
		return
	}
	_ = e.cmd.Process.Kill()
	_ = e.input.Close()
	_ = e.output.Close()
	_ = e.cmd.Wait()
	e.cmd, e.input, e.output = nil, nil, nil
	e.headerRead = false
}

func (e *VP8Encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	e.stop()
	return nil
}

// Reset releases the idle process while allowing a later desktop session to
// start a fresh encoder. Close is reserved for provider shutdown.
func (e *VP8Encoder) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stop()
}
