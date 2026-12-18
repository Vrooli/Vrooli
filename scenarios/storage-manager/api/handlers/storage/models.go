package storage

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"storage-manager/internal/census"
	"storage-manager/internal/modelinventory"
)

const ModelsPath = "/api/v1/storage/models"

func mountModels(router *mux.Router, inventory *modelinventory.Service, store *census.SnapshotStore, snapshotRoot func() string) {
	router.HandleFunc(ModelsPath, func(w http.ResponseWriter, req *http.Request) {
		report, err := inventory.Read(req.Context())
		if err != nil {
			http.Error(w, "model inventory observation interrupted", http.StatusServiceUnavailable)
			return
		}
		previous, err := store.PreviousModelStorage(req.Context(), snapshotRoot(), report.ObservedAt)
		comparison := modelinventory.Compare(report, previous)
		if err != nil {
			comparison.Evidence = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			*modelinventory.Report
			Comparison modelinventory.Comparison `json:"comparison"`
		}{report, comparison})
	}).Methods(http.MethodGet)
}
