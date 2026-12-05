package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

const (
	providerAccountResolverSubject = "ai-gateway-provider-account-resolver"
	providerAccountResolverScope   = "integration-hub:provider-account.resolve"
	maxProviderAccountResolveBytes = 8 << 10
)

type providerAccountResolveRequest struct {
	OwnerSubject string `json:"owner_subject"`
	ConnectionID string `json:"connection_id"`
}

type providerAccountResolveResponse struct {
	OwnerSubject           string `json:"owner_subject"`
	ConnectionID           string `json:"connection_id"`
	ConnectorID            string `json:"connector_id"`
	CredentialAuthorityRef string `json:"credential_authority_ref"`
}

func providerAccountResolutionHandler(hub *Hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		principal, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService || principal.Subject != providerAccountResolverSubject {
			http.Error(w, "verified AI Gateway service required", http.StatusForbidden)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), providerAccountResolverScope); err != nil {
			http.Error(w, "provider account resolution scope required", http.StatusForbidden)
			return
		}
		if hub == nil || hub.store == nil {
			http.Error(w, "provider account lookup unavailable", http.StatusServiceUnavailable)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProviderAccountResolveBytes))
		decoder.DisallowUnknownFields()
		var input providerAccountResolveRequest
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid provider account request", http.StatusBadRequest)
			return
		}
		input.OwnerSubject = strings.TrimSpace(input.OwnerSubject)
		input.ConnectionID = strings.TrimSpace(input.ConnectionID)
		if input.OwnerSubject == "" || input.ConnectionID == "" || len(input.OwnerSubject) > 512 || len(input.ConnectionID) > 128 {
			http.Error(w, "provider account owner and connection are required", http.StatusBadRequest)
			return
		}

		hub.store.mu.Lock()
		record, err := hub.authorizedRecord(input.OwnerSubject, input.ConnectionID)
		hub.store.mu.Unlock()
		if err != nil || record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED || record.ConnectorID != openRouterConnector || record.CredentialAuthorityRef != authorityRef(input.OwnerSubject, input.ConnectionID) {
			http.Error(w, "connected provider account not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(providerAccountResolveResponse{
			OwnerSubject:           input.OwnerSubject,
			ConnectionID:           record.ID,
			ConnectorID:            record.ConnectorID,
			CredentialAuthorityRef: record.CredentialAuthorityRef,
		})
	})
}
