package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

const (
	mailReadSubject = "vrooli-mail-gmail-reader"
	mailReadScope   = "integration-hub:mail.read"
)

var errMailRead = errors.New("mail read unavailable")

// mailReadFailure records which stage of a read failed and a credential-free
// reason. The handler logs it; callers still receive the same 503 as before.
type mailReadFailure struct {
	stage  string
	reason string
}

func (e *mailReadFailure) Error() string {
	return errMailRead.Error() + " at " + e.stage + ": " + e.reason
}

func (e *mailReadFailure) Unwrap() error { return errMailRead }

func mailReadStage(stage, reason string) error { return &mailReadFailure{stage: stage, reason: reason} }

// mailReadDiagnosis renders a failure for logs without ever including a token,
// refresh token, client secret, or provider body.
func mailReadDiagnosis(err error) (string, string) {
	var failure *mailReadFailure
	if errors.As(err, &failure) {
		return failure.stage, failure.reason
	}
	return "unknown", errMailRead.Error()
}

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
	if !validMailBindingInput(in.Owner, in.Connection, in.Binding, true) || len(in.PageToken) > 4096 || len(in.HistoryID) > 256 {
		return "", errMailRead
	}
	if !validGmailReadOptionalIDs(in) {
		return "", errMailRead
	}
	const base = "https://gmail.googleapis.com/gmail/v1/users/me"
	path, query, err := gmailReadTarget(in)
	if err != nil {
		return "", err
	}
	if encoded := query.Encode(); encoded != "" {
		return base + path + "?" + encoded, nil
	}
	return base + path, nil
}

func validGmailReadOptionalIDs(in gmailReadRequest) bool {
	if in.Operation != "sent_lookup" && in.RFCMessageID != "" {
		return false
	}
	return in.Operation == "attachment" || in.AttachmentID == ""
}

func gmailReadTarget(in gmailReadRequest) (string, url.Values, error) {
	switch in.Operation {
	case "profile":
		return gmailProfileTarget(in)
	case "messages":
		return gmailMessagesTarget(in)
	case "sent_lookup":
		return gmailSentTarget(in)
	case "message_raw":
		return gmailMessageTarget(in, "raw")
	case "message":
		return gmailMessageTarget(in, "full")
	case "attachment":
		return gmailAttachmentTarget(in)
	case "history":
		return gmailHistoryTarget(in)
	default:
		return "", nil, errMailRead
	}
}

func gmailProfileTarget(in gmailReadRequest) (string, url.Values, error) {
	if in.MessageID != "" || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
		return "", nil, errMailRead
	}
	return "/profile", url.Values{}, nil
}

func gmailMessagesTarget(in gmailReadRequest) (string, url.Values, error) {
	if in.MessageID != "" || in.HistoryID != "" || in.MaxResults < 1 || in.MaxResults > 500 {
		return "", nil, errMailRead
	}
	query := url.Values{"includeSpamTrash": {"true"}, "maxResults": {strconv.Itoa(in.MaxResults)}}
	addPageToken(query, in.PageToken)
	return "/messages", query, nil
}

func gmailSentTarget(in gmailReadRequest) (string, url.Values, error) {
	if in.MessageID != "" || in.HistoryID != "" || !validRFCMessageID(in.RFCMessageID) || in.MaxResults < 1 || in.MaxResults > 100 {
		return "", nil, errMailRead
	}
	query := url.Values{"q": {"rfc822msgid:" + in.RFCMessageID}, "labelIds": {"SENT"}, "maxResults": {strconv.Itoa(in.MaxResults)}}
	addPageToken(query, in.PageToken)
	return "/messages", query, nil
}

func gmailMessageTarget(in gmailReadRequest, format string) (string, url.Values, error) {
	if !validGmailReadID(in.MessageID) || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
		return "", nil, errMailRead
	}
	return "/messages/" + in.MessageID, url.Values{"format": {format}}, nil
}

func gmailAttachmentTarget(in gmailReadRequest) (string, url.Values, error) {
	if !validGmailReadID(in.MessageID) || !validGmailReadID(in.AttachmentID) || in.PageToken != "" || in.HistoryID != "" || in.MaxResults != 0 {
		return "", nil, errMailRead
	}
	return "/messages/" + in.MessageID + "/attachments/" + in.AttachmentID, url.Values{}, nil
}

func gmailHistoryTarget(in gmailReadRequest) (string, url.Values, error) {
	if in.MessageID != "" || strings.TrimSpace(in.HistoryID) == "" || in.MaxResults < 1 || in.MaxResults > 500 {
		return "", nil, errMailRead
	}
	query := url.Values{"startHistoryId": {in.HistoryID}, "maxResults": {strconv.Itoa(in.MaxResults)}}
	addPageToken(query, in.PageToken)
	return "/history", query, nil
}

func addPageToken(query url.Values, token string) {
	if token != "" {
		query.Set("pageToken", token)
	}
}

