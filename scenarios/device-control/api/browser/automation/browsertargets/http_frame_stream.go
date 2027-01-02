package browsertargets

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const frameStreamMediaType = "application/octet-stream"

type frameStreamingBrowser interface {
	OpenFrameStream(context.Context) (io.ReadCloser, error)
}

func (s *Service) ServeFrameStream(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
	ctx := req.Context()
	var observed browser
	if err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		observed = state.browser
		return nil
	}); err != nil {
		writeError(w, err)
		return
	}
	streamingBrowser, ok := observed.(frameStreamingBrowser)
	if !ok {
		writeError(w, ErrUnavailable)
		return
	}
	// Open and read outside the target lock. A stalled viewer never holds
	// the input queue or prevents a control handoff.
	stream, err := streamingBrowser.OpenFrameStream(ctx)
	if err != nil {
		writeError(w, ErrUnavailable)
		return
	}
	defer stream.Close()
	execution, leaseID := observed.OwnerIdentity()
	pageID := observed.InitialDriverPageID()
	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", frameStreamMediaType)
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	var reader driver.LiveFrameReader
	for {
		frame, err := reader.Read(stream)
		if err != nil {
			return
		}
		staleDocument := false
		if err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
			if state.browser != observed {
				return ErrOffline
			}
			if len(frame.JPEG) != 0 &&
				(frame.Source.StreamKind != "recording" || frame.Source.SessionID != observed.ID() ||
					frame.Source.ExecutionID != execution || frame.Source.LeaseID != leaseID ||
					frame.Source.PageID != pageID || !(ViewportSize{frame.Width, frame.Height}).valid()) {
				return ErrUnavailable
			}
			if frame.PageURL != "" {
				staleDocument = frame.PageURL != state.currentURL && frame.CapturedAt.Before(state.urlObservedAt)
				if !staleDocument {
					state.observeURL(frame.PageURL, frame.CapturedAt)
				}
			}
			state.lastUse = s.now()
			return nil
		}); err != nil {
			return
		}
		if staleDocument {
			continue
		}
		// Zero bytes denotes a heartbeat. Otherwise all three fields and
		// the following JPEG describe one complete viewer frame.
		var header [12]byte
		binary.BigEndian.PutUint32(header[0:4], uint32(len(frame.JPEG)))
		binary.BigEndian.PutUint32(header[4:8], uint32(frame.Width))
		binary.BigEndian.PutUint32(header[8:12], uint32(frame.Height))
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := w.Write(header[:]); err != nil {
			return
		}
		if len(frame.JPEG) != 0 {
			if _, err := w.Write(frame.JPEG); err != nil {
				return
			}
		}
		if err := controller.Flush(); err != nil {
			return
		}
		_ = controller.SetWriteDeadline(time.Time{})
	}
}
