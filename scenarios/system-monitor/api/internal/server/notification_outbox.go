package server

import (
	"encoding/json"
	"net/http"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

const alertNotificationOutboxPath = "GET /api/v1/alerts/{id}/notification-outbox"

func registerAlertNotificationOutboxRoute(mux *http.ServeMux, outbox repository.AlertNotificationOutboxRepository) {
	mux.HandleFunc(alertNotificationOutboxPath, func(w http.ResponseWriter, r *http.Request) {
		alertID := r.PathValue("id")
		rows, err := outbox.AlertNotificationOutbox(r.Context(), alertID)
		if err != nil {
			http.Error(w, "notification outbox query failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"alert_id": alertID, "notifications": rows})
	})
}
