package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const mailSendSubject = "vrooli-mail-gmail-sender"
const mailSendScope = "integration-hub:mail.send"
const gmailSendURL = "https://gmail.googleapis.com/gmail/v1/users/me/messages/send"
const maxMailSendBytes = 64 << 20

var errMailSend = errors.New("mail send unavailable or outcome unknown")

type gmailSendRequest struct {
	Owner      string `json:"owner_subject"`
	Connection string `json:"connection_id"`
	Binding    string `json:"binding_id"`
	ThreadID   string `json:"thread_id,omitempty"`
	Raw        []byte `json:"raw"`
}
type gmailSendReceipt struct {
	MessageID string `json:"message_id"`
	ThreadID  string `json:"thread_id"`
}
type gmailSendOperation interface {
	Send(context.Context, gmailSendRequest) (gmailSendReceipt, error)
}
type googleMailSendBroker struct{ googleMailReadBroker }

// Send makes exactly one provider submission. Any failure or malformed response
// is uncertain; callers must reconcile instead of automatically resending.
// It never returns provider credentials or provider error bodies.
func (b googleMailSendBroker) Send(ctx context.Context, in gmailSendRequest) (gmailSendReceipt, error) {
	if strings.TrimSpace(in.Owner) == "" || len(in.Owner) > 512 || strings.TrimSpace(in.Connection) == "" || len(in.Connection) > 128 || strings.TrimSpace(in.Binding) == "" || len(in.Binding) > 128 || (in.ThreadID != "" && !validGmailReadID(in.ThreadID)) || len(in.Raw) == 0 || len(in.Raw) > maxMailSendBytes {
		return gmailSendReceipt{}, errMailSend
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	query := gmailReadRequest{Owner: in.Owner, Connection: in.Connection, Binding: in.Binding}
	record, profile, token, err := b.authorizedToken(ctx, query, true)
	if err != nil {
		return gmailSendReceipt{}, errMailSend
	}
	payload, err := json.Marshal(struct {
		Raw      string `json:"raw"`
		ThreadID string `json:"threadId,omitempty"`
	}{Raw: base64.RawURLEncoding.EncodeToString(in.Raw), ThreadID: in.ThreadID})
	if err != nil {
		return gmailSendReceipt{}, errMailSend
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gmailSendURL, bytes.NewReader(payload))
	if err != nil {
		return gmailSendReceipt{}, errMailSend
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// Encoding a large MIME body takes time; fence the provider call against
	// binding, scope, credential or client-profile changes during encoding.
	current, err := b.current(ctx, query)
	if err != nil || !sameMailReadRecord(record, current) || !hasGmailSendScope(current) {
		return gmailSendReceipt{}, errMailSend
	}
	profiles := googleProfiles{store: b.hub.store, credentials: b.hub.credentials}
	currentProfile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	if err != nil || currentProfile != profile {
		return gmailSendReceipt{}, errMailSend
	}
	// RoundTrip does not follow redirects. No idempotency header is supplied,
	// so the transport must not retry this non-idempotent provider request.
	resp, err := b.oauth.transport.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return gmailSendReceipt{}, errMailSend
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || resp.StatusCode != http.StatusOK {
		return gmailSendReceipt{}, errMailSend
	}
	var result struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if json.Unmarshal(body, &result) != nil || !validGmailReadID(result.ID) || !validGmailReadID(result.ThreadID) || (in.ThreadID != "" && result.ThreadID != in.ThreadID) {
		return gmailSendReceipt{}, errMailSend
	}
	return gmailSendReceipt{MessageID: result.ID, ThreadID: result.ThreadID}, nil
}
func gmailSendHandler(broker gmailSendOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Subject != mailSendSubject || p.Source != identity.SourceScenarioAuthenticator || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
			http.Error(w, "verified Mail sender required", http.StatusForbidden)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), mailSendScope); err != nil {
			http.Error(w, "mail send scope required", http.StatusForbidden)
			return
		}
		var input gmailSendRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 90<<20))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Owner) == "" || len(input.Owner) > 512 || strings.TrimSpace(input.Connection) == "" || len(input.Connection) > 128 || strings.TrimSpace(input.Binding) == "" || len(input.Binding) > 128 || (input.ThreadID != "" && !validGmailReadID(input.ThreadID)) || len(input.Raw) == 0 || len(input.Raw) > maxMailSendBytes {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if !p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt) {
			http.Error(w, "verified Mail sender required", http.StatusForbidden)
			return
		}
		if broker == nil {
			http.Error(w, "mail send unavailable or outcome unknown", http.StatusServiceUnavailable)
			return
		}
		receipt, err := broker.Send(r.Context(), input)
		if err != nil {
			http.Error(w, "mail send unavailable or outcome unknown", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receipt)
	})
}
