package control

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

// runGoal executes a goal's cheapest deterministic route in one call, or reports
// the observation it would need. It never spends inference; a non-deterministic
// goal is reported with its requirement rather than guessed. A failure (an
// unknown target, an empty goal, or an unconverged route) carries the partial
// plan so the caller still learns what the route selection decided.
func (h *handler) runGoal(w http.ResponseWriter, r *http.Request) {
	var in internal.GoalRunRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "goal run request is invalid")
		return
	}
	in.Device = mux.Vars(r)["id"]
	result, err := h.service.RunGoal(r.Context(), in)
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"result": result, "error": map[string]any{"code": "goal_run_failed", "message": err.Error()}})
		return
	}
	write(w, http.StatusOK, result)
}
