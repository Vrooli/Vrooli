package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	agentidentity "agent-manager/internal/identity"
	coreidentity "github.com/vrooli/api-core/identity"
)

type codeTaskSourceIdentityReceiptIssuer interface {
	IssueCodeTaskSourceIdentityReceipt(ctx context.Context, binding agentidentity.CodeTaskSourceIdentityBinding) (agentidentity.CodeTaskSourceIdentityReceipt, error)
}

const codeTaskSourceIdentityReadScope = "agent-manager:code-task-source-identity.read"

func hasCodeTaskSourceIdentityReadScope(scopes []string) bool {
	for _, scope := range scopes {
		if scope == codeTaskSourceIdentityReadScope {
			return true
		}
	}
	return false
}

// IssueCodeTaskSourceIdentityReceipt exposes only a source-author pseudonym
// and an HMAC-bound metadata receipt. The task text and raw human subject never
// leave their owning event/identity stores.
func (h *Handler) IssueCodeTaskSourceIdentityReceipt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := coreidentity.PrincipalFromContext(r.Context())
	if !ok || !p.IsVerified() || p.Kind != coreidentity.ActorService || p.Subject != "search-hub" || !hasCodeTaskSourceIdentityReadScope(p.Scopes) {
		writeJSONError(w, http.StatusForbidden, "verified Search Hub source identity capability required")
		return
	}
	if h == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "source identity receipt owner unavailable")
		return
	}
	issuer, ok := h.svc.EventService.(codeTaskSourceIdentityReceiptIssuer)
	if !ok || issuer == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "source identity receipt owner unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var binding agentidentity.CodeTaskSourceIdentityBinding
	if err := decoder.Decode(&binding); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid source identity receipt request")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSONError(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	binding.Purpose = strings.TrimSpace(binding.Purpose)
	receipt, err := issuer.IssueCodeTaskSourceIdentityReceipt(r.Context(), binding)
	if err != nil {
		// Owner errors may contain internal identifiers. Keep response generic;
		// callers receive only the refusal code, never source body or subject.
		writeJSONError(w, http.StatusUnprocessableEntity, "source identity receipt refused")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(receipt)
}
