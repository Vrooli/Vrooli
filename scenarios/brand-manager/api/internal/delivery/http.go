package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"brand-manager/internal/httpx"
)

// Serialize writes and previews. A request cancelled while queued must never
// install files after its caller has stopped waiting.
func Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/delivery", handler(deliver))
}

func handler(run func(context.Context, request) (*receipt, error)) http.HandlerFunc {
	busy := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request) {
		var q request
		if err := httpx.ReadJSON(w, r, 32<<20, &q); err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				httpx.WriteError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Reduce the artwork size. Delivery requests can be up to 32 MB.")
			} else {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Send a single JSON delivery request.")
			}
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		case <-r.Context().Done():
			return
		}
		if r.Context().Err() != nil {
			return
		}
		result, err := run(r.Context(), q)
		if errors.Is(err, context.Canceled) {
			return
		}
		if err != nil {
			writeFailure(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	}
}

func writeFailure(w http.ResponseWriter, err error) {
	var invalid invalidDelivery
	switch {
	case errors.Is(err, errRollback):
		slog.Error("delivery rollback failed", "error", err)
		httpx.WriteError(w, 500, "rollback_failed", "Some files may have changed. Check the app and restore its backup files before trying again.")
	case errors.Is(err, errConflict):
		httpx.WriteError(w, 409, "delivery_conflict", "The app changed. Refresh the app and check its brand before trying again.")
	case errors.As(err, &invalid):
		httpx.WriteError(w, 422, "invalid_delivery", invalid.Error())
	default:
		slog.Error("delivery failed", "error", err)
		httpx.WriteError(w, 500, "delivery_failed", "Could not access the release files. Check the workspace and app folder permissions before trying again.")
	}
}
