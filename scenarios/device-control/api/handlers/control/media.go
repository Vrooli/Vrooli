package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

type routedMediaOpenRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
	Mode       string `json:"mode"`
}

type routedMediaPullRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
	After      uint64 `json:"after"`
	MaxMS      int64  `json:"max_ms"`
}

type routedMediaCloseRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "request is invalid")
		return false
	}
	return true
}

func writeRoutedMediaError(w http.ResponseWriter, err error, fallbackCode string) {
	switch {
	case errors.Is(err, internal.ErrDeviceTargetUnknown):
		writeError(w, http.StatusNotFound, "unknown_target", err.Error())
	case errors.Is(err, internal.ErrDeviceTargetLease):
		writeError(w, http.StatusConflict, "lease_invalid", err.Error())
	case errors.Is(err, internal.ErrDeviceTargetUnavailable):
		writeError(w, http.StatusServiceUnavailable, "target_unavailable", err.Error())
	default:
		writeError(w, http.StatusConflict, fallbackCode, err.Error())
	}
}

func (h *handler) routedMediaOpen(w http.ResponseWriter, r *http.Request) {
	var in routedMediaOpenRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	info, err := h.service.RoutedMediaOpen(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Mode)
	if err != nil {
		writeRoutedMediaError(w, err, "media_unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(info)
}

func (h *handler) routedMediaPull(w http.ResponseWriter, r *http.Request) {
	var in routedMediaPullRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	bundle, err := h.service.RoutedMediaPull(r.Context(), mux.Vars(r)["id"], mux.Vars(r)["session"], in.Actor, in.LeaseToken, in.After, time.Duration(in.MaxMS)*time.Millisecond)
	if err != nil {
		writeRoutedMediaError(w, err, "media_unavailable")
		return
	}
	if err := bundle.Validate(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "target_unavailable", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.vrooli.media-bundle")
	w.Header().Set("Cache-Control", "no-store")
	if err := mediabundle.Write(w, bundle); err != nil {
		return
	}
}

func (h *handler) routedMediaClose(w http.ResponseWriter, r *http.Request) {
	var in routedMediaCloseRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	if err := h.service.RoutedMediaClose(r.Context(), mux.Vars(r)["id"], mux.Vars(r)["session"], in.Actor, in.LeaseToken); err != nil {
		writeRoutedMediaError(w, err, "media_unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"closed": true})
}
