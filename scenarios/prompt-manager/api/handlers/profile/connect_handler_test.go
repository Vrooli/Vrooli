package profile

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/profile"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/profile/profile_v1connect"
)

func TestScopeIsolation(t *testing.T) {
	root := t.TempDir()
	get := func(root string, p identity.Principal) string {
		t.Helper()
		h := handler{key: func() ([]byte, error) { return installationKey(root) }}
		ctx := identity.WithPrincipal(context.Background(), p)
		result, err := h.GetLocalProfile(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Msg.StorageScope) != 64 || strings.Contains(result.Msg.String(), "private") || result.Msg.ExpiresAtUnix != p.ExpiresAt.Unix() {
			t.Fatal("invalid profile projection")
		}
		return result.Msg.StorageScope
	}
	p := identity.Principal{Subject: "private-a", Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Verified: true, Email: "private@example.test", ExpiresAt: time.Now().Add(time.Hour)}
	a := get(root, p)
	if get(t.TempDir(), p) == a {
		t.Fatal("shared installation scope")
	}
	p.Email = "new@example.test"
	p.ProviderSessionID = "session-2"
	if get(root, p) != a {
		t.Fatal("scope changed at session rotation")
	}
	p.Subject = "private-b"
	if get(root, p) == a {
		t.Fatal("shared human scope")
	}
	p.Subject = "private-a"
	p.Issuer = "second"
	if get(root, p) == a {
		t.Fatal("shared issuer scope")
	}
}

func TestDeviceProfileOverConnect(t *testing.T) {
	_, mount := NewConnectMount(t.TempDir())
	server := httptest.NewServer(mount)
	defer server.Close()
	client := rpc.NewProfileServiceClient(server.Client(), server.URL)
	req := connect.NewRequest(&pb.GetLocalProfileRequest{})
	req.Header().Set("X-Vrooli-Attribution", "operator-direct")
	resp, err := client.GetLocalProfile(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Msg.Kind != pb.LocalProfileKind_LOCAL_PROFILE_KIND_DEVICE || len(resp.Msg.StorageScope) != 64 || !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("invalid device response")
	}
}

func TestRejectedCallerNeverFallsBackToDevice(t *testing.T) {
	h := handler{key: func() ([]byte, error) { t.Fatal("should not resolve scope"); return nil, nil }}
	ctx := context.Background()
	for _, request := range []context.Context{
		identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true}),
		identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "expired", Verified: true, ExpiresAt: time.Now().Add(-time.Hour)}),
		identity.WithStatus(ctx, identity.Status{FailureClass: identity.FailureInvalid}),
		identity.WithStatus(ctx, identity.Status{State: identity.StateConflict}),
	} {
		if _, err := h.GetLocalProfile(request, nil); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("expected unauthenticated, got %v", err)
		}
	}
}

func TestIdentityFailureKeepsPrivateScopeClosed(t *testing.T) {
	for class, want := range map[identity.FailureClass]connect.Code{
		identity.FailureUnavailable: connect.CodeUnavailable,
		identity.FailureInvalid:     connect.CodeUnauthenticated,
		identity.FailureExpired:     connect.CodeUnauthenticated,
		identity.FailureConflict:    connect.CodeUnauthenticated,
	} {
		ctx := identity.WithStatus(context.Background(), identity.Status{State: identity.StateError, FailureClass: class})
		got, err := (&handler{}).GetLocalProfile(ctx, nil)
		if got != nil || connect.CodeOf(err) != want {
			t.Errorf("%v: expected no profile and %v, got %v", class, want, err)
		}
	}
}
