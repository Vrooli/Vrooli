package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/inferencecapability"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

const inferencePolicyResolverSubject = "ai-gateway-inference-policy"
const inferencePolicyResolverScope = "agent-manager:inference-policy.resolve"

// ResolveInferencePolicy exposes a run policy only when the active run and its
// independently approved operation token form a currently valid identity pair.
// It relays authority evidence; source-specific consent and billing remain
// independently enforced by AI Gateway.
func (h *Handler) ResolveInferencePolicy(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.svc.IdentityService == nil || h.svc.IdentityPairService == nil || h.svc.RunService == nil {
		writeSimpleError(w, r, "unavailable", "inference policy resolution is unavailable")
		return
	}
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService || principal.Subject != inferencePolicyResolverSubject {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "verified_ai_gateway_service_required"})
		return
	}
	if _, err := authn.RequireCapability(r.Context(), inferencePolicyResolverScope); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "inference_policy_scope_required"})
		return
	}
	var body struct {
		Role            string `json:"role"`
		Source          string `json:"source"`
		RemoteRequested bool   `json:"remote_requested"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_inference_policy_request"})
		return
	}
	body.Role = strings.TrimSpace(body.Role)
	if body.Role == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "inference_role_required"})
		return
	}
	token := strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentIdentityToken))
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "run_identity_required"})
		return
	}
	verified, err := h.svc.VerifyIdentityToken(r.Context(), token)
	if err != nil || verified == nil || !verified.Valid || verified.Claims == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "run_identity_invalid"})
		return
	}
	if verified.RunStatus != domain.RunStatusRunning {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "run_not_active"})
		return
	}
	run, err := h.svc.RunService.GetRun(r.Context(), verified.Claims.RunID)
	if err != nil || run == nil || run.ID != verified.Claims.RunID || run.Status != domain.RunStatusRunning || run.ResolvedConfig == nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "active_run_policy_unavailable"})
		return
	}
	admission := run.ResolvedConfig.Admission
	if admission == nil || admission.CreateCaller == nil || admission.CreateCaller.Kind != "human" ||
		strings.TrimSpace(admission.CreateCaller.Subject) == "" || admission.CreateCaller.Subject != run.OwnerSubject {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "verified_human_run_owner_required"})
		return
	}
	request := run.ResolvedConfig.Features.InferenceCapability
	body.Source = strings.ToLower(strings.TrimSpace(body.Source))
	if (body.Source == "" || body.Source == "local") && !body.RemoteRequested {
		writeJSON(w, http.StatusOK, map[string]any{
			"run_id": run.ID.String(), "role": body.Role, "owner_subject": admission.CreateCaller.Subject,
			"authority": "local-only",
		})
		return
	}
	if request == nil || request.Validate() != nil || (body.Source != "" && request.Source != inferencecapability.Source(body.Source)) || !containsInferenceRole(request.Roles, body.Role) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "inference_role_not_admitted"})
		return
	}
	operationToken := strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentOperationToken))
	if operationToken == "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "human_reviewed_inference_grant_required"})
		return
	}
	pair, err := h.svc.IdentityPairService.VerifyIdentityPair(r.Context(), token, operationToken)
	if err != nil || pair == nil || !pair.Valid || pair.Operation == nil || !pair.Operation.Valid || pair.Operation.Claims == nil || pair.Operation.Claims.RunID != run.ID {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "inference_operation_grant_invalid"})
		return
	}
	grantClaims := pair.Operation.Claims
	var approved inferencecapability.Request
	if json.Unmarshal([]byte(grantClaims.Meta["inference_capability"]), &approved) != nil || approved.Validate() != nil || !sameInferencePolicy(approved, *request) ||
		grantClaims.Subject != admission.CreateCaller.Subject || grantClaims.Meta["authorization_id"] == "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "inference_operation_grant_scope_mismatch"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": run.ID.String(), "role": body.Role, "policy": request.Canonicalize(),
		"owner_subject":    admission.CreateCaller.Subject,
		"authority":        "human-reviewed-operation-grant",
		"authorization_id": grantClaims.Meta["authorization_id"],
		"approver_subject": grantClaims.Subject,
	})
}

func sameInferencePolicy(a, b inferencecapability.Request) bool {
	left, err := json.Marshal(a.Canonicalize())
	if err != nil {
		return false
	}
	right, err := json.Marshal(b.Canonicalize())
	return err == nil && string(left) == string(right)
}

func containsInferenceRole(roles []string, role string) bool {
	for _, candidate := range roles {
		if candidate == role {
			return true
		}
	}
	return false
}
