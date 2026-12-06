package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

const mailReadSubject = "vrooli-mail-gmail-reader"
const mailReadScope = "integration-hub:mail.read"

var errMailRead = errors.New("mail read unavailable")

type gmailReadRequest struct {
	Owner        string `json:"owner_subject"`
	Connection   string `json:"connection_id"`
	Binding      string `json:"binding_id"`
	Operation    string `json:"operation"`
	MessageID    string `json:"message_id,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
	RFCMessageID string `json:"rfc_message_id,omitempty"`
	PageToken    string `json:"page_token,omitempty"`
	HistoryID    string `json:"history_id,omitempty"`
	MaxResults   int    `json:"max_results,omitempty"`
}
type gmailReadResult struct {
	Status int
	Body   []byte
}
type gmailReadOperation interface {
	Read(context.Context, gmailReadRequest) (gmailReadResult, error)
}

// gmailReadURL is an allowlist, not a general proxy: no caller-controlled URL,
// method, headers, search query, or provider write is accepted.
func gmailReadURL(in gmailReadRequest) (string, error) {
	if strings.TrimSpace(in.Owner) == "" || len(in.Owner) > 512 || strings.TrimSpace(in.Connection) == "" || len(in.Connection) > 128 || strings.TrimSpace(in.Binding) == "" || len(in.Binding) > 128 || len(in.PageToken) > 4096 || len(in.HistoryID) > 256 {
		return "", errMailRead
	}
	if in.Operation != "sent_lookup" && in.RFCMessageID != "" {
		return "", errMailRead
	}
	if in.Operation != "attachment" && in.AttachmentID != "" {
		return "", errMailRead
	}
	const base = "https://gmail.googleapis.com/gmail/v1/users/me"
	var path string
	q := url.Values{}
	switch in.Operation {
	case "profile":
		if in.MessageID != "" || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
			return "", errMailRead
		}
		path = "/profile"
	case "messages":
		if in.MessageID != "" || in.HistoryID != "" || in.MaxResults < 1 || in.MaxResults > 500 {
			return "", errMailRead
		}
		path = "/messages"
		q.Set("includeSpamTrash", "true")
		q.Set("maxResults", strconv.Itoa(in.MaxResults))
		if in.PageToken != "" {
			q.Set("pageToken", in.PageToken)
		}
	case "sent_lookup":
		if in.MessageID != "" || in.HistoryID != "" || !validRFCMessageID(in.RFCMessageID) || in.MaxResults < 1 || in.MaxResults > 100 {
			return "", errMailRead
		}
		path = "/messages"
		q.Set("q", "rfc822msgid:"+in.RFCMessageID)
		q.Set("labelIds", "SENT")
		q.Set("maxResults", strconv.Itoa(in.MaxResults))
		if in.PageToken != "" {
			q.Set("pageToken", in.PageToken)
		}
	case "message_raw":
		if !validGmailReadID(in.MessageID) || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
			return "", errMailRead
		}
		path = "/messages/" + in.MessageID
		q.Set("format", "raw")
	case "message":
		if !validGmailReadID(in.MessageID) || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
			return "", errMailRead
		}
		path = "/messages/" + in.MessageID
		q.Set("format", "full")
	case "attachment":
		if !validGmailReadID(in.MessageID) || !validGmailReadID(in.AttachmentID) || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
			return "", errMailRead
		}
		path = "/messages/" + in.MessageID + "/attachments/" + in.AttachmentID
	case "history":
		if in.MessageID != "" || strings.TrimSpace(in.HistoryID) == "" || in.MaxResults < 1 || in.MaxResults > 500 {
			return "", errMailRead
		}
		path = "/history"
		q.Set("startHistoryId", in.HistoryID)
		q.Set("maxResults", strconv.Itoa(in.MaxResults))
		if in.PageToken != "" {
			q.Set("pageToken", in.PageToken)
		}
	default:
		return "", errMailRead
	}
	if encoded := q.Encode(); encoded != "" {
		return base + path + "?" + encoded, nil
	}
	return base + path, nil
}

var rfcMessageIDPattern = regexp.MustCompile("^<[A-Za-z0-9.!#$%&'*+\\-/=?^_`{|}~]+@[A-Za-z0-9.-]+>$")

func validRFCMessageID(id string) bool { return len(id) <= 512 && rfcMessageIDPattern.MatchString(id) }

