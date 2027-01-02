package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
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
// one additional verified-agent approval requirement for a bounded window (up
// to the configured maxBypassMinutes, 30 days by default). Base identity,
// scope, ownership, budget and human-only decisions stay active.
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
	current, err := h.svc.GetOrchestrationSettings(r.Context())
	if err != nil || current == nil {
		http.Error(w, "orchestration settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	maxMinutes := int(current.OperationApprovals.MaxBypassDuration() / time.Minute)
	if request.DurationMinutes < 0 || request.DurationMinutes > maxMinutes {
		writeSimpleError(w, r, "durationMinutes", fmt.Sprintf("duration must be 0 to %d minutes; 0 clears the temporary bypass", maxMinutes))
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
