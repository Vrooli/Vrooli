package deployments

import (
	"encoding/json"
	"net/http"
	"strings"
)

// CloudDeploymentsHandler exposes an exact, read-only S2C destination picker.
type CloudDeploymentsHandler struct {
	reader    CloudDeploymentReader
	authorize func(*http.Request) error
}

func NewCloudDeploymentsHandler(reader CloudDeploymentReader, authorize func(*http.Request) error) *CloudDeploymentsHandler {
	return &CloudDeploymentsHandler{reader: reader, authorize: authorize}
}

func (h *CloudDeploymentsHandler) List(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.reader == nil {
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
	if scenarioID == "" || len(scenarioID) > 200 {
		http.Error(w, `{"error":"scenario_id is required"}`, http.StatusBadRequest)
		return
	}
	deployments, err := h.reader.ListScenarioDeployments(r.Context(), scenarioID)
	if err != nil {
		http.Error(w, `{"error":"S2C deployment lookup failed"}`, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"scenario_id": scenarioID, "deployments": deployments})
}
