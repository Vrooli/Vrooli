package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestValidAccountActorSharesTrustedIdentityFloor(t *testing.T) {
	now := time.Now().UTC()
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: now.Add(time.Hour)}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true, ExpiresAt: now.Add(time.Hour)}
	if !ValidAccountActor(human, now) || !ValidAccountActor(agent, now) {
		t.Fatal("valid human or delegated account actor rejected")
	}
	for name, candidate := range map[string]identity.Principal{
		"unknown source":   {Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceUnknown, Verified: true},
		"fail-open source": {Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceUIFailOpen, Verified: true},
		"expired":          {Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: now},
		"ownerless agent":  {Kind: identity.ActorAgent, Subject: "run", Source: identity.SourceAgentProvenance, Verified: true},
	} {
		t.Run(name, func(t *testing.T) {
			if ValidAccountActor(candidate, now) {
				t.Fatal("invalid account actor accepted")
			}
		})
	}
}

type exactAuthority struct{}

func (exactAuthority) AuthorizeOperation(_ context.Context, _ identity.Principal, capability, operation, target string) error {
	if capability == "vrooli-mail:read" && operation == "mail.message.read" && target == "vrooli-mail:account/a" {
		return nil
	}
	return authn.ErrOperation
}

func TestPairedAuthorityAndBindingPolicyWorkWithoutAmbientScopes(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	ctx := authn.WithRequestOperationAuthority(identity.WithPrincipal(context.Background(), agent), exactAuthority{})
	p, err := RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", "a")
	if err != nil {
		t.Fatal(err)
	}
	grants := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding}
	if ok, err := grants.CanRead(ctx, p, "a"); err != nil || !ok {
		t.Fatalf("read through shared authority: %v %v", ok, err)
	}
	if ok, err := grants.CanDraft(ctx, p, "a"); err != nil || ok {
		t.Fatalf("read authority granted draft: %v %v", ok, err)
	}
}

func TestAccountCapabilityAdmitsOnlyTheVerifiedExactOperation(t *testing.T) {
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Source: identity.SourceAgentProvenance}
	ctx := authn.WithRequestOperationAuthority(identity.WithPrincipal(context.Background(), agent), exactAuthority{})
	if p, err := RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", "a"); err != nil || p.Subject != "run" {
		t.Fatalf("scoped proof: %+v %v", p, err)
	}
	if _, err := RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", "b"); err == nil {
		t.Fatal("wrong account accepted")
	}
	if _, err := RequireAccountCapability(ctx, "vrooli-mail:write", "mail.draft.write", "a"); err == nil {
		t.Fatal("wrong operation accepted")
	}
	if _, err := RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", ""); err == nil {
		t.Fatal("unscoped proof accepted")
	}
}

func TestRequireAccountActorComposesPairedOperationAndOwner(t *testing.T) {
	now := time.Now().UTC()
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Source: identity.SourceAgentProvenance}
	ctx := authn.WithRequestOperationAuthority(identity.WithPrincipal(context.Background(), agent), exactAuthority{})
	actor, err := RequireAccountActorForOwner(ctx, "vrooli-mail:read", "mail.message.read", "a", "owner", now)
	if err != nil || actor.Subject != "run" {
		t.Fatalf("exact paired operation rejected: %+v %v", actor, err)
	}
	if _, err = RequireAccountActorForOwner(ctx, "vrooli-mail:read", "mail.message.read", "a", "another-owner", now); err == nil {
		t.Fatal("paired operation was accepted for another owner")
	}
	if _, err = RequireAccountActorForOwner(ctx, "vrooli-mail:read", "mail.message.read", "b", "owner", now); err == nil {
		t.Fatal("paired operation was accepted for another account")
	}
}
