// Package shopper exposes walk evidence, repair preparation and manual device checks.
package shopper

import (
	"context"
	"deployment-manager/internal/shopper"
	"encoding/json"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http"

	"github.com/gorilla/mux"
)

type PictureReader interface {
	WalkPictures(context.Context, *ramp.JourneyResult) ([]ramp.WalkPicture, error)
}

type Handler struct {
	service  *shopper.Service
	listings PictureReader
	prepare  shopper.PrepareTask
}

func New(s *shopper.Service, listings PictureReader) *Handler {
	return &Handler{service: s, listings: listings}
}
func (h *Handler) RegisterRoutes(r *mux.Router) {
	r.HandleFunc("/api/v1/shopper/device-checks", h.deviceChecks).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/api/v1/shopper/device-checks/report", h.reportDeviceCheck).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/shopper/repair", h.repair).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/shopper/walk", h.latest).Methods(http.MethodGet)
}
func (h *Handler) latest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, k := range []string{"app", "shop", "platform", "version", "digest"} {
		if q.Get(k) == "" {
			http.Error(w, "Specify the app, shop, platform, version and digest.", http.StatusBadRequest)
			return
		}
	}
	result, err := h.service.Latest(r.Context(), q.Get("app"), q.Get("shop"), q.Get("platform"), q.Get("version"), q.Get("digest"))
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		http.Error(w, "Shopper evidence is unavailable.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if result == nil {
		json.NewEncoder(w).Encode(map[string]string{"disposition": "unavailable", "reason": h.service.MissingReason()})
		return
	}
	// Optional evidence and repair availability must never hide the verdict.
	response := struct {
		*ramp.JourneyResult
		Pictures     []ramp.WalkPicture `json:"pictures,omitempty"`
		PictureError bool               `json:"picture_error,omitempty"`
		Repair       *shopper.Repair    `json:"repair,omitempty"`
		RepairError  bool               `json:"repair_error,omitempty"`
	}{JourneyResult: result}
	if q.Get("include") == "pictures" && h.listings != nil {
		response.Pictures, err = h.listings.WalkPictures(r.Context(), result)
		response.PictureError = err != nil
	}
	if h.prepare != nil {
		response.Repair, err = h.service.RepairStatus(r.Context(), result)
		response.RepairError = err != nil
	}
	json.NewEncoder(w).Encode(response)
}