func validGmailReadID(id string) bool {
	if len(id) < 1 || len(id) > 256 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

type googleMailReadBroker struct {
	hub   *Hub
	oauth *googleOAuth
}

func (b googleMailReadBroker) current(ctx context.Context, in gmailReadRequest) (ConnectionRecord, error) {
	if b.hub == nil || b.hub.store == nil || b.hub.credentials == nil {
		return ConnectionRecord{}, errMailRead
	}
	b.hub.store.mu.Lock()
	record, err := b.hub.authorizedRecord(in.Owner, in.Connection)
	b.hub.store.mu.Unlock()
	if err != nil || !currentMailBinding(record, in.Owner, in.Connection, in.Binding) || record.CredentialAuthorityRef != googleCandidateCredential(in.Owner, record.GoogleCandidateID) || !validAttemptID(record.GoogleCandidateID) || !validProfileID(record.GoogleProfileID) {
		return ConnectionRecord{}, errMailRead
	}
	status, err := b.hub.credentials.Status(ctx, record.CredentialAuthorityRef, googleRefreshField)
	if err != nil || !status.Configured || status.ProviderState != "available" || status.Version != record.CredentialVersion {
		return ConnectionRecord{}, errMailRead
	}
	return record, nil
}
func sameMailReadRecord(a, b ConnectionRecord) bool {
	return a.Owner == b.Owner && a.ID == b.ID && a.MailBindingID == b.MailBindingID && a.CredentialAuthorityRef == b.CredentialAuthorityRef && a.CredentialVersion == b.CredentialVersion && a.GoogleProfileID == b.GoogleProfileID && a.AccountIdentity == b.AccountIdentity && a.AccountLabel == b.AccountLabel
}

// authorizedToken resolves a version-bound token inside Integration Hub and
// rechecks both binding and profile immediately before a provider operation.
func (b googleMailReadBroker) authorizedToken(ctx context.Context, in gmailReadRequest, requireSend bool) (ConnectionRecord, googleauth.Profile, string, error) {
	if b.oauth == nil || b.oauth.authority == nil || b.oauth.transport == nil || b.oauth.now == nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	record, err := b.current(ctx, in)
	if err != nil || (requireSend && !hasGmailSendScope(record)) {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	profiles := googleProfiles{store: b.hub.store, credentials: b.hub.credentials}
	profile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	authority, err := b.oauth.authority()
	if err != nil || authority == nil || authority.Availability() != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	vault := googleCredentials{authority: authority}
	refresh, err := vault.RefreshToken(ctx, in.Owner, record.GoogleCandidateID, record.CredentialAuthorityRef, record.CredentialVersion)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	secret := ""
	if profile.Kind == googleauth.WebClient {
		secret, err = vault.ClientSecret(ctx, profile)
		if err != nil {
			return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
		}
	}
	token, err := (googleauth.Refresher{Transport: b.oauth.transport, Now: b.oauth.now}).Refresh(ctx, profile, secret, refresh)
	refresh, secret = "", ""
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	current, err := b.current(ctx, in)
	if err != nil || !sameMailReadRecord(record, current) || (requireSend && !hasGmailSendScope(current)) {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	nowProfile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	if err != nil || nowProfile != profile {
		return ConnectionRecord{}, googleauth.Profile{}, "", errMailRead
	}
	return record, profile, token.AccessToken, nil
}
func hasGmailSendScope(record ConnectionRecord) bool {
	for _, s := range record.Scopes {
		if s.GetName() == "https://www.googleapis.com/auth/gmail.send" && s.GetGranted() {
			return true
		}
	}
	return false
}
func (b googleMailReadBroker) Read(ctx context.Context, in gmailReadRequest) (gmailReadResult, error) {
	target, err := gmailReadURL(in)
	if err != nil || b.oauth == nil || b.oauth.authority == nil || b.oauth.transport == nil || b.oauth.now == nil {
		return gmailReadResult{}, errMailRead
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	record, _, token, err := b.authorizedToken(ctx, in, false)
	if err != nil {
		return gmailReadResult{}, errMailRead
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return gmailReadResult{}, errMailRead
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := b.oauth.transport.RoundTrip(req)
	if err != nil || resp == nil {
		return gmailReadResult{}, errMailRead
	}
	if resp.Body == nil {
		return gmailReadResult{}, errMailRead
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && (in.Operation == "message" || in.Operation == "message_raw" || in.Operation == "history" || in.Operation == "attachment") {
		return gmailReadResult{Status: 404}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return gmailReadResult{}, errMailRead
	}
	limit := int64(1 << 20)
	if in.Operation == "message" || in.Operation == "message_raw" || in.Operation == "attachment" {
		limit = 32 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit || !json.Valid(data) {
		return gmailReadResult{}, errMailRead
	}
	current, err := b.current(ctx, in)
	if err != nil || !sameMailReadRecord(record, current) {
		return gmailReadResult{}, errMailRead
	}
	return gmailReadResult{Status: 200, Body: data}, nil
}
func gmailReadHandler(broker gmailReadOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", 405)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Subject != mailReadSubject || p.Source != identity.SourceScenarioAuthenticator || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
			http.Error(w, "verified Mail reader required", 403)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), mailReadScope); err != nil {
			http.Error(w, "mail read scope required", 403)
			return
		}
		var input gmailReadRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid request", 400)
			return
		}
		if _, err := gmailReadURL(input); err != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		if broker == nil {
			http.Error(w, "mail read unavailable", 503)
			return
		}
		result, err := broker.Read(r.Context(), input)
		if err != nil {
			http.Error(w, "mail read unavailable", 503)
			return
		}
		if result.Status == 404 {
			http.Error(w, "provider item unavailable", 404)
			return
		}
		if result.Status != 200 || !json.Valid(result.Body) {
			http.Error(w, "mail read unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(result.Body)
	})
}
