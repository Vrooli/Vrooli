package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type fakeModifyBroker struct{ calls int }

func (f *fakeModifyBroker) Modify(_ context.Context, _ gmailModifyRequest) (gmailModifyReceipt, error) {
	f.calls++
	return gmailModifyReceipt{MessageID: "message", LabelIDs: []string{"INBOX"}}, nil
}
func TestGmailModifyHandlerRequiresSeparateScopedService(t *testing.T) {
	f := &fakeModifyBroker{}
	handler := gmailModifyHandler(f)
	p := identity.Principal{Kind: identity.ActorService, Subject: mailModifySubject, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{mailModifyScope}, ExpiresAt: time.Now().Add(time.Hour)}
	invoke := func(p identity.Principal, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/internal/mail/modify", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	body := `{"owner_subject":"owner","connection_id":"connection","binding_id":"binding","message_id":"message","action":"unarchive"}`
	reader := p
	reader.Subject = mailReadSubject
	reader.Scopes = []string{mailReadScope}
	if w := invoke(reader, body); w.Code != 403 {
		t.Fatalf("reader: %d", w.Code)
	}
	wrong := p
	wrong.Scopes = nil
	if w := invoke(wrong, body); w.Code != 403 {
		t.Fatalf("missing scope: %d", w.Code)
	}
	if w := invoke(p, `{"owner_subject":"owner","connection_id":"connection","binding_id":"binding","message_id":"message","action":"unarchive","url":"https://evil.test"}`); w.Code != 400 {
		t.Fatalf("arbitrary target: %d", w.Code)
	}
	if f.calls != 0 {
		t.Fatal("invalid request reached modify broker")
	}
	w := invoke(p, body)
	if w.Code != 200 || f.calls != 1 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "message") {
		t.Fatalf("valid: %d calls=%d", w.Code, f.calls)
	}
}

func TestGmailModifyBrokerRequiresScopeAndChecksRevocation(t *testing.T) {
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
	refreshes, modifications := 0, 0
	fail := false
	revokeOnRefresh := false
	transport := readRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "oauth2.googleapis.com" {
			refreshes++
			if revokeOnRefresh {
				store.mu.Lock()
				r := store.data.Connections[connectionStoreKey(owner, record.ID)]
				r.Scopes = r.Scopes[:1]
				store.data.Connections[connectionStoreKey(owner, record.ID)] = r
				store.mu.Unlock()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic-access","token_type":"Bearer","expires_in":3600}`))}, nil
		}
		modifications++
		if req.URL.String() != gmailModifyURL+"message/modify" || req.Method != "POST" || req.Header.Get("Authorization") != "Bearer synthetic-access" {
			t.Fatalf("provider request %s %s", req.Method, req.URL)
		}
		var payload struct {
			Add []string `json:"addLabelIds"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || len(payload.Add) != 1 || payload.Add[0] != "INBOX" {
			t.Fatalf("payload %+v %v", payload, err)
		}
		if fail {
			return nil, errors.New("synthetic lost response")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"message","labelIds":["INBOX"]}`))}, nil
	})
	oauth := &googleOAuth{authority: func() (*credentialauthority.Authority, error) { return authority, nil }, transport: transport, now: time.Now}
	broker := googleMailModifyBroker{googleMailReadBroker{hub: NewHub(store, creds), oauth: oauth}}
	input := gmailModifyRequest{Owner: owner, Connection: record.ID, Binding: "binding", MessageID: "message", Action: "unarchive"}
	if _, err = broker.Modify(context.Background(), input); err == nil || refreshes != 0 || modifications != 0 {
		t.Fatal("read scope implied modify")
	}
	addScope := func() {
		store.mu.Lock()
		r := store.data.Connections[connectionStoreKey(owner, record.ID)]
		r.Scopes = append(r.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.modify", Granted: true})
		store.data.Connections[connectionStoreKey(owner, record.ID)] = r
		store.mu.Unlock()
	}
	addScope()
	revokeOnRefresh = true
	if _, err = broker.Modify(context.Background(), input); err == nil || modifications != 0 {
		t.Fatal("revoked scope reached provider")
	}
	revokeOnRefresh = false
	addScope()
	receipt, err := broker.Modify(context.Background(), input)
	if err != nil || receipt.MessageID != "message" || modifications != 1 {
		t.Fatalf("receipt %+v %v modifications=%d", receipt, err, modifications)
	}
	fail = true
	if _, err = broker.Modify(context.Background(), input); err == nil || modifications != 2 {
		t.Fatalf("uncertain modification retried or accepted: %v modifications=%d", err, modifications)
	}
}

func TestMailActionsReflectReversibleChanges(t *testing.T) {
	for _, tc := range []struct {
		action             string
		accepted, rejected []string
	}{
		{"archive", []string{"STARRED"}, []string{"INBOX"}},
		{"unarchive", []string{"INBOX"}, []string{"STARRED"}},
		{"mark_read", []string{"INBOX"}, []string{"UNREAD"}},
		{"mark_unread", []string{"UNREAD"}, []string{"INBOX"}},
		{"star", []string{"STARRED"}, []string{"INBOX"}},
		{"unstar", []string{"INBOX"}, []string{"STARRED"}},
	} {
		if !validMailAction(tc.action) || !actionReflected(tc.action, tc.accepted) || actionReflected(tc.action, tc.rejected) || actionReflected(tc.action, nil) {
			t.Fatalf("incorrect action %s", tc.action)
		}
	}
	for _, action := range []string{"", "trash", "delete", "label", "INBOX"} {
		if validMailAction(action) {
			t.Fatalf("unexpected action %q", action)
		}
	}
}
