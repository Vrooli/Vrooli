package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type cleanupCredentials struct {
	multipleCandidateCredentials
	loseOnce bool
	changed  bool
	deletes  int
}

func (c *cleanupCredentials) DeleteExpected(_ context.Context, id, field, version string) error {
	c.deletes++
	if c.changed || field != googleRefreshField || version != "version-1" {
		return errors.New("version conflict")
	}
	delete(c.values, id)
	if c.loseOnce {
		c.loseOnce = false
		return errors.New("lost response")
	}
	return nil
}

func TestGoogleDeleteRequiresUnboundOwnerAndRecoversLostResponse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	creds := &cleanupCredentials{}
	stage := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("a", 43)
	ctx := context.Background()
	if _, err = stage.StageVerified(ctx, "owner", id, "profile", googleauth.GoogleIdentity{Subject: "sub", Email: "owner@example.test"}, "synthetic-token", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
		t.Fatal(err)
	}
	record, err := stage.selectCandidate(ctx, "owner", id)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(store, creds)
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	auth := identity.WithPrincipal(ctx, owner)
	bind := func(operationID string) *connect.Request[commonv1.ConnectionMutationRequest] {
		return connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: record.ID, RequestId: operationID, BindingScenarioSlug: "vrooli-mail", BindingContext: "mailbox"})
	}
	request := func(connection, operationID string) *connect.Request[commonv1.ConnectionMutationRequest] {
		return connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: connection, RequestId: operationID})
	}
	if _, err = hub.BindConnection(auth, bind("bind")); err != nil {
		t.Fatal(err)
	}
	if _, err = hub.DeleteConnection(auth, request(record.ID, "delete")); connect.CodeOf(err) != connect.CodeFailedPrecondition || creds.deletes != 0 {
		t.Fatalf("bound deletion: %v", err)
	}
	if _, err = hub.UnbindConnection(auth, bind("unbind")); err != nil {
		t.Fatal(err)
	}
	other := owner
	other.Subject = "other"
	if _, err = hub.DeleteConnection(identity.WithPrincipal(ctx, other), request(record.ID, "delete")); connect.CodeOf(err) != connect.CodeNotFound || creds.deletes != 0 {
		t.Fatalf("other owner: %v", err)
	}
	creds.changed = true
	if _, err = hub.DeleteConnection(auth, request(record.ID, "delete")); connect.CodeOf(err) != connect.CodeFailedPrecondition || creds.values[record.CredentialAuthorityRef] == "" {
		t.Fatalf("rotated credential: %v", err)
	}
	creds.changed = false
	creds.loseOnce = true
	if _, err = hub.DeleteConnection(auth, request(record.ID, "delete")); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("lost reply: %v", err)
	}
	if len(store.data.Connections) != 1 || len(store.data.GoogleCandidates) != 1 {
		t.Fatal("metadata removed despite uncertain cleanup")
	}
	if _, err = hub.DeleteConnection(auth, request(record.ID, "delete")); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(store.data.Connections) != 0 || len(store.data.GoogleCandidates) != 0 {
		t.Fatal("metadata not removed")
	}
	count := creds.deletes
	store, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	hub = NewHub(store, creds)
	if _, err = hub.DeleteConnection(auth, request(record.ID, "delete")); err != nil || creds.deletes != count {
		t.Fatalf("replay: %v calls=%d", err, creds.deletes)
	}
	if _, err = hub.DeleteConnection(auth, request("different", "delete")); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("request reused: %v", err)
	}
}
