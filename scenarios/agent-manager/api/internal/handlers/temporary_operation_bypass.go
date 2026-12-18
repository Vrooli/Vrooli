package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"agent-manager/internal/config"
	"agent-manager/internal/orchestration"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const maxTemporaryBypassRequestBytes = 4 << 10

type temporaryOperationBypassRequest struct {
	Operation       string `json:"operation"`
	DurationMinutes int    `json:"durationMinutes"`
}

// SetTemporaryOperationApprovalBypass lets a verified human operator suspend
// one additional verified-agent approval requirement for at most 24 hours.
// Base identity, scope, ownership, budget and human-only decisions stay active.
func (h *Handler) SetTemporaryOperationApprovalBypass(w http.ResponseWriter, r *http.Request) {
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || principal.Kind != identity.ActorHuman || !principal.IsVerified() {
		http.Error(w, "verified human operator required", http.StatusForbidden)
		return
	}
	if _, err := authn.RequireCapability(r.Context(), "agent-manager:write"); err != nil {
		http.Error(w, "agent-manager:write capability required", http.StatusForbidden)
		return
	}

	var request temporaryOperationBypassRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTemporaryBypassRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeSimpleError(w, r, "body", "invalid temporary approval bypass request")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeSimpleError(w, r, "body", "request must contain exactly one JSON object")
		return
	}
	if request.DurationMinutes < 0 || request.DurationMinutes > int(config.MaxTemporaryOperationApprovalBypass/time.Minute) {
		writeSimpleError(w, r, "durationMinutes", "duration must be 0 to 1440 minutes; 0 clears the temporary bypass")
		return
	}
	if !(config.OperationApprovalSettings{}).SupportsOperation(request.Operation) {
		writeSimpleError(w, r, "operation", "operation is not supported for temporary approval bypass")
		return
	}

	service, ok := h.svc.OrchestrationSettingsService.(orchestration.TemporaryOperationApprovalBypassService)
	if !ok {
		http.Error(w, "temporary operation approval bypass is unavailable", http.StatusServiceUnavailable)
		return
	}
	settings, err := service.SetTemporaryOperationApprovalBypass(r.Context(), request.Operation, time.Duration(request.DurationMinutes)*time.Minute)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}
