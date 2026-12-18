package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestProviderAccountResolutionBoundary(t *testing.T) {
	hub, _ := testHub(t)
	const owner = "owner@example.test"
	const body = `{"owner_subject":"owner@example.test","connection_id":"primary"}`
	for id, connector := range map[string]string{"primary": openRouterConnector, "research": "firecrawl"} {
		_, err := hub.CreateConnection(humanContext(owner), authed(&commonv1.ConnectionMutationRequest{ConnectionId: id, ConnectorId: connector, CredentialValue: "fixture-key", RequestId: "add-" + id}))
		if err != nil {
			t.Fatal(err)
		}
	}
	service := func(subject string, scopes ...string) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorService, Subject: subject, Verified: true, Scopes: scopes})
	}
	authorized := service(providerAccountResolverSubject, providerAccountResolverScope)
	check := func(ctx context.Context, method, raw string, want int) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/", strings.NewReader(raw))
		w := httptest.NewRecorder()
		providerAccountResolutionHandler(hub).ServeHTTP(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "fixture-key") {
			t.Fatalf("unexpected response %d, want %d", w.Code, want)
		}
		if want != http.StatusOK {
			if strings.Contains(w.Body.String(), authorityRef(owner, "primary")) {
				t.Fatal("authority reference disclosed on failure")
			}
			return
		}
		var result providerAccountResolveResponse
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.CredentialAuthorityRef != authorityRef(owner, "primary") || result.ConnectorID != openRouterConnector || result.OwnerSubject != owner || result.ConnectionID != "primary" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("incorrect service resolution")
		}
	}
	check(authorized, "GET", body, 405)
	for _, ctx := range []context.Context{t.Context(), humanContext(owner), service("other", providerAccountResolverScope), service(providerAccountResolverSubject)} {
		check(ctx, "POST", body, 403)
	}
	for _, invalid := range []string{"{}", body + body, strings.Replace(body, "}", `,"extra":true}`, 1), strings.Repeat(" ", maxProviderAccountResolveBytes) + body} {
		check(authorized, "POST", invalid, 400)
	}
	check(authorized, "POST", strings.Replace(body, "owner@", "other@", 1), 404)
	check(authorized, "POST", strings.Replace(body, "primary", "research", 1), 404)
	check(authorized, "POST", body, 200)
	if _, err := hub.RevokeConnection(humanContext(owner), authed(&commonv1.ConnectionMutationRequest{ConnectionId: "primary", RequestId: "remove-primary"})); err != nil {
		t.Fatal(err)
	}
	check(authorized, "POST", body, 404)
}
