package main

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const (
	mailBindingResolverSubject = "vrooli-mail-binding-resolver"
	mailBindingResolverScope   = "integration-hub:mail.binding.resolve"
)

type mailBindingRequest struct {
	OwnerSubject string `json:"owner_subject"`
	ConnectionID string `json:"connection_id"`
	BindingID    string `json:"binding_id,omitempty"`
}
type mailBindingResponse struct {
	OwnerSubject      string `json:"owner_subject"`
	ConnectionID      string `json:"connection_id"`
	BindingID         string `json:"binding_id"`
	Provider          string `json:"provider"`
	ProviderAccountID string `json:"provider_account_id"`
	Address           string `json:"address"`
	CredentialVersion string `json:"credential_version"`
	SendEnabled       bool   `json:"send_enabled"`
	ModifyEnabled     bool   `json:"modify_enabled"`
}

// mailBindingResolutionHandler authenticates Mail as a service and returns
// only metadata for a currently bound owner/account. Callers must recheck on
// each access; this response is not a persistent grant or a credential.
func mailBindingResolutionHandler(hub *Hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		input, ok := decodeMailBindingRequest(w, r)
		if !ok {
			return
		}
		current, err := hub.loadCurrentMailBinding(r.Context(), input.OwnerSubject, input.ConnectionID, input.BindingID)
		if err != nil {
			http.Error(w, "binding unavailable", 404)
			return
		}
		writeMailBindingResponse(w, current)
	})
}

func decodeMailBindingRequest(w http.ResponseWriter, r *http.Request) (mailBindingRequest, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return mailBindingRequest{}, false
	}
	if !mailBindingService(w, r) {
		return mailBindingRequest{}, false
	}
	return decodeMailBindingInput(w, r)
}

func mailBindingService(w http.ResponseWriter, r *http.Request) bool {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Subject != mailBindingResolverSubject || p.Source != identity.SourceScenarioAuthenticator || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		http.Error(w, "verified Mail service required", http.StatusForbidden)
		return false
	}
	if _, err := authn.RequireCapability(r.Context(), mailBindingResolverScope); err != nil {
		http.Error(w, "binding resolution scope required", http.StatusForbidden)
		return false
	}
	return true
}

func decodeMailBindingInput(w http.ResponseWriter, r *http.Request) (mailBindingRequest, bool) {
	var input mailBindingRequest
	if !decodeMailRequest(w, r, 8<<10, &input) || !validMailBindingInput(input.OwnerSubject, input.ConnectionID, input.BindingID, false) {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return mailBindingRequest{}, false
	}
	return input, true
}

func writeMailBindingResponse(w http.ResponseWriter, current ConnectionRecord) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(mailBindingResponse{
		OwnerSubject: current.Owner, ConnectionID: current.ID, BindingID: current.MailBindingID,
		Provider: "gmail", ProviderAccountID: current.AccountIdentity, Address: current.AccountLabel,
		CredentialVersion: current.CredentialVersion, SendEnabled: hasGmailSendScope(current),
		ModifyEnabled: hasGmailModifyScope(current),
	})
}

func decodeMailRequest(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && decoder.Decode(new(any)) == io.EOF
}
