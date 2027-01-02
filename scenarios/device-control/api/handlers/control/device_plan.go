package control

import (
	"net/http"

	"github.com/gorilla/mux"
)

// devicePlan resolves a goal against one device's declared capabilities without
// inference, reporting the deterministic route the agent would take first, and
// what must be observed when none applies. `?probe=1` permits one bounded
// semantic read to attempt the semantic-label route.
func (h *handler) devicePlan(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if _, err := h.service.DescribeDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	query := r.URL.Query()
	probe := query.Get("probe") == "1" || query.Get("probe") == "true"
	plan, err := h.service.PlanGoal(r.Context(), id, query.Get("goal"), query.Get("expect_foreground"), probe)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_plan", err.Error())
		return
	}
	write(w, http.StatusOK, plan)
}
