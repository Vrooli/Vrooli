package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func TestGmailBindingIsReadOnlyExplicitDurableAndIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	stage := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("c", 43)
	ctx := context.Background()
	if _, err = stage.StageVerified(ctx, "owner", id, "profile", googleauth.GoogleIdentity{Subject: "sub", Email: "x@example.test"}, "token", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
		t.Fatal(err)
	}
	record, err := stage.selectCandidate(ctx, "owner", id)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(store, creds)
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	auth := identity.WithPrincipal(ctx, owner)
	request := func(requestID, slug, context string, scopes ...string) *connect.Request[commonv1.ConnectionMutationRequest] {
		return connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: record.ID, RequestId: requestID, BindingScenarioSlug: slug, BindingContext: context, RequiredScopes: scopes})
	}
	if _, err = hub.BindConnection(auth, request("bad", "other", "mailbox")); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("other target: %v", err)
	}
	if _, err = hub.BindConnection(auth, request("send", "vrooli-mail", "mailbox", "https://www.googleapis.com/auth/gmail.send")); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("send escalation: %v", err)
	}
	creds.value = ""
	if _, err = hub.BindConnection(auth, request("missing", "vrooli-mail", "mailbox")); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("missing credential: %v", err)
	}
	creds.value = "token"
	bound, err := hub.BindConnection(auth, request("bind-1", "vrooli-mail", "mailbox"))
	if err != nil || len(bound.Msg.Connection.Bindings) != 1 {
		t.Fatalf("bind %+v %v", bound, err)
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	hub = NewHub(reopened, creds)
	got, err := hub.GetConnection(auth, connect.NewRequest(&commonv1.GetConnectionRequest{ConnectionId: record.ID}))
	if err != nil || len(got.Msg.Connection.Bindings) != 1 {
		t.Fatalf("restart %+v %v", got, err)
	}
	if _, err = hub.UnbindConnection(auth, request("bind-1", "vrooli-mail", "mailbox")); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("request reuse: %v", err)
	}
	unbound, err := hub.UnbindConnection(auth, request("unbind-1", "vrooli-mail", "mailbox"))
	if err != nil || len(unbound.Msg.Connection.Bindings) != 0 {
		t.Fatalf("unbind %+v %v", unbound, err)
	}
	replay, err := hub.BindConnection(auth, request("bind-1", "vrooli-mail", "mailbox"))
	if err != nil || len(replay.Msg.Connection.Bindings) != 0 {
		t.Fatalf("old request rebound: %+v %v", replay, err)
	}
	if creds.calls != 1 || creds.value != "token" {
		t.Fatal("binding modified the provider credential")
	}
}
