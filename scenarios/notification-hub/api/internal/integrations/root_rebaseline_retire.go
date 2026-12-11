package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/vrooli/api-core/authn"
	"notification-hub/internal/hub"
)

const RootRebaselineRetireRoute = "/api/v1/internal/root-rebaseline/retire"

type rootRebaselineRetirer interface {
	RetireRootRebaseline(context.Context, string, string) error
}

// RootRebaselineRetireHandler seals an expired unconsumed decision; it does not
// disclose or alter a consumed approval that may still be needed for recovery.
func RootRebaselineRetireHandler(store rootRebaselineRetirer, verifier authn.TokenVerifier) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in, ok := rootRebaselineRequestFrom(w, r, verifier, store != nil)
		if !ok {
			return
		}
		if !in.identityOnly() {
			http.Error(w, "invalid decision request", http.StatusBadRequest)
			return
		}
		if err := store.RetireRootRebaseline(r.Context(), in.RequesterRef, in.Digest); err != nil {
			if errors.Is(err, hub.ErrRootDecisionUnavailable) {
				http.Error(w, "decision unavailable", http.StatusConflict)
			} else {
				http.Error(w, "decision service unavailable", http.StatusServiceUnavailable)
			}
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"requester_ref": in.RequesterRef, "canonical_terms_sha256": in.Digest, "state": "retired"})
	})
}
