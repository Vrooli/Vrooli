package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"

	"github.com/vrooli/api-core/identity"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type readCredFixture struct{ ref, version string }

func (c readCredFixture) Provision(context.Context, CredentialProvisionRequest) error { return nil }
func (c readCredFixture) Delete(context.Context, string, string) error                { return nil }
func (c readCredFixture) Status(_ context.Context, ref, field string) (CredentialStatus, error) {
	if ref != c.ref || field != googleRefreshField {
		return CredentialStatus{}, nil
	}
	return CredentialStatus{Configured: true, ProviderState: "available", Version: c.version}, nil
}

type mailHandlerBroker struct{ calls int }

func TestGmailAttachmentReadURLIsFixedAndRejectsUnsafeParameters(t *testing.T) {
	in := gmailReadRequest{Owner: "owner", Connection: "connection", Binding: "binding", Operation: "attachment", MessageID: "message", AttachmentID: "part_123"}
	got, err := gmailReadURL(in)
	if err != nil || got != "https://gmail.googleapis.com/gmail/v1/users/me/messages/message/attachments/part_123" {
		t.Fatalf("url %q %v", got, err)
	}
	for _, id := range []string{"../profile", "a/b", "", "a?alt=media"} {
		bad := in
		bad.AttachmentID = id
		if _, err = gmailReadURL(bad); err == nil {
			t.Fatalf("unsafe attachment id %q", id)
		}
	}
	in.Operation = "profile"
	if _, err = gmailReadURL(in); err == nil {
		t.Fatal("unexpected attachment parameter accepted")
	}
}

func (b *mailHandlerBroker) Read(context.Context, gmailReadRequest) (gmailReadResult, error) {
	b.calls++
	return gmailReadResult{Status: 200, Body: []byte(`{"messages":[]}`)}, nil
}

func (b *mailHandlerBroker) Send(context.Context, gmailSendRequest) (gmailSendReceipt, error) {
	b.calls++
	return gmailSendReceipt{MessageID: "message", ThreadID: "thread"}, nil
}

func (b *mailHandlerBroker) Modify(context.Context, gmailModifyRequest) (gmailModifyReceipt, error) {
	b.calls++
	return gmailModifyReceipt{MessageID: "message", LabelIDs: []string{"INBOX"}}, nil
}

func TestGmailHandlersRequireSeparateScopedServices(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-005]
	const binding = `"owner_subject":"owner","connection_id":"connection","binding_id":"binding"`
	broker := &mailHandlerBroker{}
	for _, tc := range []struct {
		name, subject, scope, scopeError, fields, response string
		handler                                            http.Handler
		invalidFields                                      []string
	}{
		{
			"read", mailReadSubject, mailReadScope, "mail read scope required", `"operation":"messages","max_results":5`, `"messages"`, gmailReadHandler(broker),
			[]string{`"operation":"message","message_id":"../profile"`, `"operation":"send"`},
		},
		{"send", mailSendSubject, mailSendScope, "mail send scope required", `"raw":"c3ludGhldGlj"`, "message", gmailSendHandler(broker), nil},
		{"modify", mailModifySubject, mailModifyScope, "mail modification scope required", `"message_id":"message","action":"unarchive"`, "message", gmailModifyHandler(broker), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker.calls = 0
			p := identity.Principal{
				Kind: identity.ActorService, Subject: tc.subject,
				Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{tc.scope},
			}
			wrong := p
			wrong.Subject = "other"
			if tc.name != "read" {
				p.ExpiresAt = time.Now().Add(time.Hour)
				wrong = p
				wrong.Subject, wrong.Scopes = mailReadSubject, []string{mailReadScope}
			}
			unscoped := p
			unscoped.Scopes = nil
			invoke := func(principal identity.Principal, fields string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/internal/mail/"+tc.name, strings.NewReader("{"+binding+","+fields+"}"))
				w := httptest.NewRecorder()
				tc.handler.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), principal)))
				return w
			}
			for i, principal := range []identity.Principal{wrong, unscoped} {
				if w := invoke(principal, tc.fields); w.Code != http.StatusForbidden {
					t.Errorf("principal %q with scopes %v returned %d", principal.Subject, principal.Scopes, w.Code)
				} else if i == 1 && strings.TrimSpace(w.Body.String()) != tc.scopeError {
					t.Errorf("scope denial body %q, want %q", strings.TrimSpace(w.Body.String()), tc.scopeError)
				}
			}
			for _, fields := range append(tc.invalidFields, tc.fields+`,"url":"https://evil.test"`) {
				if w := invoke(p, fields); w.Code != http.StatusBadRequest {
					t.Errorf("invalid parameters %s returned %d", fields, w.Code)
				}
			}
			if broker.calls != 0 {
				t.Fatalf("invalid requests reached broker %d times", broker.calls)
			}
			w := invoke(p, tc.fields)
			if w.Code != http.StatusOK || broker.calls != 1 || w.Header().Get("Cache-Control") != "no-store" ||
				!strings.Contains(w.Body.String(), tc.response) {
				t.Fatalf("valid request returned %d with %s, broker calls %d", w.Code, w.Body, broker.calls)
			}
		})
	}
}

