package deviceworkspace

import (
	"context"
	"encoding/binary"
	"net/http"
	"sync"
	"time"

	"device-control/internal/control"
	"device-control/strategy"
)

// A capture belongs to the current target, not its viewers. Each client can
// keep one pending frame. Slow clients never queue work for the encoder.
type workspaceFrameHub struct {
	mu      sync.Mutex
	streams map[string]*workspaceFrameCapture
	produce func(context.Context, string, func(strategy.Frame)) error
}

type workspaceFrameCapture struct {
	cancel  context.CancelFunc
	viewers map[chan strategy.Frame]struct{}
	done    chan struct{}
	err     error
	latest  strategy.Frame
}

func (hub *workspaceFrameHub) subscribe(id string) (*workspaceFrameCapture, chan strategy.Frame, func(), error) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	capture := hub.streams[id]
	if capture == nil {
		if len(hub.streams) >= 4 {
			return nil, nil, nil, control.ErrDeviceTargetUnavailable
		}
		ctx, cancel := context.WithCancel(context.Background())
		capture = &workspaceFrameCapture{
			cancel: cancel, viewers: make(map[chan strategy.Frame]struct{}), done: make(chan struct{}),
		}
		hub.streams[id] = capture
		go hub.run(ctx, id, capture)
	} else if len(capture.viewers) == 0 {
		// The old encoder is still shutting down. Its replacement cannot
		// open until the target's existing encoder has stopped.
		return nil, nil, nil, control.ErrDeviceTargetUnavailable
	}

	viewer := make(chan strategy.Frame, 1)
	if !capture.latest.Timestamp.IsZero() && time.Since(capture.latest.Timestamp) < 250*time.Millisecond {
		viewer <- capture.latest
	}
	capture.viewers[viewer] = struct{}{}
	return capture, viewer, func() {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		delete(capture.viewers, viewer)
		if len(capture.viewers) == 0 {
			capture.cancel()
		}
	}, nil
}

func (hub *workspaceFrameHub) run(ctx context.Context, id string, capture *workspaceFrameCapture) {
	err := hub.produce(ctx, id, func(frame strategy.Frame) {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		capture.latest = frame
		for viewer := range capture.viewers {
			select {
			case <-viewer:
			default:
			}
			viewer <- frame
		}
	})
	hub.mu.Lock()
	defer hub.mu.Unlock()
	capture.cancel()
	capture.err = err
	delete(hub.streams, id)
	close(capture.done)
}

func (hub *workspaceFrameHub) serve(w http.ResponseWriter, r *http.Request, _, id, _ string) {
	capture, frames, unsubscribe, err := hub.subscribe(id)
	if err != nil {
		writeError(w, err)
		return
	}
	defer unsubscribe()

	var first strategy.Frame
	select {
	case first = <-frames:
	case <-capture.done:
		writeError(w, capture.err)
		return
	case <-r.Context().Done():
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	response := http.NewResponseController(w)
	write := func(frame strategy.Frame) error {
		_ = response.SetWriteDeadline(time.Now().Add(3 * time.Second))
		var header [12]byte
		if len(frame.Bytes) > 0 {
			binary.BigEndian.PutUint32(header[0:4], uint32(len(frame.Bytes)))
			binary.BigEndian.PutUint32(header[4:8], uint32(frame.Width))
			binary.BigEndian.PutUint32(header[8:12], uint32(frame.Height))
		}
		if _, err := w.Write(header[:]); err != nil {
			return err
		}
		if len(frame.Bytes) > 0 {
			if _, err := w.Write(frame.Bytes); err != nil {
				return err
			}
		}
		return response.Flush()
	}
	if write(first) != nil {
		return
	}
	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-capture.done:
			return
		case frame := <-frames:
			if write(frame) != nil {
				return
			}
		case <-heartbeat.C:
			if write(strategy.Frame{}) != nil {
				return
			}
		}
	}
}
