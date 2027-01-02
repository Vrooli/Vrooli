package deployments

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
)

// CloudDeploymentsHandler exposes an exact, read-only S2C destination picker.
type CloudDeploymentsHandler struct {
	inventory CloudInventory
	authorize func(*http.Request) error
}

func NewCloudDeploymentsHandler(inventory CloudInventory, authorize func(*http.Request) error) *CloudDeploymentsHandler {
	return &CloudDeploymentsHandler{inventory: inventory, authorize: authorize}
}

func (h *CloudDeploymentsHandler) List(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.inventory.Reader == nil {
		http.Error(w, `{"error":"S2C deployment reader unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	if h.authorize != nil {
		if err := h.authorize(r); err != nil {
			http.Error(w, `{"error":"read authorization required"}`, http.StatusForbidden)
			return
		}
	}
	scenarioID := strings.TrimSpace(r.URL.Query().Get("scenario_id"))
	if !validDeploymentScenarioID(scenarioID) {
		http.Error(w, `{"error":"scenario_id is required"}`, http.StatusBadRequest)
		return
	}
	inventory, err := h.inventory.Load(r.Context(), scenarioID)
	if err != nil {
		if connect.CodeOf(err) == connect.CodePermissionDenied || connect.CodeOf(err) == connect.CodeUnauthenticated || errors.Is(err, errCloudReaderIdentity) {
			http.Error(w, `{"error":"Use a verified deployment session with Scenario to Cloud read access, then refresh."}`, http.StatusForbidden)
			return
		}
		http.Error(w, `{"error":"Scenario to Cloud could not return deployment inventory."}`, http.StatusBadGateway)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(inventory)
}
