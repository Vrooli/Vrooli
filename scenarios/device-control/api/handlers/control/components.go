package control

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// listComponents reports each declared host component resolved for this host:
// available path and source, selected platform artifact, consumers, health
// probe and guided install/repair/verify actions. `?verify=1` also runs each
// resolved health probe. Read-only; nothing is installed or mutated.
func (h *handler) listComponents(w http.ResponseWriter, r *http.Request) {
	verify := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("verify")), "1") || strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("verify")), "true")
	write(w, http.StatusOK, map[string]any{
		"components": h.service.ComponentReadiness(r.Context(), verify),
		"actions":    strategy.Actions(),
	})
}

// listActions returns the shared action catalog: every onboarding rung and
// component lifecycle step with its owner, inputs, instructions and
// verification probe. Read-only.
func (h *handler) listActions(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"actions": strategy.Actions()})
}

// runComponentAction executes one declared component lifecycle action. Verify
// probes the resolved tool; install/update/repair deliver a pinned artifact into
// the app-managed component root or return the declared guided next action when
// no reviewed pin applies.
func (h *handler) runComponentAction(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	outcome, err := h.service.RunComponentAction(r.Context(), vars["name"], vars["action"])
	if err != nil {
		switch {
		case errors.Is(err, internal.ErrComponentUnknown):
			writeError(w, http.StatusNotFound, "component_not_found", err.Error())
		case errors.Is(err, internal.ErrComponentActionInvalid):
			writeError(w, http.StatusBadRequest, "component_action_invalid", err.Error())
		default:
			writeError(w, http.StatusConflict, "component_action_failed", err.Error())
		}
		return
	}
	write(w, http.StatusOK, outcome)
}
