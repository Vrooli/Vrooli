package accounts

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func TestRequireIndependentOwnerOperationUsesExactOwnerGrant(t *testing.T) {
	now := time.Now().UTC()
	principal := identity.Principal{
		Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer",
		Source: identity.SourceScenarioAuthenticator, Verified: true,
		Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour),
	}
	ctx := identity.WithPrincipal(context.Background(), principal)
	got, err := requireIndependentOwnerOperation(ctx, now, "mail.account.register", "vrooli-mail:connection/connection")
	if err != nil || got.OwnerSubject() != principal.OwnerSubject() {
		t.Fatalf("valid owner operation rejected: %+v %v", got, err)
	}

	cases := []struct {
		name   string
		update func(*identity.Principal)
	}{
		{name: "missing capability", update: func(p *identity.Principal) { p.Scopes = nil }},
		{name: "expired principal", update: func(p *identity.Principal) { p.ExpiresAt = now }},
		{name: "untrusted source", update: func(p *identity.Principal) { p.Source = identity.SourceUIFailOpen }},
		{name: "agent is not an owner decision", update: func(p *identity.Principal) { p.Kind = identity.ActorAgent }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := principal
			tc.update(&candidate)
			candidateCtx := identity.WithPrincipal(context.Background(), candidate)
			if _, err := requireIndependentOwnerOperation(candidateCtx, now, "mail.account.register", "vrooli-mail:connection/connection"); err == nil {
				t.Fatal("invalid owner operation was accepted")
			}
		})
	}
}
