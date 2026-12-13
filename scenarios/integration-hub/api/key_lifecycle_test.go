package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestKeyLifecycle(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-001] [REQ:INTEGRATION-HUB-P2-001]
	for _, spec := range keycatalog.All() {
		t.Run(spec.ID, func(t *testing.T) {
			hub, store := testHub(t)
			ctx := humanContext("operator")
			created, err := hub.CreateConnection(ctx, authed(&commonv1.ConnectionMutationRequest{ConnectorId: spec.ID, CredentialValue: "private-value", RequestId: "retry"}))
			if err != nil {
				t.Fatal(err)
			}
			c := created.Msg.Connection
			if c.ConnectorName != spec.Name || !strings.HasPrefix(c.Id, spec.ID+"-") || strings.Contains(c.String(), "private-value") {
				t.Fatalf("invalid metadata %v", c)
			}
			req := authed(&commonv1.ConnectionMutationRequest{ConnectionId: c.Id, RequestId: "retry", BindingScenarioSlug: "web-search", RequiredScopes: []string{spec.Scope}})
			bound, err := hub.BindConnection(ctx, req)
			if err != nil || len(bound.Msg.Connection.Bindings) != 1 {
				t.Fatalf("bind: %v %v", bound, err)
			}
			if _, err := hub.ProbeConnection(humanContext("other"), req); err == nil {
				t.Fatal("probe crossed identities")
			}
			store.unavailable = true
			probe, err := hub.ProbeConnection(ctx, req)
			if err != nil || probe.Msg.Connection.ReasonCode != "credential_authority_unavailable" {
				t.Fatalf("outage: %v %v", probe, err)
			}
			store.unavailable = false
			probe, err = hub.ProbeConnection(ctx, req)
			if err != nil || probe.Msg.Connection.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
				t.Fatalf("recovery: %v %v", probe, err)
			}
			if _, err := hub.RevokeConnection(ctx, req); err != nil {
				t.Fatal(err)
			}
			probe, err = hub.ProbeConnection(ctx, req)
			if err != nil || probe.Msg.Connection.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED {
				t.Fatalf("revocation: %v %v", probe, err)
			}
			req.Msg.RequestId = "new"
			if _, err := hub.BindConnection(ctx, req); err == nil {
				t.Fatal("revoked key bound")
			}
		})
	}
}

func TestFailedCreateCannotReplaySuccess(t *testing.T) {
	hub, authority := testHub(t)
	hub.store.path = filepath.Dir(hub.store.path)
	for i := 0; i < 2; i++ {
		_, err := hub.CreateConnection(humanContext("operator"), authed(&commonv1.ConnectionMutationRequest{ConnectorId: "firecrawl", CredentialValue: "fixture", RequestId: "one"}))
		if err == nil || authority.provisions != 0 || len(hub.store.data.Connections) != 0 || len(hub.store.data.Requests) != 0 {
			t.Fatal("failed write retained metadata")
		}
	}
}

func TestConnectorPinnedMutations(t *testing.T) {
	h, keys := testHub(t)
	ctx := humanContext("owner")
	_, err := h.CreateConnection(ctx, authed(&commonv1.ConnectionMutationRequest{ConnectorId: "firecrawl", ConnectionId: "shared", CredentialValue: "original"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(context.Context, *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error){
		h.ProbeConnection, h.RefreshConnection, h.RotateConnection, h.RevokeConnection, h.DeleteConnection,
	} {
		req := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "shared", ConnectorId: "openrouter", CredentialValue: "wrong"})
		if _, err := mutate(ctx, req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatalf("mismatch allowed: %v", err)
		}
	}
	if keys.values[authorityRef("owner", "shared")+":"+credentialField] != "original" {
		t.Fatal("provider mismatch changed key")
	}
	got, err := h.GetConnection(ctx, authed(&commonv1.GetConnectionRequest{ConnectionId: "shared"}))
	if err != nil || got.Msg.Connection.ReasonCode != "provider_unchecked" {
		t.Fatal("expected intact, unchecked connection")
	}
}

func TestUncertainKeyChangesSurviveRestart(t *testing.T) {
	for _, op := range []string{"provision", "rotate", "revoke", "delete"} {
		t.Run(op, func(t *testing.T) {
			h, keys := testHub(t)
			ctx := humanContext("owner")
			req := authed(&commonv1.ConnectionMutationRequest{ConnectorId: "firecrawl", ConnectionId: "study", CredentialValue: "fixture", RequestId: "attempt"})
			if op != "provision" {
				if _, err := h.CreateConnection(ctx, req); err != nil {
					t.Fatal(err)
				}
				r, _ := h.authorizedRecord("owner", "study")
				r.ProviderCheck = &providerCheck{State: "accepted", CheckedAt: h.now()}
				if err := h.persistLocked(r, false, "", ""); err != nil {
					t.Fatal(err)
				}
			}
			keys.unavailable = true
			mutate := h.CreateConnection
			switch op {
			case "rotate":
				mutate = h.RotateConnection
			case "revoke":
				mutate = h.RevokeConnection
			case "delete":
				mutate = h.DeleteConnection
			}
			if _, err := mutate(ctx, req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("expected authority failure, got %v", err)
			}
			store, err := NewStore(h.store.path)
			if err != nil {
				t.Fatal(err)
			}
			h.store = store
			r, err := h.authorizedRecord("owner", "study")
			if err != nil || r.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED || r.ReasonCode != op+"_pending" || r.ProviderCheck != nil || r.LastVerifiedAt != "" {
				t.Fatal("uncertain key still appears usable or was lost")
			}
			keys.unavailable = false
			if op == "delete" || op == "revoke" {
				got, err := h.ProbeConnection(ctx, req)
				if err != nil || got.Msg.Connection.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
					t.Fatal("probe reactivated pending removal")
				}
			}
			if op == "provision" {
				mutate = h.RotateConnection
			}
			if _, err := mutate(ctx, req); err != nil {
				t.Fatal(err)
			}
			r, err = h.authorizedRecord("owner", "study")
			if op == "delete" {
				if err == nil {
					t.Fatal("retry did not delete")
				}
			} else if err != nil || strings.HasSuffix(r.ReasonCode, "_pending") {
				t.Fatal("retry did not finish")
			}
		})
	}
}
