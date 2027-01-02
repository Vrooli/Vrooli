package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

type routedFramesRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
	Count      int    `json:"count"`
	MaxMS      int64  `json:"max_ms"`
}

// deviceFrames captures a bounded batch of workspace frames for the node that
// hosts the device. The lease token is admitted locally or confirmed against
// Bridge's short-lived reach record, so a dispatched viewer is authorized by
// the control plane's lease and fails closed when that reach is released.
func (h *handler) deviceFrames(w http.ResponseWriter, r *http.Request) {
	var in routedFramesRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "frame request is invalid")
		return
	}
	frames, err := h.service.RoutedFrameBatch(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Count, time.Duration(in.MaxMS)*time.Millisecond)
	if err != nil {
		switch {
		case errors.Is(err, internal.ErrDeviceTargetUnknown):
			writeError(w, http.StatusNotFound, "unknown_target", err.Error())
		case errors.Is(err, internal.ErrDeviceTargetLease):
			writeError(w, http.StatusConflict, "lease_invalid", err.Error())
		case errors.Is(err, internal.ErrDeviceTargetUnavailable):
			writeError(w, http.StatusServiceUnavailable, "target_unavailable", err.Error())
		default:
			writeError(w, http.StatusConflict, "frames_unavailable", err.Error())
		}
		return
	}
	batch := make([]framebundle.Frame, 0, len(frames))
	for _, frame := range frames {
		batch = append(batch, framebundle.Frame{
			Width: frame.Width, Height: frame.Height, MediaType: frame.MediaType,
			CapturedAt: frame.Timestamp, Bytes: frame.Bytes,
		})
	}
	for index := range batch {
		if err := batch[index].Validate(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "target_unavailable", err.Error())
			return
		}
	}
	w.Header().Set("Content-Type", "application/vnd.vrooli.frame-bundle")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Surface-Frame-Count", strconv.Itoa(len(batch)))
	if err := framebundle.Write(w, batch); err != nil {
		return
	}
}
