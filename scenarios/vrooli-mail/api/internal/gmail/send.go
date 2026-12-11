// Package gmail contains provider protocol adapters. Credentials are owned by
// Integration Hub, and this package does not establish an account connection.
package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"vrooli-mail/internal/communication"
)

const sendURL = "https://gmail.googleapis.com/gmail/v1/users/me/messages/send"
const maxResponseBytes = 1 << 20

var ErrSendResponse = errors.New("Gmail send response unavailable or inconclusive")

// TokenResolver resolves a live Gmail token for the exact authorized binding.
// The future production implementation must validate the binding and granted
// scope through Integration Hub; it must never use an ambient default account.
type TokenResolver interface {
	GmailSendToken(context.Context, string) (string, error)
}

// Sender is a single-attempt Gmail transport. It deliberately has no retries,
// redirect handling, credential fallback, or user-selectable URL. The transport
// must not retry requests; production must use a standard non-retrying transport.
type Sender struct {
	Tokens    TokenResolver
	Transport http.RoundTripper
}

func (s Sender) Submit(ctx context.Context, bindingID, threadID string, raw []byte) (communication.ProviderReceipt, error) {
	if s.Tokens == nil || s.Transport == nil || strings.TrimSpace(bindingID) == "" || len(raw) == 0 {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	token, err := s.Tokens.GmailSendToken(ctx, bindingID)
	if err != nil || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	payload := struct {
		Raw      string `json:"raw"`
		ThreadID string `json:"threadId,omitempty"`
	}{Raw: base64.RawURLEncoding.EncodeToString(raw), ThreadID: threadID}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sendURL, bytes.NewReader(encoded))
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// RoundTrip is used directly: redirects cannot forward credentials or replay
	// the non-idempotent POST. No error body or bearer token enters logs/errors.
	resp, err := s.Transport.RoundTrip(req)
	if err != nil || resp == nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	if resp.Body == nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes || resp.StatusCode != http.StatusOK {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	var result struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if err = json.Unmarshal(data, &result); err != nil || strings.TrimSpace(result.ID) == "" {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	return communication.ProviderReceipt{MessageID: result.ID, ThreadID: result.ThreadID}, nil
}
