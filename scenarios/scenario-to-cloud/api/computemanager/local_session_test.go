package computemanager

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vrooli/api-core/authn"
	actor "github.com/vrooli/api-core/identity"
)

func TestLocalSessionConfinedToVerifiedDesktopAndLoopback(t *testing.T) {
	var leaked atomic.Bool
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer sink.Close()
	var received atomic.Bool
	cfg := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("fixture-session")}}
	server := httptest.NewServer(authn.Middleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := authn.RequireHuman(r.Context())
		received.Store(err == nil && p.Source == actor.SourcePersonalLocal)
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	})))
	defer server.Close()
	for _, tc := range []struct {
		name   string
		kind   actor.ActorKind
		source actor.AuthSource
		want   bool
	}{
		{"desktop", actor.ActorHuman, actor.SourcePersonalLocal, true},
		{"shared", actor.ActorHuman, actor.SourceScenarioAuthenticator, false},
		{"agent", actor.ActorAgent, actor.SourcePersonalLocal, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leaked.Store(false)
			received.Store(false)
			ctx := actor.WithPrincipal(context.Background(), actor.Principal{Kind: tc.kind, Subject: "fixture", Source: tc.source, Verified: true})
			ctx = WithLocalSession(ctx, http.Header{"Authorization": {"LocalSession fixture-session"}})
			client := NewWithResolver(server.Client(), func(context.Context) (string, error) {
				return strings.Replace(server.URL, "127.0.0.1", "localhost", 1), nil
			})
			_, _ = client.GetInstance(ctx, "vm")
			if received.Load() != tc.want {
				t.Fatalf("verified session = %t, want %t", received.Load(), tc.want)
			}
			if tc.want {
				if leaked.Load() {
					t.Fatal("session client followed redirect")
				}
				client.ResolveURL = func(context.Context) (string, error) { return "https://example.invalid", nil }
				if _, err := client.instanceService(ctx); err == nil {
					t.Fatal("session client allowed remote host")
				}
			}
		})
	}
}
