package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const mailModifySubject = "vrooli-mail-gmail-modifier"
const mailModifyScope = "integration-hub:mail.modify"
const gmailModifyURL = "https://gmail.googleapis.com/gmail/v1/users/me/messages/"

var errMailModify = errors.New("mail modification unavailable or outcome unknown")

type gmailModifyRequest struct {
	Owner      string `json:"owner_subject"`
	Connection string `json:"connection_id"`
	Binding    string `json:"binding_id"`
	MessageID  string `json:"message_id"`
	Action     string `json:"action"`
}
type gmailModifyReceipt struct {
	MessageID string   `json:"message_id"`
	LabelIDs  []string `json:"label_ids"`
}
type gmailModifyOperation interface {
	Modify(context.Context, gmailModifyRequest) (gmailModifyReceipt, error)
}
type googleMailModifyBroker struct{ googleMailReadBroker }

// Modify makes one provider request. Failures are uncertain and require reconciliation.
// It never returns provider credentials or provider error bodies.
func (b googleMailModifyBroker) Modify(ctx context.Context, in gmailModifyRequest) (gmailModifyReceipt, error) {
	if strings.TrimSpace(in.Owner) == "" || len(in.Owner) > 512 || strings.TrimSpace(in.Connection) == "" || len(in.Connection) > 128 || strings.TrimSpace(in.Binding) == "" || len(in.Binding) > 128 || !validGmailReadID(in.MessageID) || !validMailAction(in.Action) {
		return gmailModifyReceipt{}, errMailModify
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	query := gmailReadRequest{Owner: in.Owner, Connection: in.Connection, Binding: in.Binding}
	initial, err := b.current(ctx, query)
	if err != nil || !hasGmailModifyScope(initial) {
		return gmailModifyReceipt{}, errMailModify
	}
	record, profile, token, err := b.authorizedToken(ctx, query, false)
	if err != nil || !hasGmailModifyScope(record) {
		return gmailModifyReceipt{}, errMailModify
	}
	add, remove := mailActionLabels(in.Action)
	payload, err := json.Marshal(struct {
		Add    []string `json:"addLabelIds,omitempty"`
		Remove []string `json:"removeLabelIds,omitempty"`
	}{Add: add, Remove: remove})
	if err != nil {
		return gmailModifyReceipt{}, errMailModify
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gmailModifyURL+in.MessageID+"/modify", bytes.NewReader(payload))
	if err != nil {
		return gmailModifyReceipt{}, errMailModify
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// Encoding a request takes time; fence the provider call against
	// binding, scope, credential or client-profile changes during encoding.
	current, err := b.current(ctx, query)
	if err != nil || !sameMailReadRecord(record, current) || !hasGmailModifyScope(current) {
		return gmailModifyReceipt{}, errMailModify
	}
	profiles := googleProfiles{store: b.hub.store, credentials: b.hub.credentials}
	currentProfile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	if err != nil || currentProfile != profile {
		return gmailModifyReceipt{}, errMailModify
	}
	// RoundTrip does not follow redirects. No idempotency header is supplied,
	// so the transport must not retry this provider request.
	resp, err := b.oauth.transport.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return gmailModifyReceipt{}, errMailModify
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || resp.StatusCode != http.StatusOK {
		return gmailModifyReceipt{}, errMailModify
	}
	var result struct {
		ID       string   `json:"id"`
		LabelIDs []string `json:"labelIds"`
	}
	if json.Unmarshal(body, &result) != nil || result.ID != in.MessageID || !validReturnedLabels(result.LabelIDs) || !actionReflected(in.Action, result.LabelIDs) {
		return gmailModifyReceipt{}, errMailModify
	}
	return gmailModifyReceipt{MessageID: result.ID, LabelIDs: result.LabelIDs}, nil
}
func gmailModifyHandler(broker gmailModifyOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Subject != mailModifySubject || p.Source != identity.SourceScenarioAuthenticator || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
			http.Error(w, "verified Mail modifier required", http.StatusForbidden)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), mailModifyScope); err != nil {
			http.Error(w, "mail modification scope required", http.StatusForbidden)
			return
		}
		var input gmailModifyRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Owner) == "" || len(input.Owner) > 512 || strings.TrimSpace(input.Connection) == "" || len(input.Connection) > 128 || strings.TrimSpace(input.Binding) == "" || len(input.Binding) > 128 || !validGmailReadID(input.MessageID) || !validMailAction(input.Action) {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if !p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt) {
			http.Error(w, "verified Mail modifier required", http.StatusForbidden)
			return
		}
		if broker == nil {
			http.Error(w, "mail modification unavailable or outcome unknown", http.StatusServiceUnavailable)
			return
		}
		receipt, err := broker.Modify(r.Context(), input)
		if err != nil {
			http.Error(w, "mail modification unavailable or outcome unknown", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receipt)
	})
}

// Actions are deliberately limited to reversible system-label changes.
func mailActionLabels(action string) (add, remove []string) {
	switch action {
	case "archive":
		return nil, []string{"INBOX"}
	case "unarchive":
		return []string{"INBOX"}, nil
	case "mark_read":
		return nil, []string{"UNREAD"}
	case "mark_unread":
		return []string{"UNREAD"}, nil
	case "star":
		return []string{"STARRED"}, nil
	case "unstar":
		return nil, []string{"STARRED"}
	}
	return nil, nil
}
func validMailAction(action string) bool {
	add, remove := mailActionLabels(action)
	return len(add)+len(remove) == 1
}
func validReturnedLabels(labels []string) bool {
	if len(labels) > 1000 {
		return false
	}
	for _, label := range labels {
		if !validGmailReadID(label) {
			return false
		}
	}
	return true
}
func hasGmailModifyScope(record ConnectionRecord) bool {
	for _, s := range record.Scopes {
		if s.GetName() == "https://www.googleapis.com/auth/gmail.modify" && s.GetGranted() {
			return true
		}
	}
	return false
}

func actionReflected(action string, labels []string) bool {
	if labels == nil {
		return false
	}
	add, remove := mailActionLabels(action)
	present := func(want string) bool {
		for _, label := range labels {
			if label == want {
				return true
			}
		}
		return false
	}
	for _, label := range add {
		if !present(label) {
			return false
		}
	}
	for _, label := range remove {
		if present(label) {
			return false
		}
	}
	return true
}
