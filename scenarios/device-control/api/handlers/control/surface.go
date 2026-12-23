package control

import (
	"net/http"

	"github.com/gorilla/mux"
)

// deviceSurfaceHandler returns one device's complete operational answer: each
// transport's executable steps (with the exact interface or capability gap), its
// observation modalities (with the gap and the live follow command) and, with
// `?state=1`, a bounded current-state read. It composes the operation and
// observation catalogs and never probes the device unless state is requested.
func (h *handler) deviceSurfaceHandler(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	withState := r.URL.Query().Get("state") == "1" || r.URL.Query().Get("state") == "true"
	surface, err := h.service.DeviceSurface(r.Context(), id, withState)
	if err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	write(w, http.StatusOK, surface)
}
