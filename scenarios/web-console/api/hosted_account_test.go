package main

import (
	"context"
	"encoding/json"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	"web-console/internal/sessionstore"
)

func TestHostedAccountVerifiedWorkspace(t *testing.T) {
	ctx := context.Background()
	sessions := sessionstore.NewInMemory()
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "local-user", ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"web-console:write"}}
	meta := sessionstore.Metadata{ID: "workspace", Owner: p.Subject, Status: sessionstore.StatusLive}
	if err := sessions.Save(ctx, meta); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in lpbsidentity.HostedRequest
		if r.URL.Path != lpbsidentity.HostedAccountPath || r.Header.Get("Authorization") != "Bearer fixture" || json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Principal) != 64 || in.Workspace != meta.ID {
			t.Error("invalid hosted exchange")
		}
		if in.Action == "resume" {
			http.Redirect(w, r, "/unexpected", 307)
			return
		}
		_, _ = w.Write([]byte(`{"status":"pending","request_id":"fixture"}`))
	}))
	defer server.Close()
	c := hostedAccountClient{sessions: sessions, authority: server.URL, transport: server.Client().Transport, token: func(context.Context) (string, error) { calls++; return "fixture", nil }}
	exchange := func(actor identity.Principal, action string) error {
		_, err := c.flow("web-console-one", nil).Exchange(identity.WithPrincipal(ctx, actor), meta.ID, lpbsidentity.HostedRequest{Action: action, Principal: "forged", Workspace: "forged"})
		return err
	}
	if err := exchange(p, "begin"); err != nil {
		t.Fatal(err)
	}
	if err := exchange(p, "resume"); err != hostedaccount.ErrUnavailable {
		t.Fatal("followed redirect")
	}
	tunnel := p
	tunnel.Source = identity.SourceCloudflareAccess
	tunnel.CanonicalSubject = p.Subject
	if err := exchange(tunnel, "begin"); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*identity.Principal){
		func(a *identity.Principal) { a.Source = identity.SourceCloudflareAccess },
		func(a *identity.Principal) { a.Source = identity.SourceCloudflareAccess; a.CanonicalSubject = "other" },
		func(a *identity.Principal) { a.Subject = "other" },
		func(a *identity.Principal) { a.Source = identity.SourceUIFailOpen },
		func(a *identity.Principal) { a.Kind = identity.ActorService },
		func(a *identity.Principal) { a.ExpiresAt = time.Now().Add(-time.Minute) },
		func(a *identity.Principal) { a.Scopes = []string{"web-console:read"} },
	} {
		actor := p
		modify(&actor)
		if err := exchange(actor, "begin"); err != hostedaccount.ErrOwner {
			t.Fatal("unverified owner accepted")
		}
	}
	if err := sessions.MarkArchived(ctx, meta.ID, time.Now(), "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := exchange(p, "begin"); err != hostedaccount.ErrOwner || calls != 3 {
		t.Fatalf("archived session: %v calls %d", err, calls)
	}
}
