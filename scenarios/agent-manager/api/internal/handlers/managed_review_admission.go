package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	managedReviewAdmissionPath  = "/api/v1/research/managed-review/admission"
	managedReviewAdmissionScope = "agent-manager:managed-review.admission"
)

// ManagedReviewAdmissionRole is the narrow Web Console peer identity for the
// exact read that gates the fixed research review tool profile.
var ManagedReviewAdmissionRole = principalrole.NewRole("scenario-authenticator:agent-manager", managedReviewAdmissionScope,
	"agent-manager", "-managed-review-admission", "Web Console managed review admission read")

type ManagedReviewAdmissionReader interface {
	AdmitManagedReviewCreate(context.Context, string, string, string, string) error
}

type managedReviewAdmissionRequest struct {
	SessionID   string `json:"web_console_session_id"`
	Fingerprint string `json:"create_fingerprint"`
	PriorOwner  string `json:"prior_owner_generation,omitempty"`
	ThreadID    string `json:"thread_id,omitempty"`
}

// RegisterManagedReviewAdmission installs a peer-only read. It returns the
// fixed profile kind only after the owner rechecks the durable run, dispatch,
// session and immutable Create fingerprint bindings.
func RegisterManagedReviewAdmission(router *mux.Router, reader ManagedReviewAdmissionReader) {
	router.HandleFunc(managedReviewAdmissionPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !isManagedReviewAdmissionPrincipal(r.Context()) || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_admission_caller_refused"})
			return
		}
		if _, err := authn.RequireCapability(r.Context(), managedReviewAdmissionScope); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_admission_capability_required"})
			return
		}
		if reader == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "managed_review_admission_unavailable"})
			return
		}
		var request managedReviewAdmissionRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF ||
			request.SessionID == "" || len(request.SessionID) > 256 || strings.TrimSpace(request.SessionID) != request.SessionID ||
			len(request.Fingerprint) != 64 || strings.ToLower(request.Fingerprint) != request.Fingerprint ||
			strings.TrimSpace(request.Fingerprint) != request.Fingerprint ||
			len(request.PriorOwner) > 256 || len(request.ThreadID) > 256 ||
			(strings.TrimSpace(request.PriorOwner) == "") != (strings.TrimSpace(request.ThreadID) == "") ||
			(request.PriorOwner != "" && strings.TrimSpace(request.PriorOwner) != request.PriorOwner) ||
			(request.ThreadID != "" && strings.TrimSpace(request.ThreadID) != request.ThreadID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "managed_review_admission_requires_exact_coordinates"})
			return
		}
		if err := reader.AdmitManagedReviewCreate(r.Context(), request.SessionID, request.Fingerprint, request.PriorOwner, request.ThreadID); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "managed_review_admission_refused"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"web_console_session_id": request.SessionID,
			"create_fingerprint":     request.Fingerprint,
			"prior_owner_generation": request.PriorOwner,
			"thread_id":              request.ThreadID,
			"kind":                   "research-desk-commission-manager",
		})
	}).Methods(http.MethodPost)
}

func isManagedReviewAdmissionPrincipal(ctx context.Context) bool {
	principal, ok := identity.PrincipalFromContext(ctx)
	return ok && isManagedReviewAdmissionPeer(principal)
}

func isManagedReviewAdmissionPeer(principal identity.Principal) bool {
	if !principal.IsVerified() || principal.Kind != identity.ActorService {
		return false
	}
	source, err := ManagedReviewAdmissionRole.Source(principal)
	return err == nil && source == "web-console"
}
