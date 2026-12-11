package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestConnectionOwnerRequiresIndependentHuman(t *testing.T) {
	h := &Hub{}
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	ctx := identity.WithPrincipal(context.Background(), human)
	if owner, err := h.identity(ctx); err != nil || owner != "owner" {
		t.Fatalf("human: %q %v", owner, err)
	}
	agentCtx := provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run", Subject: "owner"})
	if _, err := h.identity(agentCtx); err == nil {
		t.Fatal("agent attribution borrowed a human connection identity")
	}
}

func TestAgentCanRequestAndUseOwnConnectionMetadataGrant(t *testing.T) {
	hub, _ := testHub(t)
	for _, owner := range []string{"owner", "other"} {
		_, err := hub.CreateConnection(humanContext(owner), authed(&commonv1.ConnectionMutationRequest{ConnectionId: owner + "-connection", ConnectorId: openRouterConnector, CredentialValue: "synthetic-secret"}))
		if err != nil {
			t.Fatal(err)
		}
	}
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{"integration-hub:read"}}
	ctx := identity.WithPrincipal(context.Background(), principal)
	_, err := hub.ListConnections(ctx, connect.NewRequest(&commonv1.ListConnectionsRequest{}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "integration-connections-reading") {
		t.Fatalf("missing requestable grant: %v", err)
	}
	principal.Grant = &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"integration.connection.read"}, Targets: []string{"integration-hub:connections/self"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx = identity.WithPrincipal(context.Background(), principal)
	result, err := hub.ListConnections(ctx, connect.NewRequest(&commonv1.ListConnectionsRequest{}))
	if err != nil || len(result.Msg.Connections) != 1 || result.Msg.Connections[0].Id != "owner-connection" || result.Msg.Connections[0].CredentialAuthorityRef != "" || len(result.Msg.Connections[0].SupportedActions) != 0 {
		t.Fatalf("scoped list: %+v %v", result, err)
	}
	if _, err = hub.GetConnection(ctx, connect.NewRequest(&commonv1.GetConnectionRequest{ConnectionId: "other-connection"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("other owner connection exposed: %v", err)
	}
	if _, err = hub.CreateConnection(ctx, connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: "new", ConnectorId: openRouterConnector, CredentialValue: "synthetic"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("read grant permitted mutation: %v", err)
	}
	principal.Grant.Approver = "other"
	if _, err = hub.ListConnections(identity.WithPrincipal(context.Background(), principal), connect.NewRequest(&commonv1.ListConnectionsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("another owner's approval accepted: %v", err)
	}
	principal.Grant.Approver = "owner"
	principal.Grant.ExpiresAt = time.Now().Add(-time.Second)
	if _, err = hub.ListConnections(identity.WithPrincipal(context.Background(), principal), connect.NewRequest(&commonv1.ListConnectionsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expired grant accepted: %v", err)
	}
}
