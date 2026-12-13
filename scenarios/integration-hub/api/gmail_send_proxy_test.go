package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestGmailSendBrokerRequiresScopeAndNeverRetriesUncertainSubmission(t *testing.T) {
	store, record, newBroker := newGmailBrokerFixture(t)
	owner := record.Owner
	refreshes, sends := 0, 0
	fail := false
	revokeOnRefresh := false
	transport := testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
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
		sends++
		if req.URL.String() != gmailSendURL || req.Method != "POST" {
			t.Fatalf("provider request %s %s", req.Method, req.URL)
		}
		assertGmailFixtureHeaders(t, req, "application/json")
		var payload struct{ Raw, ThreadID string }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || payload.Raw != "c3ludGhldGlj" || payload.ThreadID != "thread" {
			t.Fatalf("payload %+v %v", payload, err)
		}
		if fail {
			return nil, errors.New("synthetic lost response")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"message","threadId":"thread"}`))}, nil
	})
	broker := googleMailSendBroker{newBroker(transport)}
	input := gmailSendRequest{Owner: owner, Connection: record.ID, Binding: "binding", ThreadID: "thread", Raw: []byte("synthetic")}
	if _, err := broker.Send(context.Background(), input); err == nil || refreshes != 0 || sends != 0 {
		t.Fatal("read scope implied send")
	}
	addScope := func() {
		store.mu.Lock()
		r := store.data.Connections[connectionStoreKey(owner, record.ID)]
		r.Scopes = append(r.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.send", Granted: true})
		store.data.Connections[connectionStoreKey(owner, record.ID)] = r
		store.mu.Unlock()
	}
	addScope()
	revokeOnRefresh = true
	if _, err := broker.Send(context.Background(), input); err == nil || sends != 0 {
		t.Fatal("revoked scope reached provider")
	}
	revokeOnRefresh = false
	addScope()
	receipt, err := broker.Send(context.Background(), input)
	if err != nil || receipt.MessageID != "message" || sends != 1 {
		t.Fatalf("receipt %+v %v sends=%d", receipt, err, sends)
	}
	fail = true
	if _, err := broker.Send(context.Background(), input); err == nil || sends != 2 {
		t.Fatalf("uncertain send retried or accepted: %v sends=%d", err, sends)
	}
}