var (
	rfcMessageIDPattern = regexp.MustCompile("^<[A-Za-z0-9.!#$%&'*+\\-/=?^_`{|}~]+@[A-Za-z0-9.-]+>$")
	gmailReadIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

func validRFCMessageID(id string) bool { return len(id) <= 512 && rfcMessageIDPattern.MatchString(id) }

func validGmailReadID(id string) bool {
	return gmailReadIDPattern.MatchString(id)
}

type googleMailReadBroker struct {
	hub   *Hub
	oauth *googleOAuth
}

func (b googleMailReadBroker) current(ctx context.Context, in gmailReadRequest) (ConnectionRecord, error) {
	record, err := b.hub.loadCurrentMailBinding(ctx, in.Owner, in.Connection, in.Binding)
	if err != nil {
		return ConnectionRecord{}, mailReadStage("binding_resolve", "current mail binding unavailable")
	}
	return record, nil
}

func sameMailReadRecord(a, b ConnectionRecord) bool {
	return a.Owner == b.Owner && a.ID == b.ID && a.MailBindingID == b.MailBindingID && a.CredentialAuthorityRef == b.CredentialAuthorityRef && a.CredentialVersion == b.CredentialVersion && a.GoogleProfileID == b.GoogleProfileID && a.AccountIdentity == b.AccountIdentity && a.AccountLabel == b.AccountLabel
}

// authorizedToken resolves a version-bound token inside Integration Hub and
// rechecks both binding and profile immediately before a provider operation.
func (b googleMailReadBroker) authorizedToken(ctx context.Context, in gmailReadRequest, requiredScope func(ConnectionRecord) bool) (ConnectionRecord, googleauth.Profile, string, error) {
	if !b.readReady() {
		return ConnectionRecord{}, googleauth.Profile{}, "", mailReadStage("broker_ready", "Google authorization is not configured")
	}
	record, profile, err := b.resolveReadProfile(ctx, in, requiredScope)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", err
	}
	token, err := b.refreshReadAccessToken(ctx, in.Owner, record, profile)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, "", err
	}
	if !b.providerBindingCurrent(ctx, in, record, profile, requiredScope) {
		return ConnectionRecord{}, googleauth.Profile{}, "", mailReadStage("binding_recheck", "binding or profile changed during the read")
	}
	return record, profile, token, nil
}

func (b googleMailReadBroker) resolveReadProfile(ctx context.Context, in gmailReadRequest, requiredScope func(ConnectionRecord) bool) (ConnectionRecord, googleauth.Profile, error) {
	record, err := b.current(ctx, in)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, err
	}
	if requiredScope != nil && !requiredScope(record) {
		return ConnectionRecord{}, googleauth.Profile{}, mailReadStage("scope", "connection lacks the required grant scope")
	}
	profiles := googleProfiles{store: b.hub.store, credentials: b.hub.credentials}
	profile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	if err != nil {
		return ConnectionRecord{}, googleauth.Profile{}, mailReadStage("profile_resolve", "Google client profile unavailable")
	}
	return record, profile, nil
}

func (b googleMailReadBroker) refreshReadAccessToken(ctx context.Context, owner string, record ConnectionRecord, profile googleauth.Profile) (string, error) {
	authority, err := b.oauth.authority()
	if err != nil || authority == nil {
		return "", mailReadStage("authority_open", "credential authority unavailable")
	}
	if err := authority.Availability(); err != nil {
		return "", mailReadStage("authority_available", "credential authority is locked or unavailable")
	}
	vault := googleCredentials{authority: authority}
	refresh, err := vault.RefreshToken(ctx, owner, record.GoogleCandidateID, record.CredentialAuthorityRef, record.CredentialVersion)
	if err != nil {
		return "", mailReadStage("refresh_token_resolve", "stored Google refresh token is unavailable at its recorded version")
	}
	secret := ""
	if profile.Kind == googleauth.WebClient {
		secret, err = vault.ClientSecret(ctx, profile)
		if err != nil {
			return "", mailReadStage("client_secret_resolve", "stored Google client secret is unavailable at its recorded version")
		}
	}
	token, err := (googleauth.Refresher{Transport: b.oauth.transport, Now: b.oauth.now}).Refresh(ctx, profile, secret, refresh)
	if err != nil {
		var failure *googleauth.RefreshFailure
		if errors.As(err, &failure) {
			return "", mailReadStage("token_refresh", fmt.Sprintf("Google refused the refresh: status %d code %q", failure.Status, failure.Code))
		}
		return "", mailReadStage("token_refresh", "Google token refresh request failed")
	}
	return token.AccessToken, nil
}

