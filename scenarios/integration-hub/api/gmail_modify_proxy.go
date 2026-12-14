package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const (
	mailModifySubject = "vrooli-mail-gmail-modifier"
	mailModifyScope   = "integration-hub:mail.modify"
	gmailModifyURL    = "https://gmail.googleapis.com/gmail/v1/users/me/messages/"
)

var errMailModify = errors.New("mail modification unavailable or outcome unknown")

type gmailModifyRequest struct {
	Owner      string `json:"owner_subject"`
	Connection string `json:"connection_id"`
	Binding    string `json:"binding_id"`
	MessageID  string `json:"message_id"`
	Action     string `json:"action"`
}

func (in gmailModifyRequest) valid() bool {
	return validMailBindingInput(in.Owner, in.Connection, in.Binding, true) &&
		validGmailReadID(in.MessageID) && validMailAction(in.Action)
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
	if !in.valid() {
		return gmailModifyReceipt{}, errMailModify
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := b.modifyRequest(ctx, in)
	if err != nil {
		return gmailModifyReceipt{}, errMailModify
	}
	// RoundTrip does not follow redirects and the transport does not retry this
	// provider mutation.
	response, err := readGmailResponse(b.oauth.transport, req, 1<<20)
	if err != nil || response.Status != http.StatusOK {
		return gmailModifyReceipt{}, errMailModify
	}
	return decodeGmailModifyReceipt(response.Body, in.MessageID, in.Action)
}

func (b googleMailModifyBroker) modifyRequest(ctx context.Context, in gmailModifyRequest) (*http.Request, error) {
	query := gmailReadRequest{Owner: in.Owner, Connection: in.Connection, Binding: in.Binding}
	record, profile, token, err := b.authorizedToken(ctx, query, hasGmailModifyScope)
	if err != nil {
		return nil, errMailModify
	}
	add, remove := mailActionLabels(in.Action)
	payload, err := json.Marshal(struct {
		Add    []string `json:"addLabelIds,omitempty"`
		Remove []string `json:"removeLabelIds,omitempty"`
	}{Add: add, Remove: remove})
	if err != nil {
		return nil, errMailModify
	}
	req, err := newGmailRequest(ctx, http.MethodPost, gmailModifyURL+in.MessageID+"/modify", token, payload)
	if err != nil {
		return nil, errMailModify
	}
	// Encoding a request takes time; fence the provider call against
	// binding, scope, credential or client-profile changes during encoding.
	if !b.providerBindingCurrent(ctx, query, record, profile, hasGmailModifyScope) {
		return nil, errMailModify
	}
	return req, nil
}

func decodeGmailModifyReceipt(body []byte, messageID, action string) (gmailModifyReceipt, error) {
	var result struct {
		ID       string   `json:"id"`
		LabelIDs []string `json:"labelIds"`
	}
	if json.Unmarshal(body, &result) != nil || result.ID != messageID || !validReturnedLabels(result.LabelIDs) || !actionReflected(action, result.LabelIDs) {
		return gmailModifyReceipt{}, errMailModify
	}
	return gmailModifyReceipt{MessageID: result.ID, LabelIDs: result.LabelIDs}, nil
}

func gmailModifyHandler(broker gmailModifyOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input gmailModifyRequest
		if !authorizeGmailOperation(w, r, mailModifySubject, mailModifyScope, "verified Mail modifier required", "mail modification scope required", 4096, &input) {
			return
		}
		if !input.valid() {
			http.Error(w, "invalid request", http.StatusBadRequest)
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
	return hasGrantedScope(record, "https://www.googleapis.com/auth/gmail.modify")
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
