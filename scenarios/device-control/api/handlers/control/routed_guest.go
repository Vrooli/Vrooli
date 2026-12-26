package control

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

type routedGuestOpenRequest struct {
	ReachID    string `json:"reach_id"`
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
}

type routedGuestCloseRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
}

type routedGuestStatusRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
}

func (h *handler) routedGuestOpen(w http.ResponseWriter, r *http.Request) {
	var in routedGuestOpenRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	info, err := h.service.RoutedGuestOpen(r.Context(), in.ReachID, in.Actor, in.LeaseToken)
	if err != nil {
		switch {
		case err == internal.ErrDeviceTargetLease:
			writeError(w, http.StatusConflict, "lease_invalid", err.Error())
		case err == internal.ErrAndroidEmulatorBusy:
			writeError(w, http.StatusConflict, "emulator_busy", err.Error())
		default:
			writeError(w, http.StatusServiceUnavailable, "emulator_unavailable", err.Error())
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(info)
}

func (h *handler) routedGuestClose(w http.ResponseWriter, r *http.Request) {
	var in routedGuestCloseRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	if err := h.service.RoutedGuestClose(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken); err != nil {
		writeRoutedMediaError(w, err, "guest_close_failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"closed": true})
}

func (h *handler) routedGuestStatus(w http.ResponseWriter, r *http.Request) {
	var in routedGuestStatusRequest
	if !decodeStrictJSON(w, r, &in, 4096) {
		return
	}
	status, err := h.service.RoutedGuestStatus(r.Context(), mux.Vars(r)["id"], in.LeaseToken)
	if err != nil {
		writeRoutedMediaError(w, err, "guest_status_failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(status)
}
