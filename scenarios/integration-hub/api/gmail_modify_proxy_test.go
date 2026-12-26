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

func TestGmailModifyBrokerRequiresScopeAndChecksRevocation(t *testing.T) {
	store, record, newBroker := newGmailBrokerFixture(t)
	owner := record.Owner
	refreshes, modifications := 0, 0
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
		modifications++
		if req.URL.String() != gmailModifyURL+"message/modify" || req.Method != "POST" {
			t.Fatalf("provider request %s %s", req.Method, req.URL)
		}
		assertGmailFixtureHeaders(t, req, "application/json")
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
	broker := googleMailModifyBroker{newBroker(transport)}
	input := gmailModifyRequest{Owner: owner, Connection: record.ID, Binding: "binding", MessageID: "message", Action: "unarchive"}
	if _, err := broker.Modify(context.Background(), input); err == nil || refreshes != 0 || modifications != 0 {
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
	if _, err := broker.Modify(context.Background(), input); err == nil || modifications != 0 {
		t.Fatal("revoked scope reached provider")
	}
	revokeOnRefresh = false
	addScope()
	receipt, err := broker.Modify(context.Background(), input)
	if err != nil || receipt.MessageID != "message" || modifications != 1 {
		t.Fatalf("receipt %+v %v modifications=%d", receipt, err, modifications)
	}
	fail = true
	if _, err := broker.Modify(context.Background(), input); err == nil || modifications != 2 {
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
