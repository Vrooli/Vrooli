package main

import (
	"net/http"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// authorizeGmailOperation owns the shared Mail-to-Integration-Hub HTTP gate.
// Operation policy and payload/result handling remain with the caller.
func authorizeGmailOperation(w http.ResponseWriter, r *http.Request, subject, scope, authError, scopeError string, limit int64, input any) bool {
	googleOAuthHeaders(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if !mailOperationPrincipal(r, subject) {
		http.Error(w, authError, http.StatusForbidden)
		return false
	}
	if _, err := authn.RequireCapability(r.Context(), scope); err != nil {
		http.Error(w, scopeError, http.StatusForbidden)
		return false
	}
	if !decodeMailRequest(w, r, limit, input) {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return false
	}
	return true
}

func mailOperationPrincipal(r *http.Request, subject string) bool {
	p, ok := identity.PrincipalFromContext(r.Context())
	return ok && p.IsVerified() && p.Kind == identity.ActorService && p.Subject == subject &&
		p.Source == identity.SourceScenarioAuthenticator && (p.ExpiresAt.IsZero() || time.Now().Before(p.ExpiresAt))
}
