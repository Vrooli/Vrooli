package deviceworkspace

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

// Viewers shares admission and encoder ownership between Studio and the Web Console.
// A capture belongs to the current target, not its viewers. Each client can
// keep one pending frame. Slow clients never queue work for the encoder.
type Viewers struct {
	still       chan struct{}
	service     *control.Service
	mu          sync.Mutex
	streams     map[string]*workspaceFrameCapture
	encoded     map[string]bool
	produce     func(context.Context, string, func(strategy.Frame)) error
	produceH264 func(context.Context, string, func(androidadb.WorkspaceH264Picture) error) error
}

func NewViewers(service *control.Service) *Viewers {
	return &Viewers{
		service: service, still: make(chan struct{}, 4),
		streams:     make(map[string]*workspaceFrameCapture),
		produce:     service.WatchDeviceTargetFrames,
		produceH264: service.WatchDeviceTargetH264Pictures,
	}
}

func (hub *Viewers) ServeFrame(w http.ResponseWriter, r *http.Request, id string) {
	select {
	case hub.still <- struct{}{}:
		defer func() { <-hub.still }()
	default:
		writeError(w, control.ErrDeviceTargetUnavailable)
		return
	}
	frame, err := hub.service.ObserveDeviceTarget(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Surface-Frame-Width", strconv.Itoa(frame.Width))
	w.Header().Set("X-Surface-Frame-Height", strconv.Itoa(frame.Height))
	_, _ = w.Write(frame.Bytes)
}

type workspaceFrameCapture struct {
	desktop *control.DesktopStream
	cancel  context.CancelFunc
	viewers map[chan strategy.Frame]struct{}
	done    chan struct{}
	err     error
	latest  strategy.Frame
}

func (hub *Viewers) subscribe(id string, desktop *control.DesktopStream) (*workspaceFrameCapture, chan strategy.Frame, func(), error) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if hub.encoded[id] {
		return nil, nil, nil, control.ErrDeviceTargetUnavailable
	}

	capture := hub.streams[id]
	if capture != nil && capture.desktop != desktop {
		// A public target name never grants access to the private owner
		// stream. Only replace an already retired desktop admission.
		if desktop == nil || capture.desktop == nil {
			return nil, nil, nil, control.ErrDeviceTargetUnavailable
		}
		select {
		case <-capture.desktop.Done():
			capture.cancel()
			delete(hub.streams, id)
			capture = nil
		default:
			return nil, nil, nil, control.ErrDeviceTargetUnavailable
		}
	}
	if desktop != nil && capture != nil && len(capture.viewers) == 0 {
		// An immediate reconnect may race a cancelled HTTP response.
		// DesktopStream serializes outstanding captures for this session.
		delete(hub.streams, id)
		capture = nil
	}
	if capture == nil {
		if len(hub.streams)+len(hub.encoded) >= 4 {
			return nil, nil, nil, control.ErrDeviceTargetUnavailable
		}
		ctx, cancel := context.WithCancel(context.Background())
		capture = &workspaceFrameCapture{
			desktop: desktop, cancel: cancel, viewers: make(map[chan strategy.Frame]struct{}), done: make(chan struct{}),
		}
		hub.streams[id] = capture
		go hub.run(ctx, id, capture)
	} else if len(capture.viewers) == 0 {
		// The old encoder is still shutting down. Its replacement cannot
		// open until the target's existing encoder has stopped.
		return nil, nil, nil, control.ErrDeviceTargetUnavailable
	}

	viewer := make(chan strategy.Frame, 1)
	if desktop == nil && !capture.latest.Timestamp.IsZero() && time.Since(capture.latest.Timestamp) < 250*time.Millisecond {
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

// ServeH264 owns one encoder per target. It never drops dependent pictures:
// a slow or disconnected client terminates capture instead.
func (hub *Viewers) ServeH264(w http.ResponseWriter, r *http.Request, id string) {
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
		if picture.Heartbeat && wrote && len(picture.AnnexB) == 0 {
			_ = response.SetWriteDeadline(time.Now().Add(3 * time.Second))
			var heartbeat [21]byte
			if n, err := w.Write(heartbeat[:]); err != nil {
				return err
			} else if n != len(heartbeat) {
				return io.ErrShortWrite
			}
			return response.Flush()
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

func (hub *Viewers) run(ctx context.Context, id string, capture *workspaceFrameCapture) {
	publish := func(frame strategy.Frame) {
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
	}
	var err error
	if capture.desktop != nil {
		err = capture.desktop.Watch(ctx, publish)
	} else {
		err = hub.produce(ctx, id, publish)
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	capture.cancel()
	capture.err = err
	if hub.streams[id] == capture {
		delete(hub.streams, id)
	}
	close(capture.done)
}

func (hub *Viewers) ServeFrames(w http.ResponseWriter, r *http.Request, id string) {
	hub.serveFrames(w, r, id, nil)
}

func (hub *Viewers) ServeDesktop(w http.ResponseWriter, r *http.Request, viewer *control.DesktopViewer, tab string) {
	if viewer == nil || hub.service.LocalDesktop(r.Context()) != viewer {
		writeError(w, control.ErrDeviceTargetUnavailable)
		return
	}
	stream, leave, err := viewer.Subscribe(r.Context(), tab)
	if err != nil {
		writeError(w, err)
		return
	}
	defer leave()
	hub.serveFrames(w, r, viewer.ID(), stream)
}

// encoderHandover bounds how long a JPEG viewer waits for this target's
// H.264 encoder to stop. A viewer that gives up on H.264 asks for JPEG at
// once, while the device is still closing the encoder it just abandoned.
const encoderHandover = 3 * time.Second

func (hub *Viewers) encoding(id string) bool {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	return hub.encoded[id]
}

func (hub *Viewers) serveFrames(w http.ResponseWriter, r *http.Request, id string, desktop *control.DesktopStream) {
	ctx := r.Context()
	capture, frames, unsubscribe, err := hub.subscribe(id, desktop)
	for deadline := time.Now().Add(encoderHandover); err != nil && hub.encoding(id) && time.Now().Before(deadline); {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
		capture, frames, unsubscribe, err = hub.subscribe(id, desktop)
	}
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
	case <-ctx.Done():
		return
	}

	if desktop != nil {
		if !desktop.Current(first.Revision) {
			writeError(w, control.ErrDeviceTargetFrame)
			return
		}
		w.Header().Set("X-Surface-Frame-Revision", first.Revision)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	response := http.NewResponseController(w)
	var previous []byte
	write := func(frame strategy.Frame) error {
		if desktop != nil && len(frame.Bytes) > 0 {
			if first.Revision != frame.Revision || !desktop.Current(frame.Revision) {
				return control.ErrDeviceTargetFrame
			}
			if bytes.Equal(previous, frame.Bytes) {
				return nil
			}
			previous = frame.Bytes
		}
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
		case <-ctx.Done():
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
