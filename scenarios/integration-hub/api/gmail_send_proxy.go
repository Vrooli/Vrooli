package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const (
	mailSendSubject  = "vrooli-mail-gmail-sender"
	mailSendScope    = "integration-hub:mail.send"
	gmailSendURL     = "https://gmail.googleapis.com/gmail/v1/users/me/messages/send"
	maxMailSendBytes = 64 << 20
)

var errMailSend = errors.New("mail send unavailable or outcome unknown")

type gmailSendRequest struct {
	Owner      string `json:"owner_subject"`
	Connection string `json:"connection_id"`
	Binding    string `json:"binding_id"`
	ThreadID   string `json:"thread_id,omitempty"`
	Raw        []byte `json:"raw"`
}

func (in gmailSendRequest) valid() bool {
	return validMailBindingInput(in.Owner, in.Connection, in.Binding, true) &&
		(in.ThreadID == "" || validGmailReadID(in.ThreadID)) && len(in.Raw) > 0 && len(in.Raw) <= maxMailSendBytes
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
	if !in.valid() {
		return gmailSendReceipt{}, errMailSend
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := b.sendRequest(ctx, in)
	if err != nil {
		return gmailSendReceipt{}, errMailSend
	}
	// RoundTrip does not follow redirects. The transport never retries this
	// non-idempotent provider submission.
	response, err := readGmailResponse(b.oauth.transport, req, 1<<20)
	if err != nil || response.Status != http.StatusOK {
		return gmailSendReceipt{}, errMailSend
	}
	return decodeGmailSendReceipt(response.Body, in.ThreadID)
}

func (b googleMailSendBroker) sendRequest(ctx context.Context, in gmailSendRequest) (*http.Request, error) {
	query := gmailReadRequest{Owner: in.Owner, Connection: in.Connection, Binding: in.Binding}
	record, profile, token, err := b.authorizedToken(ctx, query, hasGmailSendScope)
	if err != nil {
		return nil, errMailSend
	}
	payload, err := json.Marshal(struct {
		Raw      string `json:"raw"`
		ThreadID string `json:"threadId,omitempty"`
	}{Raw: base64.RawURLEncoding.EncodeToString(in.Raw), ThreadID: in.ThreadID})
	if err != nil {
		return nil, errMailSend
	}
	req, err := newGmailRequest(ctx, http.MethodPost, gmailSendURL, token, payload)
	if err != nil {
		return nil, errMailSend
	}
	// Encoding a large MIME body takes time; fence the provider call against
	// binding, scope, credential or client-profile changes during encoding.
	if !b.providerBindingCurrent(ctx, query, record, profile, hasGmailSendScope) {
		return nil, errMailSend
	}
	return req, nil
}

func decodeGmailSendReceipt(body []byte, requestedThread string) (gmailSendReceipt, error) {
	var result struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if json.Unmarshal(body, &result) != nil || !validGmailReadID(result.ID) || !validGmailReadID(result.ThreadID) || (requestedThread != "" && result.ThreadID != requestedThread) {
		return gmailSendReceipt{}, errMailSend
	}
	return gmailSendReceipt{MessageID: result.ID, ThreadID: result.ThreadID}, nil
}

func gmailSendHandler(broker gmailSendOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input gmailSendRequest
		if !authorizeGmailOperation(w, r, mailSendSubject, mailSendScope, "verified Mail sender required", "mail send scope required", 90<<20, &input) {
			return
		}
		if !input.valid() {
			http.Error(w, "invalid request", http.StatusBadRequest)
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
