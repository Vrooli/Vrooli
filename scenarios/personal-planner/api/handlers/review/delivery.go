package review

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"

	"personal-planner/internal/httpx"
	r "personal-planner/internal/review"
	"personal-planner/internal/workspaceaccess"
)

const deliveryPreferencesPath = "/api/v1/review/reminder-delivery"

func mountDeliveryPreferences(router *mux.Router, db *database.RoutedDB, setup func() r.DeliverySetup) {
	router.HandleFunc(deliveryPreferencesPath, func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		p, _ := identity.PrincipalFromContext(ctx)
		owner, ownerErr := workspaceaccess.OwnerKey(ctx)
		available := setup != nil && ownerErr == nil && !database.IsTestMode(ctx) && p.CanonicalSubject != "" &&
			owner == workspaceaccess.PartitionKey("bound", "", p.CanonicalSubject)
		if req.Method == http.MethodPut {
			if !available {
				httpx.WriteError(w, http.StatusConflict, "delivery_unavailable", "Notification Hub delivery requires a linked Planner owner and deployment setup.")
				return
			}
			var input r.DeliverySettings
			decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_settings", "Enter valid notification preferences.")
				return
			}
			if err := r.SaveDeliverySettings(ctx, db, p.CanonicalSubject, input); err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_settings", "Notification preferences could not be saved.")
				return
			}
		}
		status, err := r.ReadDeliveryStatus(ctx, db, available)
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, "delivery_unavailable", "Notification status is temporarily unavailable.")
			return
		}
		if available {
			if state := setup(); state != r.DeliveryReady {
				status.Status = string(state)
				status.HubID = ""
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
	}).Methods(http.MethodGet, http.MethodPut)
}
