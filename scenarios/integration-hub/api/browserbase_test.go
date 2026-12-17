package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type referenceOnlyKeys struct {
	*fakeCredentials
	version string
}

func (s *referenceOnlyKeys) activeReferenceVersion(_ context.Context, ref, field string) (string, error) {
	if field != credentialField || !strings.HasPrefix(ref, "vrooli/integration-hub/owners/") {
		return "", errNotFound
	}
	return s.version, nil
}
func (*referenceOnlyKeys) Status(context.Context, string, string) (CredentialStatus, error) {
	panic("a grant read must never probe a credential value")
}

func TestBrowserbasePrivateGrantLifecycle(t *testing.T) {
	h, credentials := testHub(t)
	keys := &referenceOnlyKeys{credentials, "version-one"}
	h.credentials = keys
	owner := humanContext("human-one")
	mutation := func() *connect.Request[commonv1.ConnectionMutationRequest] {
		return authed(&commonv1.ConnectionMutationRequest{ConnectionId: "shared-browser", ConnectorId: "browserbase", BindingScenarioSlug: "device-control", BindingContext: "local-browser", RequiredScopes: []string{browserbase.Scope}})
	}
	create := func(ctx context.Context) {
		req := mutation()
		req.Msg.CredentialValue = "synthetic-key"
		if _, err := h.CreateConnection(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	bind := func(ctx context.Context) {
		if _, err := h.BindConnection(ctx, mutation()); err != nil {
			t.Fatal(err)
		}
	}
	create(owner)
	variant := fmt.Sprintf("bb-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Setenv(cliutil.EnvInstanceVariant, variant)
	namespace := localhttp.ScenarioNamespace("integration-hub")
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	server := http.Server{Handler: http.HandlerFunc(h.resolveBrowserGrant)}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(&server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	resolver := browserbase.LocalResolver()
	resolve := func(allowed bool) browserbase.Grant {
		t.Helper()
		grant, err := resolver.Resolve(t.Context(), "shared-browser")
		if (err == nil) != allowed {
			t.Fatalf("grant allowed = %t, want %t", err == nil, allowed)
		}
		return grant
	}
	resolve(false)
	if _, err := h.BindConnection(humanContext("human-two"), mutation()); err == nil {
		t.Fatal("cross-owner binding")
	}
	if _, err := h.BindConnection(context.Background(), mutation()); err == nil {
		t.Fatal("anonymous binding")
	}
	wrong := mutation()
	wrong.Msg.RequiredScopes = []string{"search"}
	if _, err := h.BindConnection(owner, wrong); err == nil {
		t.Fatal("foreign scope")
	}
	wrong = mutation()
	wrong.Msg.BindingContext = "other"
	if _, err := h.BindConnection(owner, wrong); err == nil {
		t.Fatal("foreign context")
	}
	bind(owner)
	first := resolve(true)
	t.Setenv(cliutil.EnvInstanceVariant, variant+"-other")
	if _, err := browserbase.LocalResolver().Resolve(t.Context(), "shared-browser"); err == nil {
		t.Fatal("another variant resolved a paid grant")
	}
	t.Setenv(cliutil.EnvInstanceVariant, variant)
	ref, err := first.Reference()
	if err != nil || ref != authorityRef("human-one", "shared-browser") || first.Version != "version-one" {
		t.Fatal("unbound reference")
	}
	data, _ := json.Marshal(first)
	if bytes.Contains(data, []byte("synthetic-key")) || bytes.Contains(data, []byte("human-one")) {
		t.Fatal("grant disclosed a secret or subject")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", browserbase.Path, strings.NewReader(`{"connection_id":"shared-browser"}`))
	req.Header.Set("X-Vrooli-Local-HTTP-Role", "owner")
	h.resolveBrowserGrant(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatal("public role spoof")
	}
	personal := browserbase.Resolver{Transport: localhttp.NewScenarioBrowserTransport(namespace)}
	if _, err := personal.Resolve(t.Context(), "shared-browser"); err == nil {
		t.Fatal("personal browser read metadata")
	}
	if _, err := h.UnbindConnection(owner, mutation()); err != nil {
		t.Fatal(err)
	}
	resolve(false)
	bind(owner)
	if second := resolve(true); second.ID == first.ID {
		t.Fatal("unbind revived the old approval")
	}
	keys.version = "version-two"
	resolve(false)
	bind(owner)
	resolve(true)
	secondOwner := humanContext("human-two")
	create(secondOwner)
	resolve(true)
	bind(secondOwner)
	resolve(false)
	if _, err := h.UnbindConnection(secondOwner, mutation()); err != nil {
		t.Fatal(err)
	}
	resolve(true)
	rotate := mutation()
	rotate.Msg.CredentialValue = "replacement"
	if _, err := h.RotateConnection(owner, rotate); err != nil {
		t.Fatal(err)
	}
	resolve(false)
	bind(owner)
	resolve(true)
	if _, err := h.RevokeConnection(owner, mutation()); err != nil {
		t.Fatal(err)
	}
	resolve(false)
}
