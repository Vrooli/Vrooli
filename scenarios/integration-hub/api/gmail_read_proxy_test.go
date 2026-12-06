package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

type readRoundTrip func(*http.Request) (*http.Response, error)

func (f readRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeReadBroker struct{ calls int }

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

func (b *fakeReadBroker) Read(_ context.Context, _ gmailReadRequest) (gmailReadResult, error) {
	b.calls++
	return gmailReadResult{Status: 200, Body: []byte(`{"messages":[]}`)}, nil
}
func TestGmailReadHandlerRequiresScopedServiceAndRejectsArbitraryTargets(t *testing.T) {
	broker := &fakeReadBroker{}
	h := gmailReadHandler(broker)
	p := identity.Principal{Kind: identity.ActorService, Subject: mailReadSubject, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{mailReadScope}}
	invoke := func(principal identity.Principal, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/internal/mail/read", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	good := `{"owner_subject":"owner","connection_id":"connection","binding_id":"binding","operation":"messages","max_results":5}`
	wrong := p
	wrong.Subject = "other"
	if w := invoke(wrong, good); w.Code != 403 {
		t.Fatalf("wrong service %d", w.Code)
	}
	wrong = p
	wrong.Scopes = nil
	if w := invoke(wrong, good); w.Code != 403 {
		t.Fatalf("missing scope %d", w.Code)
	}
	for _, body := range []string{`{"owner_subject":"owner","connection_id":"c","binding_id":"b","operation":"message","message_id":"../profile"}`, `{"owner_subject":"owner","connection_id":"c","binding_id":"b","operation":"send"}`, `{"owner_subject":"owner","connection_id":"c","binding_id":"b","operation":"profile","url":"https://evil.test"}`} {
		if w := invoke(p, body); w.Code != 400 {
			t.Fatalf("unsafe request %d", w.Code)
		}
	}
	if broker.calls != 0 {
		t.Fatalf("invalid calls reached broker %d", broker.calls)
	}
	w := invoke(p, good)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || broker.calls != 1 {
		t.Fatalf("valid %d calls %d", w.Code, broker.calls)
	}
}
func TestGmailReadBrokerRechecksBindingAndKeepsTokensInternal(t *testing.T) {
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
	if err = profiles.Put(owner, "profile", googleauth.DesktopClient, "client", "http://127.0.0.1:5555/callback"); err != nil {
		t.Fatal(err)
	}
	record := ConnectionRecord{ID: "connection", Owner: owner, ConnectorID: "gmail", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, MailBindingID: "binding", AccountIdentity: "google-sub", AccountLabel: "x@example.test", CredentialAuthorityRef: ref, CredentialVersion: version, GoogleCandidateID: id, GoogleProfileID: "profile", Scopes: []*commonv1.ConnectionScope{{Name: "https://www.googleapis.com/auth/gmail.readonly", Granted: true}}, Bindings: []*commonv1.ConnectionBinding{{ScenarioSlug: "vrooli-mail", Context: "mailbox"}}}
	store.mu.Lock()
	store.data.Connections[connectionStoreKey(owner, record.ID)] = record
	store.mu.Unlock()
	calls := 0
	revoke := false
	transport := readRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls%2 == 1 {
			if req.URL.Host != "oauth2.googleapis.com" {
				t.Fatalf("refresh host %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic-access","token_type":"Bearer","expires_in":3600}`))}, nil
		}
		if req.URL.Host != "gmail.googleapis.com" || req.Method != "GET" || req.Header.Get("Authorization") != "Bearer synthetic-access" {
			t.Fatalf("provider request %s", req.URL)
		}
		if revoke {
			store.mu.Lock()
			r := store.data.Connections[connectionStoreKey(owner, record.ID)]
			r.MailBindingID = "replaced"
			store.data.Connections[connectionStoreKey(owner, record.ID)] = r
			store.mu.Unlock()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"messages":[]}`))}, nil
	})
	oauth := &googleOAuth{authority: func() (*credentialauthority.Authority, error) { return authority, nil }, transport: transport, now: time.Now}
	broker := googleMailReadBroker{hub: NewHub(store, creds), oauth: oauth}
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
