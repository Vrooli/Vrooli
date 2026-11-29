package browsertargets

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func registerHistoryRoutes(r chi.Router, service *Service) {
	r.Get("/history", targetEndpoint(func(w http.ResponseWriter, _ *http.Request, owner string, id uuid.UUID) {
		checkpoints, err := service.History(owner, id)
		writeResult(w, http.StatusOK, map[string]any{"checkpoints": checkpoints}, err)
	}))
	r.Get("/history/{checkpointID}", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
		value := chi.URLParam(req, "checkpointID")
		checkpointID, err := uuid.Parse(value)
		if err != nil || checkpointID == uuid.Nil || checkpointID.String() != value {
			writeError(w, ErrNotFound)
			return
		}
		image, err := service.HistoryImage(owner, id, checkpointID)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(image)
	}))
}