func newGmailBrokerFixture(t *testing.T) (*Store, ConnectionRecord, func(http.RoundTripper) googleMailReadBroker) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	owner, id := "owner", strings.Repeat("x", 43)
	ref := googleCandidateCredential(owner, id)
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "vault"), "a synthetic sufficiently long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	key, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(key, googleRefreshField, "synthetic-refresh"); err != nil {
		t.Fatal(err)
	}
	version := authority.Status(key, googleRefreshField).Version
	creds := readCredFixture{ref: ref, version: version}
	profiles := googleProfiles{store: store, credentials: creds}
	if err = profiles.Put(t.Context(), owner, "profile", googleauth.DesktopClient, "client", "http://127.0.0.1:5555/callback"); err != nil {
		t.Fatal(err)
	}
	record := ConnectionRecord{ID: "connection", Owner: owner, ConnectorID: "gmail", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, MailBindingID: "binding", AccountIdentity: "google-sub", AccountLabel: "x@example.test", CredentialAuthorityRef: ref, CredentialVersion: version, GoogleCandidateID: id, GoogleProfileID: "profile", Scopes: []*commonv1.ConnectionScope{{Name: "https://www.googleapis.com/auth/gmail.readonly", Granted: true}}, Bindings: []*commonv1.ConnectionBinding{{ScenarioSlug: "vrooli-mail", Context: "mailbox"}}}
	store.mu.Lock()
	store.data.Connections[connectionStoreKey(owner, record.ID)] = record
	store.mu.Unlock()
	hub := NewHub(store, creds)
	return store, record, func(transport http.RoundTripper) googleMailReadBroker {
		return googleMailReadBroker{
			hub: hub,
			oauth: &googleOAuth{
				authority: func() (*credentialauthority.Authority, error) { return authority, nil },
				transport: transport, now: time.Now,
			},
		}
	}
}

func assertGmailFixtureHeaders(t *testing.T, req *http.Request, contentType string) {
	t.Helper()
	if req.Header.Get("Authorization") != "Bearer synthetic-access" ||
		req.Header.Get("Accept") != "application/json" || req.Header.Get("Content-Type") != contentType {
		t.Fatal("unexpected Gmail provider request headers")
	}
}

func TestGmailReadBrokerRechecksBindingAndKeepsTokensInternal(t *testing.T) {
	store, record, newBroker := newGmailBrokerFixture(t)
	owner := record.Owner
	calls := 0
	revoke := false
	transport := testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls%2 == 1 {
			if req.URL.Host != "oauth2.googleapis.com" {
				t.Fatalf("refresh host %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic-access","token_type":"Bearer","expires_in":3600}`))}, nil
		}
		if req.URL.Host != "gmail.googleapis.com" || req.Method != "GET" {
			t.Fatalf("provider request %s", req.URL)
		}
		assertGmailFixtureHeaders(t, req, "")
		if revoke {
			store.mu.Lock()
			r := store.data.Connections[connectionStoreKey(owner, record.ID)]
			r.MailBindingID = "replaced"
			store.data.Connections[connectionStoreKey(owner, record.ID)] = r
			store.mu.Unlock()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"messages":[]}`))}, nil
	})
	broker := newBroker(transport)
	in := gmailReadRequest{Owner: owner, Connection: record.ID, Binding: "binding", Operation: "messages", MaxResults: 5}
	result, err := broker.Read(context.Background(), in)
	if err != nil || result.Status != 200 || strings.Contains(string(result.Body), "synthetic-access") || !json.Valid(result.Body) {
		t.Fatalf("result %d %v", result.Status, err)
	}
	revoke = true
	result, err = broker.Read(context.Background(), in)
	if err == nil || len(result.Body) != 0 {
		t.Fatalf("revoked response leaked: %+v %v", result, err)
	}
	before := calls
	if _, err = broker.Read(context.Background(), in); err == nil || calls != before {
		t.Fatalf("stale binding used provider: %v calls %d", err, calls-before)
	}
}

