package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func TestGoogleCandidateSelectionIsOwnerScopedUnboundAndRestartSafe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	stager := googleCandidateStager{store: store, credentials: creds}
	ctx := context.Background()
	id := strings.Repeat("a", 43)
	if _, err = stager.StageVerified(ctx, "owner", id, "profile", googleauth.GoogleIdentity{Subject: "subject", Email: "person@example.test"}, "synthetic-token", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
		t.Fatal(err)
	}
	if _, err = stager.selectCandidate(ctx, "other", id); err == nil {
		t.Fatal("different owner selected candidate")
	}
	record, err := stager.selectCandidate(ctx, "owner", id)
	if err != nil || record.ConnectorID != "gmail" || record.AccountIdentity != "subject" || len(record.Bindings) != 0 || record.CredentialVersion != "version-1" {
		t.Fatalf("selection %+v %v", record, err)
	}
	if again, err := stager.selectCandidate(ctx, "owner", id); err != nil || again.ID != record.ID || creds.calls != 1 {
		t.Fatalf("repeat %+v calls=%d err=%v", again, creds.calls, err)
	}
	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reloadedStager := googleCandidateStager{store: reloaded, credentials: creds}
	if got, err := reloadedStager.selectCandidate(ctx, "owner", id); err != nil || got.ID != record.ID || got.Owner != "owner" {
		t.Fatalf("restart %+v %v", got, err)
	}
	hub := NewHub(reloaded, creds)
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true, Source: identity.SourceScenarioAuthenticator}
	authenticated := identity.WithPrincipal(ctx, principal)
	list, err := hub.ListConnections(authenticated, connect.NewRequest(&commonv1.ListConnectionsRequest{}))
	if err != nil || len(list.Msg.Connections) != 1 || list.Msg.Connections[0].ConnectorName != "Gmail" || len(list.Msg.Connections[0].SupportedActions) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	mutation := connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: record.ID, CredentialValue: "wrong", BindingScenarioSlug: "vrooli-mail"})
	for name, call := range map[string]func() (any, error){"rotate": func() (any, error) { return hub.RotateConnection(authenticated, mutation) }, "probe": func() (any, error) { return hub.ProbeConnection(authenticated, mutation) }, "revoke": func() (any, error) { return hub.RevokeConnection(authenticated, mutation) }} {
		if _, err = call(); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err = hub.DeleteConnection(authenticated, mutation); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("delete without request ID: %v", err)
	}
}

func TestCandidateSelectionRequiresCurrentCredentialAndVerifiedOwner(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	stager := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("b", 43)
	ctx := context.Background()
	if _, err = stager.StageVerified(ctx, "owner", id, "profile", googleauth.GoogleIdentity{Subject: "sub", Email: "email@example.test"}, "token", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
		t.Fatal(err)
	}
	handler := googleCandidateHandler(stager)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/oauth/candidate", strings.NewReader(`{"candidate_id":"`+id+`"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Fatalf("anonymous %d", response.Code)
	}
	creds.value = ""
	if _, err = stager.selectCandidate(ctx, "owner", id); err == nil || len(store.data.Connections) != 0 {
		t.Fatal("missing credential was selected")
	}
}