// providerBindingCurrent checks the binding and profile observed when the
// token was requested, including the scope of the intended operation.
func (b googleMailReadBroker) providerBindingCurrent(ctx context.Context, in gmailReadRequest, record ConnectionRecord, profile googleauth.Profile, requiredScope func(ConnectionRecord) bool) bool {
	current, err := b.current(ctx, in)
	if err != nil || !sameMailReadRecord(record, current) || (requiredScope != nil && !requiredScope(current)) {
		return false
	}
	profiles := googleProfiles{store: b.hub.store, credentials: b.hub.credentials}
	currentProfile, err := profiles.ResolveProfile(ctx, in.Owner, record.GoogleProfileID)
	return err == nil && currentProfile == profile
}

func hasGmailSendScope(record ConnectionRecord) bool {
	return hasGrantedScope(record, "https://www.googleapis.com/auth/gmail.send")
}

func (b googleMailReadBroker) Read(ctx context.Context, in gmailReadRequest) (gmailReadResult, error) {
	target, err := gmailReadURL(in)
	if err != nil {
		return gmailReadResult{}, err
	}
	if !b.readReady() {
		return gmailReadResult{}, mailReadStage("broker_ready", "Google authorization is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	record, _, token, err := b.authorizedToken(ctx, in, nil)
	if err != nil {
		return gmailReadResult{}, err
	}
	response, err := b.fetchGmailRead(ctx, in, target, token)
	if err != nil {
		return gmailReadResult{}, err
	}
	if err := b.validateGmailRead(ctx, in, record, response); err != nil {
		return gmailReadResult{}, err
	}
	return response, nil
}

func (b googleMailReadBroker) fetchGmailRead(ctx context.Context, in gmailReadRequest, target, token string) (gmailReadResult, error) {
	req, err := newGmailRequest(ctx, http.MethodGet, target, token, nil)
	if err != nil {
		return gmailReadResult{}, mailReadStage("provider_request", "could not build the Gmail request")
	}
	response, err := readGmailResponse(b.oauth.transport, req, gmailReadResponseLimit(in.Operation))
	if err != nil {
		return gmailReadResult{}, err
	}
	return response, nil
}

func (b googleMailReadBroker) validateGmailRead(ctx context.Context, in gmailReadRequest, record ConnectionRecord, response gmailReadResult) error {
	if response.Status == http.StatusNotFound && gmailReadNotFoundAllowed(in.Operation) {
		return nil
	}
	if response.Status != http.StatusOK || !json.Valid(response.Body) {
		return mailReadStage("provider_status", fmt.Sprintf("Gmail returned status %d with an unusable body", response.Status))
	}
	current, err := b.current(ctx, in)
	if err != nil {
		return err
	}
	if !sameMailReadRecord(record, current) {
		return mailReadStage("binding_recheck", "binding changed during the read")
	}
	return nil
}

func (b googleMailReadBroker) readReady() bool {
	return b.oauth != nil && b.oauth.authority != nil && b.oauth.transport != nil && b.oauth.now != nil
}

func gmailReadResponseLimit(operation string) int64 {
	if operation == "message" || operation == "message_raw" || operation == "attachment" {
		return 32 << 20
	}
	return 1 << 20
}

func gmailReadNotFoundAllowed(operation string) bool {
	switch operation {
	case "message", "message_raw", "history", "attachment":
		return true
	default:
		return false
	}
}

func newGmailRequest(ctx context.Context, method, target, token string, payload []byte) (*http.Request, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// readGmailResponse consumes a single provider response. Only a successful
// response body can leave the transport boundary.
func readGmailResponse(transport http.RoundTripper, req *http.Request, limit int64) (gmailReadResult, error) {
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil || resp == nil || resp.Body == nil {
		return gmailReadResult{}, mailReadStage("provider_transport", "Gmail request failed at the transport")
	}
	if resp.StatusCode != http.StatusOK {
		return gmailReadResult{Status: resp.StatusCode}, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return gmailReadResult{}, mailReadStage("provider_body", "Gmail response body could not be read within the limit")
	}
	return gmailReadResult{Status: resp.StatusCode, Body: data}, nil
}

func gmailReadHandler(broker gmailReadOperation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input gmailReadRequest
		if !authorizeGmailOperation(w, r, mailReadSubject, mailReadScope, "verified Mail reader required", "mail read scope required", 16<<10, &input) {
			return
		}
		if _, err := gmailReadURL(input); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if broker == nil {
			http.Error(w, "mail read unavailable", http.StatusServiceUnavailable)
			return
		}
		result, err := broker.Read(r.Context(), input)
		if err != nil {
			stage, reason := mailReadDiagnosis(err)
			slog.Warn("mail read failed", "stage", stage, "reason", reason, "connection", input.Connection, "operation", input.Operation)
			http.Error(w, "mail read unavailable", http.StatusServiceUnavailable)
			return
		}
		if result.Status == http.StatusNotFound {
			http.Error(w, "provider item unavailable", http.StatusNotFound)
			return
		}
		if result.Status != http.StatusOK || !json.Valid(result.Body) {
			http.Error(w, "mail read unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(result.Body)
	})
}
