package handlers

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/httpjson"
)

// ValidateSelector checks a selector on an existing recording session.
func (h *Handler) ValidateSelector(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), recordModeTimeout)
	defer cancel()
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		h.respondError(w, ErrMissingRequiredField.WithDetails(map[string]string{"field": "sessionId"}))
		return
	}
	var req struct {
		Selector string `json:"selector"`
	}
	if err := httpjson.DecodeBounded(w, r, &req); err != nil {
		h.respondError(w, ErrInvalidRequest.WithDetails(map[string]string{"error": "Invalid JSON body: " + err.Error()}))
		return
	}
	if req.Selector == "" {
		h.respondError(w, ErrMissingRequiredField.WithDetails(map[string]string{"field": "selector"}))
		return
	}
	resp, err := h.recordModeService.ValidateSelector(ctx, sessionID, &driver.ValidateSelectorRequest{Selector: req.Selector})
	if err != nil {
		h.log.WithError(err).Error("Failed to validate selector")
		h.respondError(w, ErrServiceUnavailable.WithDetails(map[string]string{"error": err.Error()}))
		return
	}
	h.respondProto(w, http.StatusOK, resp)
}
