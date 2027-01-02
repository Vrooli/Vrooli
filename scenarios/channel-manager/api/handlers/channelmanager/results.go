package channelmanager

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/module"

	coremodule "github.com/vrooli/api-core/module"
)

var resultsEndpoints = []module.EndpointDescriptor{
	{ID: "channel_manager_results", Path: "/api/v1/results", Method: http.MethodGet, Summary: "Read seven days of attributed campaign activity", Category: "channel-manager", Response: &module.Schema{Type: "object"}, RESTException: coremodule.OpsRESTException("Operator dashboard report grouped by published post and UTC day.")},
	{ID: "channel_manager_record_result", Path: "/api/v1/results", Method: http.MethodPost, Summary: "Record a source receipt for a campaign event", Category: "channel-manager", Response: &module.Schema{Type: "object"}, RESTException: coremodule.OpsJSONRESTException("Operator import of dated analytics and checkout evidence.")},
}

func (h *api) results(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := h.clock.Now().UTC()
	if r.Method == http.MethodGet || r.URL.Query().Get("source") == "site" {
		if source := r.URL.Query().Get("source"); source != "" {
			h.resultSource(w, r, source)
			return
		}
		days, err := h.store.ResultDays(r.Context(), now)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "Could not load results."})
			return
		}
		writeJSON(w, 200, map[string]any{"through": now, "days": days})
		return
	}
	var event core.ResultEvent
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"error": "Expected a single campaign event."})
		return
	}
	created, err := h.store.RecordResult(r.Context(), event, now)
	var invalid core.ResultError
	switch {
	case errors.Is(err, core.ResultConflict):
		writeJSON(w, 409, map[string]string{"error": err.Error()})
	case errors.As(err, &invalid):
		writeJSON(w, 422, map[string]string{"error": err.Error()})
	case err != nil:
		writeJSON(w, 500, map[string]string{"error": "Could not record evidence."})
	case created:
		writeJSON(w, 201, map[string]bool{"created": true})
	default:
		writeJSON(w, 200, map[string]bool{"created": false})
	}
}