func TestSentRecoveryURLsAreTypedAndCannotInjectSearch(t *testing.T) {
	base := gmailReadRequest{Owner: "owner", Connection: "connection", Binding: "binding", Operation: "sent_lookup", RFCMessageID: "<unique@example.test>", MaxResults: 10, PageToken: "next"}
	target, err := gmailReadURL(base)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "gmail.googleapis.com" || u.Path != "/gmail/v1/users/me/messages" || u.Query().Get("q") != "rfc822msgid:<unique@example.test>" || u.Query().Get("labelIds") != "SENT" || u.Query().Get("pageToken") != "next" {
		t.Fatalf("target %s", target)
	}
	for _, id := range []string{"<x@example.test> OR in:inbox", "<x@example.test>\n", "", "../x"} {
		bad := base
		bad.RFCMessageID = id
		if _, err = gmailReadURL(bad); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	raw := gmailReadRequest{Owner: "owner", Connection: "connection", Binding: "binding", Operation: "message_raw", MessageID: "msg_1"}
	target, err = gmailReadURL(raw)
	if err != nil || !strings.Contains(target, "/messages/msg_1?format=raw") {
		t.Fatalf("raw %q %v", target, err)
	}
	raw.MessageID = "../other"
	if _, err = gmailReadURL(raw); err == nil {
		t.Fatal("path traversal accepted")
	}
}

type trackedMailBody struct {
	io.Reader
	closed bool
}

func (body *trackedMailBody) Close() error {
	body.closed = true
	return nil
}

func TestGmailResponseBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, payload, want string
		status              int
		transportError      error
		wantError           bool
	}{
		{"at limit", "abcd", "abcd", http.StatusOK, nil, false},
		{"over limit", "abcde", "", http.StatusOK, nil, true},
		{"provider error body", "private details", "", http.StatusNotFound, nil, false},
		{"connection lost", "partial", "", http.StatusOK, errors.New("fixture transport failed"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &trackedMailBody{Reader: strings.NewReader(tc.payload)}
			calls := 0
			transport := testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Body: body}, tc.transportError
			})
			result, err := readGmailResponse(transport, httptest.NewRequest(http.MethodGet, "/fixture", nil), 4)
			if (err != nil) != tc.wantError || calls != 1 || !body.closed || string(result.Body) != tc.want ||
				(!tc.wantError && result.Status != tc.status) {
				t.Fatalf("response = %+v, error = %v, calls = %d, closed = %t", result, err, calls, body.closed)
			}
		})
	}
}

// A refused Google refresh must tell an operator why, without leaking the
// refresh token, the client secret, or provider description text.
func TestGmailReadFailureNamesTheStageWithoutLeakingCredentials(t *testing.T) {
	_, record, newBroker := newGmailBrokerFixture(t)
	transport := testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))}, nil
	})
	broker := newBroker(transport)
	_, err := broker.Read(t.Context(), gmailReadRequest{Owner: record.Owner, Connection: record.ID, Binding: record.MailBindingID, Operation: "messages", MaxResults: 5})
	if !errors.Is(err, errMailRead) {
		t.Fatalf("read error = %v", err)
	}
	stage, reason := mailReadDiagnosis(err)
	if stage != "token_refresh" || !strings.Contains(reason, "invalid_grant") || !strings.Contains(reason, "400") {
		t.Fatalf("diagnosis = %q / %q", stage, reason)
	}
	if strings.Contains(err.Error(), "synthetic-refresh") || strings.Contains(err.Error(), "expired or revoked") {
		t.Fatalf("diagnosis leaked provider text or credentials: %v", err)
	}
}

func TestMailReadDiagnosisDefaultsForUnknownErrors(t *testing.T) {
	stage, reason := mailReadDiagnosis(errors.New("something else"))
	if stage != "unknown" || reason != errMailRead.Error() {
		t.Fatalf("diagnosis = %q / %q", stage, reason)
	}
}
