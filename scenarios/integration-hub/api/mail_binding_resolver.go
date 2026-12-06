package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

const mailBindingResolverSubject = "vrooli-mail-binding-resolver"
const mailBindingResolverScope = "integration-hub:mail.binding.resolve"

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

func currentMailBinding(record ConnectionRecord, owner, id, bindingID string) bool {
	if record.Owner != owner || record.ID != id || record.ConnectorID != "gmail" || record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED || record.MailBindingID == "" || (bindingID != "" && record.MailBindingID != bindingID) || record.CredentialVersion == "" || record.AccountIdentity == "" || record.AccountLabel == "" {
		return false
	}
	bound, read := false, false
	for _, b := range record.Bindings {
		if b.GetScenarioSlug() == "vrooli-mail" && b.GetContext() == "mailbox" {
			bound = true
		}
	}
	for _, s := range record.Scopes {
		if s.GetName() == "https://www.googleapis.com/auth/gmail.readonly" && s.GetGranted() {
			read = true
		}
	}
	return bound && read
}

// mailBindingResolutionHandler authenticates Mail as a service and returns
// only metadata for a currently bound owner/account. Callers must recheck on
// each access; this response is not a persistent grant or a credential.
func mailBindingResolutionHandler(hub *Hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", 405)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Subject != mailBindingResolverSubject || p.Source != identity.SourceScenarioAuthenticator || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
			http.Error(w, "verified Mail service required", 403)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), mailBindingResolverScope); err != nil {
			http.Error(w, "binding resolution scope required", 403)
			return
		}
		if hub == nil || hub.store == nil || hub.credentials == nil {
			http.Error(w, "binding resolution unavailable", 503)
			return
		}
		var input mailBindingRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(input.OwnerSubject) == "" || strings.TrimSpace(input.ConnectionID) == "" || len(input.OwnerSubject) > 512 || len(input.ConnectionID) > 128 || len(input.BindingID) > 128 {
			http.Error(w, "invalid request", 400)
			return
		}
		hub.store.mu.Lock()
		record, err := hub.authorizedRecord(input.OwnerSubject, input.ConnectionID)
		hub.store.mu.Unlock()
		if err != nil || !currentMailBinding(record, input.OwnerSubject, input.ConnectionID, input.BindingID) {
			http.Error(w, "binding unavailable", 404)
			return
		}
		status, err := hub.credentials.Status(r.Context(), record.CredentialAuthorityRef, googleRefreshField)
		if err != nil || !status.Configured || status.ProviderState != "available" || status.Version != record.CredentialVersion {
			http.Error(w, "binding unavailable", 404)
			return
		}
		hub.store.mu.Lock()
		current, err := hub.authorizedRecord(input.OwnerSubject, input.ConnectionID)
		valid := err == nil && currentMailBinding(current, input.OwnerSubject, input.ConnectionID, record.MailBindingID) && current.CredentialVersion == record.CredentialVersion && current.CredentialAuthorityRef == record.CredentialAuthorityRef && current.AccountIdentity == record.AccountIdentity && current.AccountLabel == record.AccountLabel
		hub.store.mu.Unlock()
		if !valid {
			http.Error(w, "binding unavailable", 404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(mailBindingResponse{OwnerSubject: current.Owner, ConnectionID: current.ID, BindingID: current.MailBindingID, Provider: "gmail", ProviderAccountID: current.AccountIdentity, Address: current.AccountLabel, CredentialVersion: current.CredentialVersion, SendEnabled: hasGmailSendScope(current), ModifyEnabled: hasGmailModifyScope(current)})
	})
}
