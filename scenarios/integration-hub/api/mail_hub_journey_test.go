package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"

	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestMailHubSyntheticJourney(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-005]
	if os.Getenv("VROOLI_RUN_MAIL_HUB_JOURNEY") != "1" {
		t.Skip("run make test-hub-journey from Vrooli Mail")
	}
	store, record, factory := newGmailBrokerFixture(t)
	store.mu.Lock()
	record.Scopes = append(record.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.send", Granted: true})
	record.Scopes = append(record.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.modify", Granted: true})
	store.data.Connections[connectionStoreKey(record.Owner, record.ID)] = record
	store.mu.Unlock()
	var sends, profiles, searches, rawReads, modifications, requests atomic.Int32
	var sentMu sync.Mutex
	var sentRaw, sentMessageID string
	jsonResponse := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	broker := factory(testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "oauth2.googleapis.com" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic-access","token_type":"Bearer","expires_in":3600}`))}, nil
		}
		if req.Method == http.MethodGet {
			if req.URL.Scheme != "https" || req.URL.Host != "gmail.googleapis.com" || req.Header.Get("Authorization") != "Bearer synthetic-access" {
				t.Errorf("unexpected synthetic Gmail read: %s %s", req.Method, req.URL)
				return nil, errors.New("bad fixture request")
			}
			sentMu.Lock()
			defer sentMu.Unlock()
			switch req.URL.Path {
			case "/gmail/v1/users/me/profile":
				profiles.Add(1)
				return jsonResponse(`{"emailAddress":"mail@example.test","messagesTotal":1,"threadsTotal":1,"historyId":"cursor"}`)
			case "/gmail/v1/users/me/messages":
				searches.Add(1)
				want := url.Values{"q": {"rfc822msgid:" + sentMessageID}, "labelIds": {"SENT"}, "maxResults": {"100"}}
				if sentMessageID != "" && req.URL.Query().Encode() == want.Encode() {
					return jsonResponse(`{"messages":[{"id":"message","threadId":"thread"}]}`)
				}
			case "/gmail/v1/users/me/messages/message":
				rawReads.Add(1)
				if sentRaw != "" && req.URL.RawQuery == "format=raw" {
					data, err := json.Marshal(map[string]any{"id": "message", "threadId": "thread", "labelIds": []string{"SENT"}, "raw": sentRaw})
					if err != nil {
						return nil, err
					}
					return jsonResponse(string(data))
				}
			}
			t.Errorf("unexpected synthetic Gmail read: %s", req.URL)
			return nil, errors.New("bad fixture request")
		}
		if strings.HasSuffix(req.URL.Path, "/modify") {
			modifications.Add(1)
			var body struct {
				Add    []string `json:"addLabelIds"`
				Remove []string `json:"removeLabelIds"`
			}
			if req.URL.String() != gmailModifyURL+"message/modify" || req.Header.Get("Authorization") != "Bearer synthetic-access" || json.NewDecoder(req.Body).Decode(&body) != nil || len(body.Add) != 1 || body.Add[0] != "INBOX" {
				t.Errorf("unexpected synthetic Gmail modify: %s %s %+v", req.Method, req.URL, body)
				return nil, errors.New("bad fixture request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"message","labelIds":["INBOX"]}`))}, nil
		}
		var body struct {
			Raw      string
			ThreadID string
		}
		if req.URL.String() != gmailSendURL || req.Method != "POST" ||
			req.Header.Get("Authorization") != "Bearer synthetic-access" ||
			json.NewDecoder(req.Body).Decode(&body) != nil || body.ThreadID != "thread" {
			t.Errorf("unexpected synthetic Gmail request: %s %s %+v", req.Method, req.URL, body)
			return nil, errors.New("bad fixture request")
		}
		if sends.Add(1) != 1 {
			t.Error("duplicate provider submission")
			return nil, errors.New("unexpected duplicate submission")
		}
		raw, err := base64.RawURLEncoding.DecodeString(body.Raw)
		if err != nil {
			return nil, err
		}
		message, err := mail.ReadMessage(strings.NewReader(string(raw)))
		if err != nil {
			return nil, err
		}
		id := message.Header.Get("Message-ID")
		if id == "" {
			t.Error("reviewed submission lacked a Message-ID")
			return nil, errors.New("missing Message-ID")
		}
		sentMu.Lock()
		sentRaw, sentMessageID = body.Raw, id
		sentMu.Unlock()
		return nil, errors.New("synthetic lost response after accepting the message")
	}))
	handler := gmailSendHandler(googleMailSendBroker{googleMailReadBroker: broker})
	mux := http.NewServeMux()
	register := func(path, subject, scope string, handler http.Handler) {
		mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer synthetic-hub-token" {
				http.Error(w, "fixture token required", 401)
				return
			}
			p := identity.Principal{Kind: identity.ActorService, Subject: subject, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{scope}, ExpiresAt: time.Now().Add(time.Hour)}
			if requests.Add(1) == 6 && path == "/api/v1/internal/mail/send" {
				store.mu.Lock()
				key := connectionStoreKey(record.Owner, record.ID)
				current := store.data.Connections[key]
				current.Scopes = current.Scopes[:1]
				store.data.Connections[key] = current
				store.mu.Unlock()
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, r.WithContext(identity.WithPrincipal(r.Context(), p)))
			if recorder.Code >= http.StatusBadRequest {
				t.Logf("Hub route %s returned %d: %s", path, recorder.Code, strings.TrimSpace(recorder.Body.String()))
			}
			for key, values := range recorder.Header() {
				for _, value := range values {
					w.Header().Add(key, value)
				}
			}
			w.WriteHeader(recorder.Code)
			_, _ = w.Write(recorder.Body.Bytes())
		}))
	}
	register("/api/v1/internal/mail/read", mailReadSubject, mailReadScope, gmailReadHandler(broker))
	register("/api/v1/internal/mail/modify", mailModifySubject, mailModifyScope, gmailModifyHandler(googleMailModifyBroker{googleMailReadBroker: broker}))
	register("/api/v1/internal/mail/send", mailSendSubject, mailSendScope, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	mailAPI, err := filepath.Abs("../../vrooli-mail/api")
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, "go", "test", "./internal/gmail", "-run", "^TestMailHubSyntheticRoundTrip$", "-count=1", "-v")
	child.Dir = mailAPI
	child.Env = append(os.Environ(), "VROOLI_RUN_MAIL_HUB_JOURNEY=1", "VROOLI_MAIL_TEST_HUB="+server.URL)
	output, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s\nHub requests=%d, provider profile=%d sent searches=%d raw reads=%d modifications=%d sends=%d",
			err, output, requests.Load(), profiles.Load(), searches.Load(), rawReads.Load(), modifications.Load(), sends.Load())
	}
	t.Logf("%s", output)
	if requests.Load() != 6 || profiles.Load() != 1 || searches.Load() != 1 || rawReads.Load() != 1 || modifications.Load() != 1 || sends.Load() != 1 {
		t.Fatalf("Hub requests=%d, provider profile=%d sent searches=%d raw reads=%d modifications=%d sends=%d; expected six Hub requests and one of each provider operation",
			requests.Load(), profiles.Load(), searches.Load(), rawReads.Load(), modifications.Load(), sends.Load())
	}
	t.Log("provider accepted exactly one submission and served one Sent search and one raw message read")
}
