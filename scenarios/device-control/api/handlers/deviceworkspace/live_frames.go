package deviceworkspace

import (
	"context"
	"encoding/binary"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"device-control/internal/control"
	"device-control/strategy"
	"device-control/strategy/androidadb"
)

// A capture belongs to the current target, not its viewers. Each client can
// keep one pending frame. Slow clients never queue work for the encoder.
type workspaceFrameHub struct {
	mu          sync.Mutex
	streams     map[string]*workspaceFrameCapture
	encoded     map[string]bool
	produce     func(context.Context, string, func(strategy.Frame)) error
	produceH264 func(context.Context, string, func(androidadb.WorkspaceH264Picture) error) error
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
	if hub.encoded[id] {
		return nil, nil, nil, control.ErrDeviceTargetUnavailable
	}

	capture := hub.streams[id]
	if capture == nil {
		if len(hub.streams)+len(hub.encoded) >= 4 {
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

// serveH264 owns one encoder per target. It never drops dependent pictures:
// a slow or disconnected client terminates capture instead.
func (hub *workspaceFrameHub) serveH264(w http.ResponseWriter, r *http.Request, _, id, _ string) {
	hub.mu.Lock()
	if hub.encoded == nil {
		hub.encoded = make(map[string]bool)
	}
	if hub.produceH264 == nil || hub.encoded[id] || hub.streams[id] != nil || len(hub.encoded)+len(hub.streams) >= 4 {
		hub.mu.Unlock()
		writeError(w, control.ErrDeviceTargetUnavailable)
		return
	}
	hub.encoded[id] = true
	hub.mu.Unlock()
	defer func() { hub.mu.Lock(); delete(hub.encoded, id); hub.mu.Unlock() }()

	wrote := false
	response := http.NewResponseController(w)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	startup := time.AfterFunc(8*time.Second, cancel)
	defer startup.Stop()
	err := hub.produceH264(ctx, id, func(picture androidadb.WorkspaceH264Picture) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(picture.AnnexB) == 0 || len(picture.AnnexB) > 8<<20 || picture.Width < 1 || picture.Height < 1 || picture.Width > 16384 || picture.Height > 16384 {
			return control.ErrDeviceTargetUnavailable
		}
		if !wrote {
			startup.Stop()
			w.Header().Set("Content-Type", "application/vnd.vrooli.h264-pictures")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			wrote = true
		}
		_ = response.SetWriteDeadline(time.Now().Add(3 * time.Second))
		var header [21]byte
		binary.BigEndian.PutUint32(header[:4], uint32(len(picture.AnnexB)))
		if picture.Keyframe {
			header[4] = 1
		}
		binary.BigEndian.PutUint64(header[5:13], uint64(picture.ReceivedAt.UnixMicro()))
		binary.BigEndian.PutUint32(header[13:17], uint32(picture.Width))
		binary.BigEndian.PutUint32(header[17:21], uint32(picture.Height))
		if n, err := w.Write(header[:]); err != nil {
			return err
		} else if n != len(header) {
			return io.ErrShortWrite
		}
		if n, err := w.Write(picture.AnnexB); err != nil {
			return err
		} else if n != len(picture.AnnexB) {
			return io.ErrShortWrite
		}
		return response.Flush()
	})
	if !wrote && r.Context().Err() == nil {
		if err == nil {
			err = control.ErrDeviceTargetUnavailable
		}
		writeError(w, err)
	} else if wrote && err != nil && r.Context().Err() == nil {
		// Once a streaming response starts, a failure cannot become an HTTP
		// error status. Retain the server-side cause for diagnosing early EOF.
		log.Printf("Android H.264 workspace stream ended: %v", err)
	}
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
		select {
		case <-capture.done:
			writeError(w, capture.err)
			return
		default:
		}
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
			select {
			case <-capture.done:
				return
			default:
			}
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
