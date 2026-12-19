package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
)

type googleMailBindingRequest struct {
	ConnectionID string `json:"connection_id"`
}

type googleMailBindingResponse struct {
	ConnectionID string `json:"connection_id"`
	Bound        bool   `json:"bound"`
}

func validGoogleMailConnectionID(id string) bool {
	if len(id) <= len("gmail-") || len(id) > 128 || !strings.HasPrefix(id, "gmail-") {
		return false
	}
	for _, c := range strings.TrimPrefix(id, "gmail-") {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// googleMailBindingHandler binds a newly selected Gmail connection to Vrooli
// Mail after explicit owner choice in the Web Console. Identity and authority
// stay with Integration Hub; this endpoint forwards the verified owner headers
// and uses a stable request id so a lost response can be retried safely.
func (s *Server) googleMailBindingHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if !s.hubAvailable() || !s.hubOwnerPresent(r) || delegatedHubRequest(r) {
		writeRequestCatalogError(w, r, "google.mail.binding", "permission_denied", "A verified owner is required to bind Vrooli Mail")
		return
	}
	var request googleMailBindingRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || !validGoogleMailConnectionID(request.ConnectionID) {
		writeRequestCatalogError(w, r, "google.mail.binding", "invalid_argument", "Invalid Gmail connection")
		return
	}
	client, err := s.hubClient()
	if err != nil {
		writeRequestCatalogError(w, r, "google.mail.binding", "dependency_unavailable", "Integration Hub is unavailable")
		return
	}
	mutation := connect.NewRequest(&commonv1.ConnectionMutationRequest{
		ConnectionId:        request.ConnectionID,
		ConnectorId:         "gmail",
		BindingScenarioSlug: "vrooli-mail",
		BindingContext:      "mailbox",
		RequestId:           "google-mail-binding-" + request.ConnectionID,
	})
	if err := s.applyOwnerHeaders(r.Context(), r, "integration-hub", mutation.Header()); err != nil {
		writeRequestCatalogError(w, r, "google.mail.binding", "permission_denied", "A verified owner is required to bind Vrooli Mail")
		return
	}
	ctx, cancel := contextWithHubTimeout(r)
	defer cancel()
	if _, err = client.BindConnection(ctx, mutation); err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnauthenticated, connect.CodePermissionDenied:
			writeRequestCatalogError(w, r, "google.mail.binding", "permission_denied", "Owner access required to bind Vrooli Mail")
		case connect.CodeInvalidArgument, connect.CodeFailedPrecondition, connect.CodeNotFound:
			writeRequestCatalogError(w, r, "google.mail.binding", "invalid_argument", "This Gmail account cannot be bound to Vrooli Mail")
		default:
			writeRequestCatalogFailure(w, r, "google.mail.binding", "binding_failed", "Vrooli Mail binding could not be saved", err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, googleMailBindingResponse{ConnectionID: request.ConnectionID, Bound: true})
}

type googleMailRegisterResponse struct {
	ConnectionID string `json:"connection_id"`
	AccountID    string `json:"account_id"`
	Address      string `json:"address"`
	BindingID    string `json:"binding_id"`
}

// googleMailRegisterHandler registers the bound Gmail connection with Vrooli
// Mail under the same verified owner, returning the local mail account ID so
// the browser can complete the connection without a terminal step.
func (s *Server) googleMailRegisterHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if !s.hubOwnerPresent(r) || delegatedHubRequest(r) {
		writeRequestCatalogError(w, r, "google.mail.register", "permission_denied", "A verified owner session is required to register Vrooli Mail")
		return
	}
	var request googleMailBindingRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || !validGoogleMailConnectionID(request.ConnectionID) {
		writeRequestCatalogError(w, r, "google.mail.register", "invalid_argument", "Invalid Gmail connection")
		return
	}
	base, err := discovery.ResolveScenarioURLDefault(r.Context(), "vrooli-mail")
	if err != nil || !keycatalog.SecureBase(base) {
		writeRequestCatalogError(w, r, "google.mail.register", "dependency_unavailable", "Vrooli Mail is unavailable")
		return
	}
	client := accountsconnect.NewAccountsServiceClient(&http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, base)
	registration := connect.NewRequest(&accountsv1.RegisterAccountRequest{
		ConnectionId:           request.ConnectionID,
		ReadGrantExpiresAtUnix: time.Now().Add(365 * 24 * time.Hour).Unix(),
	})
	if err := s.applyOwnerHeaders(r.Context(), r, "vrooli-mail", registration.Header()); err != nil {
		writeRequestCatalogError(w, r, "google.mail.register", "permission_denied", "A verified owner session is required to register Vrooli Mail")
		return
	}
	ctx, cancel := contextWithHubTimeout(r)
	defer cancel()
	response, err := client.RegisterAccount(ctx, registration)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnauthenticated, connect.CodePermissionDenied:
			writeRequestCatalogError(w, r, "google.mail.register", "permission_denied", "Owner access required to register Vrooli Mail")
		case connect.CodeInvalidArgument, connect.CodeFailedPrecondition:
			writeRequestCatalogError(w, r, "google.mail.register", "invalid_argument", "This Gmail connection cannot be registered with Vrooli Mail")
		default:
			writeRequestCatalogFailure(w, r, "google.mail.register", "registration_failed", "Vrooli Mail account registration failed", err)
		}
		return
	}
	account := response.Msg.GetAccount()
	if account == nil || strings.TrimSpace(account.GetId()) == "" || strings.TrimSpace(account.GetAddress()) == "" {
		writeRequestCatalogError(w, r, "google.mail.register", "registration_failed", "Vrooli Mail returned an incomplete account")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, googleMailRegisterResponse{
		ConnectionID: request.ConnectionID,
		AccountID:    account.GetId(),
		Address:      account.GetAddress(),
		BindingID:    account.GetBindingId(),
	})
}
