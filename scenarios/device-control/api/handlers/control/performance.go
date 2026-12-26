package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// devicePerformance is a read-only observation that returns a bounded
// performance snapshot and its triage. It carries no lease and changes no
// device state. An optional baseline snapshot in the request body asks the
// service to also report the measured change since that baseline.
func (h *handler) devicePerformance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SampleMS  int                           `json:"sample_ms"`
		Top       int                           `json:"top"`
		Package   string                        `json:"package"`
		Transport string                        `json:"transport"`
		Baseline  *strategy.PerformanceSnapshot `json:"baseline"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "performance request is invalid")
		return
	}
	if in.SampleMS < 0 || in.SampleMS > 10_000 {
		writeError(w, http.StatusBadRequest, "invalid_request", "sample_ms must be between 0 and 10000")
		return
	}
	if in.Top < 0 || in.Top > 200 {
		writeError(w, http.StatusBadRequest, "invalid_request", "top must be between 0 and 200")
		return
	}
	query := strategy.PerformanceQuery{SampleMS: in.SampleMS, TopN: in.Top, Package: in.Package}
	result, err := h.service.InspectPerformance(r.Context(), mux.Vars(r)["id"], in.Transport, query, in.Baseline)
	if err != nil {
		writeError(w, http.StatusConflict, "performance_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, result)
}
